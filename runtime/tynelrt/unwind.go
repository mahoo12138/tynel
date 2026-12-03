package tynelrt

import (
	"fmt"
	"os"
	"runtime"
	"strings"
)

// ExitUncaughtError 是未捕获语言级 Error 异常的进程退出码。
// 编译失败占 1–5，运行时数据错误占 6，@tynel/test 断言失败占 7，未捕获异常占 8。
const ExitUncaughtError = 8

// Error 是 Tynel 内置 Error 对象的堆分配表示。
// 通过 *Error 传递，指针身份自然满足 === / !== 引用相等语义，全部字段对 Go GC 可见。
type Error struct {
	name    String
	message String
	stack   String
	classID int32
	payload any
}

func builtinErrorClassID(name string) int32 {
	switch name {
	case "TypeError":
		return 1
	case "RangeError":
		return 2
	case "SyntaxError":
		return 3
	case "ReferenceError":
		return 4
	default:
		return 0
	}
}

// throwSignal 是仅供本包内部构造与匹配的私有异常哨兵。
// ErrorRunTry 与 ErrorRunMain 只截获 throwSignal，非 throwSignal 的 Go panic 原样继续传播。
type throwSignal struct {
	err *Error
}

var (
	uncaughtErrorHook func(err *Error, formatted string)
	selfPkgPrefix     = func() string {
		var pcs [1]uintptr
		if runtime.Callers(1, pcs[:]) == 0 {
			return ""
		}
		f, _ := runtime.CallersFrames(pcs[:]).Next()
		if idx := strings.LastIndex(f.Function, "."); idx > 0 {
			return f.Function[:idx+1]
		}
		return ""
	}()
)

// ErrorNew 构造一个新的内置 Error 实例，并在构造点采集调用栈。
func ErrorNew(message String) *Error {
	return newErrorWithSkip("Error", message, 3)
}

// ErrorNewNamed 构造指定内置错误子类名（如 TypeError、RangeError 等）的 Error 实例。
func ErrorNewNamed(name, message String) *Error {
	nameUTF8 := name.ToUTF8()
	if nameUTF8 == "" {
		nameUTF8 = "Error"
	}
	return newErrorWithSkip(nameUTF8, message, 3)
}

func newErrorWithSkip(nameUTF8 string, message String, skip int) *Error {
	msgUTF8 := message.ToUTF8()
	stackUTF8 := captureErrorStack(nameUTF8, msgUTF8, skip)
	return &Error{
		name:    StringFromUTF8(nameUTF8),
		message: message,
		stack:   StringFromUTF8(stackUTF8),
		classID: builtinErrorClassID(nameUTF8),
	}
}

// ErrorName 返回 Error.name（如 "Error"、"TypeError"、"RangeError" 等）。
func ErrorName(e *Error) String {
	if e == nil {
		return StringFromUTF8("Error")
	}
	return e.name
}

// ErrorMessage 返回 Error.message。
func ErrorMessage(e *Error) String {
	if e == nil {
		return String{}
	}
	return e.message
}

// ErrorStack 返回在 Error 构造点采集的格式化堆栈文本。
func ErrorStack(e *Error) String {
	if e == nil {
		return String{}
	}
	return e.stack
}

// ErrorClassID 返回 Error 的运行时类别标签（0=Error, 1=TypeError, 2=RangeError, 3=SyntaxError, 4=ReferenceError, >=100=用户子类）。
func ErrorClassID(e *Error) float64 {
	if e == nil {
		return 0
	}
	return float64(e.classID)
}

// ErrorAttach 将用户自定义 Error 子类标签与载荷对象挂载到基础 Error 实例上。
func ErrorAttach(e *Error, classID float64, payload any) {
	if e == nil {
		return
	}
	e.classID = int32(classID)
	e.payload = payload
}

// ErrorSetName 更新 Error 实例的 name 属性（供自定义 Error 子类构造器设置 this.name）。
func ErrorSetName(e *Error, name String) {
	if e == nil {
		return
	}
	e.name = name
}

// ErrorPayload 返回挂载在 Error 实例上的用户子类对象载荷。
func ErrorPayload(e *Error) any {
	if e == nil {
		return nil
	}
	return e.payload
}

// ErrorThrow 抛出一个语言级 Error 异常并开始栈展开。
func ErrorThrow(e *Error) {
	if e == nil {
		e = ErrorNew(String{})
	}
	panic(throwSignal{err: e})
}

// ErrorRunTry 执行一个结构化 try / catch / finally 语句块。
//
// finallyFn 返回 true 表示 finally 内部发生了跳出当前 try 的控制流转移
// （return / break / continue），按 ECMA-262 语义将覆盖 try/catch 中尚未处理的异常。
func ErrorRunTry(body func(), hasCatch bool, catchFn func(*Error), hasFinally bool, finallyFn func() bool) {
	pending, hasPending := runProtected(body)
	if hasPending && hasCatch {
		caught := pending
		pending = nil
		hasPending = false
		pending, hasPending = runProtected(func() {
			catchFn(caught)
		})
	}
	if hasFinally {
		var override bool
		finErr, finThrew := runProtected(func() {
			override = finallyFn()
		})
		if finThrew {
			ErrorThrow(finErr)
		}
		if override {
			return
		}
	}
	if hasPending {
		ErrorThrow(pending)
	}
}

