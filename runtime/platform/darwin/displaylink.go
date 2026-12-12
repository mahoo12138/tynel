//go:build darwin && arm64

package darwin

import (
	"math"
	"sync"
	"sync/atomic"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

// framePump 管理单个窗口的按需 CADisplayLink 帧驱动：
// 1. 仅在 RequestFrame() 被调用时解除暂停（setPaused:NO），并申请 60–120Hz ProMotion 帧率区间；
// 2. 每次 tick 触发前先清除 needsFrame 标记；
// 3. 若回调期间及下一个 VSync 周期均未再次调用 RequestFrame()，立即重新暂停（setPaused:YES），
//    兼顾连续 120Hz 动画不抖动与静止窗口零轮询。
type framePump struct {
	mu            sync.Mutex
	displayLink   objc.ID
	selSetPaused  objc.SEL
	active        atomic.Bool
	needsFrame    atomic.Bool
	pollRequested atomic.Bool
	ticks         atomic.Int64
	onTick        func()
}

var (
	dlClassOnce sync.Once
	dlTargetCls objc.Class
	dlTargetObj objc.ID

	dlMu      sync.RWMutex
	dlByObjID = map[objc.ID]*framePump{}
)

func ensureDisplayLinkTarget() objc.ID {
	dlClassOnce.Do(func() {
		ensureAppKit()
		super := objc.GetClass("NSObject")
		cls := objc.AllocateClassPair(super, "TynelDisplayLinkTarget", 0)
		imp := ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
			sender := objc.ID(f.X[2])
			dlMu.RLock()
			pump := dlByObjID[sender]
			dlMu.RUnlock()
			if pump != nil {
				pump.handleTick()
			}
		})
		objc.AddMethod(cls, objc.RegisterSelector("onDisplayLink:"), imp, "v@:@")
		objc.RegisterClassPair(cls)
		dlTargetCls = cls
		dlTargetObj = objc.Send(objc.Send(objc.ID(cls), objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
	})
	return dlTargetObj
}

// setDisplayLinkFrameRateRange 通过 AAPCS64 HFA（s0..s2）设置 CADisplayLink.preferredFrameRateRange，
// 使 macOS ProMotion 屏幕在连续动画期间自动爬升至 120Hz。
func setDisplayLinkFrameRateRange(dl objc.ID, sel objc.SEL, minHz, maxHz, prefHz float32) {
	var f ffi.CallFrame
	f.Fn = objc.MsgSendAddr()
	f.X[0] = uintptr(dl)
	f.X[1] = uintptr(sel)
	f.D[0] = uint64(math.Float32bits(minHz))
	f.D[1] = uint64(math.Float32bits(maxHz))
	f.D[2] = uint64(math.Float32bits(prefHz))
	ffi.Call(&f)
}

func newFramePump(nsView, nsWindow objc.ID, onTick func()) *framePump {
	p := &framePump{onTick: onTick}
	if nsView != 0 || nsWindow != 0 {
		p.attachToView(nsView, nsWindow)
	}
	return p
}

func (p *framePump) attachToView(nsView, nsWindow objc.ID) {
	ensureAppKit()
	ensureCF()
	objc.WithAutoreleasePool(func() {
		target := ensureDisplayLinkTarget()
		selMake := objc.RegisterSelector("displayLinkWithTarget:selector:")
		selTick := objc.RegisterSelector("onDisplayLink:")
		selSetPaused := objc.RegisterSelector("setPaused:")
		selResponds := objc.RegisterSelector("respondsToSelector:")

		var dl objc.ID
		if nsView != 0 && objc.SendBool(nsView, selResponds, uintptr(selMake)) {
			dl = objc.Send(nsView, selMake, uintptr(target), uintptr(selTick))
		}
		if dl == 0 && nsWindow != 0 && objc.SendBool(nsWindow, selResponds, uintptr(selMake)) {
			dl = objc.Send(nsWindow, selMake, uintptr(target), uintptr(selTick))
		}
		if dl == 0 {
			return
		}
		objc.Retain(dl)

		selSetRange := objc.RegisterSelector("setPreferredFrameRateRange:")
		if objc.SendBool(dl, selResponds, uintptr(selSetRange)) {
			setDisplayLinkFrameRateRange(dl, selSetRange, 60, 120, 120)
		}

		objc.Send(dl, selSetPaused, 1)
		mainRL := objc.Send(objc.ID(objc.GetClass("NSRunLoop")), objc.RegisterSelector("mainRunLoop"))
		objc.Send(dl, objc.RegisterSelector("addToRunLoop:forMode:"), uintptr(mainRL), cfRunLoopCommonModes)

		p.mu.Lock()
		p.displayLink = dl
		p.selSetPaused = selSetPaused
		p.mu.Unlock()

		dlMu.Lock()
		dlByObjID[dl] = p
		dlMu.Unlock()
	})
}

func (p *framePump) RequestFrame() {
	p.needsFrame.Store(true)
	p.pollRequested.Store(true)
	if p.active.Swap(true) {
		return
	}
	p.mu.Lock()
	dl := p.displayLink
	sel := p.selSetPaused
	p.mu.Unlock()
	if dl != 0 {
		objc.Send(dl, sel, 0)
	}
}

func (p *framePump) ConsumePollRequest() bool {
	return p.pollRequested.Swap(false)
}

func (p *framePump) handleTick() {
	if !p.needsFrame.Swap(false) {
		p.pause()
		return
	}
	p.ticks.Add(1)
	if p.onTick != nil {
		p.onTick()
	}
	// 无头单测（displayLink == 0）维持单 tick 后立即暂停语义；
	// 真实 CADisplayLink 保持活跃至下一次 VSync，避免每帧 pause/unpause 抖动导致 ProMotion 降频。
	p.mu.Lock()
	hasDL := p.displayLink != 0
	p.mu.Unlock()
	if !hasDL && !p.needsFrame.Load() {
		p.pause()
	}
}

func (p *framePump) pause() {
	p.active.Store(false)
	p.mu.Lock()
	dl := p.displayLink
	sel := p.selSetPaused
	p.mu.Unlock()
	if dl != 0 {
		objc.Send(dl, sel, 1)
	}
}

func (p *framePump) IsActive() bool {
	return p.active.Load()
}

func (p *framePump) TotalTicks() int64 {
	return p.ticks.Load()
}

func (p *framePump) Invalidate() {
	p.active.Store(false)
	p.needsFrame.Store(false)
	p.mu.Lock()
	dl := p.displayLink
	p.displayLink = 0
	p.mu.Unlock()
	if dl != 0 {
		dlMu.Lock()
		delete(dlByObjID, dl)
		dlMu.Unlock()
		objc.Send(dl, objc.RegisterSelector("invalidate"))
		objc.Release(dl)
	}
}
