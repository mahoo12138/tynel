package atlas

import (
	"errors"
	"testing"
)

func TestAtlasShelfPackingAndDirtyRect(t *testing.T) {
	a := New(64, 64, FormatR8)
	bmp := make([]byte, 16*16)
	for i := range bmp {
		bmp[i] = 200
	}

	k1 := GlyphKey{FontID: 1, GlyphID: 65, SizeQuarterPx: 64, ScaleQuarter: 8, Format: FormatR8}
	e1, evicted, err := a.Insert(k1, 16, 16, 1, 12, 10, bmp)
	if err != nil || evicted {
		t.Fatalf("首次插入失败: err=%v evicted=%v", err, evicted)
	}
	if e1.W != 16 || e1.H != 16 || e1.X != 1 || e1.Y != 1 {
		t.Fatalf("首个条目坐标异常: %+v", e1)
	}
	// 验证 1px 填充边为 0（防渗色）
	px := a.Pixels()
	if px[0] != 0 || px[1*64+0] != 0 || px[1*64+17] != 0 {
		t.Fatalf("padding 边界应保持 0")
	}
	// 验证采样中心
	cov := a.SampleR8((e1.U0+e1.U1)*0.5, (e1.V0+e1.V1)*0.5)
	if cov < 0.75 || cov > 0.82 {
		t.Fatalf("SampleR8 中心覆盖率异常: %v", cov)
	}

	dirty := a.TakeDirty()
	if !dirty.Valid || dirty.X0 != 0 || dirty.Y0 != 0 || dirty.X1 != 18 || dirty.Y1 != 18 {
		t.Fatalf("脏矩形异常: %+v", dirty)
	}
	if a.TakeDirty().Valid {
		t.Fatal("TakeDirty 后脏标记应被清除")
	}

	// 验证 Lookup 命中与纪元更新
	a.BeginFrame()
	hit, ok := a.Lookup(k1)
	if !ok || hit.LastUsedEpoch != 2 {
		t.Fatalf("Lookup 命中或纪元更新失败: ok=%v entry=%+v", ok, hit)
	}
}

func TestAtlasEvictionOnFullAndBGRA8(t *testing.T) {
	// 小图集（32×32），每块 12×12 + 1px padding，最多装 2×2 = 4 块
	a := New(32, 32, FormatBGRA8)
	bmp := make([]byte, 12*12*4)
	for i := 0; i < len(bmp); i += 4 {
		bmp[i+0] = 255 // B
		bmp[i+1] = 128 // G
		bmp[i+2] = 64  // R
		bmp[i+3] = 255 // A
	}

	evictedSeen := false
	for i := uint32(1); i <= 6; i++ {
		k := GlyphKey{FontID: 2, GlyphID: i, SizeQuarterPx: 48, ScaleQuarter: 4, Format: FormatBGRA8}
		e, evicted, err := a.Insert(k, 12, 12, 0, 10, 12, bmp)
		if err != nil {
			t.Fatalf("第 %d 次插入失败: %v", i, err)
		}
		if evicted {
			evictedSeen = true
		}
		r, g, b, alpha := a.SampleBGRA8((e.U0+e.U1)*0.5, (e.V0+e.V1)*0.5)
		if alpha < 0.99 || b < 0.99 || r < 0.24 || r > 0.26 || g < 0.49 || g > 0.51 {
			t.Fatalf("BGRA8 采样异常: rgba=(%v,%v,%v,%v)", r, g, b, alpha)
		}
	}
	if !evictedSeen {
		t.Fatal("图集装满后应触发自动淘汰与重置")
	}

	// 超大字形应返回 ErrGlyphTooLarge
	big := make([]byte, 40*40*4)
	if _, _, err := a.Insert(GlyphKey{GlyphID: 99, Format: FormatBGRA8}, 40, 40, 0, 0, 0, big); !errors.Is(err, ErrGlyphTooLarge) {
		t.Fatalf("超大字形应返回 ErrGlyphTooLarge, got %v", err)
	}
}
