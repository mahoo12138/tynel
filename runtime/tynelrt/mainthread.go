package tynelrt

import (
	"runtime"
	"sync"
	"sync/atomic"
)

var (
	mainThreadLockOnce sync.Once
	mainThreadLocked   atomic.Bool
	mainThreadCheckMu  sync.RWMutex
	mainThreadChecker  func() bool
)

// LockMainThread 将调用 goroutine 幂等锁定到当前 OS 线程（主线程 init/入口调用）。
//
// 普通 CLI 程序无需调用本函数，不产生任何运行时开销；
// 原生 GUI/AppKit 平台底座在初始化阶段调用，确保主线程事件循环与窗口回调
// 始终稳定驻留在进程主 OS 线程上（零 cgo）。
func LockMainThread() {
	mainThreadLockOnce.Do(func() {
		runtime.LockOSThread()
		mainThreadLocked.Store(true)
	})
}

// MainThreadLocked 报告当前进程是否已通过 LockMainThread 锁定主 OS 线程。
func MainThreadLocked() bool {
	return mainThreadLocked.Load()
}

// RegisterMainThreadChecker 允许平台层（如 darwin 下的 pthread_main_np 或无头 fake 后端）
// 注册权威的主 OS 线程检测函数。传 nil 可恢复默认检测行为。
func RegisterMainThreadChecker(fn func() bool) {
	mainThreadCheckMu.Lock()
	mainThreadChecker = fn
	mainThreadCheckMu.Unlock()
}

// IsMainThread 报告当前调用是否运行在主 OS 线程上。
// 若平台层已注册权威检测函数则优先委托给平台层，否则回退为 MainThreadLocked()。
func IsMainThread() bool {
	mainThreadCheckMu.RLock()
	fn := mainThreadChecker
	mainThreadCheckMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return mainThreadLocked.Load()
}
