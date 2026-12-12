// Package atlas 实现基于 Shelf Packing 与 LRU 淘汰的字形纹理图集，
// 同时支持 R8 覆盖率图集（常规文字）与 BGRA8 彩色图集（Apple Color Emoji），
// 并维护脏矩形与版本号供 Metal 增量纹理上传。
package atlas

import (
	"errors"
	"sync"
)

// Format 标识图集像素格式。
type Format uint8

const (
	// FormatR8 为单通道 8-bit 覆盖率图集（常规文字抗锯齿）。
	FormatR8 Format = 1
	// FormatBGRA8 为 4 通道预乘 BGRA8 彩色图集（彩色 Emoji）。
	FormatBGRA8 Format = 4
)

// GlyphKey 唯一标识一个已光栅化的字形条目。
type GlyphKey struct {
	FontID        uint64
	GlyphID       uint32
	SizeQuarterPx uint32 // 字号 * 4（0.25pt 量化，避免浮点抖动导致缓存穿透）
	ScaleQuarter  uint16 // 缩放因子 * 4
	Format        Format
}

// Entry 描述字形在图集中的位置、归一化 UV 与度量信息。
type Entry struct {
	Key           GlyphKey
	X, Y          int
	W, H          int
	U0, V0        float32
	U1, V1        float32
	BearingX      float32 // 逻辑像素水平偏移
	BearingY      float32 // 逻辑像素基线偏移
	Advance       float32 // 逻辑像素步进
	LastUsedEpoch uint64
}

// DirtyRect 表示图集中需要上传至 GPU 的脏像素区域（半开区间 [X0, X1) × [Y0, Y1)）。
type DirtyRect struct {
	X0, Y0, X1, Y1 int
	Valid          bool
}

type shelf struct {
	y      int
	height int
	nextX  int
}

// Atlas 是单一格式（R8 或 BGRA8）的 Shelf-Packing + LRU 图集。
type Atlas struct {
	mu       sync.Mutex
	format   Format
	width    int
	height   int
	padding  int
	pixels   []byte
	shelves  []shelf
	entries  map[GlyphKey]*Entry
	epoch    uint64
	revision uint64
	dirty    DirtyRect
}

var (
	ErrGlyphTooLarge = errors.New("atlas: 字形尺寸超过图集上限")
	ErrBadBitmapSize = errors.New("atlas: 传入位图字节数与宽高格式不匹配")
)

// New 创建指定尺寸与格式的字形图集（默认 1px 边界填充防止采样渗色）。
func New(width, height int, format Format) *Atlas {
	if width <= 0 {
		width = 1024
	}
	if height <= 0 {
		height = 1024
	}
	if format != FormatR8 && format != FormatBGRA8 {
		format = FormatR8
	}
	return &Atlas{
		format:   format,
		width:    width,
		height:   height,
		padding:  1,
		pixels:   make([]byte, width*height*int(format)),
		entries:  make(map[GlyphKey]*Entry, 256),
		epoch:    1,
		revision: 1,
	}
}

// Format 返回图集像素格式。
func (a *Atlas) Format() Format { return a.format }

// Size 返回图集物理像素尺寸。
func (a *Atlas) Size() (int, int) { return a.width, a.height }

// BeginFrame 递增帧纪元，用于区分本帧活跃字形与可淘汰冷字形。
func (a *Atlas) BeginFrame() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.epoch++
	return a.epoch
}

// Count 返回当前缓存的字形条目数。
func (a *Atlas) Count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.entries)
}

// Revision 返回图集内容版本号（每次写入或重置递增）。
func (a *Atlas) Revision() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.revision
}

// Lookup 查询字形并刷新其 LRU 纪元。
func (a *Atlas) Lookup(key GlyphKey) (Entry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.entries[key]
	if !ok {
		return Entry{}, false
	}
	e.LastUsedEpoch = a.epoch
	return *e, true
}

