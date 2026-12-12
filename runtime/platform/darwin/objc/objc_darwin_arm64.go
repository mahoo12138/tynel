//go:build darwin && arm64

// Package objc 提供 darwin/arm64 零 cgo（CGO_ENABLED=0）的 Objective-C Runtime 封装，
// 覆盖类/选择器缓存、objc_msgSend（含 HFA 结构体 CGRect/CGSize/CGPoint）、
// 规避 KVO 递归的 SendSuper、锁线程 WithAutoreleasePool、运行时子类注册与 NSString 互转。
package objc

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
)

// ID 表示 Objective-C 对象指针。
type ID uintptr

// Class 表示 Objective-C 类指针。
type Class uintptr

// SEL 表示 Objective-C 选择器句柄。
type SEL uintptr

// CGPoint 对应 CoreGraphics CGPoint（darwin/arm64 上为双 float64 HFA）。
type CGPoint struct {
	X float64
	Y float64
}

// CGSize 对应 CoreGraphics CGSize（darwin/arm64 上为双 float64 HFA）。
type CGSize struct {
	Width  float64
	Height float64
}

// CGRect 对应 CoreGraphics CGRect（darwin/arm64 上为四 float64 HFA）。
type CGRect struct {
	Origin CGPoint
	Size   CGSize
}

type objcSuper struct {
	receiver   ID
	superClass Class
}

const nsUTF8StringEncoding = 4

var (
	initOnce sync.Once

	fnGetClass           uintptr
	fnSelRegisterName    uintptr
	fnMsgSend            uintptr
	fnMsgSendSuper       uintptr
	fnObjectGetClass     uintptr
	fnClassGetSuperclass uintptr
	fnAllocateClassPair  uintptr
	fnAddMethod          uintptr
	fnRegisterClassPair  uintptr
	fnGetProtocol        uintptr
	fnAddProtocol        uintptr
	fnPoolPush           uintptr
	fnPoolPop            uintptr
	fnRetain             uintptr
	fnRelease            uintptr

	classCache sync.Map // string -> Class
	selCache   sync.Map // string -> SEL
)

func ensureInit() {
	initOnce.Do(func() {
		libObjc := ffi.MustOpen("/usr/lib/libobjc.A.dylib")
		// 预先加载 Foundation，确保 NSString/NSObject/NSAutoreleasePool 等基础类已注册。
		ffi.MustOpen("/System/Library/Frameworks/Foundation.framework/Foundation")

		fnGetClass = ffi.MustSym(libObjc, "objc_getClass")
		fnSelRegisterName = ffi.MustSym(libObjc, "sel_registerName")
		fnMsgSend = ffi.MustSym(libObjc, "objc_msgSend")
		fnMsgSendSuper = ffi.MustSym(libObjc, "objc_msgSendSuper")
		fnObjectGetClass = ffi.MustSym(libObjc, "object_getClass")
		fnClassGetSuperclass = ffi.MustSym(libObjc, "class_getSuperclass")
		fnAllocateClassPair = ffi.MustSym(libObjc, "objc_allocateClassPair")
		fnAddMethod = ffi.MustSym(libObjc, "class_addMethod")
		fnRegisterClassPair = ffi.MustSym(libObjc, "objc_registerClassPair")
		fnGetProtocol = ffi.MustSym(libObjc, "objc_getProtocol")
		fnAddProtocol = ffi.MustSym(libObjc, "class_addProtocol")
		fnPoolPush = ffi.MustSym(libObjc, "objc_autoreleasePoolPush")
		fnPoolPop = ffi.MustSym(libObjc, "objc_autoreleasePoolPop")
		fnRetain = ffi.MustSym(libObjc, "objc_retain")
		fnRelease = ffi.MustSym(libObjc, "objc_release")
	})
}

// MsgSendAddr 返回已解析的 objc_msgSend 符号地址，供需要自定义寄存器布局的框架（如 Metal）复用。
func MsgSendAddr() uintptr {
	ensureInit()
	return fnMsgSend
}

// GetClass 按名称查找并缓存 Objective-C Class。
func GetClass(name string) Class {
	if v, ok := classCache.Load(name); ok {
		return v.(Class)
	}
	ensureInit()
	cname := ffi.CString(name)
	cls := Class(ffi.Call1(fnGetClass, uintptr(unsafe.Pointer(&cname[0]))))
	if cls != 0 {
		classCache.Store(name, cls)
	}
	return cls
}

// RegisterSelector 注册并缓存 Objective-C SEL。
func RegisterSelector(name string) SEL {
	if v, ok := selCache.Load(name); ok {
		return v.(SEL)
	}
	ensureInit()
	cname := ffi.CString(name)
	sel := SEL(ffi.Call1(fnSelRegisterName, uintptr(unsafe.Pointer(&cname[0]))))
	if sel != 0 {
		selCache.Store(name, sel)
	}
	return sel
}