// ErrorRunMain 在程序顶层执行入口函数，拦截所有逃逸到最外层的语言级 Error：
// 向 stderr 输出格式化诊断与堆栈、触发受控退出钩子，并以退出码 8 终止进程。
func ErrorRunMain(entry func()) {
	defer func() {
		if r := recover(); r != nil {
			if sig, ok := r.(throwSignal); ok {
				formatted := formatUncaughtError(sig.err)
				if hook := uncaughtErrorHook; hook != nil {
					hook(sig.err, formatted)
					return
				}
				fmt.Fprint(stderrWriter, formatted)
				RunExitHooks()
				os.Exit(ExitUncaughtError)
			}
			panic(r)
		}
	}()
	entry()
}

// RunProtected 同步执行 fn 并仅拦截 Tynel 语言级 Error（throwSignal），
// 供 runtime 子包零协程开销捕获受控异常；非 throwSignal 的内部 Go panic 原样透传。
func RunProtected(fn func()) (thrown *Error, ok bool) {
	return runProtected(fn)
}

func runProtected(fn func()) (thrown *Error, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if sig, isTynel := r.(throwSignal); isTynel {
				thrown = sig.err
				ok = true
				return
			}
			panic(r)
		}
	}()
	fn()
	return nil, false
}

func formatUncaughtError(e *Error) string {
	if e == nil {
		return "Uncaught Error\n"
	}
	stack := e.stack.ToUTF8()
	if stack == "" {
		name := e.name.ToUTF8()
		if name == "" {
			name = "Error"
		}
		msg := e.message.ToUTF8()
		if msg == "" {
			return "Uncaught " + name + "\n"
		}
		return "Uncaught " + name + ": " + msg + "\n"
	}
	if strings.HasSuffix(stack, "\n") {
		return "Uncaught " + stack
	}
	return "Uncaught " + stack + "\n"
}

func captureErrorStack(name, message string, skip int) string {
	var b strings.Builder
	b.WriteString(name)
	if message != "" {
		b.WriteString(": ")
		b.WriteString(message)
	}

	var pcs [64]uintptr
	n := runtime.Callers(skip+1, pcs[:])
	if n == 0 {
		return b.String()
	}
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if shouldIncludeErrorFrame(frame) {
			fnName := formatErrorFrameFunc(frame.Function)
			b.WriteString("\n    at ")
			b.WriteString(fnName)
			if frame.File != "" {
				b.WriteString(" (")
				b.WriteString(frame.File)
				if frame.Line > 0 {
					fmt.Fprintf(&b, ":%d", frame.Line)
				}
				b.WriteString(")")
			}
		}
		if !more {
			break
		}
	}
	return b.String()
}

func shouldIncludeErrorFrame(frame runtime.Frame) bool {
	fn := frame.Function
	if fn == "" {
		return false
	}
	if frame.File == "<autogenerated>" || strings.HasSuffix(frame.File, "/support.go") {
		return false
	}
	if strings.HasPrefix(fn, "runtime.") ||
		strings.HasPrefix(fn, "testing.") ||
		strings.HasPrefix(fn, "sort.") ||
		strings.HasPrefix(fn, "reflect.") ||
		strings.HasPrefix(fn, "internal/") {
		return false
	}
	if selfPkgPrefix != "" && strings.HasPrefix(fn, selfPkgPrefix) {
		return false
	}
	if strings.Contains(fn, "/runtime/") {
		return false
	}
	if strings.HasPrefix(fn, "main.tynel") ||
		strings.HasPrefix(fn, "main._tynel_coll_") ||
		strings.HasPrefix(fn, "main._tynel_obj_") ||
		strings.HasPrefix(fn, "main._tynel_json_") ||
		strings.HasPrefix(fn, "main._tynel_opt_") {
		return false
	}
	// Go main.main 入口包装只负责转发到 _tynel_entry_main，隐藏避免冗余。
	if fn == "main.main" && (frame.File == "" || strings.HasSuffix(frame.File, ".go")) {
		return false
	}
	return true
}

func formatErrorFrameFunc(fn string) string {
	fn = strings.TrimPrefix(fn, "main.")
	// 剥离 Go 编译器为 try/catch/finally 闭包生成的 .funcN 后缀。
	for {
		idx := strings.LastIndex(fn, ".func")
		if idx <= 0 {
			break
		}
		suffix := fn[idx+5:]
		if suffix == "" || !isAllDigits(suffix) {
			break
		}
		fn = fn[:idx]
	}
	if fn == "_tynel_entry_main" {
		return "main"
	}
	// 剥离多模块合并生成的 m<数字>$ 前缀，还原 TypeScript 原始函数名。
	if len(fn) >= 3 && fn[0] == 'm' {
		if dollar := strings.IndexByte(fn, '$'); dollar > 1 && isAllDigits(fn[1:dollar]) {
			fn = fn[dollar+1:]
		}
	}
	return fn
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}
