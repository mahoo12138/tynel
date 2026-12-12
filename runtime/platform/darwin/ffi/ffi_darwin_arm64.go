//go:build darwin && arm64

// Package ffi 提供 darwin/arm64 零 cgo（CGO_ENABLED=0）的原生 C/ObjC 动态库加载与调用跳板。
//
// 所有跨边界调用通过 syscall.syscall6 切到系统栈 g0 并执行 ARM64 汇编跳板，
// 支持完整 AAPCS64 寄存器约定（8 个通用寄存器 x0..x7、8 个浮点寄存器 d0..d7，
// 以及返回寄存器 x0..x1 与 d0..d3，覆盖 CGRect/CGSize/CGPoint HFA 传参与返回）。
package ffi

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

//go:linkname syscall6 syscall.syscall6
func syscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

//go:linkname cgocall runtime.cgocall
func cgocall(fn, arg unsafe.Pointer) int32

//go:cgo_import_dynamic libc_dlopen dlopen "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_dlsym dlsym "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_dlerror dlerror "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_pthread_main_np pthread_main_np "/usr/lib/libSystem.B.dylib"

func trampolinePCs() (ffiCall, dlopen, dlsym, dlerror, pthreadMain uintptr)

var (
	pcFFICall, pcDlopen, pcDlsym, pcDlerror, pcPthreadMain = trampolinePCs()
)

const (
	rtldNow    = 0x2
	rtldGlobal = 0x8
)

// CallFrame 描述一次 AAPCS64 C/ObjC 原生调用的完整寄存器快照。
// 字段偏移与 ffi_darwin_arm64.s 严格一一对应，禁止随意调整顺序。
type CallFrame struct {
	Fn    uintptr    // offset 0
	X     [8]uintptr // offset 8..64   (x0..x7)
	D     [8]uint64  // offset 72..128 (d0..d7)
	RetX0 uintptr    // offset 136
	RetX1 uintptr    // offset 144
	RetD0 uint64     // offset 152
	RetD1 uint64     // offset 160
	RetD2 uint64     // offset 168
	RetD3 uint64     // offset 176
}

var (
	libCache   sync.Map // path string -> uintptr
	symCache   sync.Map // handle+name -> uintptr
	mainInitMu sync.Once
)

// RegisterDarwinMainThreadChecker 将 macOS pthread_main_np 绑定到 tynelrt.IsMainThread。
func RegisterDarwinMainThreadChecker() {
	mainInitMu.Do(func() {
		tynelrt.RegisterMainThreadChecker(PthreadMainNP)
	})
}

// PthreadMainNP 通过 libSystem.B.dylib 的 pthread_main_np 权威判断当前 OS 线程是否为主线程。
func PthreadMainNP() bool {
	r, _, _ := syscall6(pcPthreadMain, 0, 0, 0, 0, 0, 0)
	return r != 0
}

// Call 通过 runtime.cgocall 与 ARM64 汇编跳板执行一次完整 AAPCS64 原生调用。
// 使用 runtime.cgocall 维护正确的 m.incgo/m.ncgo 计数，保障嵌套 C-to-Go 回调安全可重入。
func Call(frame *CallFrame) {
	if frame == nil || frame.Fn == 0 {
		panic("ffi.Call: nil frame or zero function pointer")
	}
	cgocall(unsafe.Pointer(pcFFICall), unsafe.Pointer(frame))
}

// Call0 调用无参原生函数并返回 x0。
func Call0(fn uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	Call(&f)
	return f.RetX0
}

// Call1 调用 1 个整数/指针参数的原生函数并返回 x0。
func Call1(fn, a0 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	Call(&f)
	return f.RetX0
}

// Call2 调用 2 个整数/指针参数的原生函数并返回 x0。
func Call2(fn, a0, a1 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	f.X[1] = a1
	Call(&f)
	return f.RetX0
}

