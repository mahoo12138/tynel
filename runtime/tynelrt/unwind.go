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
	name := StringFromUTF8("Error")
	msgUTF8 := message.ToUTF8()
	stackUTF8 := captureErrorStack("Error", msgUTF8, 2)
	return &Error{
		name:    name,
		message: message,
		stack:   StringFromUTF8(stackUTF8),
	}
}

// ErrorName 返回 Error.name（当前阶段固定为 "Error"）。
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
		msg := e.message.ToUTF8()
		if msg == "" {
			return "Uncaught Error\n"
		}
		return "Uncaught Error: " + msg + "\n"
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
		if shouldIncludeErrorFrame(frame.Function) {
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

func shouldIncludeErrorFrame(fn string) bool {
	if fn == "" {
		return false
	}
	if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "testing.") {
		return false
	}
	if selfPkgPrefix != "" && strings.HasPrefix(fn, selfPkgPrefix) {
		return false
	}
	if strings.HasPrefix(fn, "main.tynelError") {
		return false
	}
	return true
}

func formatErrorFrameFunc(fn string) string {
	fn = strings.TrimPrefix(fn, "main.")
	if fn == "_tynel_entry_main" {
		return "main"
	}
	return fn
}
