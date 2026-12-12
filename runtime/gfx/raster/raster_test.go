package raster

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

func TestRasterQuadShadowGradientAndClip(t *testing.T) {
	enc := scene.NewEncoder(512)
	enc.Reset(scene.PackRGBA(20, 24, 32, 255))
	enc.Shadow(scene.Shadow{
		Bounds:     scene.Rect{X: 20, Y: 20, W: 80, H: 60},
		Color:      scene.PackRGBA(0, 0, 0, 160),
		Radii:      scene.Radii{TL: 10, TR: 10, BR: 10, BL: 10},
		BlurRadius: 12,
	})
	enc.Quad(scene.Quad{
		Bounds:      scene.Rect{X: 20, Y: 20, W: 80, H: 60},
		BgColor:     scene.PackRGBA(60, 130, 246, 255),
		BorderColor: scene.PackRGBA(255, 255, 255, 255),
		Radii:       scene.Radii{TL: 10, TR: 10, BR: 10, BL: 10},
		BorderWidth: 2,
		CornerStyle: scene.CornerSquircle,
	})
	enc.PushClip(scene.Rect{X: 110, Y: 20, W: 30, H: 60})
	enc.Gradient(scene.Gradient{
		Bounds:     scene.Rect{X: 110, Y: 20, W: 60, H: 60},
		StartColor: scene.PackRGBA(255, 0, 0, 255),
		EndColor:   scene.PackRGBA(0, 0, 255, 255),
		Radii:      scene.Radii{TL: 4, TR: 4, BR: 4, BL: 4},
		AngleRad:   0,
		Kind:       scene.GradientLinear,
	})
	enc.PopClip()

	sc, err := scene.Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("Decode 失败: %v", err)
	}
	img := Render(sc, 200, 120, 1.0)

	// 检查背景点 (5, 5)
	bgOff := (5*200 + 5) * 4
	if img.Pixels[bgOff+2] != 20 || img.Pixels[bgOff+1] != 24 || img.Pixels[bgOff+0] != 32 {
		t.Fatalf("背景像素异常: BGRA=%v", img.Pixels[bgOff:bgOff+4])
	}
	// 检查 Quad 中心 (60, 50) -> RGBA(60, 130, 246, 255)
	qOff := (50*200 + 60) * 4
	if img.Pixels[qOff+2] != 60 || img.Pixels[qOff+1] != 130 || img.Pixels[qOff+0] != 246 {
		t.Fatalf("Quad 中心像素异常: BGRA=%v", img.Pixels[qOff:qOff+4])
	}
	// 检查被裁剪掉的右侧渐变区 (150, 50) 应保持背景色
	clipOff := (50*200 + 150) * 4
	if img.Pixels[clipOff+2] != 20 || img.Pixels[clipOff+1] != 24 || img.Pixels[clipOff+0] != 32 {
		t.Fatalf("裁剪外像素被污染: BGRA=%v", img.Pixels[clipOff:clipOff+4])
	}

	// 自比较应零差异
	rep, err := CompareImages(img, img, 0)
	if err != nil || rep.MismatchedCount != 0 || rep.MaxChannelDiff != 0 {
		t.Fatalf("自比较应零差异: rep=%+v err=%v", rep, err)
	}
}
