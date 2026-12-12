//go:build darwin && arm64

package darwin

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

var (
	appKitOnce     sync.Once
	appDelegateCls objc.Class
	appDelegateObj objc.ID
	activeBackend  atomic.Pointer[Backend]
)

func ensureAppKit() {
	appKitOnce.Do(func() {
		ffi.MustOpen("/System/Library/Frameworks/AppKit.framework/AppKit")
		ffi.MustOpen("/System/Library/Frameworks/QuartzCore.framework/QuartzCore")
		ffi.RegisterDarwinMainThreadChecker()
	})
}

func ensureAppDelegate() objc.ID {
	ensureAppKit()
	if appDelegateObj != 0 {
		return appDelegateObj
	}
	super := objc.GetClass("NSObject")
	cls := objc.AllocateClassPair(super, "TynelAppDelegate", 0)

	impFinish := ffi.RegisterCallback(func(*ffi.CallbackFrame) {
		if b := activeBackend.Load(); b != nil {
			b.handleDidFinishLaunching()
		}
	})
	objc.AddMethod(cls, objc.RegisterSelector("applicationDidFinishLaunching:"), impFinish, "v@:@")

	impTermLast := ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		f.RetX0 = 1 // YES
	})
	objc.AddMethod(cls, objc.RegisterSelector("applicationShouldTerminateAfterLastWindowClosed:"), impTermLast, "B@:@")

	objc.RegisterClassPair(cls)
	appDelegateCls = cls
	appDelegateObj = objc.Send(objc.Send(objc.ID(cls), objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
	return appDelegateObj
}

// Backend 实现 darwin/arm64 零 cgo AppKit 平台后端。
type Backend struct {
	mu      sync.Mutex
	nextID  atomic.Int64
	windows map[platform.WindowID]*Window
	events  []platform.Event
	onReady func(platform.Backend)
	nsApp   objc.ID
}

// New 创建 darwin/arm64 平台后端实例。
func New() *Backend {
	return &Backend{
		windows: make(map[platform.WindowID]*Window),
	}
}

func (b *Backend) Name() string { return "darwin" }

func (b *Backend) IsMainThread() bool { return ffi.PthreadMainNP() }

func (b *Backend) PostMain(fn func()) { PostMain(fn) }

func (b *Backend) handleDidFinishLaunching() {
	b.mu.Lock()
	cb := b.onReady
	b.onReady = nil
	b.mu.Unlock()
	if cb != nil {
		cb(b)
	}
}

// Run 锁定主线程，初始化 NSApplication 与 CFRunLoopSource，并进入原生事件循环。
func (b *Backend) Run(onReady func(platform.Backend)) error {
	tynelrt.LockMainThread()
	ensureAppKit()
	ensureCF()
	initMainRunLoopSource(0)

	b.mu.Lock()
	b.onReady = onReady
	b.mu.Unlock()
	activeBackend.Store(b)

	objc.WithAutoreleasePool(func() {
		nsApp := objc.Send(objc.ID(objc.GetClass("NSApplication")), objc.RegisterSelector("sharedApplication"))
		b.nsApp = nsApp
		objc.Send(nsApp, objc.RegisterSelector("setActivationPolicy:"), 0)
		objc.Send(nsApp, objc.RegisterSelector("setDelegate:"), uintptr(ensureAppDelegate()))
		objc.Send(nsApp, objc.RegisterSelector("activateIgnoringOtherApps:"), 1)
		objc.Send(nsApp, objc.RegisterSelector("run"))
	})
	return nil
}

// Quit 停止 NSApplication 主循环并派发退出事件。
func (b *Backend) Quit() {
	b.pushEvent(platform.Event{
		Kind:        platform.EventAppQuit,
		TimestampNs: time.Now().UnixNano(),
	})
	PostMain(func() {
		if b.nsApp != 0 {
			objc.Send(b.nsApp, objc.RegisterSelector("stop:"), 0)
		}
	})
}

func (b *Backend) pushEvent(ev platform.Event) {
	b.mu.Lock()
	b.events = append(b.events, ev)
	w := b.windows[ev.WindowID]
	b.mu.Unlock()
	if w != nil {
		w.dispatchEvent(ev)
	}
}

// ensureInteractiveApp 惰性初始化 NSApplication，支持以轮询模式（appCreateWindow + appPollEventCount）直接运行原生窗口。
func (b *Backend) ensureInteractiveApp() {
	b.mu.Lock()
	already := b.nsApp != 0
	b.mu.Unlock()
	if already {
		return
	}

	tynelrt.LockMainThread()
	ensureAppKit()
	ensureCF()
	initMainRunLoopSource(0)
	activeBackend.Store(b)

	objc.WithAutoreleasePool(func() {
		nsApp := objc.Send(objc.ID(objc.GetClass("NSApplication")), objc.RegisterSelector("sharedApplication"))
		b.mu.Lock()
		b.nsApp = nsApp
		b.mu.Unlock()
		objc.Send(nsApp, objc.RegisterSelector("setActivationPolicy:"), 0)
		objc.Send(nsApp, objc.RegisterSelector("setDelegate:"), uintptr(ensureAppDelegate()))
		objc.Send(nsApp, objc.RegisterSelector("finishLaunching"))
		objc.Send(nsApp, objc.RegisterSelector("activateIgnoringOtherApps:"), 1)
	})
}

func (b *Backend) pumpAppKitEvents() {
	b.mu.Lock()
	nsApp := b.nsApp
	hasQueued := len(b.events) > 0
	b.mu.Unlock()
	if nsApp == 0 || !b.IsMainThread() {
		return
	}

	objc.WithAutoreleasePool(func() {
		nsDateCls := objc.ID(objc.GetClass("NSDate"))
		selNext := objc.RegisterSelector("nextEventMatchingMask:untilDate:inMode:dequeue:")
		selSend := objc.RegisterSelector("sendEvent:")
		selUpdate := objc.RegisterSelector("updateWindows")
		mode := objc.NSStringFromGo("kCFRunLoopDefaultMode")
		mask := ^uintptr(0) // NSEventMaskAny

		var firstDate objc.ID
		if hasQueued {
			firstDate = objc.Send(nsDateCls, objc.RegisterSelector("distantPast"))
		} else {
			// 空闲时在内核 RunLoop 中休眠最多 16ms，任何输入/缩放/显示刷新都会立即唤醒
			firstDate = objc.SendWithFloat64(nsDateCls, objc.RegisterSelector("dateWithTimeIntervalSinceNow:"), 0.016)
		}

		ev := objc.Send(nsApp, selNext, mask, uintptr(firstDate), uintptr(mode), 1)
		if ev != 0 {
			objc.Send(nsApp, selSend, uintptr(ev))
			past := objc.Send(nsDateCls, objc.RegisterSelector("distantPast"))
			for i := 0; i < 64; i++ {
				ev = objc.Send(nsApp, selNext, mask, uintptr(past), uintptr(mode), 1)
				if ev == 0 {
					break
				}
				objc.Send(nsApp, selSend, uintptr(ev))
			}
		}
		objc.Send(nsApp, selUpdate)
	})
}

func (b *Backend) PollEvents() []platform.Event {
	b.pumpAppKitEvents()
	b.mu.Lock()
	if len(b.events) == 0 {
		b.mu.Unlock()
		return nil
	}
	out := b.events
	b.events = nil
	b.mu.Unlock()
	return out
}
