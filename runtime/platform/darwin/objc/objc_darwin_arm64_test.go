//go:build darwin && arm64

package objc

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
)

func TestNSStringRoundTripAndAutoreleasePool(t *testing.T) {
	WithAutoreleasePool(func() {
		cases := []string{
			"",
			"hello tynel",
			"你好，Tynel 原生 Metal 底座 🚀",
		}
		for _, want := range cases {
			ns := NSStringFromGo(want)
			if ns == 0 {
				t.Fatalf("NSStringFromGo(%q) 返回 nil", want)
			}
			got := GoStringFromNSString(ns)
			if got != want {
				t.Fatalf("NSString 往返不匹配: got %q want %q", got, want)
			}
		}
	})
}

func TestNSNumberAndNSValueRectHFA(t *testing.T) {
	WithAutoreleasePool(func() {
		numCls := ID(GetClass("NSNumber"))
		num := SendWithFloat64(numCls, RegisterSelector("numberWithDouble:"), 42.75)
		if num == 0 {
			t.Fatal("NSNumber numberWithDouble: 返回 nil")
		}
		got := SendFloat64(num, RegisterSelector("doubleValue"))
		if got != 42.75 {
			t.Fatalf("doubleValue = %v, want 42.75", got)
		}

		// 测试 CGRect 传入与返回（NSValue valueWithRect: / rectValue 需要 Foundation）
		valCls := ID(GetClass("NSValue"))
		wantRect := CGRect{
			Origin: CGPoint{X: 12.5, Y: 34.25},
			Size:   CGSize{Width: 640.0, Height: 480.5},
		}
		val := SendWithRect(valCls, RegisterSelector("valueWithRect:"), wantRect)
		if val == 0 {
			t.Fatal("NSValue valueWithRect: 返回 nil")
		}
		gotRect := SendRect(val, RegisterSelector("rectValue"))
		if gotRect != wantRect {
			t.Fatalf("rectValue = %+v, want %+v", gotRect, wantRect)
		}
	})
}

func TestCustomSubclassCallbackAndSendSuper(t *testing.T) {
	WithAutoreleasePool(func() {
		superCls := GetClass("NSObject")
		cls := AllocateClassPair(superCls, "TynelObjCTestProbe", 0)
		if cls == 0 {
			t.Fatal("AllocateClassPair 返回 0")
		}

		var called int
		selAdd := RegisterSelector("addValue:to:")
		imp := ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
			called++
			a := int64(f.X[2])
			b := int64(f.X[3])
			f.RetX0 = uintptr(a + b)
		})
		if !AddMethod(cls, selAdd, imp, "q@:qq") {
			t.Fatal("AddMethod 失败")
		}
		RegisterClassPair(cls)

		obj := Send(ID(cls), RegisterSelector("alloc"))
		obj = SendSuper(obj, cls, RegisterSelector("init"))
		if obj == 0 {
			t.Fatal("SendSuper init 返回 nil")
		}
		defer Release(obj)

		sum := SendInt(obj, selAdd, 19, 23)
		if sum != 42 || called != 1 {
			t.Fatalf("自定义 ObjC 方法返回 sum=%d called=%d, want 42 / 1", sum, called)
		}
	})
}