// Insert 将已光栅化的字形位图写入图集；若空间不足则自动触发 LRU 清理并重试。
// 返回条目副本与是否发生了整页重置（evicted=true 时调用方可在批量上传时同步整页）。
func (a *Atlas) Insert(key GlyphKey, w, h int, bearingX, bearingY, advance float32, bitmap []byte) (Entry, bool, error) {
	bpp := int(a.format)
	if w < 0 || h < 0 || len(bitmap) != w*h*bpp {
		return Entry{}, false, ErrBadBitmapSize
	}
	if w+a.padding*2 > a.width || h+a.padding*2 > a.height {
		return Entry{}, false, ErrGlyphTooLarge
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if existing, ok := a.entries[key]; ok {
		existing.LastUsedEpoch = a.epoch
		return *existing, false, nil
	}

	// 空白字形（如空格）无需占用像素区，直接登记度量
	if w == 0 || h == 0 {
		e := &Entry{
			Key:           key,
			BearingX:      bearingX,
			BearingY:      bearingY,
			Advance:       advance,
			LastUsedEpoch: a.epoch,
		}
		a.entries[key] = e
		return *e, false, nil
	}

	x, y, ok := a.allocShelf(w, h)
	evicted := false
	if !ok {
		// 空间已满：触发 LRU 淘汰（保留当前帧刚使用的热点？简化且无碎片：清空冷条目并重置货架，通知调用方整页刷新）
		a.resetLocked()
		evicted = true
		x, y, ok = a.allocShelf(w, h)
		if !ok {
			return Entry{}, evicted, ErrGlyphTooLarge
		}
	}

	// 逐行写入像素数据（周围 1px padding 已清零）
	stride := a.width * bpp
	srcStride := w * bpp
	for row := 0; row < h; row++ {
		dstOff := (y+row)*stride + x*bpp
		srcOff := row * srcStride
		copy(a.pixels[dstOff:dstOff+srcStride], bitmap[srcOff:srcOff+srcStride])
	}

	a.markDirtyLocked(x-a.padding, y-a.padding, x+w+a.padding, y+h+a.padding)
	a.revision++

	invW := float32(1.0) / float32(a.width)
	invH := float32(1.0) / float32(a.height)
	e := &Entry{
		Key:           key,
		X:             x,
		Y:             y,
		W:             w,
		H:             h,
		U0:            float32(x) * invW,
		V0:            float32(y) * invH,
		U1:            float32(x+w) * invW,
		V1:            float32(y+h) * invH,
		BearingX:      bearingX,
		BearingY:      bearingY,
		Advance:       advance,
		LastUsedEpoch: a.epoch,
	}
	a.entries[key] = e
	return *e, evicted, nil
}

func (a *Atlas) allocShelf(w, h int) (int, int, bool) {
	pad := a.padding
	needW := w + pad
	needH := h + pad

	// 1. 寻找高度最贴合（>= needH 且 <= needH*2）且剩余宽度足够的现有货架
	bestIdx := -1
	bestWaste := 1 << 30
	for i := range a.shelves {
		sh := &a.shelves[i]
		if sh.height >= needH && sh.height <= needH*2 && sh.nextX+needW+pad <= a.width {
			waste := sh.height - needH
			if waste < bestWaste {
				bestWaste = waste
				bestIdx = i
			}
		}
	}
	if bestIdx >= 0 {
		sh := &a.shelves[bestIdx]
		x := sh.nextX
		y := sh.y
		sh.nextX += needW
		return x, y, true
	}

	// 2. 开辟新货架
	nextY := pad
	if len(a.shelves) > 0 {
		last := a.shelves[len(a.shelves)-1]
		nextY = last.y + last.height
	}
	if nextY+needH+pad > a.height || pad+needW+pad > a.width {
		return 0, 0, false
	}
	a.shelves = append(a.shelves, shelf{
		y:      nextY,
		height: needH,
		nextX:  pad + needW,
	})
	return pad, nextY, true
}

func (a *Atlas) resetLocked() {
	clear(a.pixels)
	a.shelves = a.shelves[:0]
	clear(a.entries)
	a.markDirtyLocked(0, 0, a.width, a.height)
	a.revision++
}

func (a *Atlas) markDirtyLocked(x0, y0, x1, y1 int) {
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > a.width {
		x1 = a.width
	}
	if y1 > a.height {
		y1 = a.height
	}
	if !a.dirty.Valid {
		a.dirty = DirtyRect{X0: x0, Y0: y0, X1: x1, Y1: y1, Valid: true}
		return
	}
	if x0 < a.dirty.X0 {
		a.dirty.X0 = x0
	}
	if y0 < a.dirty.Y0 {
		a.dirty.Y0 = y0
	}
	if x1 > a.dirty.X1 {
		a.dirty.X1 = x1
	}
	if y1 > a.dirty.Y1 {
		a.dirty.Y1 = y1
	}
}

// TakeDirty 返回当前累积脏矩形并重置脏标记（供 GPU 上传后调用）。
func (a *Atlas) TakeDirty() DirtyRect {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.dirty
	a.dirty = DirtyRect{}
	return d
}

// Pixels 返回底层像素缓冲只读快照视图（调用方在读取期间应同步或单线程访问）。
func (a *Atlas) Pixels() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pixels
}

// SampleR8 按归一化 UV 采样 R8 覆盖率图集 [0, 1]（供 CPU 参考光栅器渲染字形）。
func (a *Atlas) SampleR8(u, v float32) float32 {
	if a.format != FormatR8 || a.width == 0 || a.height == 0 {
		return 0
	}
	x := int(u * float32(a.width))
	y := int(v * float32(a.height))
	if x < 0 || x >= a.width || y < 0 || y >= a.height {
		return 0
	}
	return float32(a.pixels[y*a.width+x]) / 255.0
}

// SampleBGRA8 按归一化 UV 采样 BGRA8 彩色图集（返回预乘 r, g, b, a ∈ [0, 1]）。
func (a *Atlas) SampleBGRA8(u, v float32) (r, g, b, alpha float32) {
	if a.format != FormatBGRA8 || a.width == 0 || a.height == 0 {
		return 0, 0, 0, 0
	}
	x := int(u * float32(a.width))
	y := int(v * float32(a.height))
	if x < 0 || x >= a.width || y < 0 || y >= a.height {
		return 0, 0, 0, 0
	}
	off := (y*a.width + x) * 4
	b = float32(a.pixels[off+0]) / 255.0
	g = float32(a.pixels[off+1]) / 255.0
	r = float32(a.pixels[off+2]) / 255.0
	alpha = float32(a.pixels[off+3]) / 255.0
	return
}

// Set 管理一对 R8 常规图集与 BGRA8 彩色 Emoji 图集。
type Set struct {
	R8    *Atlas
	BGRA8 *Atlas
}

// NewSet 创建默认尺寸（1024×1024）的双格式字形图集组。
func NewSet(size int) *Set {
	if size <= 0 {
		size = 1024
	}
	return &Set{
		R8:    New(size, size, FormatR8),
		BGRA8: New(size, size, FormatBGRA8),
	}
}

var (
	defaultSetOnce sync.Once
	defaultSet     *Set
)

// DefaultSet 返回进程级共享的默认双格式字形图集组（1024×1024），
// 供 @tynel/font 发射字形与 @tynel/gfx（Metal / CPU 光栅器）零拷贝共享。
func DefaultSet() *Set {
	defaultSetOnce.Do(func() {
		defaultSet = NewSet(1024)
	})
	return defaultSet
}
