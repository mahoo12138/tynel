package tynelrt

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"sync"
)

// ExitData 是运行时数据错误的退出状态。编译失败使用 1–5，数据错误单独占 6，
// 与意外的 Go 运行时致命故障（通常退出 2）明确隔离。
const ExitData = 6

var (
	testHookMu    sync.Mutex
	dataErrorHook func(message string)
	exitHooksMu   sync.Mutex
	exitHooks     []func()
)

// RegisterExitHook 注册在受控退出（process.exit、数据错误或断言失败）前执行一次的收尾钩子。
// 默认构建从不注册钩子，保持零运行时开销；启用 --profile 时用于落盘采样缓冲。
func RegisterExitHook(fn func()) {
	if fn == nil {
		return
	}
	exitHooksMu.Lock()
	defer exitHooksMu.Unlock()
	exitHooks = append(exitHooks, fn)
}

// RunExitHooks 按后进先出顺序执行并清空已注册的受控退出钩子。
// 单个钩子发生异常不会阻断其余已注册资源释放钩子的执行。
func RunExitHooks() {
	exitHooksMu.Lock()
	hooks := exitHooks
	exitHooks = nil
	exitHooksMu.Unlock()
	for i := len(hooks) - 1; i >= 0; i-- {
		runCleanupSafely(hooks[i])
	}
}

func runCleanupSafely(fn func()) {
	if fn == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	fn()
}

type dataErrorTrap struct {
	message string
}

// DataError 把运行时数据错误写到标准错误并以退出状态 6 终止进程。
// 在生产二进制中，它不触发 Go panic、不打印栈追踪，也不经由 recover。
func DataError(message string) {
	if hook := dataErrorHook; hook != nil {
		hook(message)
		return
	}
	fmt.Fprintf(stderrWriter, "tynel: 数据错误：%s\n", message)
	RunExitHooks()
	os.Exit(ExitData)
}

// CatchDataError 仅供 runtime/... 单元测试捕获 DataError 调用并断言错误原因。
// 若 fn 触发的是普通 Go panic 而非 DataError，本函数不会吞没它，而是原样继续 panic，
// 保持「数据错误」与「非预期运行时故障」的边界清晰。
func CatchDataError(fn func()) (message string, trapped bool) {
	testHookMu.Lock()
	defer testHookMu.Unlock()

	prev := dataErrorHook
	dataErrorHook = func(msg string) {
		panic(dataErrorTrap{message: msg})
	}
	defer func() {
		dataErrorHook = prev
	}()

	defer func() {
		if r := recover(); r != nil {
			if trap, ok := r.(dataErrorTrap); ok {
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

// WithStreamsForTest 仅供单元测试临时重定向受控输出流。
func WithStreamsForTest(stdout, stderr io.Writer, fn func()) {
	testHookMu.Lock()
	defer testHookMu.Unlock()

	prevOut, prevErr := stdoutWriter, stderrWriter
	if stdout != nil {
		stdoutWriter = stdout
	}
	if stderr != nil {
		stderrWriter = stderr
	}
	defer func() {
		stdoutWriter = prevOut
		stderrWriter = prevErr
	}()
	fn()
}

// IndexToInt 把 number 数组下标转成整数；非整数、NaN、无穷或超出 int32 范围
// 均触发运行时数据错误（退出 6）。
func IndexToInt(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < -2147483648 || v > 2147483647 {
		DataError("数组索引 " + FormatNumber(v) + " 不是有效整数")
	}
	return int(v)
}

// CheckBounds 检查数组下标是否在 [0, length) 内；越界按运行时数据错误退出 6，
// 既不返回 undefined，也不沿用 Go panic。
func CheckBounds(index, length int) {
	if index < 0 || index >= length {
		DataError("数组索引 " + strconv.Itoa(index) + " 越界；长度 " + strconv.Itoa(length))
	}
}

// CheckUnionTag 检查联合值在拆箱前确实属于目标成员。
func CheckUnionTag(tag, expected int32) {
	if tag != expected {
		DataError("联合标签 " + strconv.Itoa(int(tag)) + " 与期望的 " + strconv.Itoa(int(expected)) + " 不一致")
	}
}

// RequireIntInRange 验证 binary64 为位于 [min, max] 内的整数，否则触发数据错误退出 6。
func RequireIntInRange(label string, v float64, min, max int) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < -2147483648 || v > 2147483647 {
		DataError(label + " " + FormatNumber(v) + " 不是有效整数")
	}
	n := int(v)
	if n < min || n > max {
		DataError(label + " " + strconv.Itoa(n) + " 超出允许范围 [" + strconv.Itoa(min) + ", " + strconv.Itoa(max) + "]")
	}
	return n
}
