package coretext

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/gfx/raster"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

func TestCoreTextToAtlasToDisplayListToRasterizer(t *testing.T) {
	text := "Hello 中文 🚀"
	lay := LayoutText(text, Options{FontSize: 22})
	defer lay.Release()

	atlases := atlas.NewSet(512)
	textColor := scene.PackRGBA(240, 244, 248, 255)
	glyphs, err := lay.EmitGlyphs(16, 16, textColor, 2.0, atlases)
	if err != nil {
		t.Fatalf("EmitGlyphs failed: %v", err)
	}
	if len(glyphs) == 0 {
		t.Fatal("expected emitted glyphs")
	}

	bgColor := scene.PackRGBA(18, 24, 38, 255)
	enc := scene.NewEncoder(2048)
	enc.Reset(bgColor)
	for _, g := range glyphs {
		enc.Glyph(g)
	}

	sc, err := scene.Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("scene.Decode failed: %v", err)
	}
	if len(sc.Commands) != len(glyphs) {
		t.Fatalf("decoded %d commands, want %d", len(sc.Commands), len(glyphs))
	}

	const physW, physH = 480, 120
	img := raster.RenderWithAtlas(sc, physW, physH, 2.0, atlases)

	// Verify rendered pixels differ from background (both bright grayscale text & colored emoji)
	bgR, bgG, bgB := byte(18), byte(24), byte(38)
	litPixels := 0
	coloredEmojiPixels := 0
	for i := 0; i < len(img.Pixels); i += 4 {
		b, g, r := img.Pixels[i+0], img.Pixels[i+1], img.Pixels[i+2]
		if r != bgR || g != bgG || b != bgB {
			litPixels++
		}
		// Emoji pixels have distinct hue (large channel spread, unlike neutral light gray text)
		maxC := maxByte(r, maxByte(g, b))
		minC := minByte(r, minByte(g, b))
		if int(maxC)-int(minC) > 40 {
			coloredEmojiPixels++
		}
	}
	if litPixels < 100 {
		t.Fatalf("expected >= 100 rendered text pixels, got %d", litPixels)
	}
	if coloredEmojiPixels < 20 {
		t.Fatalf("expected >= 20 colored emoji pixels, got %d", coloredEmojiPixels)
	}
}

func maxByte(a, b byte) byte {
	if a > b {
		return a
	}
	return b
}

func minByte(a, b byte) byte {
	if a < b {
		return a
	}
	return b
}
