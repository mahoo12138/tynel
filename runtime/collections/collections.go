// Package rtcollections 提供 Native ABI v1 @tynel/collections 的运行时边界校验、键规范化与稳定排序支撑。
package rtcollections

import (
	"math"
	"sort"
	"strconv"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// MaxLength 是集合容量与数组长度的统一上限，防止非法大分配耗尽内存。
const MaxLength = 1 << 26

func Cap(v float64) int {
	return tynelrt.RequireIntInRange("列表容量", v, 0, MaxLength)
}

func Count(v float64) int {
	return tynelrt.RequireIntInRange("数组长度", v, 0, MaxLength)
}

func CheckIndex(index float64, length int) int {
	n := tynelrt.RequireIntInRange("列表索引", index, -2147483648, 2147483647)
	if n < 0 || n >= length {
		tynelrt.DataError("列表索引 " + strconv.Itoa(n) + " 越界；长度 " + strconv.Itoa(length))
	}
	return n
}

func CheckLastIndex(length int) int {
	if length <= 0 {
		tynelrt.DataError("空列表不能执行 listPop")
	}
	return length - 1
}

func CheckConcatLen(a, b int) int {
	if a < 0 || b < 0 || a > MaxLength-b {
		tynelrt.DataError("数组长度超过上限 " + strconv.Itoa(MaxLength))
	}
	return a + b
}

func SliceStart(length int, start float64) int {
	return tynelrt.ClampSliceIndex(start, length)
}

func SliceEnd(length, from int, end float64) int {
	to := tynelrt.ClampSliceIndex(end, length)
	if to < from {
		return from
	}
	return to
}

func ArrayRange(start, end float64) []float64 {
	s := tynelrt.RequireIntInRange("区间起点", start, -2147483648, 2147483647)
	e := tynelrt.RequireIntInRange("区间终点", end, -2147483648, 2147483647)
	if e <= s {
		return nil
	}
	span := int64(e) - int64(s)
	if span > MaxLength {
		tynelrt.DataError("区间长度 " + strconv.FormatInt(span, 10) + " 超过上限 " + strconv.Itoa(MaxLength))
	}
	out := make([]float64, int(span))
	for i := range out {
		out[i] = float64(s + i)
	}
	return out
}

// KeyNumber 按 ECMA-262 SameValueZero 将 float64 规范化为 uint64 哈希键：
// -0 与 +0 均归为 0，所有 NaN 位模式均归为同一 canonical quiet NaN。
func KeyNumber(v float64) uint64 {
	if v == 0 {
		return 0
	}
	if math.IsNaN(v) {
		return 0x7ff8000000000001
	}
	return math.Float64bits(v)
}

// NormNumberKey 在插入 Map/Set 键数组时将 -0 规范化为 +0（ECMA-262 24.1.3.9 / 24.2.3.1）。
func NormNumberKey(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

// KeyString 将 UTF-16 code unit 序列无损编码为 Go string 哈希键，完整保留孤立代理项与任意字符。
func KeyString(s tynelrt.String) string {
	units := s.Units()
	n := len(units)
	if n == 0 {
		return ""
	}
	buf := make([]byte, n*2)
	for i, u := range units {
		buf[i*2] = byte(u)
		buf[i*2+1] = byte(u >> 8)
	}
	return string(buf)
}

type callbackSorter struct {
	n    int
	less func(i, j int) bool
	swap func(i, j int)
}

func (s callbackSorter) Len() int           { return s.n }
func (s callbackSorter) Less(i, j int) bool { return s.less(i, j) }
func (s callbackSorter) Swap(i, j int)      { s.swap(i, j) }

// StableSort 使用标准库 sort.Stable 执行零反射稳定排序。
func StableSort(n int, less func(i, j int) bool, swap func(i, j int)) {
	if n <= 1 {
		return
	}
	sort.Stable(callbackSorter{n: n, less: less, swap: swap})
}
