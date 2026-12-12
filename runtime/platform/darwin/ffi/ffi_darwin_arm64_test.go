//go:build darwin && arm64

package ffi

import (
	"math"
	"testing"
	"unsafe"
)

func TestOpenSymAndIntegerCall(t *testing.T) {
	libSys := MustOpen("/usr/lib/libSystem.B.dylib")
	strlenFn := MustSym(libSys, "strlen")

	cs := CString("hello-tynel-ffi")
	got := Call1(strlenFn, uintptr(unsafe.Pointer(&cs[0])))
	if got != 15 {
		t.Fatalf("strlen = %d, want 15", got)
	}
}

func TestFloatAndCGRectHFACall(t *testing.T) {
	cg := MustOpen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	// CGRect CGRectInset(CGRect rect, CGFloat dx, CGFloat dy)
	// AAPCS64: rect in d0..d3, dx in d4, dy in d5; returns CGRect in d0..d3.
	cgRectInset := MustSym(cg, "CGRectInset")

	var f CallFrame
	f.Fn = cgRectInset
	f.D[0] = Float64Bits(10)  // x
	f.D[1] = Float64Bits(20)  // y
	f.D[2] = Float64Bits(100) // w
	f.D[3] = Float64Bits(50)  // h
	f.D[4] = Float64Bits(5)   // dx
	f.D[5] = Float64Bits(3)   // dy
	Call(&f)

	rx := Float64FromBits(f.RetD0)
	ry := Float64FromBits(f.RetD1)
	rw := Float64FromBits(f.RetD2)
	rh := Float64FromBits(f.RetD3)
	if rx != 15 || ry != 23 || rw != 90 || rh != 44 {
		t.Fatalf("CGRectInset = (%v,%v,%v,%v), want (15,23,90,44)", rx, ry, rw, rh)
	}

	// 验证 math.sin 通过浮点参数与返回
	libSys := MustOpen("/usr/lib/libSystem.B.dylib")
	sinFn := MustSym(libSys, "sin")
	var sf CallFrame
	sf.Fn = sinFn
	sf.D[0] = Float64Bits(math.Pi / 2)
	Call(&sf)
	if math.Abs(Float64FromBits(sf.RetD0)-1.0) > 1e-12 {
		t.Fatalf("sin(pi/2) = %v, want 1.0", Float64FromBits(sf.RetD0))
	}
}

func TestCallbackWithQsort(t *testing.T) {
	libSys := MustOpen("/usr/lib/libSystem.B.dylib")
	qsortFn := MustSym(libSys, "qsort")

	calls := 0
	cmpPtr := RegisterCallback(func(frame *CallbackFrame) {
		calls++
		a := *(*int64)(unsafe.Pointer(frame.X[0]))
		b := *(*int64)(unsafe.Pointer(frame.X[1]))
		switch {
		case a < b:
			frame.RetX0 = ^uintptr(0) // -1
		case a > b:
			frame.RetX0 = 1
		default:
			frame.RetX0 = 0
		}
	})

	nums := []int64{42, -7, 100, 3, 0, 19, -7, 8}
	Call4(qsortFn, uintptr(unsafe.Pointer(&nums[0])), uintptr(len(nums)), unsafe.Sizeof(int64(0)), cmpPtr)

	if calls == 0 {
		t.Fatal("qsort 未触发 Go 回调")
	}
	want := []int64{-7, -7, 0, 3, 8, 19, 42, 100}
	for i := range want {
		if nums[i] != want[i] {
			t.Fatalf("qsort 排序结果 nums=%v, want=%v", nums, want)
		}
	}
}
