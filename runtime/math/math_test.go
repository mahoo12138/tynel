package rtmath

import (
	"math"
	"testing"
)

func TestMathECMA262SpecialValues(t *testing.T) {
	// Round 向 +Inf 舍入，[-0.5, 0) 返回 -0。
	if got := Round(-2.5); got != -2 {
		t.Errorf("Round(-2.5)=%v，期望 -2", got)
	}
	if got := Round(2.5); got != 3 {
		t.Errorf("Round(2.5)=%v，期望 3", got)
	}
	if got := Round(-0.5); got != 0 || !math.Signbit(got) {
		t.Errorf("Round(-0.5)=%v signbit=%v，期望 -0", got, math.Signbit(got))
	}
	if got := Round(-0.1); got != 0 || !math.Signbit(got) {
		t.Errorf("Round(-0.1)=%v signbit=%v，期望 -0", got, math.Signbit(got))
	}
	large := float64(1 << 53)
	if got := Round(large); got != large {
		t.Errorf("Round(2^53)=%v，期望 %v", got, large)
	}
	if !math.IsNaN(Round(math.NaN())) {
		t.Error("Round(NaN) 应为 NaN")
	}

	// Pow 修正 Go 与 ECMA-262 差异。
	if !math.IsNaN(Pow(1, math.NaN())) {
		t.Error("Pow(1, NaN) 必须为 NaN")
	}
	if !math.IsNaN(Pow(1, math.Inf(1))) || !math.IsNaN(Pow(-1, math.Inf(-1))) {
		t.Error("Pow(±1, ±Inf) 必须为 NaN")
	}
	if got := Pow(2, 10); got != 1024 {
		t.Errorf("Pow(2, 10)=%v，期望 1024", got)
	}

	// Sign 保留 ±0 与 NaN。
	negZero := math.Copysign(0, -1)
	if got := Sign(negZero); got != 0 || !math.Signbit(got) {
		t.Errorf("Sign(-0) 应保留 -0")
	}
	if Sign(-9) != -1 || Sign(9) != 1 || !math.IsNaN(Sign(math.NaN())) {
		t.Error("Sign 结果不符")
	}

	// 其余基础函数抽样核对。
	if Abs(-5) != 5 || Floor(2.9) != 2 || Ceil(2.1) != 3 || Trunc(-2.9) != -2 {
		t.Error("Abs/Floor/Ceil/Trunc 异常")
	}
	if Sqrt(9) != 3 || Min(3, 7) != 3 || Max(3, 7) != 7 || Hypot(3, 4) != 5 {
		t.Error("Sqrt/Min/Max/Hypot 异常")
	}
	if Log2(8) != 3 || Log10(1000) != 3 || Exp(0) != 1 || Cos(0) != 1 || Sin(0) != 0 || Tan(0) != 0 {
		t.Error("超越函数基线值异常")
	}
	if Asin(0) != 0 || Atan(0) != 0 || Atan2(0, 1) != 0 || math.Abs(Acos(1)) > 1e-12 || math.Abs(Log(math.E)-1) > 1e-12 {
		t.Error("反三角与自然对数异常")
	}
}
