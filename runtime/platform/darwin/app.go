//go:build darwin && arm64

package darwin

import (
	"fmt"
	"os"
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
	pumping atomic.Bool

	pumpOnce            sync.Once
	pumpNSDateCls       objc.ID
	pumpSelNext         objc.SEL
	pumpSelSend         objc.SEL
	pumpSelUpdate       objc.SEL
	pumpSelDistantPast  objc.SEL
	pumpSelDateInterval objc.SEL
	pumpDefaultMode     objc.ID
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

// wakeEventLoop 在 CADisplayLink VSync 回调触发时立即中断 nextEventMatchingMask 休眠，
// 使轮询主循环以微秒级延迟对齐硬件 60Hz/120Hz 刷新节拍，避免 16ms 定时休眠漂移。
func (b *Backend) wakeEventLoop() {
	if !b.pumping.Load() {
		return
	}
	ensureCF()
	mainLoopMu.Lock()
	rl := mainRunLoop
	mainLoopMu.Unlock()
	if rl == 0 {
		rl = ffi.Call0(fnCFRunLoopGetMain)
	}
	if rl != 0 {
		ffi.Call1(fnCFRunLoopStop, rl)
	}
}

func (b *Backend) hasActiveFramePump() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, w := range b.windows {
		if w != nil && w.IsFrameLoopActive() {
			return true
		}
	}
	return false
}

func (b *Backend) consumeFrameRequest() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	requested := false
	for _, w := range b.windows {
		if w != nil && w.ConsumeFrameRequest() {
			requested = true
		}
	}
	return requested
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

func (b *Backend) ensurePumpCache() {
	b.pumpOnce.Do(func() {
		ensureCF()
		b.pumpNSDateCls = objc.ID(objc.GetClass("NSDate"))
		b.pumpSelNext = objc.RegisterSelector("nextEventMatchingMask:untilDate:inMode:dequeue:")
		b.pumpSelSend = objc.RegisterSelector("sendEvent:")
		b.pumpSelUpdate = objc.RegisterSelector("updateWindows")
		b.pumpSelDistantPast = objc.RegisterSelector("distantPast")
		b.pumpSelDateInterval = objc.RegisterSelector("dateWithTimeIntervalSinceNow:")
		b.pumpDefaultMode = objc.ID(cfRunLoopDefaultMode)
	})
}

const (
	cfRunLoopRunFinished      = 1
	cfRunLoopRunStopped       = 2
	cfRunLoopRunTimedOut      = 3
	cfRunLoopRunHandledSource = 4
)

func (b *Backend) hasQueuedEvents() bool {
	b.mu.Lock()
	n := len(b.events)
	b.mu.Unlock()
	return n > 0
}

func (b *Backend) drainAppKitEvents(nsApp objc.ID) int {
	mask := ^uintptr(0) // NSEventMaskAny
	past := objc.Send(b.pumpNSDateCls, b.pumpSelDistantPast)
	dispatched := 0
	for i := 0; i < 64; i++ {
		ev := objc.Send(nsApp, b.pumpSelNext, mask, uintptr(past), uintptr(b.pumpDefaultMode), 1)
		if ev == 0 {
			break
		}
		objc.Send(nsApp, b.pumpSelSend, uintptr(ev))
		dispatched++
	}
	if dispatched > 0 {
		objc.Send(nsApp, b.pumpSelUpdate)
	}
	return dispatched
}