// Call3 调用 3 个整数/指针参数的原生函数并返回 x0。
func Call3(fn, a0, a1, a2 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	f.X[1] = a1
	f.X[2] = a2
	Call(&f)
	return f.RetX0
}

// Call4 调用 4 个整数/指针参数的原生函数并返回 x0。
func Call4(fn, a0, a1, a2, a3 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	f.X[1] = a1
	f.X[2] = a2
	f.X[3] = a3
	Call(&f)
	return f.RetX0
}

// Call5 调用 5 个整数/指针参数的原生函数并返回 x0。
func Call5(fn, a0, a1, a2, a3, a4 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	f.X[1] = a1
	f.X[2] = a2
	f.X[3] = a3
	f.X[4] = a4
	Call(&f)
	return f.RetX0
}

// Call6 调用 6 个整数/指针参数的原生函数并返回 x0。
func Call6(fn, a0, a1, a2, a3, a4, a5 uintptr) uintptr {
	var f CallFrame
	f.Fn = fn
	f.X[0] = a0
	f.X[1] = a1
	f.X[2] = a2
	f.X[3] = a3
	f.X[4] = a4
	f.X[5] = a5
	Call(&f)
	return f.RetX0
}

// Float64Bits 将 float64 转为 CallFrame.D 寄存器位模式。
func Float64Bits(v float64) uint64 { return math.Float64bits(v) }

// Float64FromBits 将 CallFrame.RetD* 位模式还原为 float64。
func Float64FromBits(bits uint64) float64 { return math.Float64frombits(bits) }

// CString 返回以 NUL 结尾的字节切片（供传给 C 字符串参数使用，调用方需保证存活期间不回收）。
func CString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// GoString 从以 NUL 结尾的 C 字符串指针复制为 Go 字符串。
func GoString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var n int
	for {
		b := *(*byte)(unsafe.Pointer(ptr + uintptr(n)))
		if b == 0 {
			break
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
}

func dlerrorString() string {
	p, _, _ := syscall6(pcDlerror, 0, 0, 0, 0, 0, 0)
	if p == 0 {
		return "unknown dlerror"
	}
	return GoString(p)
}

// Open 通过 dlopen 动态加载 macOS 系统框架或动态库并缓存句柄。
func Open(path string) (uintptr, error) {
	if v, ok := libCache.Load(path); ok {
		return v.(uintptr), nil
	}
	cpath := CString(path)
	h, _, _ := syscall6(pcDlopen, uintptr(unsafe.Pointer(&cpath[0])), rtldNow|rtldGlobal, 0, 0, 0, 0)
	if h == 0 {
		return 0, fmt.Errorf("dlopen(%q) 失败: %s", path, dlerrorString())
	}
	actual, _ := libCache.LoadOrStore(path, h)
	return actual.(uintptr), nil
}

// MustOpen 加载动态库，失败时 panic。
func MustOpen(path string) uintptr {
	h, err := Open(path)
	if err != nil {
		panic(err)
	}
	return h
}

type symKey struct {
	handle uintptr
	name   string
}

// Sym 通过 dlsym 解析符号地址并缓存。
func Sym(handle uintptr, name string) (uintptr, error) {
	if handle == 0 {
		return 0, errors.New("dlsym: 零句柄")
	}
	key := symKey{handle: handle, name: name}
	if v, ok := symCache.Load(key); ok {
		return v.(uintptr), nil
	}
	cname := CString(name)
	addr, _, _ := syscall6(pcDlsym, handle, uintptr(unsafe.Pointer(&cname[0])), 0, 0, 0, 0)
	if addr == 0 {
		return 0, fmt.Errorf("dlsym(%q) 失败: %s", name, dlerrorString())
	}
	actual, _ := symCache.LoadOrStore(key, addr)
	return actual.(uintptr), nil
}

// MustSym 解析符号地址，失败时 panic。
func MustSym(handle uintptr, name string) uintptr {
	addr, err := Sym(handle, name)
	if err != nil {
		panic(err)
	}
	return addr
}
