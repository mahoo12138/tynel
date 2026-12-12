//go:build darwin && arm64

package darwin

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestMainThreadCheckerRegistration(t *testing.T) {
	ensureAppKit()
	if !tynelrt.IsMainThread() && ffi.PthreadMainNP() {
		t.Fatal("tynelrt.IsMainThread 与 ffi.PthreadMainNP 不一致")
	}
}

func TestCFRunLoopPostMainFromBackground(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ensureCF()
	curRL := ffi.Call0(fnCFRunLoopGetCurrent)
	initMainRunLoopSource(curRL)

	var executed atomic.Bool
	go func() {
		time.Sleep(15 * time.Millisecond)
		PostMain(func() {
			executed.Store(true)
		})
	}()

	runCurrentLoopOnce(1.0)
	if !executed.Load() {
		t.Fatal("CFRunLoopSource 未能在后台 PostMain 后唤醒当前 RunLoop")
	}
}

func TestIsolatedPasteboardRoundTrip(t *testing.T) {
	ensureAppKit()
	objc.WithAutoreleasePool(func() {
		pbCls := objc.ID(objc.GetClass("NSPasteboard"))
		if pbCls == 0 {
			t.Fatal("NSPasteboard 类未加载")
		}
		pb := objc.Send(pbCls, objc.RegisterSelector("pasteboardWithUniqueName"))
		if pb == 0 {
			if got := clipboardReadFrom(0); got != "" {
				t.Fatalf("nil pasteboard 应返回空串，got %q", got)
			}
			t.Skip("当前无头沙箱环境无 Pasteboard Mach 服务，跳过 NSPasteboard 往返读写")
		}
		defer objc.Send(pb, objc.RegisterSelector("releaseGlobally"))

		want := "Tynel 零 cgo 剪贴板往返验证 ✓"
		clipboardWriteTo(pb, want)
		got := clipboardReadFrom(pb)
		if got != want {
			t.Fatalf("pasteboard 往返不匹配: got %q want %q", got, want)
		}
	})
}

func TestSettledWindowSleeps(t *testing.T) {
	var ticks atomic.Int32
	pump := newFramePump(0, 0, func() {
		ticks.Add(1)
	})
	defer pump.Invalidate()

	if pump.IsActive() {
		t.Fatal("初始静止 framePump 不应处于活跃状态")
	}
	pump.RequestFrame()
	if !pump.IsActive() {
		t.Fatal("RequestFrame 后 framePump 应被唤醒")
	}
	pump.handleTick()
	if ticks.Load() != 1 {
		t.Fatalf("首次 tick 计数 = %d, want 1", ticks.Load())
	}
	// 未在回调中继续 RequestFrame，静止后必须立即暂停，不产生任何后续 tick
	if pump.IsActive() {
		t.Fatal("静止窗口 tick 后必须自动暂停，违反零轮询约束")
	}
	for i := 0; i < 5; i++ {
		pump.handleTick()
	}
	if pump.TotalTicks() != 1 {
		t.Fatalf("TotalTicks = %d, want 1", pump.TotalTicks())
	}
}

func TestMetalViewNSTextInputClientRegistration(t *testing.T) {
	ensureWindowClasses()
	if metalViewCls == 0 {
		t.Fatal("TynelMetalView 类未注册")
	}
	selectors := []string{
		"insertText:replacementRange:",
		"setMarkedText:selectedRange:replacementRange:",
		"unmarkText",
		"hasMarkedText",
		"markedRange",
		"selectedRange",
		"firstRectForCharacterRange:actualRange:",
		"validAttributesForMarkedText",
		"attributedSubstringForProposedRange:actualRange:",
		"characterIndexForPoint:",
	}
	selInstancesRespond := objc.RegisterSelector("instancesRespondToSelector:")
	for _, name := range selectors {
		sel := objc.RegisterSelector(name)
		if objc.SendUint(objc.ID(metalViewCls), selInstancesRespond, uintptr(sel)) == 0 {
			t.Fatalf("TynelMetalView 未实现 NSTextInputClient 方法 %q", name)
		}
	}
}
