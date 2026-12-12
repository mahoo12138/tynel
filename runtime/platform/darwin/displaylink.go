//go:build darwin && arm64

package darwin

import (
	"sync"
	"sync/atomic"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

// framePump 管理单个窗口的按需 CADisplayLink 帧驱动：
// 1. 仅在 RequestFrame() 被调用时解除暂停（setPaused:NO）；
// 2. 每次 tick 触发前先清除 needsFrame 标记；
// 3. 若回调期间未再次调用 RequestFrame()，立即重新暂停（setPaused:YES），确保静止窗口零轮询。
type framePump struct {
	mu          sync.Mutex
	displayLink objc.ID
	active      atomic.Bool
	needsFrame  atomic.Bool
	ticks       atomic.Int64
	onTick      func()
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

func newFramePump(nsView objc.ID, onTick func()) *framePump {
	p := &framePump{onTick: onTick}
	if nsView != 0 {
		p.attachToView(nsView)
	}
	return p
}

func (p *framePump) attachToView(nsView objc.ID) {
	ensureAppKit()
	objc.WithAutoreleasePool(func() {
		target := ensureDisplayLinkTarget()
		selMake := objc.RegisterSelector("displayLinkWithTarget:selector:")
		selTick := objc.RegisterSelector("onDisplayLink:")
		if !objc.SendBool(nsView, objc.RegisterSelector("respondsToSelector:"), uintptr(selMake)) {
			return
		}
		dl := objc.Send(nsView, selMake, uintptr(target), uintptr(selTick))
		if dl == 0 {
			return
		}
		objc.Retain(dl)
		objc.Send(dl, objc.RegisterSelector("setPaused:"), 1)
		mainRL := objc.Send(objc.ID(objc.GetClass("NSRunLoop")), objc.RegisterSelector("mainRunLoop"))
		mode := objc.NSStringFromGo("kCFRunLoopCommonModes")
		objc.Send(dl, objc.RegisterSelector("addToRunLoop:forMode:"), uintptr(mainRL), uintptr(mode))

		p.mu.Lock()
		p.displayLink = dl
		p.mu.Unlock()

		dlMu.Lock()
		dlByObjID[dl] = p
		dlMu.Unlock()
	})
}

func (p *framePump) RequestFrame() {
	p.needsFrame.Store(true)
	if p.active.Swap(true) {
		return
	}
	p.mu.Lock()
	dl := p.displayLink
	p.mu.Unlock()
	if dl != 0 {
		objc.Send(dl, objc.RegisterSelector("setPaused:"), 0)
	}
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
	if !p.needsFrame.Load() {
		p.pause()
	}
}

func (p *framePump) pause() {
	p.active.Store(false)
	p.mu.Lock()
	dl := p.displayLink
	p.mu.Unlock()
	if dl != 0 {
		objc.Send(dl, objc.RegisterSelector("setPaused:"), 1)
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
