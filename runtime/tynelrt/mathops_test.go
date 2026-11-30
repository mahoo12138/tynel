package tynelrt

import (
	"math"
	"testing"
)

func TestModECMA262(t *testing.T) {
	negZero := math.Copysign(0, -1)
	if got := Mod(negZero, 1); got != 0 || !math.Signbit(got) {
		t.Fatalf("-0 %% 1 应为 -0，实际 %v (signbit=%v)", got, math.Signbit(got))
	}
	if got := Mod(-4, 2); got != 0 || !math.Signbit(got) {
		t.Fatalf("-4 %% 2 应为 -0，实际 %v (signbit=%v)", got, math.Signbit(got))
	}
	if got := Mod(4, -2); got != 0 || math.Signbit(got) {
		t.Fatalf("4 %% -2 应为 +0，实际 %v (signbit=%v)", got, math.Signbit(got))
	}
	if got := Mod(-5, 3); got != -2 {
		t.Fatalf("-5 %% 3 应为 -2，实际 %v", got)
	}
	if got := Mod(5, -3); got != 2 {
		t.Fatalf("5 %% -3 应为 2，实际 %v", got)
	}
	if !math.IsNaN(Mod(1, 0)) || !math.IsNaN(Mod(math.Inf(1), 2)) || !math.IsNaN(Mod(math.NaN(), 2)) {
		t.Fatal("除零、无穷被除数或 NaN 取余应返回 NaN")
	}
	if got := Mod(negZero, math.Inf(1)); got != 0 || !math.Signbit(got) {
		t.Fatalf("-0 %% +Inf 应为 -0，实际 %v", got)
	}
	if got := Mod(3.5, math.Inf(-1)); got != 3.5 {
		t.Fatalf("3.5 %% -Inf 应为 3.5，实际 %v", got)
	}
}

func TestBitwiseAndToInt32ECMA262(t *testing.T) {
	negZero := math.Copysign(0, -1)
	if got := BitNot(0); got != -1 {
		t.Fatalf("~0 = %v，期望 -1", got)
	}
	if got := BitNot(-1); got != 0 {
		t.Fatalf("~(-1) = %v，期望 0", got)
	}
	if got := BitNot(math.NaN()); got != -1 {
		t.Fatalf("~NaN = %v，期望 -1", got)
	}
	if got := BitNot(math.Inf(1)); got != -1 {
		t.Fatalf("~Inf = %v，期望 -1", got)
	}
	if got := BitNot(negZero); got != -1 {
		t.Fatalf("~(-0) = %v，期望 -1", got)
	}
	if got := BitOr(math.NaN(), 0); got != 0 || math.Signbit(got) {
		t.Fatalf("NaN | 0 = %v，期望 +0", got)
	}
	if got := BitOr(negZero, 0); got != 0 || math.Signbit(got) {
		t.Fatalf("-0 | 0 = %v，期望 +0", got)
	}
	if got := BitOr(2147483648, 0); got != -2147483648 {
		t.Fatalf("2^31 | 0 = %v，期望 -2147483648", got)
	}
	if got := BitOr(4294967297, 0); got != 1 {
		t.Fatalf("(2^32+1) | 0 = %v，期望 1", got)
	}
	if got := BitAnd(0xff, 0x0f); got != 0x0f {
		t.Fatalf("0xff & 0x0f = %v，期望 15", got)
	}
	if got := BitXor(0xaa, 0x55); got != 0xff {
		t.Fatalf("0xaa ^ 0x55 = %v，期望 255", got)
	}
	if got := Shl(1, 31); got != -2147483648 {
		t.Fatalf("1 << 31 = %v，期望 -2147483648", got)
	}
	if got := Shl(1, 32); got != 1 {
		t.Fatalf("1 << 32 = %v，期望 1", got)
	}
	if got := Shl(1, -1); got != -2147483648 {
		t.Fatalf("1 << -1 = %v，期望 -2147483648", got)
	}
	if got := Shr(-8, 1); got != -4 {
		t.Fatalf("-8 >> 1 = %v，期望 -4", got)
	}
	if got := Ushr(0x80000000, 1); got != 0x40000000 {
		t.Fatalf("0x80000000 >>> 1 = %v，期望 1073741824", got)
	}
	if got := Ushr(-1, 0); got != 4294967295 {
		t.Fatalf("-1 >>> 0 = %v，期望 4294967295", got)
	}
	// 超出 int64 范围的大数模 2^32 回绕。
	if got := ToUint32(1e20); got != 1661992960 {
		t.Fatalf("ToUint32(1e20) = %d，期望 1661992960", got)
	}
}
