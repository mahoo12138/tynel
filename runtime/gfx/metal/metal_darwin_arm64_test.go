//go:build darwin && arm64

package metal

import (
	"math"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/gfx/raster"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

func TestMetalVsCPUPixelDiff(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Skipf("当前环境无法初始化 Metal GPU（可能处于无 GPU 沙箱）: %v", err)
	}
	defer r.Close()
	t.Logf("Metal GPU Device: %s", r.DeviceName())

	enc := scene.NewEncoder(1024)
	enc.Reset(scene.PackRGBA(24, 28, 36, 255))
	enc.Shadow(scene.Shadow{
		Bounds:     scene.Rect{X: 24, Y: 24, W: 96, H: 64},
		Color:      scene.PackRGBA(0, 0, 0, 140),
		Radii:      scene.Radii{TL: 12, TR: 12, BR: 12, BL: 12},
		BlurRadius: 14,
		Spread:     2,
	})
	enc.Quad(scene.Quad{
		Bounds:      scene.Rect{X: 24, Y: 24, W: 96, H: 64},
		BgColor:     scene.PackRGBA(59, 130, 246, 255),
		BorderColor: scene.PackRGBA(255, 255, 255, 200),
		Radii:       scene.Radii{TL: 12, TR: 12, BR: 12, BL: 12},
		BorderWidth: 2,
		CornerStyle: scene.CornerSquircle,
	})
	enc.PushClip(scene.Rect{X: 140, Y: 20, W: 50, H: 70})
	enc.Gradient(scene.Gradient{
		Bounds:     scene.Rect{X: 140, Y: 20, W: 90, H: 70},
		StartColor: scene.PackRGBA(244, 63, 94, 255),
		EndColor:   scene.PackRGBA(16, 185, 129, 255),
		Radii:      scene.Radii{TL: 8, TR: 8, BR: 8, BL: 8},
		AngleRad:   float32(math.Pi / 4),
		Kind:       scene.GradientLinear,
	})
	enc.PopClip()

	sc, err := scene.Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("Decode 失败: %v", err)
	}

	const w, h = 512, 256
	const scale = float32(2.0)

	gpuImg, err := r.RenderOffscreen(sc, w, h, scale)
	if err != nil {
		t.Fatalf("Metal RenderOffscreen 失败: %v", err)
	}
	cpuImg := raster.Render(sc, w, h, scale)

	// 允许 GPU/CPU 浮点舍入 ±2 通道误差，差异像素比例需低于 0.5%
	rep, err := raster.CompareImages(gpuImg, cpuImg, 2)
	if err != nil {
		t.Fatalf("CompareImages 失败: %v", err)
	}
	stats := r.LastStats()
	t.Logf("Metal vs CPU Diff: total=%d mismatched=%d ratio=%.5f%% maxDiff=%d | drawCalls=%d instances=%d frameUs=%d",
		rep.TotalPixels, rep.MismatchedCount, rep.MismatchRatio*100, rep.MaxChannelDiff,
		stats.DrawCalls, stats.InstanceCount, stats.FrameTimeUs)
	if rep.MismatchRatio > 0.005 {
		t.Fatalf("Metal 与 CPU 光栅化差分超标: mismatched=%d/%d (%.3f%%), maxChannelDiff=%d",
			rep.MismatchedCount, rep.TotalPixels, rep.MismatchRatio*100, rep.MaxChannelDiff)
	}
	if stats.DrawCalls != 2 || stats.InstanceCount != 3 {
		t.Fatalf("期望 2 次合并 DrawCall（裁剪前 2 图元 + 裁剪内 1 图元）共 3 实例，实际 drawCalls=%d instances=%d",
			stats.DrawCalls, stats.InstanceCount)
	}
}

func TestMetalTenThousandQuadsBatching(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Skipf("当前环境无法初始化 Metal GPU: %v", err)
	}
	defer r.Close()

	const count = 10000
	enc := scene.NewEncoder(count * 64)
	enc.Reset(scene.PackRGBA(15, 23, 42, 255))
	for i := 0; i < count; i++ {
		col := float32(i % 100)
		row := float32(i / 100)
		enc.Quad(scene.Quad{
			Bounds:      scene.Rect{X: col * 8, Y: row * 6, W: 7, H: 5},
			BgColor:     scene.PackRGBA(uint8((i*7)%255), uint8((i*13)%255), 220, 255),
			Radii:       scene.Radii{TL: 2, TR: 2, BR: 2, BL: 2},
			CornerStyle: scene.CornerSquircle,
		})
	}
	sc, err := scene.Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("Decode 失败: %v", err)
	}

	// 预热一帧（跳过首次着色器管线冷启动）
	if _, err := r.RenderOffscreen(sc, 800, 600, 1.0); err != nil {
		t.Fatalf("预热帧失败: %v", err)
	}
	// 实测稳定帧
	if _, err := r.RenderOffscreen(sc, 800, 600, 1.0); err != nil {
		t.Fatalf("10k 图元渲染失败: %v", err)
	}
	stats := r.LastStats()
	t.Logf("10,000 Quads Metal 批处理: drawCalls=%d instances=%d frameUs=%d (%.2f ms)",
		stats.DrawCalls, stats.InstanceCount, stats.FrameTimeUs, float64(stats.FrameTimeUs)/1000.0)
	if stats.DrawCalls != 1 || stats.InstanceCount != count {
		t.Fatalf("期望 1 次实例化 DrawCall 绘制 %d 图元，实际 drawCalls=%d instances=%d",
			count, stats.DrawCalls, stats.InstanceCount)
	}
}
