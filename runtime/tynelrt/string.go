// Package tynelrt 是 Tynel 在 Go Runtime 之上的最小核心适配层。
//
// 它固定 Runtime ABI v1 的字符串物理表示（UTF-16 code unit 序列 + GC 可见
// 指针）、binary64 特殊值格式化与受限输出、以及「运行时数据错误退出 6、不泄漏
// Go panic 栈」的错误隔离边界。本包仅依赖 Go 标准库，可直接运行 go test，
// 不修改上游 Go src/runtime。
package tynelrt

import (
	"math"
	"unicode/utf16"
	"unsafe"
)

// String 是 Tynel 字符串的 Runtime ABI v1 表示：UTF-16 code unit 序列。
//
// data 指向由 Go GC 管理的 uint16 数组，length 是 code unit 数。空字符串的
// data 为 nil、length 为 0。打印和 I/O 边界再转换成 UTF-8；用户代码不能直接
// 观察这层存储。
type String struct {
	data   *uint16
	length int32
}

// Units 返回字符串的只读 UTF-16 code unit 视图。调用方不得修改返回的切片。
func (s String) Units() []uint16 {
	if s.length == 0 || s.data == nil {
		return nil
	}
	return unsafe.Slice(s.data, int(s.length))
}

// Len 返回 UTF-16 code unit 数。
func (s String) Len() int {
	return int(s.length)
}

// ToUTF8 把内部 UTF-16 code unit 序列解码为 Go UTF-8 字符串。
func (s String) ToUTF8() string {
	return string(utf16.Decode(s.Units()))
}

// StringFromUnits 接管一份新分配的 code unit 数组。调用后调用方不能再修改它。
func StringFromUnits(units []uint16) String {
	if len(units) == 0 {
		return String{}
	}
	return String{data: unsafe.SliceData(units), length: int32(len(units))}
}

// StringFromUTF8 把源码或 I/O 边界的 UTF-8 文本转成 UTF-16 存储。
func StringFromUTF8(v string) String {
	return StringFromUnits(utf16.Encode([]rune(v)))
}

// StringConcat 按 code unit 拼接两个字符串，结果拥有独立存储。
func StringConcat(a, b String) String {
	units := make([]uint16, int(a.length)+int(b.length))
	copy(units, a.Units())
	copy(units[int(a.length):], b.Units())
	return StringFromUnits(units)
}

// StringLen 返回 UTF-16 code unit 数（binary64）。JavaScript 的 string.length 与它
// 一致，而不是 UTF-8 字节数或 Unicode 码点数。
func StringLen(s String) float64 {
	return float64(s.length)
}

// UnitsEqual 逐 code unit 比较两个 UTF-16 切片是否完全相等。
func UnitsEqual(x, y []uint16) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// StringEqual 按 code unit 序列比较字符串内容。
func StringEqual(a, b String) bool {
	return UnitsEqual(a.Units(), b.Units())
}

// CopyUnits 分配并复制独立存储的 UTF-16 字符串。
func CopyUnits(src []uint16) String {
	if len(src) == 0 {
		return String{}
	}
	out := make([]uint16, len(src))
	copy(out, src)
	return StringFromUnits(out)
}

// CopyRange 按 UTF-16 code unit 区间分配并复制新字符串，不共享底层数组，
// 保证孤立代理项与不可变切片语义。
func CopyRange(units []uint16, start, end int) String {
	if start < 0 {
		start = 0
	}
	if end > len(units) {
		end = len(units)
	}
	if start >= end {
		return String{}
	}
	copied := make([]uint16, end-start)
	copy(copied, units[start:end])
	return StringFromUnits(copied)
}

// ClampSliceIndex 按 ECMA-262 slice 下标规则把 binary64 折叠到 [0, length]：
// 负数从尾部回折，NaN / -Inf 归 0，+Inf 归 length。
func ClampSliceIndex(x float64, length int) int {
	if math.IsNaN(x) || x == 0 {
		return 0
	}
	if math.IsInf(x, -1) {
		return 0
	}
	if math.IsInf(x, 1) {
		return length
	}
	trunc := math.Trunc(x)
	if trunc < 0 {
		v := float64(length) + trunc
		if v <= 0 {
			return 0
		}
		return int(v)
	}
	if trunc >= float64(length) {
		return length
	}
	return int(trunc)
}

// ClampNonNegIndex 把 binary64 下标折叠到 [0, length]（负数与 NaN 归 0）。
func ClampNonNegIndex(x float64, length int) int {
	if math.IsNaN(x) || x <= 0 {
		return 0
	}
	if math.IsInf(x, 1) {
		return length
	}
	trunc := math.Trunc(x)
	if trunc >= float64(length) {
		return length
	}
	return int(trunc)
}
