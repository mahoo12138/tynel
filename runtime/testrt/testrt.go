// Package testrt 提供内置 @tynel/test 标准库模块的原生运行时断言原语。
//
// 断言失败时将可读原因写到标准错误并以专用退出状态 7（ExitAssertionFailed）结束当前
// 隔离测试子进程，使其与正常通过（0）、编译器诊断（1–5）和运行时数据错误（6）严格区分。
package testrt

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"sync"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// ExitAssertionFailed 是测试断言失败时的专用退出状态。
const ExitAssertionFailed = 7

var (
	hookMu            sync.Mutex
	assertionFailHook func(message string)
)

type assertionTrap struct {
	message string
}

func raiseFailure(message string) {
	if hook := assertionFailHook; hook != nil {
		hook(message)
		return
	}
	fmt.Fprintf(os.Stderr, "tynel: 断言失败：%s\n", message)
	tynelrt.RunExitHooks()
	os.Exit(ExitAssertionFailed)
}

// CatchAssertionFailure 仅供 runtime/testrt 单元测试捕获断言失败并校验失败消息。
func CatchAssertionFailure(fn func()) (message string, trapped bool) {
	hookMu.Lock()
	defer hookMu.Unlock()

	prev := assertionFailHook
	assertionFailHook = func(msg string) {
		panic(assertionTrap{message: msg})
	}
	defer func() {
		assertionFailHook = prev
	}()

	defer func() {
		if r := recover(); r != nil {
			if trap, ok := r.(assertionTrap); ok {
				message = trap.message
				trapped = true
				return
			}
			panic(r)
		}
	}()
	fn()
	return "", false
}

func formatNum(v float64) string {
	if v == 0 && math.Signbit(v) {
		return "-0"
	}
	return tynelrt.FormatNumber(v)
}

// Fail 无条件触发测试断言失败。
func Fail(message tynelrt.String) {
	msg := message.ToUTF8()
	if msg == "" {
		msg = "调用了 fail()"
	}
	raiseFailure(msg)
}

// Assert 在 condition 为 false 时以给定消息触发断言失败。
func Assert(condition bool, message tynelrt.String) {
	if condition {
		return
	}
	msg := message.ToUTF8()
	if msg == "" {
		msg = "条件为 false"
	}
	raiseFailure(msg)
}

// AssertTrue 断言布尔值为 true。
func AssertTrue(actual bool) {
	if !actual {
		raiseFailure("期望 true，实际为 false")
	}
}

// AssertFalse 断言布尔值为 false。
func AssertFalse(actual bool) {
	if actual {
		raiseFailure("期望 false，实际为 true")
	}
}

// AssertEqualNumber 按 IEEE 754 === 语义断言两个数值相等。
func AssertEqualNumber(actual, expected float64) {
	if actual != expected {
		raiseFailure("数值不相等：实际 " + formatNum(actual) + "，期望 " + formatNum(expected))
	}
}

// AssertNotEqualNumber 断言两个数值不相等。
func AssertNotEqualNumber(actual, expected float64) {
	if actual == expected {
		raiseFailure("数值不应相等：均为 " + formatNum(actual))
	}
}

// AssertApprox 断言 |actual - expected| <= tolerance（tolerance 须为非负有限数）。
func AssertApprox(actual, expected, tolerance float64) {
	if math.IsNaN(tolerance) || math.IsInf(tolerance, 0) || tolerance < 0 {
		raiseFailure("assertApprox 的 tolerance 非法：" + formatNum(tolerance))
	}
	if math.IsNaN(actual) || math.IsNaN(expected) {
		raiseFailure("assertApprox 包含 NaN：实际 " + formatNum(actual) + "，期望 " + formatNum(expected))
	}
	if math.IsInf(actual, 0) || math.IsInf(expected, 0) {
		if actual != expected {
			raiseFailure("近似比较失败：实际 " + formatNum(actual) + "，期望 " + formatNum(expected))
		}
		return
	}
	diff := math.Abs(actual - expected)
	if diff > tolerance {
		raiseFailure("近似比较超出误差上限 " + formatNum(tolerance) + "：实际 " + formatNum(actual) + "，期望 " + formatNum(expected) + "（差值 " + formatNum(diff) + "）")
	}
}

// AssertEqualString 按 UTF-16 code unit 序列严格断言两个字符串相等。
func AssertEqualString(actual, expected tynelrt.String) {
	if !tynelrt.StringEqual(actual, expected) {
		raiseFailure("字符串不相等：实际 " + strconv.Quote(actual.ToUTF8()) + "，期望 " + strconv.Quote(expected.ToUTF8()))
	}
}

// AssertNotEqualString 断言两个字符串不相等。
func AssertNotEqualString(actual, expected tynelrt.String) {
	if tynelrt.StringEqual(actual, expected) {
		raiseFailure("字符串不应相等：均为 " + strconv.Quote(actual.ToUTF8()))
	}
}

// AssertEqualBool 断言两个布尔值相等。
func AssertEqualBool(actual, expected bool) {
	if actual != expected {
		raiseFailure(fmt.Sprintf("布尔值不相等：实际 %t，期望 %t", actual, expected))
	}
}
