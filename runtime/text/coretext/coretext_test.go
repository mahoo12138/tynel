package coretext

import (
	"runtime"
	"testing"
	"unicode/utf16"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

func TestShapeMixedScriptAndEmoji(t *testing.T) {
	t.Setenv("TYNEL_FONT", "")
	text := "Hello 世界 こんにちは 🚀"
	lay := LayoutText(text, Options{FontSize: 18})
	defer lay.Release()

	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		if lay.Backend() != "coretext" {
			t.Fatalf("expected coretext backend on darwin/arm64, got %q", lay.Backend())
		}
	}
	wantUTF16 := len(utf16.Encode([]rune(text)))
	if lay.UTF16Len != wantUTF16 {
		t.Fatalf("UTF16Len = %d, want %d", lay.UTF16Len, wantUTF16)
	}
	if len(lay.Lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lay.Lines))
	}
	if lay.Width <= 0 || lay.Height <= 0 {
		t.Fatalf("expected positive layout size, got %.2fx%.2f", lay.Width, lay.Height)
	}

	ln := lay.Lines[0]
	if len(ln.Glyphs) == 0 {
		t.Fatal("expected non-empty glyph list")
	}
	hasColor := false
	hasGray := false
	fontIDs := map[uint64]bool{}
	for _, g := range ln.Glyphs {
		fontIDs[g.FontID] = true
		if g.IsColor {
			hasColor = true
		} else {
			hasGray = true
		}
	}
	if !hasGray {
		t.Fatal("expected grayscale glyphs for Latin/CJK text")
	}
	if !hasColor {
		t.Fatal("expected color emoji glyph for 🚀")
	}
	if lay.Backend() == "coretext" && len(fontIDs) < 2 {
		t.Fatalf("expected CoreText font fallback across Latin/CJK/Emoji, only got %d distinct FontID", len(fontIDs))
	}
}

func TestShapeMultilineWrapMaxLinesEllipsis(t *testing.T) {
	text := "Tynel 原生渲染引擎支持多行自动换行、中英文混排以及超长文本的省略号截断测试。"

	lay := LayoutText(text, Options{
		FontSize: 16,
		MaxWidth: 160,
	})
	defer lay.Release()
	if len(lay.Lines) < 2 {
		t.Fatalf("expected multiple wrapped lines at MaxWidth=160, got %d (width=%.1f)", len(lay.Lines), lay.Width)
	}
	for i := 1; i < len(lay.Lines); i++ {
		if lay.Lines[i].Y <= lay.Lines[i-1].Y {
			t.Fatalf("line %d Y=%.2f should be below line %d Y=%.2f", i, lay.Lines[i].Y, i-1, lay.Lines[i-1].Y)
		}
	}

	trunc := LayoutText(text, Options{
		FontSize: 16,
		MaxWidth: 160,
		MaxLines: 2,
		Ellipsis: true,
	})
	defer trunc.Release()
	if len(trunc.Lines) != 2 {
		t.Fatalf("expected exactly 2 lines with MaxLines=2, got %d", len(trunc.Lines))
	}
	if trunc.Height >= lay.Height {
		t.Fatalf("truncated height %.2f should be smaller than full height %.2f", trunc.Height, lay.Height)
	}
}

func TestHitTestCaretAndSelectionRoundTrip(t *testing.T) {
	text := "Hi世界🚀!"
	// UTF-16 indices: H(0) i(1) 世(2) 界(3) 🚀(4..5) !(6) end(7)
	for _, mode := range []string{"", "fallback"} {
		t.Run("mode="+mode, func(t *testing.T) {
			t.Setenv("TYNEL_FONT", mode)
			lay := LayoutText(text, Options{FontSize: 18})
			defer lay.Release()

			// Valid UTF-16 codepoint boundaries (skip index 5 inside surrogate pair 🚀)
			validOffsets := []int{0, 1, 2, 3, 4, 6, 7}
			prevX := float32(-1)
			for _, off := range validOffsets {
				caret := lay.CaretRect(off)
				if caret.H <= 0 {
					t.Fatalf("caret height at %d must be positive, got %.2f", off, caret.H)
				}
				if caret.X < prevX {
					t.Fatalf("caret X went backwards at offset %d: %.2f < %.2f", off, caret.X, prevX)
				}
				prevX = caret.X

				hit := lay.HitTest(caret.X, caret.Y+caret.H*0.5)
				if hit == 5 {
					t.Fatalf("HitTest landed inside UTF-16 surrogate pair at index 5")
				}
				if hit != off {
					t.Fatalf("HitTest round-trip at offset %d (x=%.2f): got %d", off, caret.X, hit)
				}
			}

			if got := lay.HitTest(-50, -10); got != 0 {
				t.Fatalf("HitTest(-50, -10) = %d, want 0", got)
			}
			if got := lay.HitTest(9999, 9999); got != lay.UTF16Len {
				t.Fatalf("HitTest(9999, 9999) = %d, want %d", got, lay.UTF16Len)
			}

			sel := lay.SelectionRects(2, 6)
			if len(sel) != 1 || sel[0].W <= 0 || sel[0].H <= 0 {
				t.Fatalf("expected 1 positive selection rect for [2,6), got %+v", sel)
			}
			selRev := lay.SelectionRects(6, 2)
			if len(selRev) != 1 || selRev[0] != sel[0] {
				t.Fatalf("reversed selection %+v != forward selection %+v", selRev, sel)
			}
			if empty := lay.SelectionRects(3, 3); len(empty) != 0 {
				t.Fatalf("expected empty selection for [3,3), got %+v", empty)
			}
		})
	}
}

