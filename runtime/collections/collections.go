// Package rtcollections 提供 Native ABI v1 @tynel/collections 的运行时边界校验与区间支撑。
package rtcollections

import (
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
