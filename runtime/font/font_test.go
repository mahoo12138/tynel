package font

import (
	"testing"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	rtgfx "github.com/Mahoo12138/tynel/runtime/gfx"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

func TestFontBridgeLayoutEmitAndRender(t *testing.T) {
	t.Setenv("TYNEL_GFX", "cpu")
	handle := FontLayoutText("Hello 世界 🚀", "", 20, 0, 0, false)
	if handle <= 0 {
		t.Fatal("FontLayoutText returned invalid handle")
	}
	defer FontLayoutDestroy(handle)

	if FontLayoutWidth(handle) <= 0 || FontLayoutHeight(handle) <= 0 {
		t.Fatalf("unexpected layout size: %.2fx%.2f", FontLayoutWidth(handle), FontLayoutHeight(handle))
	}
	if FontLayoutLineCount(handle) != 1 {
		t.Fatalf("line count = %d, want 1", FontLayoutLineCount(handle))
	}

	cx := FontLayoutCaretX(handle, 6)
	cy := FontLayoutCaretY(handle, 6)
	ch := FontLayoutCaretHeight(handle, 6)
	if ch <= 0 {
		t.Fatalf("caret height = %.2f, want > 0", ch)
	}
	if hit := FontLayoutHitTest(handle, cx, cy+ch*0.5); hit != 6 {
		t.Fatalf("HitTest round-trip = %d, want 6", hit)
	}
	if selCnt := FontLayoutSelectionCount(handle, 0, 8); selCnt != 1 {
		t.Fatalf("SelectionCount = %d, want 1", selCnt)
	}
	if FontLayoutSelectionWidth(handle, 0, 8, 0) <= 0 {
		t.Fatal("expected positive selection width")
	}

	// Build a Display List buffer and emit glyphs directly into it
	enc := scene.NewEncoder(512)
	enc.Reset(scene.PackRGBA(15, 23, 42, 255))
	buf := rtbytes.FromSlice(enc.Bytes())

	color := rtgfx.GfxPackRgba(248, 250, 252, 255)
	emitted := FontLayoutEmitGlyphs(handle, buf, 12, 12, color, 2.0)
	if emitted <= 0 {
		t.Fatalf("expected emitted glyphs > 0, got %d", emitted)
	}
	if FontAtlasR8Count() <= 0 || FontAtlasColorCount() <= 0 {
		t.Fatalf("expected non-empty R8 (%d) and Color (%d) atlases", FontAtlasR8Count(), FontAtlasColorCount())
	}

	ren := rtgfx.GfxCreateRenderer()
	defer rtgfx.GfxDestroyRenderer(ren)

	out := rtgfx.GfxRenderOffscreen(ren, buf, 400, 100, 2.0)
	if len(out.Data()) != 400*100*4 {
		t.Fatalf("offscreen buffer len = %d, want %d", len(out.Data()), 400*100*4)
	}
	if rtgfx.GfxLastInstanceCount(ren) != emitted {
		t.Fatalf("GfxLastInstanceCount = %d, want %d", rtgfx.GfxLastInstanceCount(ren), emitted)
	}

	// Ensure rendered pixels differ from background
	nonBg := 0
	px := out.Data()
	for i := 0; i < len(px); i += 4 {
		if px[i+0] != 42 || px[i+1] != 23 || px[i+2] != 15 {
			nonBg++
		}
	}
	if nonBg < 80 {
		t.Fatalf("expected >= 80 rendered glyph pixels, got %d", nonBg)
	}
}
