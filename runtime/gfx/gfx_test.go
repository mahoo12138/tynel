package gfx

import (
	"testing"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

func TestGfxOffscreenRenderAndStats(t *testing.T) {
	t.Setenv("TYNEL_GFX", "cpu")
	id := GfxCreateRenderer()
	if id <= 0 {
		t.Fatalf("GfxCreateRenderer 返回无效 ID: %d", id)
	}
	defer GfxDestroyRenderer(id)

	if got := GfxRendererBackend(id); got != "cpu" {
		t.Fatalf("期望 cpu 后端，实际 %q", got)
	}

	enc := scene.NewEncoder(256)
	enc.Reset(scene.RGBA(GfxPackRgba(10, 20, 30, 255)))
	enc.Quad(scene.Quad{
		Bounds:      scene.Rect{X: 10, Y: 10, W: 40, H: 40},
		BgColor:     scene.RGBA(GfxPackRgba(200, 100, 50, 255)),
		Radii:       scene.Radii{TL: 4, TR: 4, BR: 4, BL: 4},
		CornerStyle: scene.CornerSquircle,
	})

	dl := rtbytes.FromSlice(enc.Bytes())
	pixels := GfxRenderOffscreen(id, dl, 64, 64, 1.0)
	if len(pixels.Data()) != 64*64*4 {
		t.Fatalf("离屏像素字节数 = %d, want %d", len(pixels.Data()), 64*64*4)
	}
	// 检查 Quad 中心 (30, 30) -> BGRA(50, 100, 200, 255)
	off := (30*64 + 30) * 4
	p := pixels.Data()
	if p[off+0] != 50 || p[off+1] != 100 || p[off+2] != 200 || p[off+3] != 255 {
		t.Fatalf("中心像素异常: BGRA=%v", p[off:off+4])
	}
	if GfxLastInstanceCount(id) != 1 || GfxLastDrawCallCount(id) != 1 {
		t.Fatalf("统计异常: draws=%d instances=%d", GfxLastDrawCallCount(id), GfxLastInstanceCount(id))
	}
}
