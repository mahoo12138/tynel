// Package coretext 提供零 cgo（CGO_ENABLED=0）的 macOS CoreText 文本排版、
// 多行断行/省略号截断、UTF-16 坐标命中测试、选区矩形计算与 CoreGraphics 字形光栅化，
// 并在非 darwin/arm64 或无头回退模式下提供确定性纯 Go 排版回退实现。
package coretext

import (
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

// Layout 表示一次多行文本排版结果。
type Layout struct {
	Text      string
	UTF16Len  int
	Width     float32
	Height    float32
	Lines     []Line
	backend   string // "coretext" or "fallback"
	releaseFn func() // 释放持有的 CoreText 字体引用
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

// HitTest 将局部逻辑坐标 (x, y) 映射到最近的 UTF-16 码元偏移（与 Tynel string 偏移一致）。
func (l *Layout) HitTest(x, y float32) int {
	if l == nil || len(l.Lines) == 0 {
		return 0
	}
	// 1. 定位目标行
	lineIdx := len(l.Lines) - 1
	if y < 0 {
		lineIdx = 0
	} else {
		for i, ln := range l.Lines {
			if y < ln.Y+ln.Height {
				lineIdx = i
				break
			}
		}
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
	// 2. 在行内合法 UTF-16 码点边界中找最近落点（跳过低代理项，避免吸附回代理对起点）
	units := utf16.Encode([]rune(l.Text))
	bestIdx := 0
	bestDist := float32(1e30)
	for i, ox := range ln.CharOffsets {
		absIdx := ln.StartUTF16 + i
		if isLowSurrogateAt(units, absIdx) {
			continue
		}
		d := x - ox
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist = d
			bestIdx = i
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
			invScale := 1.0 / scale
			out = append(out, scene.Glyph{
				Bounds: scene.Rect{
					X: originX + g.X + entry.BearingX,
					Y: originY + ln.BaselineY - g.Y - entry.BearingY,
					W: float32(entry.W) * invScale,
					H: float32(entry.H) * invScale,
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
