// Package rttext 提供 Native ABI v1 @tynel/text 的 UTF-16 code unit / ECMA-262 运行时实现。
package rttext

import (
	"math"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func indexUnits(haystack, needle []uint16, from int) int {
	if from < 0 {
		from = 0
	}
	if from > len(haystack) {
		from = len(haystack)
	}
	n := len(needle)
	if n == 0 {
		return from
	}
	limit := len(haystack) - n
	if from > limit {
		return -1
	}
	if n == 1 {
		target := needle[0]
		for i := from; i <= limit; i++ {
			if haystack[i] == target {
				return i
			}
		}
		return -1
	}
	if n > 4 && limit-from+1 > 64 {
		return indexUnitsKMP(haystack, needle, from)
	}
	first := needle[0]
	last := needle[n-1]
	for i := from; i <= limit; i++ {
		if haystack[i] != first || haystack[i+n-1] != last {
			continue
		}
		matched := true
		for j := 1; j < n-1; j++ {
			if haystack[i+j] != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func indexUnitsKMP(haystack, needle []uint16, from int) int {
	n := len(needle)
	lps := make([]int, n)
	for i, length := 1, 0; i < n; {
		if needle[i] == needle[length] {
			length++
			lps[i] = length
			i++
		} else if length > 0 {
			length = lps[length-1]
		} else {
			i++
		}
	}
	for i, j := from, 0; i < len(haystack); {
		if haystack[i] == needle[j] {
			i++
			j++
			if j == n {
				return i - n
			}
		} else if j > 0 {
			j = lps[j-1]
		} else {
			i++
		}
	}
	return -1
}

func lastIndexUnits(haystack, needle []uint16, pos float64, hasPos bool) int {
	length := len(haystack)
	n := len(needle)
	var start int
	switch {
	case !hasPos || math.IsNaN(pos) || math.IsInf(pos, 1):
		start = length
	case math.IsInf(pos, -1) || pos < 0:
		start = 0
	default:
		trunc := math.Trunc(pos)
		if trunc >= float64(length) {
			start = length
		} else {
			start = int(trunc)
		}
	}
	if start > length-n {
		start = length - n
	}
	if start < 0 {
		return -1
	}
	if n == 0 {
		return start
	}
	if n == 1 {
		target := needle[0]
		for i := start; i >= 0; i-- {
			if haystack[i] == target {
				return i
			}
		}
		return -1
	}
	if n > 4 && start+1 > 64 {
		return lastIndexUnitsKMP(haystack, needle, start)
	}
	first := needle[0]
	last := needle[n-1]
	for i := start; i >= 0; i-- {
		if haystack[i] != first || haystack[i+n-1] != last {
			continue
		}
		matched := true
		for j := 1; j < n-1; j++ {
			if haystack[i+j] != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func lastIndexUnitsKMP(haystack, needle []uint16, start int) int {
	n := len(needle)
	lps := make([]int, n)
	for i, length := 1, 0; i < n; {
		if needle[n-1-i] == needle[n-1-length] {
			length++
			lps[i] = length
			i++
		} else if length > 0 {
			length = lps[length-1]
		} else {
			i++
		}
	}
	for i, j := start+n-1, 0; i >= 0; {
		if haystack[i] == needle[n-1-j] {
			i--
			j++
			if j == n {
				return i + 1
			}
		} else if j > 0 {
			j = lps[j-1]
		} else {
			i--
		}
	}
	return -1
}

func matchAt(haystack, needle []uint16, start int) bool {
	if start < 0 || start+len(needle) > len(haystack) {
		return false
	}
	for i, c := range needle {
		if haystack[start+i] != c {
			return false
		}
	}
	return true
}

// isSpace 严格遵循 ECMA-262 WhiteSpace 与 LineTerminator 集合，
// 显式不包含 Go unicode.IsSpace 会匹配的 U+0085 NEL。
func isSpace(u uint16) bool {
	switch u {
	case 0x0009, 0x000A, 0x000B, 0x000C, 0x000D, 0x0020,
		0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return u >= 0x2000 && u <= 0x200A
}

func exactIndex(x float64, length int) (int, bool) {
	if math.IsNaN(x) || x == 0 {
		return 0, length > 0
	}
	if math.IsInf(x, 0) {
		return 0, false
	}
	trunc := math.Trunc(x)
	if trunc < 0 || trunc >= float64(length) {
		return 0, false
	}
	return int(trunc), true
}

func Slice(s tynelrt.String, start, end float64) tynelrt.String {
	u := s.Units()
	from := tynelrt.ClampSliceIndex(start, len(u))
	to := tynelrt.ClampSliceIndex(end, len(u))
	return tynelrt.CopyRange(u, from, to)
}

func SliceFrom(s tynelrt.String, start float64) tynelrt.String {
	u := s.Units()
	from := tynelrt.ClampSliceIndex(start, len(u))
	return tynelrt.CopyRange(u, from, len(u))
}

func Substring(s tynelrt.String, start, end float64) tynelrt.String {
	u := s.Units()
	from := tynelrt.ClampNonNegIndex(start, len(u))
	to := tynelrt.ClampNonNegIndex(end, len(u))
	if from > to {
		from, to = to, from
	}
	return tynelrt.CopyRange(u, from, to)
}

func SubstringFrom(s tynelrt.String, start float64) tynelrt.String {
	u := s.Units()
	from := tynelrt.ClampNonNegIndex(start, len(u))
	return tynelrt.CopyRange(u, from, len(u))
}

func IndexOf(s, search tynelrt.String) float64 {
	return float64(indexUnits(s.Units(), search.Units(), 0))
}

func IndexOfFrom(s, search tynelrt.String, pos float64) float64 {
	u := s.Units()
	from := tynelrt.ClampNonNegIndex(pos, len(u))
	return float64(indexUnits(u, search.Units(), from))
}

func LastIndexOf(s, search tynelrt.String) float64 {
	return float64(lastIndexUnits(s.Units(), search.Units(), 0, false))
}

func LastIndexOfFrom(s, search tynelrt.String, pos float64) float64 {
	return float64(lastIndexUnits(s.Units(), search.Units(), pos, true))
}

func Includes(s, search tynelrt.String) bool {
	return indexUnits(s.Units(), search.Units(), 0) != -1
}

func IncludesFrom(s, search tynelrt.String, pos float64) bool {
	u := s.Units()
	from := tynelrt.ClampNonNegIndex(pos, len(u))
	return indexUnits(u, search.Units(), from) != -1
}

func StartsWith(s, search tynelrt.String) bool {
	return matchAt(s.Units(), search.Units(), 0)
}

func StartsWithAt(s, search tynelrt.String, pos float64) bool {
	u := s.Units()
	from := tynelrt.ClampNonNegIndex(pos, len(u))
	return matchAt(u, search.Units(), from)
}

func EndsWith(s, search tynelrt.String) bool {
	u, nu := s.Units(), search.Units()
	return matchAt(u, nu, len(u)-len(nu))
}

func EndsWithAt(s, search tynelrt.String, endPos float64) bool {
	u, nu := s.Units(), search.Units()
	end := tynelrt.ClampNonNegIndex(endPos, len(u))
	return matchAt(u, nu, end-len(nu))
}

func Trim(s tynelrt.String) tynelrt.String {
	u := s.Units()
	start := 0
	for start < len(u) && isSpace(u[start]) {
		start++
	}
	end := len(u)
	for end > start && isSpace(u[end-1]) {
		end--
	}
	return tynelrt.CopyRange(u, start, end)
}

func TrimStart(s tynelrt.String) tynelrt.String {
	u := s.Units()
	start := 0
	for start < len(u) && isSpace(u[start]) {
		start++
	}
	return tynelrt.CopyRange(u, start, len(u))
}

func TrimEnd(s tynelrt.String) tynelrt.String {
	u := s.Units()
	end := len(u)
	for end > 0 && isSpace(u[end-1]) {
		end--
	}
	return tynelrt.CopyRange(u, 0, end)
}

func CharAt(s tynelrt.String, index float64) tynelrt.String {
	u := s.Units()
	idx, ok := exactIndex(index, len(u))
	if !ok {
		return tynelrt.String{}
	}
	return tynelrt.StringFromUnits([]uint16{u[idx]})
}

func CharCodeAt(s tynelrt.String, index float64) float64 {
	u := s.Units()
	idx, ok := exactIndex(index, len(u))
	if !ok {
		return math.NaN()
	}
	return float64(u[idx])
}

func FromCharCode(code float64) tynelrt.String {
	if math.IsNaN(code) || math.IsInf(code, 0) || code == 0 {
		return tynelrt.StringFromUnits([]uint16{0})
	}
	trunc := math.Trunc(code)
	mod := math.Mod(trunc, 65536)
	if mod < 0 {
		mod += 65536
	}
	return tynelrt.StringFromUnits([]uint16{uint16(mod)})
}

func Repeat(s tynelrt.String, count float64) tynelrt.String {
	if math.IsNaN(count) || count == 0 {
		return tynelrt.String{}
	}
	n := math.Trunc(count)
	if math.IsInf(count, 1) || n < 0 {
		tynelrt.DataError("repeat 重复次数 " + tynelrt.FormatNumber(count) + " 不能为负数或无穷大")
	}
	unitLen := s.Len()
	if n == 0 || unitLen == 0 {
		return tynelrt.String{}
	}
	const maxTextUnits = 1 << 28
	if n > float64(maxTextUnits/unitLen) {
		tynelrt.DataError("repeat 结果长度超过上限")
	}
	total := unitLen * int(n)
	out := make([]uint16, total)
	copy(out, s.Units())
	for filled := unitLen; filled < total; filled *= 2 {
		copy(out[filled:], out[:filled])
	}
	return tynelrt.StringFromUnits(out)
}
