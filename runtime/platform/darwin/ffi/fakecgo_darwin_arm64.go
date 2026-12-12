//go:build darwin && arm64 && !cgo

package ffi

import "unsafe"

// 在 CGO_ENABLED=0 模式下向 Go 运行时提供最小 darwin/arm64 cgo 钩子，
// 使 runtime.cgocall / runtime.cgocallback 与 OS 线程创建完整可用，
// 全程零 C 代码、零外部依赖、零 runtime 源码补丁。
// 所有函数指针必须以静态链接期重定位初始化（在 runtime.main() 之前生效）。

//go:linkname _iscgo runtime.iscgo
var _iscgo bool = true

//go:linkname x_cgo_init x_cgo_init
//go:linkname _cgo_init _cgo_init
var x_cgo_init byte
var _cgo_init = unsafe.Pointer(&x_cgo_init)

//go:linkname _cgo_pthread_key_created _cgo_pthread_key_created
var _cgo_pthread_key_created = unsafe.Pointer(&fakecgoPthreadKeyCreated)

//go:linkname x_cgo_thread_start x_cgo_thread_start
//go:linkname _cgo_thread_start _cgo_thread_start
var x_cgo_thread_start byte
var _cgo_thread_start = unsafe.Pointer(&x_cgo_thread_start)

//go:linkname x_cgo_notify_runtime_init_done x_cgo_notify_runtime_init_done
//go:linkname _cgo_notify_runtime_init_done _cgo_notify_runtime_init_done
var x_cgo_notify_runtime_init_done byte
var _cgo_notify_runtime_init_done = unsafe.Pointer(&x_cgo_notify_runtime_init_done)

//go:linkname x_cgo_setenv x_cgo_setenv
//go:linkname _cgo_setenv runtime._cgo_setenv
var x_cgo_setenv byte
var _cgo_setenv = unsafe.Pointer(&x_cgo_setenv)

//go:linkname x_cgo_unsetenv x_cgo_unsetenv
//go:linkname _cgo_unsetenv runtime._cgo_unsetenv
var x_cgo_unsetenv byte
var _cgo_unsetenv = unsafe.Pointer(&x_cgo_unsetenv)

//go:linkname _set_crosscall2 runtime.set_crosscall2
var _set_crosscall2 = fakecgoSetCrosscall2

func fakecgoSetCrosscall2() {}

var (
	fakecgoPthreadKeyCreated uintptr
	fakecgoSetgGCC           uintptr
)

//go:cgo_import_dynamic libc_malloc malloc "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_free free "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_setenv setenv "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_unsetenv unsetenv "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_self pthread_self "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_get_stacksize_np pthread_get_stacksize_np "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_attr_init pthread_attr_init "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_attr_setdetachstate pthread_attr_setdetachstate "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_attr_setstacksize pthread_attr_setstacksize "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_attr_destroy pthread_attr_destroy "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_create pthread_create "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_sigmask pthread_sigmask "/usr/lib/libSystem.B.dylib"
