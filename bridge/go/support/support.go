//go:build tynelapp

// Package main 是 Tynel 的固定支持文件。
//
// 它只提供 NIR 无法表达、也不该由用户书写的最小宿主支持：把 number 输出到
// 标准输出。用户函数不在这里，它们由 bridge 从 NIR 构造成 IR 节点后加入同一
// 个包。这个文件对所有输入都相同，不随 NIR 变化。
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"sort"
	"strconv"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// tynelString 是 Tynel 字符串的 Runtime 表示：UTF-16 code unit 序列。
//
// data 指向一个由 GC 管理的 uint16 数组，length 是 code unit 数。空字符串的
// data 为 nil、length 为 0。打印和 I/O 边界再转换成 UTF-8；用户代码不能直接
// 观察这层存储。
type tynelString struct {
	data   *uint16
	length int32
}

// units 返回字符串的只读视图。调用方不得修改返回的切片。
func (s tynelString) units() []uint16 {
	if s.length == 0 || s.data == nil {
		return nil
	}
	return unsafe.Slice(s.data, int(s.length))
}

// tynelStringFromUnits 接管一份新分配的 code unit 数组。调用后调用方不能再
// 修改它。
func tynelStringFromUnits(units []uint16) tynelString {
	if len(units) == 0 {
		return tynelString{}
	}
	return tynelString{data: unsafe.SliceData(units), length: int32(len(units))}
}

// tynelStringFromUTF8 把源码或 I/O 边界的 UTF-8 文本转成 UTF-16 存储。
// 非法 UTF-8 和孤立代理项不是合法源码字面量，转换时由 Go 的 rune 处理。
func tynelStringFromUTF8(v string) tynelString {
	return tynelStringFromUnits(utf16.Encode([]rune(v)))
}

// tynelStringConcat 按 code unit 拼接两个字符串，结果拥有独立存储。
func tynelStringConcat(a, b tynelString) tynelString {
	units := make([]uint16, int(a.length)+int(b.length))
	copy(units, a.units())
	copy(units[int(a.length):], b.units())
	return tynelStringFromUnits(units)
}

// tynelStringLen 返回 UTF-16 code unit 数。JavaScript 的 string.length 与它
// 一致，而不是 UTF-8 字节数或 Unicode 码点数。
func tynelStringLen(s tynelString) float64 {
	return float64(s.length)
}

// tynelStringToUTF8 把内部 UTF-16 code unit 序列解码为 Go UTF-8 字符串。
func tynelStringToUTF8(s tynelString) string {
	return string(utf16.Decode(s.units()))
}