func (b *Backend) pumpAppKitEvents() {
	b.mu.Lock()
	nsApp := b.nsApp
	hasQueued := len(b.events) > 0
	b.mu.Unlock()
	if nsApp == 0 || !b.IsMainThread() {
		return
	}

	ensureCF()
	trace := darwinPerfTrace()
	var t0 time.Time
	if trace {
		t0 = time.Now()
	}
	var drainDur, sleepDur time.Duration
	var reqHit, slept bool

	objc.WithAutoreleasePool(func() {
		b.ensurePumpCache()

		// 1. 先非阻塞排空已到达的 AppKit 事件（确保 WindowServer Mach 端口源已就绪）
		dispatched := b.drainAppKitEvents(nsApp)
		if trace {
			drainDur = time.Since(t0)
		}
		// 2. 连续动画活跃态（应用刚调用 RequestFrame）：非阻塞立即返回，
		//    直接交由 CAMetalLayer（displaySyncEnabled=YES）硬件 VSync 在 nextDrawable 处精准锁 60/120Hz，
		//    彻底消除 macOS RunLoop Timer Coalescing 导致的 15~38 FPS 掉帧。
		reqHit = b.consumeFrameRequest()
		if reqHit || dispatched > 0 || hasQueued || b.hasQueuedEvents() {
			return
		}

		// 3. 完全静止空闲态：在内核 CFRunLoop 深度休眠（0% CPU），任意键鼠/窗口事件立即唤醒。
		slept = true
		sleepStart := time.Now()
		waitDur := 50 * time.Millisecond
		deadline := sleepStart.Add(waitDur)

		for {
			rem := time.Until(deadline)
			if rem <= 0 {
				break
			}
			b.pumping.Store(true)
			var f ffi.CallFrame
			f.Fn = fnCFRunLoopRunInMode
			f.X[0] = cfRunLoopDefaultMode
			f.X[1] = 1 // returnAfterSourceHandled = true
			f.D[0] = ffi.Float64Bits(rem.Seconds())
			ffi.Call(&f)
			b.pumping.Store(false)

			if b.drainAppKitEvents(nsApp) > 0 || b.hasQueuedEvents() {
				break
			}
			res := int32(f.RetX0)
			if res == cfRunLoopRunTimedOut || res == cfRunLoopRunStopped || res == cfRunLoopRunFinished {
				break
			}
		}
		if trace {
			sleepDur = time.Since(sleepStart)
		}
	})
	if trace {
		recordDarwinPollTrace(drainDur, sleepDur, reqHit, slept)
	}
}

var (
	darwinTraceOnce    sync.Once
	darwinTraceOn      bool
	darwinTraceMu      sync.Mutex
	darwinTraceWinStart time.Time
	darwinTracePolls   int
	darwinTraceReqHits int
	darwinTraceSleeps  int
	darwinTraceDrainUs int64
	darwinTraceSleepUs int64
)

func darwinPerfTrace() bool {
	darwinTraceOnce.Do(func() {
		darwinTraceOn = os.Getenv("TYNEL_PERF_TRACE") == "1"
	})
	return darwinTraceOn
}

func recordDarwinPollTrace(drainDur, sleepDur time.Duration, reqHit, slept bool) {
	darwinTraceMu.Lock()
	defer darwinTraceMu.Unlock()
	now := time.Now()
	if darwinTraceWinStart.IsZero() {
		darwinTraceWinStart = now
	}
	darwinTracePolls++
	if reqHit {
		darwinTraceReqHits++
	}
	if slept {
		darwinTraceSleeps++
	}
	darwinTraceDrainUs += drainDur.Microseconds()
	darwinTraceSleepUs += sleepDur.Microseconds()
	if el := now.Sub(darwinTraceWinStart); el >= time.Second {
		fmt.Fprintf(os.Stderr, "[perf:darwin] polls=%d reqHits=%d sleeps=%d avgDrain=%.2fms avgSleep=%.2fms elapsed=%.0fms\n",
			darwinTracePolls, darwinTraceReqHits, darwinTraceSleeps,
			float64(darwinTraceDrainUs)/float64(max(1, darwinTracePolls))/1000.0,
			float64(darwinTraceSleepUs)/float64(max(1, darwinTraceSleeps))/1000.0,
			float64(el.Milliseconds()))
		darwinTraceWinStart = now
		darwinTracePolls = 0
		darwinTraceReqHits = 0
		darwinTraceSleeps = 0
		darwinTraceDrainUs = 0
		darwinTraceSleepUs = 0
	}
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
