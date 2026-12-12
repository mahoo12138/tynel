package metal

import (
	"testing"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

func TestBuildBatchesAndTenThousandQuads(t *testing.T) {
	if got := unsafe.Sizeof(GpuPrimitive{}); got != 96 {
		t.Fatalf("GpuPrimitive 大小应为 96 字节，实际 %d", got)
	}
	if got := unsafe.Sizeof(FrameUniforms{}); got != 16 {
		t.Fatalf("FrameUniforms 大小应为 16 字节，实际 %d", got)
	}

	// 验证裁剪分批与合并
	enc := scene.NewEncoder(512)
	enc.Reset(scene.PackRGBA(0, 0, 0, 255))
	enc.Shadow(scene.Shadow{Bounds: scene.Rect{X: 10, Y: 10, W: 50, H: 40}, BlurRadius: 8})
	enc.Quad(scene.Quad{Bounds: scene.Rect{X: 10, Y: 10, W: 50, H: 40}})
	enc.PushClip(scene.Rect{X: 20, Y: 20, W: 100, H: 80})
	enc.Gradient(scene.Gradient{Bounds: scene.Rect{X: 20, Y: 20, W: 80, H: 60}})
	enc.Quad(scene.Quad{Bounds: scene.Rect{X: 30, Y: 30, W: 40, H: 40}})
	enc.PopClip()
	enc.Quad(scene.Quad{Bounds: scene.Rect{X: 120, Y: 10, W: 30, H: 30}})

	sc, err := scene.Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("Decode 失败: %v", err)
	}
	prims, batches := buildBatches(sc, 400, 300, 2.0)
	if len(prims) != 5 {
		t.Fatalf("期望 5 个图元，实际 %d", len(prims))
	}
	if len(batches) != 3 {
		t.Fatalf("期望 3 个裁剪合并批次，实际 %d: %+v", len(batches), batches)
	}
	if batches[0].count != 2 || batches[1].count != 2 || batches[2].count != 1 {
		t.Fatalf("各批次实例数异常: %+v", batches)
	}

	// 验证 10,000 个圆角矩形合并为单次实例化 DrawCall
	const n = 10000
	enc10k := scene.NewEncoder(n * 64)
	enc10k.Reset(scene.PackRGBA(10, 10, 10, 255))
	for i := 0; i < n; i++ {
		enc10k.Quad(scene.Quad{
			Bounds:      scene.Rect{X: float32(i % 100 * 8), Y: float32(i / 100 * 6), W: 7, H: 5},
			BgColor:     scene.PackRGBA(59, 130, 246, 255),
			Radii:       scene.Radii{TL: 2, TR: 2, BR: 2, BL: 2},
			CornerStyle: scene.CornerSquircle,
		})
	}
	sc10k, err := scene.Decode(enc10k.Bytes())
	if err != nil {
		t.Fatalf("10k Decode 失败: %v", err)
	}
	p10k, b10k := buildBatches(sc10k, 800, 600, 1.0)
	if len(p10k) != n || len(b10k) != 1 || b10k[0].count != n {
		t.Fatalf("10k 批处理失败: prims=%d batches=%+v", len(p10k), b10k)
	}
}
