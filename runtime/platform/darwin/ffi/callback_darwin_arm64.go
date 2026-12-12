//go:build darwin && arm64

package ffi

import (
	"sync"
	"unsafe"
)

// MaxCallbacks 是固定静态 C-to-Go 回调跳板槽位总数。
// 按签名或处理器类型在启动期注册一次，绝不按窗口或按帧动态分配，亦不依赖 JIT/RWX 内存。
const MaxCallbacks = 64

// CallbackFrame 描述一次 C-to-Go 回调进入时的 AAPCS64 寄存器快照与返回槽位。
// 字段偏移与 cb_darwin_arm64.s 严格一一对应。
type CallbackFrame struct {
	Slot  uint64     // offset 0
	X     [8]uintptr // offset 8..64   (x0..x7)
	D     [8]uint64  // offset 72..128 (d0..d7)
	RetX0 uintptr    // offset 136
	RetX1 uintptr    // offset 144
	RetD0 uint64     // offset 152
	RetD1 uint64     // offset 160
	RetD2 uint64     // offset 168
	RetD3 uint64     // offset 176
}

// CallbackFunc 是 C-to-Go 回调的 Go 侧处理函数。
type CallbackFunc func(frame *CallbackFrame)

var (
	cbMu           sync.Mutex
	cbHandlers     [MaxCallbacks]CallbackFunc
	cbNext         int
	cbDispatchFunc = cbDispatch
	// cgocallbackg1 以 ABIInternal func(unsafe.Pointer) 方式调用 fn，
	// 因此这里提取 Go funcval 中的 ABIInternal 入口 PC，而非 ABI0 符号地址。
	cbDispatchPC = **(**uintptr)(unsafe.Pointer(&cbDispatchFunc))
)

func cbSlotPC(slot int) uintptr

// cbDispatch 由 runtime.cgocallbackg1 在 Go 栈上以 ABIInternal 调用。
func cbDispatch(raw unsafe.Pointer) {
	if raw == nil {
		return
	}
	frame := (*CallbackFrame)(raw)
	if frame.Slot >= MaxCallbacks {
		return
	}
	fn := cbHandlers[frame.Slot]
	if fn != nil {
		fn(frame)
	}
}

// RegisterCallback 从固定静态跳板池分配一个 C 可调用函数指针。
// 仅应在初始化阶段按固定处理器/方法签名注册，切勿在热路径或按窗口重复注册。
func RegisterCallback(fn CallbackFunc) uintptr {
	if fn == nil {
		panic("ffi.RegisterCallback: nil callback")
	}
	cbMu.Lock()
	defer cbMu.Unlock()
	if cbNext >= MaxCallbacks {
		panic("ffi.RegisterCallback: 静态回调跳板池已满（上限 64）")
	}
	slot := cbNext
	cbNext++
	cbHandlers[slot] = fn
	return cbSlotPC(slot)
}
