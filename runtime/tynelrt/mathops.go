package tynelrt

import "math"

const two32 = float64(uint64(1) << 32)

// Mod 实现 ECMA-262 Number::remainder（IEEE 754 浮点取余，保留 -0 与 NaN/Inf 语义）。
func Mod(a, b float64) float64 {
	return math.Mod(a, b)
}

// ToUint32 实现 ECMA-262 §7.1.7 ToUint32：
// NaN、±Infinity、±0 返回 0；有限数向零截断并对 2^32 取非负模。
func ToUint32(x float64) uint32 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return 0
	}
	intVal := math.Trunc(x)
	rem := math.Mod(intVal, two32)
	if rem < 0 {
		rem += two32
	}
	return uint32(rem)
}

// ToInt32 实现 ECMA-262 §7.1.6 ToInt32（与 ToUint32 相同的二补码位模式）。
func ToInt32(x float64) int32 {
	return int32(ToUint32(x))
}

// BitNot 实现 ECMA-262 一元 ~x。
func BitNot(x float64) float64 {
	return float64(^ToInt32(x))
}

// BitAnd 实现 ECMA-262 a & b。
func BitAnd(a, b float64) float64 {
	return float64(ToInt32(a) & ToInt32(b))
}

// BitOr 实现 ECMA-262 a | b。
func BitOr(a, b float64) float64 {
	return float64(ToInt32(a) | ToInt32(b))
}

// BitXor 实现 ECMA-262 a ^ b。
func BitXor(a, b float64) float64 {
	return float64(ToInt32(a) ^ ToInt32(b))
}

// Shl 实现 ECMA-262 a << b（移位量按 ToUint32(b) & 0x1f 屏蔽）。
func Shl(a, b float64) float64 {
	shift := ToUint32(b) & 0x1f
	return float64(ToInt32(a) << shift)
}

// Shr 实现 ECMA-262 a >> b（有符号 32 位算术右移）。
func Shr(a, b float64) float64 {
	shift := ToUint32(b) & 0x1f
	return float64(ToInt32(a) >> shift)
}

// Ushr 实现 ECMA-262 a >>> b（无符号 32 位逻辑右移）。
func Ushr(a, b float64) float64 {
	shift := ToUint32(b) & 0x1f
	return float64(ToUint32(a) >> shift)
}
