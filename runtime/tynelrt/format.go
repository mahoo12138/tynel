package tynelrt

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
)

var (
	stdoutWriter io.Writer = os.Stdout
	stderrWriter io.Writer = os.Stderr
)

// Stdout 返回当前受控标准输出写入端（默认 os.Stdout）。
func Stdout() io.Writer { return stdoutWriter }

// Stderr 返回当前受控标准错误写入端（默认 os.Stderr）。
func Stderr() io.Writer { return stderrWriter }

// WriteStream 在 I/O 边界将 UTF-16 字符串解码为 UTF-8 写入目标流。
func WriteStream(w io.Writer, s String, newline bool) {
	text := s.ToUTF8()
	if newline {
		fmt.Fprintln(w, text)
		return
	}
	fmt.Fprint(w, text)
}

// NumberFromBits 按位构造一个 number。go/constant 表示不了 NaN、无穷和负零，
// 编译器后端对这三类值改用它，避免位模式在编译期被改写。
func NumberFromBits(bits uint64) float64 {
	return math.Float64frombits(bits)
}

// FormatNumber 把 binary64 写成一行文本：有限值使用最短可回读十进制（'g', -1），
// 四个特殊值固定为 NaN、+Inf、-Inf 与 -0。
func FormatNumber(v float64) string {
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

// NumberToString 按模板插值 / ECMA-262 ToString(number) 语义将 binary64 转为 UTF-16 String：
// -0 归一化为 "0"，正负无穷为 "Infinity" / "-Infinity"，NaN 为 "NaN"，
// 有限值采用最短可回读十进制表示。
func NumberToString(v float64) String {
	switch {
	case math.IsNaN(v):
		return StringFromUTF8("NaN")
	case math.IsInf(v, 1):
		return StringFromUTF8("Infinity")
	case math.IsInf(v, -1):
		return StringFromUTF8("-Infinity")
	case v == 0:
		return StringFromUTF8("0")
	}
	return StringFromUTF8(strconv.FormatFloat(v, 'g', -1, 64))
}

// PrintFloat64 是 NIR print(number) 语句的目标。
func PrintFloat64(v float64) {
	fmt.Fprintln(stdoutWriter, FormatNumber(v))
}

// PrintBool 是 NIR print(boolean) 语句的目标，拼写固定为 true 与 false。
func PrintBool(v bool) {
	if v {
		fmt.Fprintln(stdoutWriter, "true")
		return
	}
	fmt.Fprintln(stdoutWriter, "false")
}

// PrintString 是 NIR print(string) 语句的目标，在打印边界转回 UTF-8。
func PrintString(s String) {
	WriteStream(stdoutWriter, s, true)
}
