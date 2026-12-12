//go:build !(darwin && arm64)

package coretext

func layoutPlatform(text string, opts Options) *Layout { return nil }

func rasterizeGlyph(backend string, g GlyphInfo, scale float32) ([]byte, int, int, float32, float32, error) {
	bmp, w, h, bx, by := rasterizeFallbackGlyph(g, scale)
	return bmp, w, h, bx, by, nil
}