func tynelUnitsEqual(x, y []uint16) bool {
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

// tynelStringEqual 按 code unit 序列比较内容。
func tynelStringEqual(a, b tynelString) bool {
	return tynelUnitsEqual(a.units(), b.units())
}

// tynelPrintString 在打印边界把 UTF-16 转回 UTF-8，每次写一行。
func tynelPrintString(s tynelString) {
	tynelWriteStream(os.Stdout, s, true)
}

func tynelWriteStream(w *os.File, s tynelString, newline bool) {
	text := tynelStringToUTF8(s)
	if newline {
		fmt.Fprintln(w, text)
		return
	}
	fmt.Fprint(w, text)
}

// tynelNumberFromBits 按位构造一个 number。go/constant 表示不了 NaN、
// 无穷和负零，bridge 对这三类值改用它，避免位模式在编译期被改写。
func tynelNumberFromBits(bits uint64) float64 {
	return math.Float64frombits(bits)
}

// tynelFormatNumber 把 binary64 写成一行文本。
//
// 有限值用最短且可回读的十进制写法（strconv 的 'g' 格式、精度 -1），所以
// 0.1 + 0.2 输出 0.30000000000000004，而不是四舍五入后的 0.3。四个特殊值
// 用固定拼写，避免不同格式化路径给出不同结果。
//
// 这套拼写是本阶段自定的，不是 JavaScript console.log 的协议：那边无穷写作
// Infinity，负零也写作 -0，而这里的 +Inf / -Inf 沿用 Go 的写法。接上完整的
// 数值语义时（03.x）会一并改。
func tynelFormatNumber(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case v == 0 && math.Signbit(v):
		return "-0"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// tynelPrintFloat64 是 NIR 里 print 语句的目标。
//
// 每次调用写一行，行尾一个换行符。它是受限输出，不是 Node 的 console：
// 只接受一个 number，没有格式化占位符，也不写标准错误。
func tynelPrintFloat64(v float64) {
	fmt.Fprintln(os.Stdout, tynelFormatNumber(v))
}

// tynelPrintBool 输出 boolean。拼写固定为 true 与 false，与 Go 的默认格式
// 一致，但不依赖它——输出的拼写是编译器约定的一部分。
func tynelPrintBool(v bool) {
	if v {
		fmt.Fprintln(os.Stdout, "true")
		return
	}
	fmt.Fprintln(os.Stdout, "false")
}

// tynelExitData 是运行时数据错误的退出状态。编译失败使用 1–5，数据错误单独
// 占 6，避免把「程序运行到非法状态」和「源码/能力/环境/内部故障」混在一起。
const tynelExitData = 6

// tynelDataError 把运行时数据错误写到标准错误并退出。它不是 Go panic：
// 用户程序不打印栈，也不经过 recover；错误边界是进程状态。
func tynelDataError(message string) {
	fmt.Fprintf(os.Stderr, "tynel: 数据错误：%s\n", message)
	os.Exit(tynelExitData)
}

// tynelIndexToInt 把 number 下标转成整数。JSON/TypeScript 的数字是 binary64，
// 非整数、NaN、无穷和超出 int32 范围的下标都不是数组元素访问。
func tynelIndexToInt(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < -2147483648 || v > 2147483647 {
		tynelDataError("数组索引 " + tynelFormatNumber(v) + " 不是有效整数")
	}
	return int(v)
}

// tynelCheckBounds 检查数组下标。越界是运行时数据错误，不返回 undefined，
// 也不沿用 Go 的 panic。
func tynelCheckBounds(index, length int) {
	if index < 0 || index >= length {
		tynelDataError("数组索引 " + strconv.Itoa(index) + " 越界；长度 " + strconv.Itoa(length))
	}
}

// tynelCheckUnionTag 检查联合值在拆箱前确实属于目标成员。缩窄正确时不会
// 触发；它防止坏 NIR 或编译器缺陷把错误的 payload 当成目标类型读取。
func tynelCheckUnionTag(tag, expected int32) {
	if tag != expected {
		tynelDataError("联合标签 " + strconv.Itoa(int(tag)) + " 与期望的 " + strconv.Itoa(int(expected)) + " 不一致")
	}
}

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/math 固定运行时支持（IEEE 754 / ECMA-262 binary64）
// ---------------------------------------------------------------------------

func tynelMathAbs(x float64) float64   { return math.Abs(x) }
func tynelMathFloor(x float64) float64 { return math.Floor(x) }
func tynelMathCeil(x float64) float64  { return math.Ceil(x) }
func tynelMathTrunc(x float64) float64 { return math.Trunc(x) }

// tynelMathRound 按 ECMA-262 Math.round 语义向正无穷舍入，并在 [-0.5, 0) 时返回 -0。
// Go 标准库 math.Round 会向远离零的方向舍入（如 math.Round(-2.5) == -3），因此不能直接复用。
func tynelMathRound(x float64) float64 {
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

func tynelMathSign(x float64) float64 {
	if math.IsNaN(x) || x == 0 {
		return x
	}
	if x < 0 {
		return -1
	}
	return 1
}

func tynelMathSqrt(x float64) float64  { return math.Sqrt(x) }
func tynelMathSin(x float64) float64   { return math.Sin(x) }
func tynelMathCos(x float64) float64   { return math.Cos(x) }
func tynelMathTan(x float64) float64   { return math.Tan(x) }
func tynelMathAsin(x float64) float64  { return math.Asin(x) }
func tynelMathAcos(x float64) float64  { return math.Acos(x) }
func tynelMathAtan(x float64) float64  { return math.Atan(x) }
func tynelMathExp(x float64) float64   { return math.Exp(x) }
func tynelMathLog(x float64) float64   { return math.Log(x) }
func tynelMathLog2(x float64) float64  { return math.Log2(x) }
func tynelMathLog10(x float64) float64 { return math.Log10(x) }
func tynelMathMin(a, b float64) float64 {
	return math.Min(a, b)
}
func tynelMathMax(a, b float64) float64 {
	return math.Max(a, b)
}

// tynelMathPow 修正 Go math.Pow 与 ECMA-262 Math.pow 的特殊值差异：
// pow(1, NaN) 与 pow(±1, ±Infinity) 必须返回 NaN。
func tynelMathPow(base, exponent float64) float64 {
	if math.IsNaN(exponent) {
		return math.NaN()
	}
	if math.Abs(base) == 1 && math.IsInf(exponent, 0) {
		return math.NaN()
	}
	return math.Pow(base, exponent)
}

func tynelMathAtan2(y, x float64) float64 { return math.Atan2(y, x) }
func tynelMathHypot(a, b float64) float64 { return math.Hypot(a, b) }

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/text 固定运行时支持（UTF-16 code unit / ECMA-262 语义）
// ---------------------------------------------------------------------------

// tynelTextCopyRange 按 UTF-16 code unit 区间分配并复制新字符串，不共享底层数组，
// 保证孤立代理项与不可变切片语义。
func tynelTextCopyRange(units []uint16, start, end int) tynelString {
	if start < 0 {
		start = 0
	}
	if end > len(units) {
		end = len(units)
	}
	if start >= end {
		return tynelString{}
	}
	copied := make([]uint16, end-start)
	copy(copied, units[start:end])
	return tynelStringFromUnits(copied)
}

func tynelTextClampSliceIndex(x float64, length int) int {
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

func tynelTextClampNonNegIndex(x float64, length int) int {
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

func tynelTextIndexUnits(haystack, needle []uint16, from int) int {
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
	for i := from; i <= limit; i++ {
		if haystack[i] != needle[0] {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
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

func tynelTextLastIndexUnits(haystack, needle []uint16, pos float64, hasPos bool) int {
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
	for i := start; i >= 0; i-- {
		if haystack[i] != needle[0] {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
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

func tynelTextMatchAt(haystack, needle []uint16, start int) bool {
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

// tynelTextIsSpace 严格遵循 ECMA-262 WhiteSpace 与 LineTerminator 集合，
// 显式不包含 Go unicode.IsSpace 会匹配的 U+0085 NEL。
func tynelTextIsSpace(u uint16) bool {
	switch u {
	case 0x0009, 0x000A, 0x000B, 0x000C, 0x000D, 0x0020,
		0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return u >= 0x2000 && u <= 0x200A
}

func tynelTextExactIndex(x float64, length int) (int, bool) {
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

func tynelTextSlice(s tynelString, start, end float64) tynelString {
	u := s.units()
	from := tynelTextClampSliceIndex(start, len(u))
	to := tynelTextClampSliceIndex(end, len(u))
	return tynelTextCopyRange(u, from, to)
}

func tynelTextSliceFrom(s tynelString, start float64) tynelString {
	u := s.units()
	from := tynelTextClampSliceIndex(start, len(u))
	return tynelTextCopyRange(u, from, len(u))
}

func tynelTextSubstring(s tynelString, start, end float64) tynelString {
	u := s.units()
	from := tynelTextClampNonNegIndex(start, len(u))
	to := tynelTextClampNonNegIndex(end, len(u))
	if from > to {
		from, to = to, from
	}
	return tynelTextCopyRange(u, from, to)
}

func tynelTextSubstringFrom(s tynelString, start float64) tynelString {
	u := s.units()
	from := tynelTextClampNonNegIndex(start, len(u))
	return tynelTextCopyRange(u, from, len(u))
}

func tynelTextIndexOf(s, search tynelString) float64 {
	return float64(tynelTextIndexUnits(s.units(), search.units(), 0))
}

func tynelTextIndexOfFrom(s, search tynelString, pos float64) float64 {
	u := s.units()
	from := tynelTextClampNonNegIndex(pos, len(u))
	return float64(tynelTextIndexUnits(u, search.units(), from))
}

func tynelTextLastIndexOf(s, search tynelString) float64 {
	return float64(tynelTextLastIndexUnits(s.units(), search.units(), 0, false))
}

func tynelTextLastIndexOfFrom(s, search tynelString, pos float64) float64 {
	return float64(tynelTextLastIndexUnits(s.units(), search.units(), pos, true))
}

func tynelTextIncludes(s, search tynelString) bool {
	return tynelTextIndexUnits(s.units(), search.units(), 0) != -1
}

func tynelTextIncludesFrom(s, search tynelString, pos float64) bool {
	u := s.units()
	from := tynelTextClampNonNegIndex(pos, len(u))
	return tynelTextIndexUnits(u, search.units(), from) != -1
}

func tynelTextStartsWith(s, search tynelString) bool {
	return tynelTextMatchAt(s.units(), search.units(), 0)
}

func tynelTextStartsWithAt(s, search tynelString, pos float64) bool {
	u := s.units()
	from := tynelTextClampNonNegIndex(pos, len(u))
	return tynelTextMatchAt(u, search.units(), from)
}

func tynelTextEndsWith(s, search tynelString) bool {
	u, nu := s.units(), search.units()
	return tynelTextMatchAt(u, nu, len(u)-len(nu))
}

func tynelTextEndsWithAt(s, search tynelString, endPos float64) bool {
	u, nu := s.units(), search.units()
	end := tynelTextClampNonNegIndex(endPos, len(u))
	return tynelTextMatchAt(u, nu, end-len(nu))
}

func tynelTextTrim(s tynelString) tynelString {
	u := s.units()
	start := 0
	for start < len(u) && tynelTextIsSpace(u[start]) {
		start++
	}
	end := len(u)
	for end > start && tynelTextIsSpace(u[end-1]) {
		end--
	}
	return tynelTextCopyRange(u, start, end)
}

func tynelTextTrimStart(s tynelString) tynelString {
	u := s.units()
	start := 0
	for start < len(u) && tynelTextIsSpace(u[start]) {
		start++
	}
	return tynelTextCopyRange(u, start, len(u))
}

func tynelTextTrimEnd(s tynelString) tynelString {
	u := s.units()
	end := len(u)
	for end > 0 && tynelTextIsSpace(u[end-1]) {
		end--
	}
	return tynelTextCopyRange(u, 0, end)
}

func tynelTextCharAt(s tynelString, index float64) tynelString {
	u := s.units()
	idx, ok := tynelTextExactIndex(index, len(u))
	if !ok {
		return tynelString{}
	}
	return tynelStringFromUnits([]uint16{u[idx]})
}

func tynelTextCharCodeAt(s tynelString, index float64) float64 {
	u := s.units()
	idx, ok := tynelTextExactIndex(index, len(u))
	if !ok {
		return math.NaN()
	}
	return float64(u[idx])
}

func tynelTextFromCharCode(code float64) tynelString {
	if math.IsNaN(code) || math.IsInf(code, 0) || code == 0 {
		return tynelStringFromUnits([]uint16{0})
	}
	trunc := math.Trunc(code)
	mod := math.Mod(trunc, 65536)
	if mod < 0 {
		mod += 65536
	}
	return tynelStringFromUnits([]uint16{uint16(mod)})
}

func tynelTextRepeat(s tynelString, count float64) tynelString {
	if math.IsNaN(count) || count == 0 {
		return tynelString{}
	}
	n := math.Trunc(count)
	if math.IsInf(count, 1) || n < 0 {
		tynelDataError("repeat 重复次数 " + tynelFormatNumber(count) + " 不能为负数或无穷大")
	}
	if n == 0 || s.length == 0 {
		return tynelString{}
	}
	const maxTextUnits = 1 << 28
	unitLen := int(s.length)
	if n > float64(maxTextUnits/unitLen) {
		tynelDataError("repeat 结果长度超过上限")
	}
	total := unitLen * int(n)
	out := make([]uint16, total)
	copy(out, s.units())
	for filled := unitLen; filled < total; filled *= 2 {
		copy(out[filled:], out[:filled])
	}
	return tynelStringFromUnits(out)
}

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/process 与 @tynel/io 固定运行时支持
// ---------------------------------------------------------------------------

func tynelRequireIntInRange(label string, v float64, min, max int) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < -2147483648 || v > 2147483647 {
		tynelDataError(label + " " + tynelFormatNumber(v) + " 不是有效整数")
	}
	n := int(v)
	if n < min || n > max {
		tynelDataError(label + " " + strconv.Itoa(n) + " 超出允许范围 [" + strconv.Itoa(min) + ", " + strconv.Itoa(max) + "]")
	}
	return n
}

func tynelUserArgCount() int {
	if len(os.Args) <= 1 {
		return 0
	}
	return len(os.Args) - 1
}

func tynelProcessArgCount() float64 {
	return float64(tynelUserArgCount())
}

func tynelProcessArgAt(index float64) tynelString {
	idx := tynelRequireIntInRange("参数索引", index, 0, tynelUserArgCount()-1)
	return tynelStringFromUTF8(os.Args[1+idx])
}

func tynelProcessExit(code float64) {
	status := tynelRequireIntInRange("退出状态码", code, 0, 255)
	os.Exit(status)
}

func tynelIOWriteStdout(s tynelString)     { tynelWriteStream(os.Stdout, s, false) }
func tynelIOWriteStdoutLine(s tynelString) { tynelWriteStream(os.Stdout, s, true) }
func tynelIOWriteStderr(s tynelString)     { tynelWriteStream(os.Stderr, s, false) }
func tynelIOWriteStderrLine(s tynelString) { tynelWriteStream(os.Stderr, s, true) }

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/collections 固定运行时校验与区间支撑
// ---------------------------------------------------------------------------

const tynelMaxCollectionLength = 1 << 26

func tynelCollectionCap(v float64) int {
	return tynelRequireIntInRange("列表容量", v, 0, tynelMaxCollectionLength)
}

func tynelCollectionCount(v float64) int {
	return tynelRequireIntInRange("数组长度", v, 0, tynelMaxCollectionLength)
}

func tynelCheckCollectionIndex(index float64, length int) int {
	n := tynelRequireIntInRange("列表索引", index, -2147483648, 2147483647)
	if n < 0 || n >= length {
		tynelDataError("列表索引 " + strconv.Itoa(n) + " 越界；长度 " + strconv.Itoa(length))
	}
	return n
}

func tynelCheckCollectionLastIndex(length int) int {
	if length <= 0 {
		tynelDataError("空列表不能执行 listPop")
	}
	return length - 1
}

func tynelCheckCollectionConcatLen(a, b int) int {
	if a < 0 || b < 0 || a > tynelMaxCollectionLength-b {
		tynelDataError("数组长度超过上限 " + strconv.Itoa(tynelMaxCollectionLength))
	}
	return a + b
}

func tynelCollectionSliceStart(length int, start float64) int {
	return tynelTextClampSliceIndex(start, length)
}

func tynelCollectionSliceEnd(length, from int, end float64) int {
	to := tynelTextClampSliceIndex(end, length)
	if to < from {
		return from
	}
	return to
}

func tynelCollectionsArrayRange(start, end float64) []float64 {
	s := tynelRequireIntInRange("区间起点", start, -2147483648, 2147483647)
	e := tynelRequireIntInRange("区间终点", end, -2147483648, 2147483647)
	if e <= s {
		return nil
	}
	span := int64(e) - int64(s)
	if span > tynelMaxCollectionLength {
		tynelDataError("区间长度 " + strconv.FormatInt(span, 10) + " 超过上限 " + strconv.Itoa(tynelMaxCollectionLength))
	}
	out := make([]float64, int(span))
	for i := range out {
		out[i] = float64(s + i)
	}
	return out
}

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/path POSIX 纯词法路径处理（UTF-16 code unit）
// ---------------------------------------------------------------------------

var (
	tynelPathUnitsDot    = []uint16{'.'}
	tynelPathUnitsDotDot = []uint16{'.', '.'}
	tynelPathUnitsSlash  = []uint16{'/'}
)

func tynelPathCopyUnits(src []uint16) tynelString {
	if len(src) == 0 {
		return tynelString{}
	}
	out := make([]uint16, len(src))
	copy(out, src)
	return tynelStringFromUnits(out)
}

func tynelPathIsAbsolute(p tynelString) bool {
	u := p.units()
	return len(u) > 0 && u[0] == '/'
}

func tynelPathSplitSegments(u []uint16) (isAbs bool, trailingSlash bool, stack [][]uint16) {
	if len(u) == 0 {
		return false, false, nil
	}
	isAbs = u[0] == '/'
	trailingSlash = u[len(u)-1] == '/'
	start := 0
	for i := 0; i <= len(u); i++ {
		if i == len(u) || u[i] == '/' {
			seg := u[start:i]
			start = i + 1
			if len(seg) == 0 || tynelUnitsEqual(seg, tynelPathUnitsDot) {
				continue
			}
			if tynelUnitsEqual(seg, tynelPathUnitsDotDot) {
				if len(stack) > 0 && !tynelUnitsEqual(stack[len(stack)-1], tynelPathUnitsDotDot) {
					stack = stack[:len(stack)-1]
				} else if !isAbs {
					stack = append(stack, tynelPathUnitsDotDot)
				}
				continue
			}
			stack = append(stack, seg)
		}
	}
	return isAbs, trailingSlash, stack
}

func tynelPathBuildNormalized(isAbs, keepTrailing bool, stack [][]uint16) []uint16 {
	var out []uint16
	if isAbs {
		out = append(out, '/')
		for i, seg := range stack {
			if i > 0 {
				out = append(out, '/')
			}
			out = append(out, seg...)
		}
		if len(stack) > 0 && keepTrailing {
			out = append(out, '/')
		}
		return out
	}
	if len(stack) == 0 {
		if keepTrailing {
			return []uint16{'.', '/'}
		}
		return []uint16{'.'}
	}
	for i, seg := range stack {
		if i > 0 {
			out = append(out, '/')
		}
		out = append(out, seg...)
	}
	if keepTrailing {
		out = append(out, '/')
	}
	return out
}

func tynelPathNormalize(p tynelString) tynelString {
	u := p.units()
	if len(u) == 0 {
		return tynelStringFromUTF8(".")
	}
	isAbs, trailing, stack := tynelPathSplitSegments(u)
	return tynelStringFromUnits(tynelPathBuildNormalized(isAbs, trailing, stack))
}

func tynelPathJoinSlice(parts []tynelString) tynelString {
	var joined []uint16
	for _, part := range parts {
		u := part.units()
		if len(u) == 0 {
			continue
		}
		if len(joined) > 0 {
			joined = append(joined, '/')
		}
		joined = append(joined, u...)
	}
	if len(joined) == 0 {
		return tynelStringFromUTF8(".")
	}
	isAbs, trailing, stack := tynelPathSplitSegments(joined)
	return tynelStringFromUnits(tynelPathBuildNormalized(isAbs, trailing, stack))
}

func tynelPathJoin(a, b tynelString) tynelString {
	return tynelPathJoinSlice([]tynelString{a, b})
}

func tynelPathJoinAll(parts []tynelString) tynelString {
	return tynelPathJoinSlice(parts)
}

func tynelPathDirname(p tynelString) tynelString {
	u := p.units()
	if len(u) == 0 {
		return tynelStringFromUTF8(".")
	}
	hasRoot := u[0] == '/'
	end := -1
	matchedSlash := true
	for i := len(u) - 1; i >= 1; i-- {
		if u[i] == '/' {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if hasRoot {
			return tynelStringFromUTF8("/")
		}
		return tynelStringFromUTF8(".")
	}
	return tynelPathCopyUnits(u[:end])
}

func tynelPathBaseRange(u []uint16) (start, end int) {
	if len(u) == 0 {
		return 0, 0
	}
	end = -1
	start = 0
	matchedSlash := true
	for i := len(u) - 1; i >= 0; i-- {
		if u[i] == '/' {
			if !matchedSlash {
				start = i + 1
				break
			}
		} else if end == -1 {
			matchedSlash = false
			end = i + 1
		}
	}
	if end == -1 {
		return 0, 0
	}
	return start, end
}

func tynelPathBasename(p tynelString) tynelString {
	u := p.units()
	start, end := tynelPathBaseRange(u)
	return tynelPathCopyUnits(u[start:end])
}

func tynelPathBasenameWithoutExt(p, ext tynelString) tynelString {
	u := p.units()
	start, end := tynelPathBaseRange(u)
	base := u[start:end]
	eu := ext.units()
	if len(eu) > 0 && len(base) >= len(eu) && tynelUnitsEqual(base[len(base)-len(eu):], eu) {
		return tynelPathCopyUnits(base[:len(base)-len(eu)])
	}
	return tynelPathCopyUnits(base)
}

func tynelPathExtSpan(u []uint16, startPart int) (extStart, extEnd int) {
	startDot := -1
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(u) - 1; i >= startPart; i-- {
		c := u[i]
		if c == '/' {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if c == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if startDot == -1 || end == -1 || preDotState == 0 ||
		(preDotState == 1 && startDot == end-1 && startDot == startPart+1) {
		return end, end
	}
	return startDot, end
}

func tynelPathExtname(p tynelString) tynelString {
	u := p.units()
	s, e := tynelPathExtSpan(u, 0)
	if s < 0 || s >= e {
		return tynelString{}
	}
	return tynelPathCopyUnits(u[s:e])
}

func tynelPathResolveFrom(base, target tynelString) tynelString {
	bu, tu := base.units(), target.units()
	var src []uint16
	if len(tu) > 0 && tu[0] == '/' {
		src = tu
	} else {
		switch {
		case len(bu) > 0 && len(tu) > 0:
			src = make([]uint16, 0, len(bu)+1+len(tu))
			src = append(src, bu...)
			src = append(src, '/')
			src = append(src, tu...)
		case len(bu) > 0:
			src = bu
		default:
			src = tu
		}
	}
	if len(src) == 0 {
		return tynelStringFromUTF8(".")
	}
	isAbs, _, stack := tynelPathSplitSegments(src)
	return tynelStringFromUnits(tynelPathBuildNormalized(isAbs, false, stack))
}

func tynelPathRelative(from, to tynelString) tynelString {
	fu, tu := from.units(), to.units()
	absFrom, _, fromStack := tynelPathSplitSegments(fu)
	absTo, _, toStack := tynelPathSplitSegments(tu)
	if absFrom != absTo || (!absFrom && len(fromStack) > 0 && tynelUnitsEqual(fromStack[0], tynelPathUnitsDotDot)) {
		return tynelStringFromUnits(tynelPathBuildNormalized(absTo, false, toStack))
	}
	common := 0
	for common < len(fromStack) && common < len(toStack) && tynelUnitsEqual(fromStack[common], toStack[common]) {
		common++
	}
	var out []uint16
	for i := common; i < len(fromStack); i++ {
		if len(out) > 0 {
			out = append(out, '/')
		}
		out = append(out, tynelPathUnitsDotDot...)
	}
	for i := common; i < len(toStack); i++ {
		if len(out) > 0 {
			out = append(out, '/')
		}
		out = append(out, toStack[i]...)
	}
	return tynelStringFromUnits(out)
}

func tynelPathParse(p tynelString) (root, dir, base, ext, name tynelString) {
	u := p.units()
	if len(u) == 0 {
		return
	}
	isAbs := u[0] == '/'
	startPart := 0
	if isAbs {
		root = tynelStringFromUnits(append([]uint16(nil), tynelPathUnitsSlash...))
		startPart = 1
	}
	end := -1
	startDot := -1
	startSlash := 0
	preDotState := 0
	matchedSlash := true
	for i := len(u) - 1; i >= startPart; i-- {
		c := u[i]
		if c == '/' {
			if !matchedSlash {
				startSlash = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if c == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if end != -1 {
		baseStart := startSlash
		if baseStart < startPart {
			baseStart = startPart
		}
		hasValidExt := startDot != -1 && preDotState != 0 && !(preDotState == 1 && startDot == end-1 && startDot == baseStart+1)
		if hasValidExt {
			name = tynelPathCopyUnits(u[baseStart:startDot])
			ext = tynelPathCopyUnits(u[startDot:end])
		} else {
			name = tynelPathCopyUnits(u[baseStart:end])
		}
		base = tynelPathCopyUnits(u[baseStart:end])
	}
	if isAbs && startSlash <= 1 {
		dir = tynelStringFromUnits(append([]uint16(nil), tynelPathUnitsSlash...))
	} else if startSlash > startPart {
		dir = tynelPathCopyUnits(u[:startSlash-1])
	}
	return root, dir, base, ext, name
}

func tynelPathFormat(root, dir, base, ext, name tynelString) tynelString {
	du := dir.units()
	if len(du) == 0 {
		du = root.units()
	}
	bu := base.units()
	if len(bu) == 0 {
		nu, eu := name.units(), ext.units()
		bu = make([]uint16, 0, len(nu)+1+len(eu))
		bu = append(bu, nu...)
		if len(eu) > 0 {
			if eu[0] != '.' {
				bu = append(bu, '.')
			}
			bu = append(bu, eu...)
		}
	}
	if len(du) == 0 {
		return tynelPathCopyUnits(bu)
	}
	ru := root.units()
	if tynelUnitsEqual(du, ru) {
		out := make([]uint16, 0, len(du)+len(bu))
		out = append(out, du...)
		out = append(out, bu...)
		return tynelStringFromUnits(out)
	}
	out := make([]uint16, 0, len(du)+1+len(bu))
	out = append(out, du...)
	out = append(out, '/')
	out = append(out, bu...)
	return tynelStringFromUnits(out)
}

// ---------------------------------------------------------------------------
// Native ABI v1: @tynel/fs 受控同步文件与目录操作（显式结果模型）
// ---------------------------------------------------------------------------

const tynelMaxFsFileBytes = 64 << 20

func tynelFsCheckPath(label string, p tynelString) (string, tynelString, tynelString) {
	u := p.units()
	if len(u) == 0 {
		return "", tynelStringFromUTF8("EINVAL"), tynelStringFromUTF8(label + " 路径不能为空")
	}
	for _, c := range u {
		if c == 0 {
			return "", tynelStringFromUTF8("EINVAL"), tynelStringFromUTF8(label + " 路径包含非法 NUL 字节")
		}
	}
	return tynelStringToUTF8(p), tynelString{}, tynelString{}
}

func tynelFsErrorCode(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT:
			return "ENOENT"
		case syscall.EEXIST:
			return "EEXIST"
		case syscall.EACCES:
			return "EACCES"
		case syscall.EPERM:
			return "EPERM"
		case syscall.EISDIR:
			return "EISDIR"
		case syscall.ENOTDIR:
			return "ENOTDIR"
		case syscall.ENOTEMPTY:
			return "ENOTEMPTY"
		case syscall.EINVAL:
			return "EINVAL"
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, fs.ErrExist):
		return "EEXIST"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES"
	case errors.Is(err, fs.ErrInvalid):
		return "EINVAL"
	}
	return "EIO"
}

func tynelFsErr(err error) (bool, tynelString, tynelString) {
	return false, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
}

func tynelFsReadTextFile(p tynelString) (bool, tynelString, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("readTextFile", p)
	if code.length > 0 {
		return false, tynelString{}, code, errMsg
	}
	f, err := os.Open(path)
	if err != nil {
		return false, tynelString{}, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, tynelString{}, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	if info.IsDir() {
		return false, tynelString{}, tynelStringFromUTF8("EISDIR"), tynelStringFromUTF8("不能以文本方式读取目录: " + path)
	}
	if info.Size() > tynelMaxFsFileBytes {
		return false, tynelString{}, tynelStringFromUTF8("EFBIG"), tynelStringFromUTF8("文件超过 64 MiB 文本读取上限")
	}
	data, err := io.ReadAll(io.LimitReader(f, tynelMaxFsFileBytes+1))
	if err != nil {
		return false, tynelString{}, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	if len(data) > tynelMaxFsFileBytes {
		return false, tynelString{}, tynelStringFromUTF8("EFBIG"), tynelStringFromUTF8("文件超过 64 MiB 文本读取上限")
	}
	return true, tynelStringFromUTF8(string(data)), tynelString{}, tynelString{}
}

func tynelFsWriteTextFile(p, content tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("writeTextFile", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.WriteFile(path, []byte(tynelStringToUTF8(content)), 0o644); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsAppendTextFile(p, content tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("appendTextFile", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return tynelFsErr(err)
	}
	if _, err := io.WriteString(f, tynelStringToUTF8(content)); err != nil {
		_ = f.Close()
		return tynelFsErr(err)
	}
	if err := f.Close(); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsExists(p tynelString) (bool, bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("exists", p)
	if code.length > 0 {
		return false, false, code, errMsg
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, false, tynelString{}, tynelString{}
		}
		return false, false, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	return true, true, tynelString{}, tynelString{}
}

func tynelFsStat(p tynelString) (bool, bool, bool, float64, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("stat", p)
	if code.length > 0 {
		return false, false, false, 0, code, errMsg
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, false, false, 0, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	return true, info.Mode().IsRegular(), info.IsDir(), float64(info.Size()), tynelString{}, tynelString{}
}

func tynelFsReadDir(p tynelString) (bool, []tynelString, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("readDir", p)
	if code.length > 0 {
		return false, nil, code, errMsg
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, nil, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	out := make([]tynelString, len(names))
	for i, name := range names {
		out[i] = tynelStringFromUTF8(name)
	}
	return true, out, tynelString{}, tynelString{}
}

func tynelFsMkdir(p tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("mkdir", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsMkdirAll(p tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("mkdirAll", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsRemove(p tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("remove", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.Remove(path); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsRemoveAll(p tynelString) (bool, tynelString, tynelString) {
	path, code, errMsg := tynelFsCheckPath("removeAll", p)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.RemoveAll(path); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsRename(oldP, newP tynelString) (bool, tynelString, tynelString) {
	oldPath, code, errMsg := tynelFsCheckPath("rename", oldP)
	if code.length > 0 {
		return false, code, errMsg
	}
	newPath, code, errMsg := tynelFsCheckPath("rename", newP)
	if code.length > 0 {
		return false, code, errMsg
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsCopyFile(src, dst tynelString) (bool, tynelString, tynelString) {
	srcPath, code, errMsg := tynelFsCheckPath("copyFile", src)
	if code.length > 0 {
		return false, code, errMsg
	}
	dstPath, code, errMsg := tynelFsCheckPath("copyFile", dst)
	if code.length > 0 {
		return false, code, errMsg
	}
	sf, err := os.Open(srcPath)
	if err != nil {
		return tynelFsErr(err)
	}
	defer sf.Close()
	info, err := sf.Stat()
	if err != nil {
		return tynelFsErr(err)
	}
	if info.IsDir() {
		return false, tynelStringFromUTF8("EISDIR"), tynelStringFromUTF8("不能复制目录: " + srcPath)
	}
	df, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return tynelFsErr(err)
	}
	if _, err := io.Copy(df, sf); err != nil {
		_ = df.Close()
		return tynelFsErr(err)
	}
	if err := df.Close(); err != nil {
		return tynelFsErr(err)
	}
	return true, tynelString{}, tynelString{}
}

func tynelFsCwd() (bool, tynelString, tynelString, tynelString) {
	wd, err := os.Getwd()
	if err != nil {
		return false, tynelString{}, tynelStringFromUTF8(tynelFsErrorCode(err)), tynelStringFromUTF8(err.Error())
	}
	return true, tynelStringFromUTF8(wd), tynelString{}, tynelString{}
}

// ============================================================================
// @tynel/time 原生支持：墙上时钟、单调时钟、同步休眠与严格 UTC 历法/ISO-8601
// ============================================================================

var tynelProcessStart = time.Now()

const (
	// 0000-01-01T00:00:00.000Z 与 9999-12-31T23:59:59.999Z 的 Unix 毫秒边界。
	tynelTimeMinUtcMs int64   = -62167219200000
	tynelTimeMaxUtcMs int64   = 253402300799999
	tynelTimeMaxSleep float64 = 9223372036854
)

func tynelTimeNowUnixMs() float64 {
	return float64(time.Now().UnixMilli())
}

func tynelTimeNowUnixSec() float64 {
	return float64(time.Now().Unix())
}

func tynelTimeMonotonicMs() float64 {
	return float64(time.Since(tynelProcessStart).Nanoseconds()) / 1e6
}

func tynelTimeMonotonicNs() float64 {
	return float64(time.Since(tynelProcessStart).Nanoseconds())
}

func tynelTimeSleepMs(ms float64) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		tynelDataError("time.sleepMs: 休眠毫秒数必须是非负有限数字")
	}
	if ms > tynelTimeMaxSleep {
		tynelDataError("time.sleepMs: 休眠毫秒数超出支持上限")
	}
	if ms == 0 {
		return
	}
	time.Sleep(time.Duration(ms * 1e6))
}

func tynelTimeClipUtcMs(unixMs float64) (int64, string) {
	if math.IsNaN(unixMs) || math.IsInf(unixMs, 0) {
		return 0, "时间戳必须是有限数字"
	}
	tr := math.Trunc(unixMs)
	if tr < float64(tynelTimeMinUtcMs) || tr > float64(tynelTimeMaxUtcMs) {
		return 0, "时间戳超出支持范围 [0000-01-01T00:00:00.000Z, 9999-12-31T23:59:59.999Z]"
	}
	return int64(tr), ""
}

func tynelTimeCheckIntRange(name string, v float64, minV, maxV int) (int, string) {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
		return 0, name + " 必须是有限整数"
	}
	if v < float64(minV) || v > float64(maxV) {
		return 0, fmt.Sprintf("%s 超出允许范围 [%d, %d]", name, minV, maxV)
	}
	return int(v), ""
}

func tynelTimeDaysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (year%4 == 0 && year%100 != 0) || year%400 == 0 {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func tynelTimeToUtcDateTime(unixMs float64) (bool, float64, float64, float64, float64, float64, float64, float64, float64, tynelString) {
	ms, errText := tynelTimeClipUtcMs(unixMs)
	if errText != "" {
		return false, 0, 0, 0, 0, 0, 0, 0, 0, tynelStringFromUTF8(errText)
	}
	t := time.UnixMilli(ms).UTC()
	return true,
		float64(t.Year()),
		float64(t.Month()),
		float64(t.Day()),
		float64(t.Hour()),
		float64(t.Minute()),
		float64(t.Second()),
		float64(t.Nanosecond() / 1_000_000),
		float64(t.Weekday()),
		tynelString{}
}

func tynelTimeFromUtcDateTime(year, month, day, hour, minute, second, millisecond float64) (bool, float64, tynelString) {
	y, errText := tynelTimeCheckIntRange("year", year, 0, 9999)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	mo, errText := tynelTimeCheckIntRange("month", month, 1, 12)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	d, errText := tynelTimeCheckIntRange("day", day, 1, tynelTimeDaysInMonth(y, mo))
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	h, errText := tynelTimeCheckIntRange("hour", hour, 0, 23)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	mi, errText := tynelTimeCheckIntRange("minute", minute, 0, 59)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	s, errText := tynelTimeCheckIntRange("second", second, 0, 59)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	ms, errText := tynelTimeCheckIntRange("millisecond", millisecond, 0, 999)
	if errText != "" {
		return false, 0, tynelStringFromUTF8(errText)
	}
	t := time.Date(y, time.Month(mo), d, h, mi, s, ms*1_000_000, time.UTC)
	return true, float64(t.UnixMilli()), tynelString{}
}

func tynelTimeFormatUtcIso(unixMs float64) (bool, tynelString, tynelString) {
	ms, errText := tynelTimeClipUtcMs(unixMs)
	if errText != "" {
		return false, tynelString{}, tynelStringFromUTF8(errText)
	}
	t := time.UnixMilli(ms).UTC()
	iso := fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d.%03dZ",
		t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/1_000_000)
	return true, tynelStringFromUTF8(iso), tynelString{}
}

func tynelTimeParseDigits(u []uint16, start, count int) (int, bool) {
	if start+count > len(u) {
		return 0, false
	}
	v := 0
	for i := 0; i < count; i++ {
		c := u[start+i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

func tynelTimeParseUtcIso(text tynelString) (bool, float64, tynelString) {
	bad := func(msg string) (bool, float64, tynelString) {
		return false, 0, tynelStringFromUTF8(msg)
	}
	u := text.units()
	if len(u) < 20 {
		return bad("无效的 RFC 3339 / ISO-8601 时间字符串")
	}
	for _, c := range u {
		if c >= 0x80 {
			return bad("时间字符串只能包含 ASCII 字符")
		}
	}
	if u[4] != '-' || u[7] != '-' || u[10] != 'T' || u[13] != ':' || u[16] != ':' {
		return bad("时间字符串必须满足 YYYY-MM-DDTHH:MM:SS(.f)?(Z|±HH:MM) 格式")
	}
	y, ok := tynelTimeParseDigits(u, 0, 4)
	if !ok {
		return bad("年份必须是 4 位数字")
	}
	mo, ok := tynelTimeParseDigits(u, 5, 2)
	if !ok || mo < 1 || mo > 12 {
		return bad("月份超出 [01, 12]")
	}
	d, ok := tynelTimeParseDigits(u, 8, 2)
	if !ok || d < 1 || d > tynelTimeDaysInMonth(y, mo) {
		return bad("日期超出该月有效天数")
	}
	h, ok := tynelTimeParseDigits(u, 11, 2)
	if !ok || h > 23 {
		return bad("小时超出 [00, 23]")
	}
	mi, ok := tynelTimeParseDigits(u, 14, 2)
	if !ok || mi > 59 {
		return bad("分钟超出 [00, 59]")
	}
	s, ok := tynelTimeParseDigits(u, 17, 2)
	if !ok || s > 59 {
		return bad("秒数超出 [00, 59]")
	}
	pos := 19
	ms := 0
	if pos < len(u) && u[pos] == '.' {
		pos++
		fracStart := pos
		for pos < len(u) && u[pos] >= '0' && u[pos] <= '9' {
			pos++
		}
		fracLen := pos - fracStart
		if fracLen < 1 || fracLen > 9 {
			return bad("小数秒必须包含 1 到 9 位数字")
		}
		mul := 100
		for i := 0; i < fracLen && i < 3; i++ {
			ms += int(u[fracStart+i]-'0') * mul
			mul /= 10
		}
	}
	if pos >= len(u) {
		return bad("缺少时区后缀（Z 或 ±HH:MM）")
	}
	var offsetSec int64
	switch u[pos] {
	case 'Z':
		if pos+1 != len(u) {
			return bad("时区 Z 后存在多余字符")
		}
	case '+', '-':
		if pos+6 != len(u) || u[pos+3] != ':' {
			return bad("时区偏移必须为 ±HH:MM 格式")
		}
		offH, okH := tynelTimeParseDigits(u, pos+1, 2)
		offM, okM := tynelTimeParseDigits(u, pos+4, 2)
		if !okH || !okM || offH > 23 || offM > 59 {
			return bad("时区偏移超出 [00:00, 23:59]")
		}
		offsetSec = int64(offH*3600 + offM*60)
		if u[pos] == '-' {
			offsetSec = -offsetSec
		}
	default:
		return bad("未知的时区后缀")
	}
	utcMs := time.Date(y, time.Month(mo), d, h, mi, s, ms*1_000_000, time.UTC).UnixMilli() - offsetSec*1000
	if utcMs < tynelTimeMinUtcMs || utcMs > tynelTimeMaxUtcMs {
		return bad("解析后的 UTC 时间戳超出 [0000..9999] 支持范围")
	}
	return true, float64(utcMs), tynelString{}
}
