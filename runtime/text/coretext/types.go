// Package coretext 提供零 cgo（CGO_ENABLED=0）的 macOS CoreText 文本排版、
// 多行断行/省略号截断、UTF-16 坐标命中测试、选区矩形计算与 CoreGraphics 字形光栅化，
// 并在非 darwin/arm64 或无头回退模式下提供确定性纯 Go 排版回退实现。
package coretext

import (
	"sync"
	"unicode/utf16"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

// Options 控制一次文本排版的参数。
type Options struct {
	FontName string  // 空串表示系统默认 UI 字体（San Francisco + 系统 CJK/Emoji 回退）
	FontSize float64 // 逻辑字号（pt），默认 14
	MaxWidth float64 // <= 0 表示单行不换行
	MaxLines int     // <= 0 表示不限制行数
	Ellipsis bool    // 超过 MaxLines 且截断时在末行末尾追加省略号
}

// GlyphInfo 描述排版后单个已定位字形（含其实际解析出的字体与坐标）。
type GlyphInfo struct {
	FontRef  uintptr // CoreText CTFontRef（已 retain 至 Layout 生命周期）或回退字体 ID
	FontID   uint64  // 稳定字体标识，用作 Atlas GlyphKey
	GlyphID  uint32
	IsColor  bool    // true 表示彩色字形（如 Apple Color Emoji）
	X        float32 // 相对于行左边界的逻辑 X 坐标
	Y        float32 // 相对于行基线的逻辑 Y 偏移
	FontSize float32
}

// Line 描述排版后的单行度量与字形序列。
type Line struct {
	Index      int
	StartUTF16 int // 相对原文本的 UTF-16 码元起始下标（与 Tynel string 零转换对齐）
	EndUTF16   int // 相对原文本的 UTF-16 码元结束下标（半开区间）
	Y          float32
	BaselineY  float32
	Ascent     float32
	Descent    float32
	Leading    float32
	Width      float32
	Height     float32
	Glyphs     []GlyphInfo

	// 行内每个 UTF-16 码元位置的水平偏移表（长度 = EndUTF16 - StartUTF16 + 1），
	// 用于零跨 FFI 耗时完成高频 HitTest、CaretRect 与 SelectionRects 查询。
	CharOffsets []float32
}

type cachedAtlasGlyph struct {
	relX, relY float32
	w, h       float32
	u0, v0     float32
	u1, v1     float32
	atlasKind  scene.AtlasKind
}

// Layout 表示一次多行文本排版结果。
type Layout struct {
	Text      string
	UTF16Len  int
	Width     float32
	Height    float32
	Lines     []Line
	backend   string // "coretext" or "fallback"
	releaseFn func() // 释放持有的 CoreText 字体引用

	cacheMu       sync.Mutex
	utf16Units    []uint16
	cachedAtlases *atlas.Set
	cachedScaleQ  uint16
	cachedR8Rev   uint64
	cachedBGRARev uint64
	cachedGlyphs  []cachedAtlasGlyph
}

// Release 释放排版结果持有的原生字体引用（可安全重复调用）。
func (l *Layout) Release() {
	if l != nil && l.releaseFn != nil {
		l.releaseFn()
		l.releaseFn = nil
	}
}

// Backend 返回执行本次排版的后端名称（"coretext" 或 "fallback"）。
func (l *Layout) Backend() string {
	if l == nil {
		return ""
	}
	return l.backend
}

func (l *Layout) getUTF16Units() []uint16 {
	l.cacheMu.Lock()
	units := l.utf16Units
	if units == nil && len(l.Text) > 0 {
		units = utf16.Encode([]rune(l.Text))
		l.utf16Units = units
	}
	l.cacheMu.Unlock()
	return units
}

// HitTest 将局部逻辑坐标 (x, y) 映射到最近的 UTF-16 码元偏移（与 Tynel string 偏移一致）。
func (l *Layout) HitTest(x, y float32) int {
	if l == nil || len(l.Lines) == 0 {
		return 0
	}
	// 1. 二分定位目标行 O(log(lines))
	lineIdx := len(l.Lines) - 1
	if y < 0 {
		lineIdx = 0
	} else {
		lo, hi := 0, len(l.Lines)-1
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if y < l.Lines[mid].Y+l.Lines[mid].Height {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		lineIdx = lo
	}
	ln := l.Lines[lineIdx]
	if len(ln.CharOffsets) == 0 {
		return ln.StartUTF16
	}
	if x <= ln.CharOffsets[0] {
		return ln.StartUTF16
	}
	last := len(ln.CharOffsets) - 1
	if x >= ln.CharOffsets[last] {
		return ln.StartUTF16 + last
	}
	// 2. 二分查找行内最近合法 UTF-16 码点边界 O(log L)（跳过低代理项）
	units := l.getUTF16Units()
	lo, hi := 0, last
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if ln.CharOffsets[mid] < x {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	right := lo
	for right <= last && isLowSurrogateAt(units, ln.StartUTF16+right) {
		right++
	}
	left := lo - 1
	for left >= 0 && isLowSurrogateAt(units, ln.StartUTF16+left) {
		left--
	}
	bestIdx := 0
	bestDist := float32(1e30)
	if left >= 0 {
		d := x - ln.CharOffsets[left]
		if d < 0 {
			d = -d
		}
		bestIdx = left
		bestDist = d
	}
	if right <= last {
		d := x - ln.CharOffsets[right]
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestIdx = right
		}
	}
	return ln.StartUTF16 + bestIdx
}

// CaretRect 返回指定 UTF-16 码元偏移处的光标矩形。
func (l *Layout) CaretRect(utf16Offset int) scene.Rect {
	if l == nil || len(l.Lines) == 0 {
		return scene.Rect{X: 0, Y: 0, W: 1.5, H: 16}
	}
	if utf16Offset < 0 {
		utf16Offset = 0
	}
	if utf16Offset > l.UTF16Len {
		utf16Offset = l.UTF16Len
	}
	for i, ln := range l.Lines {
		isLast := i == len(l.Lines)-1
		if utf16Offset >= ln.StartUTF16 && (utf16Offset < ln.EndUTF16 || (isLast && utf16Offset <= ln.EndUTF16)) {
			rel := utf16Offset - ln.StartUTF16
			x := float32(0)
			if rel >= 0 && rel < len(ln.CharOffsets) {
				x = ln.CharOffsets[rel]
			} else if len(ln.CharOffsets) > 0 {
				x = ln.CharOffsets[len(ln.CharOffsets)-1]
			}
			return scene.Rect{X: x, Y: ln.Y, W: 1.5, H: ln.Height}
		}
	}
	last := l.Lines[len(l.Lines)-1]
	return scene.Rect{X: last.Width, Y: last.Y, W: 1.5, H: last.Height}
}

// SelectionRects 计算 [startUTF16, endUTF16) 区间覆盖的逐行高亮矩形列表。
func (l *Layout) SelectionRects(startUTF16, endUTF16 int) []scene.Rect {
	if l == nil || len(l.Lines) == 0 {
		return nil
	}
	if startUTF16 > endUTF16 {
		startUTF16, endUTF16 = endUTF16, startUTF16
	}
	if startUTF16 < 0 {
		startUTF16 = 0
	}
	if endUTF16 > l.UTF16Len {
		endUTF16 = l.UTF16Len
	}
	if startUTF16 == endUTF16 {
		return nil
	}
	var rects []scene.Rect
	for _, ln := range l.Lines {
		segStart := maxInt(startUTF16, ln.StartUTF16)
		segEnd := minInt(endUTF16, ln.EndUTF16)
		if segStart >= segEnd {
			continue
		}
		x0 := offsetInLine(ln, segStart)
		x1 := offsetInLine(ln, segEnd)
		if x1 < x0 {
			x0, x1 = x1, x0
		}
		if x1 > x0 {
			rects = append(rects, scene.Rect{
				X: x0,
				Y: ln.Y,
				W: x1 - x0,
				H: ln.Height,
			})
		}
	}
	return rects
}

// EmitGlyphs 将排版结果中的全部字形按需光栅化进图集，并生成可直接编码进 Display List 的 scene.Glyph 列表。
func (l *Layout) EmitGlyphs(originX, originY float32, color scene.RGBA, scale float32, atlases *atlas.Set) ([]scene.Glyph, error) {
	if l == nil || atlases == nil || len(l.Lines) == 0 {
		return nil, nil
	}
	if scale <= 0 {
		scale = 1
	}
	scaleQ := uint16(scale*4 + 0.5)
	var r8Rev, bgraRev uint64
	if atlases.R8 != nil {
		r8Rev = atlases.R8.Revision()
	}
	if atlases.BGRA8 != nil {
		bgraRev = atlases.BGRA8.Revision()
	}

	l.cacheMu.Lock()
	if l.cachedAtlases == atlases && l.cachedScaleQ == scaleQ && l.cachedR8Rev == r8Rev && l.cachedBGRARev == bgraRev {
		cached := l.cachedGlyphs
		l.cacheMu.Unlock()
		out := make([]scene.Glyph, len(cached))
		for i, cg := range cached {
			out[i] = scene.Glyph{
				Bounds: scene.Rect{
					X: originX + cg.relX,
					Y: originY + cg.relY,
					W: cg.w,
					H: cg.h,
				},
				U0:        cg.u0,
				V0:        cg.v0,
				U1:        cg.u1,
				V1:        cg.v1,
				Color:     color,
				AtlasKind: cg.atlasKind,
			}
		}
		return out, nil
	}
	l.cacheMu.Unlock()

	invScale := 1.0 / scale
	cached := make([]cachedAtlasGlyph, 0, len(l.Text))
	out := make([]scene.Glyph, 0, len(l.Text))

	for _, ln := range l.Lines {
		for _, g := range ln.Glyphs {
			fmtKind := atlas.FormatR8
			targetAtlas := atlases.R8
			atlasKind := scene.AtlasR8
			if g.IsColor {
				fmtKind = atlas.FormatBGRA8
				targetAtlas = atlases.BGRA8
				atlasKind = scene.AtlasBGRA8
			}
			key := atlas.GlyphKey{
				FontID:        g.FontID,
				GlyphID:       g.GlyphID,
				SizeQuarterPx: uint32(g.FontSize*4 + 0.5),
				ScaleQuarter:  scaleQ,
				Format:        fmtKind,
			}
			entry, ok := targetAtlas.Lookup(key)
			if !ok {
				bmp, bw, bh, bx, by, err := rasterizeGlyph(l.backend, g, scale)
				if err != nil {
					return nil, err
				}
				entry, _, err = targetAtlas.Insert(key, bw, bh, bx, by, 0, bmp)
				if err != nil {
					return nil, err
				}
			}
			if entry.W == 0 || entry.H == 0 {
				continue
			}
			relX := g.X + entry.BearingX
			relY := ln.BaselineY - g.Y - entry.BearingY
			w := float32(entry.W) * invScale
			h := float32(entry.H) * invScale
			cached = append(cached, cachedAtlasGlyph{
				relX:      relX,
				relY:      relY,
				w:         w,
				h:         h,
				u0:        entry.U0,
				v0:        entry.V0,
				u1:        entry.U1,
				v1:        entry.V1,
				atlasKind: atlasKind,
			})
			out = append(out, scene.Glyph{
				Bounds: scene.Rect{
					X: originX + relX,
					Y: originY + relY,
					W: w,
					H: h,
				},
				U0:        entry.U0,
				V0:        entry.V0,
				U1:        entry.U1,
				V1:        entry.V1,
				Color:     color,
				AtlasKind: atlasKind,
			})
		}
	}

	if atlases.R8 != nil {
		r8Rev = atlases.R8.Revision()
	}
	if atlases.BGRA8 != nil {
		bgraRev = atlases.BGRA8.Revision()
	}
	l.cacheMu.Lock()
	l.cachedAtlases = atlases
	l.cachedScaleQ = scaleQ
	l.cachedR8Rev = r8Rev
	l.cachedBGRARev = bgraRev
	l.cachedGlyphs = cached
	l.cacheMu.Unlock()
	return out, nil
}

func offsetInLine(ln Line, utf16Idx int) float32 {
	rel := utf16Idx - ln.StartUTF16
	if rel <= 0 || len(ln.CharOffsets) == 0 {
		return 0
	}
	if rel >= len(ln.CharOffsets) {
		return ln.CharOffsets[len(ln.CharOffsets)-1]
	}
	return ln.CharOffsets[rel]
}

func isLowSurrogateAt(units []uint16, idx int) bool {
	return idx > 0 && idx < len(units) &&
		units[idx] >= 0xDC00 && units[idx] <= 0xDFFF &&
		units[idx-1] >= 0xD800 && units[idx-1] <= 0xDBFF
}

// clampToUTF16Boundary 确保下标不落在 UTF-16 代理对中间。
func clampToUTF16Boundary(s string, idx int) int {
	if idx <= 0 {
		return 0
	}
	units := utf16.Encode([]rune(s))
	if idx >= len(units) {
		return len(units)
	}
	if units[idx] >= 0xDC00 && units[idx] <= 0xDFFF && idx > 0 && units[idx-1] >= 0xD800 && units[idx-1] <= 0xDBFF {
		return idx - 1
	}
	return idx
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