// ObjectGetClass 返回对象的运行时 Class。
func ObjectGetClass(obj ID) Class {
	if obj == 0 {
		return 0
	}
	ensureInit()
	return Class(ffi.Call1(fnObjectGetClass, uintptr(obj)))
}

// ClassGetSuperclass 返回给定 Class 的父类。
func ClassGetSuperclass(cls Class) Class {
	if cls == 0 {
		return 0
	}
	ensureInit()
	return Class(ffi.Call1(fnClassGetSuperclass, uintptr(cls)))
}

// Retain 增加对象引用计数。
func Retain(obj ID) ID {
	if obj == 0 {
		return 0
	}
	ensureInit()
	return ID(ffi.Call1(fnRetain, uintptr(obj)))
}

// Release 减少对象引用计数。
func Release(obj ID) {
	if obj == 0 {
		return
	}
	ensureInit()
	ffi.Call1(fnRelease, uintptr(obj))
}

// WithAutoreleasePool 锁定当前 OS 线程并在独立的 ObjC AutoreleasePool 作用域内执行 fn。
func WithAutoreleasePool(fn func()) {
	ensureInit()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := ffi.Call0(fnPoolPush)
	defer ffi.Call1(fnPoolPop, pool)
	fn()
}

// AllocateClassPair 分配运行时自定义 Objective-C 子类。
func AllocateClassPair(super Class, name string, extraBytes uintptr) Class {
	ensureInit()
	cname := ffi.CString(name)
	return Class(ffi.Call3(fnAllocateClassPair, uintptr(super), uintptr(unsafe.Pointer(&cname[0])), extraBytes))
}

// AddMethod 向尚未注册的运行时类添加一个方法实现（IMP 通常来自 ffi.RegisterCallback）。
func AddMethod(cls Class, sel SEL, imp uintptr, typeEncoding string) bool {
	ensureInit()
	ctypes := ffi.CString(typeEncoding)
	r := ffi.Call4(fnAddMethod, uintptr(cls), uintptr(sel), imp, uintptr(unsafe.Pointer(&ctypes[0])))
	return byte(r) != 0
}

// RegisterClassPair 完成运行时子类注册，并写入类缓存。
func RegisterClassPair(cls Class) {
	ensureInit()
	ffi.Call1(fnRegisterClassPair, uintptr(cls))
}

// AddProtocol 向运行时类声明遵循指定的 Objective-C 协议。
func AddProtocol(cls Class, protocolName string) bool {
	ensureInit()
	cname := ffi.CString(protocolName)
	proto := ffi.Call1(fnGetProtocol, uintptr(unsafe.Pointer(&cname[0])))
	if proto == 0 {
		return false
	}
	r := ffi.Call2(fnAddProtocol, uintptr(cls), proto)
	return byte(r) != 0
}

func fillMsgFrame(f *ffi.CallFrame, target ID, sel SEL, args ...uintptr) {
	if len(args) > 6 {
		panic("objc.Send: 最多支持 6 个通用寄存器额外参数")
	}
	f.Fn = fnMsgSend
	f.X[0] = uintptr(target)
	f.X[1] = uintptr(sel)
	for i, a := range args {
		f.X[2+i] = a
	}
}

// Send 向 target 发送 Objective-C 消息并返回 ID/uintptr。
func Send(target ID, sel SEL, args ...uintptr) ID {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	ffi.Call(&f)
	return ID(f.RetX0)
}

// SendBool 发送返回 BOOL 的 Objective-C 消息。
func SendBool(target ID, sel SEL, args ...uintptr) bool {
	return byte(Send(target, sel, args...)) != 0
}

// SendInt 发送返回 NSInteger/int64 的 Objective-C 消息。
func SendInt(target ID, sel SEL, args ...uintptr) int64 {
	return int64(Send(target, sel, args...))
}

// SendUint 发送返回 NSUInteger/uint64 的 Objective-C 消息。
func SendUint(target ID, sel SEL, args ...uintptr) uint64 {
	return uint64(Send(target, sel, args...))
}

// SendFloat64 发送返回 double/CGFloat 的 Objective-C 消息。
func SendFloat64(target ID, sel SEL, args ...uintptr) float64 {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	ffi.Call(&f)
	return ffi.Float64FromBits(f.RetD0)
}

