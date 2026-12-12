package coretext

import (
	"os"
	"unicode/utf16"
)

// LayoutText 使用当前平台后端（darwin/arm64 默认 CoreText；TYNEL_FONT=fallback 或非 darwin 使用确定性回退）执行多行文本排版。
func LayoutText(text string, opts Options) *Layout {
	if opts.FontSize <= 0 {
		opts.FontSize = 14
	}
	if os.Getenv("TYNEL_FONT") == "fallback" {
		return layoutFallback(text, opts)
	}
	if l := layoutPlatform(text, opts); l != nil {
		return l
	}
	return layoutFallback(text, opts)
}

func layoutFallback(text string, opts Options) *Layout {
	size := float32(opts.FontSize)
	ascent := size * 0.8
	descent := size * 0.2
	leading := size * 0.2
	lineH := ascent + descent + leading

	runes := []rune(text)
	utf16Units := utf16.Encode(runes)
	totalUTF16 := len(utf16Units)

	if len(runes) == 0 {
		return &Layout{
			Text:     text,
			UTF16Len: 0,
			Width:    0,
			Height:   lineH,
			Lines: []Line{{
				Index:       0,
				StartUTF16:  0,
				EndUTF16:    0,
				Y:           0,
				BaselineY:   ascent,
				Ascent:      ascent,
				Descent:     descent,
				Leading:     leading,
				Height:      lineH,
				CharOffsets: []float32{0},
			}},
			backend: "fallback",
		}
	}

	runeWidth := func(r rune) float32 {
		if r == '\n' {
			return 0
		}
		if r >= 0x2E80 { // CJK / Emoji 宽字符
			return size
		}
		return size * 0.6
	}

	var lines []Line
	curX := float32(0)
	lineStartUTF16 := 0
	curUTF16 := 0
	var glyphs []GlyphInfo
	offsets := []float32{0}

	flushLine := func(endUTF16 int) {
		idx := len(lines)
		y := float32(idx) * lineH
		lines = append(lines, Line{
			Index:       idx,
			StartUTF16:  lineStartUTF16,
			EndUTF16:    endUTF16,
			Y:           y,
			BaselineY:   y + ascent,
			Ascent:      ascent,
			Descent:     descent,
			Leading:     leading,
			Width:       curX,
			Height:      lineH,
			Glyphs:      glyphs,
			CharOffsets: offsets,
		})
		curX = 0
		glyphs = nil
		offsets = []float32{0}
	}

	maxW := float32(opts.MaxWidth)
	for _, r := range runes {
		uLen := 1
		if r > 0xFFFF {
			uLen = 2
		}
		if r == '\n' {
			flushLine(curUTF16)
			curUTF16 += uLen
			lineStartUTF16 = curUTF16
			if opts.MaxLines > 0 && len(lines) >= opts.MaxLines {
				break
			}
			continue
		}
		rw := runeWidth(r)
		if maxW > 0 && curX > 0 && curX+rw > maxW {
			flushLine(curUTF16)
			lineStartUTF16 = curUTF16
			if opts.MaxLines > 0 && len(lines) >= opts.MaxLines {
				break
			}
		}
		if r != ' ' {
			glyphs = append(glyphs, GlyphInfo{
				FontID:   1,
				GlyphID:  uint32(r),
				IsColor:  r >= 0x1F300,
				X:        curX,
				Y:        0,
				FontSize: size,
			})
		}
		curX += rw
		curUTF16 += uLen
		if uLen == 2 {
			offsets = append(offsets, curX, curX)
		} else {
			offsets = append(offsets, curX)
		}
	}

	if opts.MaxLines <= 0 || len(lines) < opts.MaxLines {
		if len(lines) == 0 || lineStartUTF16 < totalUTF16 || len(glyphs) > 0 {
			flushLine(curUTF16)
		}
	}

	maxLineW := float32(0)
	for _, ln := range lines {
		if ln.Width > maxLineW {
			maxLineW = ln.Width
		}
	}
	return &Layout{
		Text:     text,
		UTF16Len: totalUTF16,
		Width:    maxLineW,
		Height:   float32(len(lines)) * lineH,
		Lines:    lines,
		backend:  "fallback",
	}
}

// rasterizeFallbackGlyph 生成确定性占位字形位图（用于无 CoreText 环境或回退测试）。
func rasterizeFallbackGlyph(g GlyphInfo, scale float32) (bmp []byte, w, h int, bearingX, bearingY float32) {
	w = int(g.FontSize*0.6*scale + 0.5)
	if g.GlyphID >= 0x2E80 {
		w = int(g.FontSize*scale + 0.5)
	}
	h = int(g.FontSize*0.8*scale + 0.5)
	if w < 2 {
		w = 2
	}
	if h < 2 {
		h = 2
	}
	if g.IsColor {
		bmp = make([]byte, w*h*4)
		for i := 0; i < len(bmp); i += 4 {
			bmp[i+0] = 60  // B
			bmp[i+1] = 180 // G
			bmp[i+2] = 255 // R
			bmp[i+3] = 255 // A
		}
	} else {
		bmp = make([]byte, w*h)
		for i := range bmp {
			bmp[i] = 220
		}
	}
	return bmp, w, h, 0, float32(h) / scale
}
