// Package rtmath 提供 Native ABI v1 @tynel/math 的 IEEE 754 / ECMA-262 binary64 运行时实现。
package rtmath

import "math"

func Abs(x float64) float64   { return math.Abs(x) }
func Floor(x float64) float64 { return math.Floor(x) }
func Ceil(x float64) float64  { return math.Ceil(x) }
func Trunc(x float64) float64 { return math.Trunc(x) }

// Round 按 ECMA-262 Math.round 语义向正无穷舍入，并在 [-0.5, 0) 时返回 -0。
// Go 标准库 math.Round 会向远离零的方向舍入（如 math.Round(-2.5) == -3），因此不能直接复用。
func Round(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	if x >= -0.5 && x < 0 {
		return math.Copysign(0, -1)
	}
	// |x| >= 2^52 时 IEEE 754 binary64 没有小数位，直接返回避免精度加减误差。
	if math.Abs(x) >= 4503599627370496 {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		return f + 1
	}
	return f
}

func Sign(x float64) float64 {
	if math.IsNaN(x) || x == 0 {
		return x
	}
	if x < 0 {
		return -1
	}
	return 1
}

func Sqrt(x float64) float64  { return math.Sqrt(x) }
func Sin(x float64) float64   { return math.Sin(x) }
func Cos(x float64) float64   { return math.Cos(x) }
func Tan(x float64) float64   { return math.Tan(x) }
func Asin(x float64) float64  { return math.Asin(x) }
func Acos(x float64) float64  { return math.Acos(x) }
func Atan(x float64) float64  { return math.Atan(x) }
func Exp(x float64) float64   { return math.Exp(x) }
func Log(x float64) float64   { return math.Log(x) }
func Log2(x float64) float64  { return math.Log2(x) }
func Log10(x float64) float64 { return math.Log10(x) }
func Min(a, b float64) float64 {
	return math.Min(a, b)
}
func Max(a, b float64) float64 {
	return math.Max(a, b)
}

// Pow 修正 Go math.Pow 与 ECMA-262 Math.pow 的特殊值差异：
// pow(1, NaN) 与 pow(±1, ±Infinity) 必须返回 NaN。
func Pow(base, exponent float64) float64 {
	if math.IsNaN(exponent) {
		return math.NaN()
	}
	if math.Abs(base) == 1 && math.IsInf(exponent, 0) {
		return math.NaN()
	}
	return math.Pow(base, exponent)
}

func Atan2(y, x float64) float64 { return math.Atan2(y, x) }
func Hypot(a, b float64) float64 { return math.Hypot(a, b) }