func TestMultilineSelectionRects(t *testing.T) {
	text := "First line\nSecond line\nThird line"
	lay := LayoutText(text, Options{FontSize: 16})
	defer lay.Release()
	if len(lay.Lines) != 3 {
		t.Fatalf("expected 3 explicit lines, got %d", len(lay.Lines))
	}
	rects := lay.SelectionRects(3, len(text)-3)
	if len(rects) != 3 {
		t.Fatalf("expected 3 selection rects across 3 lines, got %d: %+v", len(rects), rects)
	}
	for i, r := range rects {
		if r.W <= 0 || r.H <= 0 {
			t.Fatalf("selection rect %d invalid: %+v", i, r)
		}
	}
}

func TestEmitGlyphsRasterizationAndAtlasCache(t *testing.T) {
	text := "Hello 中文 🚀"
	lay := LayoutText(text, Options{FontSize: 20})
	defer lay.Release()

	atlases := atlas.NewSet(512)
	color := scene.PackRGBA(25, 51, 76, 255)

	glyphs1, err := lay.EmitGlyphs(10, 20, color, 2.0, atlases)
	if err != nil {
		t.Fatalf("EmitGlyphs first call failed: %v", err)
	}
	if len(glyphs1) == 0 {
		t.Fatal("expected emitted glyphs")
	}

	r8Count := atlases.R8.Count()
	bgraCount := atlases.BGRA8.Count()
	if r8Count == 0 {
		t.Fatal("expected R8 grayscale glyphs in atlas")
	}
	if bgraCount == 0 {
		t.Fatal("expected BGRA8 color emoji glyph in atlas")
	}

	r8NonZero := 0
	for _, b := range atlases.R8.Pixels() {
		if b != 0 {
			r8NonZero++
		}
	}
	if r8NonZero == 0 {
		t.Fatal("R8 atlas pixels are all zero after CoreGraphics rasterization")
	}
	bgraNonZero := 0
	for _, b := range atlases.BGRA8.Pixels() {
		if b != 0 {
			bgraNonZero++
		}
	}
	if bgraNonZero == 0 {
		t.Fatal("BGRA8 atlas pixels are all zero after CoreGraphics emoji rasterization")
	}

	revR8 := atlases.R8.Revision()
	revBGRA := atlases.BGRA8.Revision()

	glyphs2, err := lay.EmitGlyphs(10, 20, color, 2.0, atlases)
	if err != nil {
		t.Fatalf("EmitGlyphs second call failed: %v", err)
	}
	if len(glyphs2) != len(glyphs1) {
		t.Fatalf("second EmitGlyphs count %d != first %d", len(glyphs2), len(glyphs1))
	}
	if atlases.R8.Count() != r8Count || atlases.BGRA8.Count() != bgraCount {
		t.Fatalf("expected cache hit: counts changed R8 %d->%d, BGRA8 %d->%d",
			r8Count, atlases.R8.Count(), bgraCount, atlases.BGRA8.Count())
	}
	if atlases.R8.Revision() != revR8 || atlases.BGRA8.Revision() != revBGRA {
		t.Fatal("expected atlas revisions unchanged on cache hit")
	}
}

func TestEmptyTextAndDoubleRelease(t *testing.T) {
	lay := LayoutText("", Options{FontSize: 14})
	if lay.UTF16Len != 0 || lay.Width != 0 {
		t.Fatalf("unexpected empty layout metrics: len=%d w=%.2f", lay.UTF16Len, lay.Width)
	}
	if hit := lay.HitTest(10, 10); hit != 0 {
		t.Fatalf("empty HitTest = %d, want 0", hit)
	}
	lay.Release()
	lay.Release()
}
