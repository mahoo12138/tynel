package scene

import (
	"errors"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	enc := NewEncoder(512)
	clear := PackRGBA(0x18, 0x1A, 0x20, 0xFF)
	enc.Reset(clear)
	enc.PushClip(Rect{X: 10, Y: 20, W: 300, H: 200})
	enc.Shadow(Shadow{
		Bounds:     Rect{X: 40, Y: 50, W: 120, H: 80},
		Color:      PackRGBA(0, 0, 0, 96),
		Radii:      Radii{TL: 12, TR: 12, BR: 12, BL: 12},
		BlurRadius: 16,
		Spread:     2,
	})
	enc.Quad(Quad{
		Bounds:      Rect{X: 40, Y: 50, W: 120, H: 80},
		BgColor:     PackRGBA(0x3B, 0x82, 0xF6, 0xFF),
		BorderColor: PackRGBA(0xFF, 0xFF, 0xFF, 0x80),
		Radii:       Radii{TL: 12, TR: 8, BR: 12, BL: 8},
		BorderWidth: 1.5,
		CornerStyle: CornerSquircle,
	})
	enc.Gradient(Gradient{
		Bounds:     Rect{X: 180, Y: 50, W: 100, H: 80},
		StartColor: PackRGBA(0xFF, 0x6B, 0x6B, 0xFF),
		EndColor:   PackRGBA(0x4E, 0xCD, 0xC4, 0xFF),
		Radii:      Radii{TL: 6, TR: 6, BR: 6, BL: 6},
		AngleRad:   1.5707963,
		Kind:       GradientLinear,
	})
	enc.PopClip()

	sc, err := Decode(enc.Bytes())
	if err != nil {
		t.Fatalf("Decode 失败: %v", err)
	}
	if sc.ClearColor != clear {
		t.Fatalf("ClearColor = 0x%08x, want 0x%08x", sc.ClearColor, clear)
	}
	if len(sc.Commands) != 5 {
		t.Fatalf("Commands 数量 = %d, want 5", len(sc.Commands))
	}
	if sc.Commands[0].Op != OpPushClip || sc.Commands[0].Clip.W != 300 {
		t.Fatalf("PushClip 解码错误: %+v", sc.Commands[0])
	}
	if sc.Commands[1].Op != OpShadow || sc.Commands[1].Shadow.BlurRadius != 16 {
		t.Fatalf("Shadow 解码错误: %+v", sc.Commands[1])
	}
	q := sc.Commands[2].Quad
	if sc.Commands[2].Op != OpQuad || q.CornerStyle != CornerSquircle || q.BorderWidth != 1.5 {
		t.Fatalf("Quad 解码错误: %+v", sc.Commands[2])
	}
	g := sc.Commands[3].Gradient
	if sc.Commands[3].Op != OpGradient || g.Kind != GradientLinear {
		t.Fatalf("Gradient 解码错误: %+v", sc.Commands[3])
	}
	if sc.Commands[4].Op != OpPopClip {
		t.Fatalf("PopClip 解码错误: %+v", sc.Commands[4])
	}
}

func TestDecodeErrors(t *testing.T) {
	if _, err := Decode([]byte{1, 2, 3}); !errors.Is(err, ErrTruncated) {
		t.Fatalf("短缓冲应报 ErrTruncated, got %v", err)
	}
	badMagic := make([]byte, HeaderSize)
	if _, err := Decode(badMagic); !errors.Is(err, ErrBadMagic) {
		t.Fatalf("非法魔数应报 ErrBadMagic, got %v", err)
	}
	enc := NewEncoder(64)
	enc.Reset(0)
	enc.Quad(Quad{Bounds: Rect{W: 10, H: 10}})
	raw := enc.Bytes()
	if _, err := Decode(raw[:len(raw)-4]); !errors.Is(err, ErrTruncated) {
		t.Fatalf("截断 Quad 应报 ErrTruncated, got %v", err)
	}
}
