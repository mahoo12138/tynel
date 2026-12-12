//go:build darwin && arm64

// Package darwin 提供 macOS (darwin/arm64) 零 cgo 原生 AppKit/CoreFoundation 平台底座。
package darwin

import (
	"sync"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
)

// cfRunLoopSourceContext 对应 CoreFoundation CFRunLoopSourceContext（版本 0）。
type cfRunLoopSourceContext struct {
	version         int64
	info            uintptr
	retain          uintptr
	release         uintptr
	copyDescription uintptr
	equal           uintptr
	hash            uintptr
	schedule        uintptr
	cancel          uintptr
	perform         uintptr
}

var (
	cfOnce sync.Once

	fnCFRunLoopGetMain      uintptr
	fnCFRunLoopGetCurrent   uintptr
	fnCFRunLoopSourceCreate uintptr
	fnCFRunLoopAddSource    uintptr
	fnCFRunLoopSourceSignal uintptr
	fnCFRunLoopWakeUp       uintptr
	fnCFRunLoopRunInMode    uintptr
	fnCFRunLoopStop         uintptr
	cfRunLoopCommonModes    uintptr
	cfRunLoopDefaultMode    uintptr

	mainLoopMu      sync.Mutex
	mainLoopReady   bool
	mainRunLoop     uintptr
	mainSource      uintptr
	mainQueue       []func()
	mainSourceCtx   cfRunLoopSourceContext
	mainPerformCB   uintptr
)

func ensureCF() {
	cfOnce.Do(func() {
		cf := ffi.MustOpen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		fnCFRunLoopGetMain = ffi.MustSym(cf, "CFRunLoopGetMain")
		fnCFRunLoopGetCurrent = ffi.MustSym(cf, "CFRunLoopGetCurrent")
		fnCFRunLoopSourceCreate = ffi.MustSym(cf, "CFRunLoopSourceCreate")
		fnCFRunLoopAddSource = ffi.MustSym(cf, "CFRunLoopAddSource")
		fnCFRunLoopSourceSignal = ffi.MustSym(cf, "CFRunLoopSourceSignal")
		fnCFRunLoopWakeUp = ffi.MustSym(cf, "CFRunLoopWakeUp")
		fnCFRunLoopRunInMode = ffi.MustSym(cf, "CFRunLoopRunInMode")
		fnCFRunLoopStop = ffi.MustSym(cf, "CFRunLoopStop")

		symCommon := ffi.MustSym(cf, "kCFRunLoopCommonModes")
		cfRunLoopCommonModes = *(*uintptr)(unsafe.Pointer(symCommon))
		symDefault := ffi.MustSym(cf, "kCFRunLoopDefaultMode")
		cfRunLoopDefaultMode = *(*uintptr)(unsafe.Pointer(symDefault))

		mainPerformCB = ffi.RegisterCallback(func(*ffi.CallbackFrame) {
			drainMainQueue()
		})
	})
}

// initMainRunLoopSource 将自定义 CFRunLoopSource 挂入目标 RunLoop 的 kCFRunLoopCommonModes，
// 确保窗口实时缩放或菜单跟踪期间跨线程派发仍可即时唤醒。
func initMainRunLoopSource(rl uintptr) {
	ensureCF()
	mainLoopMu.Lock()
	if mainLoopReady && mainRunLoop == rl {
		mainLoopMu.Unlock()
		return
	}
	if rl == 0 {
		rl = ffi.Call0(fnCFRunLoopGetMain)
	}
	mainSourceCtx = cfRunLoopSourceContext{
		version: 0,
		perform: mainPerformCB,
	}
	src := ffi.Call3(fnCFRunLoopSourceCreate, 0, 0, uintptr(unsafe.Pointer(&mainSourceCtx)))
	ffi.Call3(fnCFRunLoopAddSource, rl, src, cfRunLoopCommonModes)
	mainRunLoop = rl
	mainSource = src
	mainLoopReady = true
	mainLoopMu.Unlock()
}

func drainMainQueue() {
	for {
		mainLoopMu.Lock()
		if len(mainQueue) == 0 {
			mainLoopMu.Unlock()
			return
		}
		batch := mainQueue
		mainQueue = nil
		mainLoopMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

// PostMain 将任务投递到主线程 RunLoop 异步执行（线程安全，零轮询唤醒）。
func PostMain(fn func()) {
	if fn == nil {
		return
	}
	ensureCF()
	mainLoopMu.Lock()
	mainQueue = append(mainQueue, fn)
	src := mainSource
	rl := mainRunLoop
	mainLoopMu.Unlock()

	if src != 0 && rl != 0 {
		ffi.Call1(fnCFRunLoopSourceSignal, src)
		ffi.Call1(fnCFRunLoopWakeUp, rl)
	}
}

// OnMain 保证 fn 在 macOS 主线程上同步执行；若当前已在主线程则直接内联执行。
func OnMain(fn func()) {
	if fn == nil {
		return
	}
	if ffi.PthreadMainNP() {
		fn()
		return
	}
	done := make(chan struct{})
	PostMain(func() {
		defer close(done)
		fn()
	})
	<-done
}

// Await 在 macOS 主线程上同步执行 fn 并返回结果。
func Await[T any](fn func() T) T {
	var out T
	OnMain(func() {
		out = fn()
	})
	return out
}

// runCurrentLoopOnce 在当前线程 RunLoop 中以默认模式运行一次（供测试验证唤醒路径）。
func runCurrentLoopOnce(seconds float64) int32 {
	ensureCF()
	var f ffi.CallFrame
	f.Fn = fnCFRunLoopRunInMode
	f.X[0] = cfRunLoopDefaultMode
	f.X[1] = 1 // returnAfterSourceHandled = true
	f.D[0] = ffi.Float64Bits(seconds)
	ffi.Call(&f)
	return int32(f.RetX0)
}