// SendPoint 发送返回 CGPoint（d0, d1）的 Objective-C 消息。
func SendPoint(target ID, sel SEL, args ...uintptr) CGPoint {
	if target == 0 {
		return CGPoint{}
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	ffi.Call(&f)
	return CGPoint{
		X: ffi.Float64FromBits(f.RetD0),
		Y: ffi.Float64FromBits(f.RetD1),
	}
}

// SendSize 发送返回 CGSize（d0, d1）的 Objective-C 消息。
func SendSize(target ID, sel SEL, args ...uintptr) CGSize {
	if target == 0 {
		return CGSize{}
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	ffi.Call(&f)
	return CGSize{
		Width:  ffi.Float64FromBits(f.RetD0),
		Height: ffi.Float64FromBits(f.RetD1),
	}
}

// SendRect 发送返回 CGRect（d0..d3 HFA）的 Objective-C 消息。
func SendRect(target ID, sel SEL, args ...uintptr) CGRect {
	if target == 0 {
		return CGRect{}
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	ffi.Call(&f)
	return CGRect{
		Origin: CGPoint{
			X: ffi.Float64FromBits(f.RetD0),
			Y: ffi.Float64FromBits(f.RetD1),
		},
		Size: CGSize{
			Width:  ffi.Float64FromBits(f.RetD2),
			Height: ffi.Float64FromBits(f.RetD3),
		},
	}
}

// SendWithFloat64 发送携带 1 个 float64/CGFloat 参数（d0）与可选整数参数的 Objective-C 消息。
func SendWithFloat64(target ID, sel SEL, v float64, args ...uintptr) ID {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	f.D[0] = ffi.Float64Bits(v)
	ffi.Call(&f)
	return ID(f.RetX0)
}

// SendWithPoint 发送携带 CGPoint（d0, d1）与可选整数参数的 Objective-C 消息。
func SendWithPoint(target ID, sel SEL, p CGPoint, args ...uintptr) ID {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	f.D[0] = ffi.Float64Bits(p.X)
	f.D[1] = ffi.Float64Bits(p.Y)
	ffi.Call(&f)
	return ID(f.RetX0)
}

// SendWithSize 发送携带 CGSize（d0, d1）与可选整数参数的 Objective-C 消息。
func SendWithSize(target ID, sel SEL, s CGSize, args ...uintptr) ID {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	f.D[0] = ffi.Float64Bits(s.Width)
	f.D[1] = ffi.Float64Bits(s.Height)
	ffi.Call(&f)
	return ID(f.RetX0)
}

// SendWithRect 发送携带 CGRect（d0..d3 HFA）与可选整数参数的 Objective-C 消息。
func SendWithRect(target ID, sel SEL, r CGRect, args ...uintptr) ID {
	if target == 0 {
		return 0
	}
	ensureInit()
	var f ffi.CallFrame
	fillMsgFrame(&f, target, sel, args...)
	f.D[0] = ffi.Float64Bits(r.Origin.X)
	f.D[1] = ffi.Float64Bits(r.Origin.Y)
	f.D[2] = ffi.Float64Bits(r.Size.Width)
	f.D[3] = ffi.Float64Bits(r.Size.Height)
	ffi.Call(&f)
	return ID(f.RetX0)
}

// SendSuper 通过定义类的父类分发 objc_msgSendSuper，规避 KVO 动态子类引发的无限递归。
func SendSuper(target ID, definingClass Class, sel SEL, args ...uintptr) ID {
	if target == 0 || definingClass == 0 {
		return 0
	}
	if len(args) > 6 {
		panic("objc.SendSuper: 最多支持 6 个通用寄存器额外参数")
	}
	ensureInit()
	sup := objcSuper{
		receiver:   target,
		superClass: ClassGetSuperclass(definingClass),
	}
	var f ffi.CallFrame
	f.Fn = fnMsgSendSuper
	f.X[0] = uintptr(unsafe.Pointer(&sup))
	f.X[1] = uintptr(sel)
	for i, a := range args {
		f.X[2+i] = a
	}
	ffi.Call(&f)
	runtime.KeepAlive(&sup)
	return ID(f.RetX0)
}

// NSStringFromGo 创建 autoreleased NSString（应在 WithAutoreleasePool 内使用）。
func NSStringFromGo(s string) ID {
	nsStringCls := ID(GetClass("NSString"))
	if len(s) == 0 {
		return Send(nsStringCls, RegisterSelector("string"))
	}
	buf := []byte(s)
	alloc := Send(nsStringCls, RegisterSelector("alloc"))
	initSel := RegisterSelector("initWithBytes:length:encoding:")
	str := Send(alloc, initSel, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), nsUTF8StringEncoding)
	runtime.KeepAlive(buf)
	return Send(str, RegisterSelector("autorelease"))
}

// GoStringFromNSString 将 NSString 转为 Go 字符串。
func GoStringFromNSString(ns ID) string {
	if ns == 0 {
		return ""
	}
	ptr := Send(ns, RegisterSelector("UTF8String"))
	return ffi.GoString(uintptr(ptr))
}
