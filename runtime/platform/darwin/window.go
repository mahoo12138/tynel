//go:build darwin && arm64

package darwin

import (
	"math"
	"sync"
	"time"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

const (
	nsWindowStyleMaskTitled         = 1 << 0
	nsWindowStyleMaskClosable       = 1 << 1
	nsWindowStyleMaskMiniaturizable = 1 << 2
	nsWindowStyleMaskResizable      = 1 << 3
	nsBackingStoreBuffered          = 2
)

var (
	winClassesOnce sync.Once
	winDelegateCls objc.Class
	metalViewCls   objc.Class

	winRegistryMu sync.RWMutex
	winByNSWindow = map[objc.ID]*Window{}
	winByNSView   = map[objc.ID]*Window{}
)

func ensureWindowClasses() {
	winClassesOnce.Do(func() {
		ensureAppKit()
		registerWindowDelegateClass()
		registerMetalViewClass()
	})
}

func registerWindowDelegateClass() {
	super := objc.GetClass("NSObject")
	cls := objc.AllocateClassPair(super, "TynelWindowDelegate", 0)
	objc.AddProtocol(cls, "NSWindowDelegate")

	windowFromNotif := func(notif objc.ID) *Window {
		if notif == 0 {
			return nil
		}
		nsWin := objc.Send(notif, objc.RegisterSelector("object"))
		winRegistryMu.RLock()
		w := winByNSWindow[nsWin]
		winRegistryMu.RUnlock()
		return w
	}

	objc.AddMethod(cls, objc.RegisterSelector("windowDidResize:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.emitResize()
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowWillClose:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.handleWillClose()
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowDidBecomeKey:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.backend.pushEvent(platform.Event{Kind: platform.EventWindowFocus, WindowID: w.id, TimestampNs: time.Now().UnixNano()})
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowDidResignKey:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.backend.pushEvent(platform.Event{Kind: platform.EventWindowBlur, WindowID: w.id, TimestampNs: time.Now().UnixNano()})
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowDidChangeBackingProperties:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.syncBackingScale()
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowWillStartLiveResize:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.setPresentsWithTransaction(true)
		}
	}), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("windowDidEndLiveResize:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		if w := windowFromNotif(objc.ID(f.X[2])); w != nil {
			w.setPresentsWithTransaction(false)
		}
	}), "v@:@")

	objc.RegisterClassPair(cls)
	winDelegateCls = cls
}

func normalizeModifiers(flags uint64) int32 {
	var out int32
	if flags&(1<<17) != 0 { // NSEventModifierFlagShift
		out |= 1
	}
	if flags&(1<<18) != 0 { // NSEventModifierFlagControl
		out |= 2
	}
	if flags&(1<<19) != 0 { // NSEventModifierFlagOption
		out |= 4
	}
	if flags&(1<<20) != 0 { // NSEventModifierFlagCommand
		out |= 8
	}
	return out
}

func flippedLocation(w *Window, nsEv objc.ID) (float64, float64) {
	pt := objc.SendPoint(nsEv, objc.RegisterSelector("locationInWindow"))
	sz := w.ContentSize()
	return pt.X, sz.Height - pt.Y
}

func registerMetalViewClass() {
	super := objc.GetClass("NSView")
	cls := objc.AllocateClassPair(super, "TynelMetalView", 0)

	objc.AddMethod(cls, objc.RegisterSelector("makeBackingLayer"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		layer := objc.Send(objc.ID(objc.GetClass("CAMetalLayer")), objc.RegisterSelector("layer"))
		f.RetX0 = uintptr(layer)
	}), "@@:")

	yesImp := ffi.RegisterCallback(func(f *ffi.CallbackFrame) { f.RetX0 = 1 })
	objc.AddMethod(cls, objc.RegisterSelector("wantsUpdateLayer"), yesImp, "B@:")
	objc.AddMethod(cls, objc.RegisterSelector("acceptsFirstResponder"), yesImp, "B@:")
	objc.AddMethod(cls, objc.RegisterSelector("isFlipped"), yesImp, "B@:")

	dispatchMouse := func(kind platform.EventKind, button int32) uintptr {
		return ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
			view := objc.ID(f.X[0])
			nsEv := objc.ID(f.X[2])
			winRegistryMu.RLock()
			w := winByNSView[view]
			winRegistryMu.RUnlock()
			if w == nil || nsEv == 0 {
				return
			}
			x, y := flippedLocation(w, nsEv)
			mods := normalizeModifiers(objc.SendUint(nsEv, objc.RegisterSelector("modifierFlags")))
			w.backend.pushEvent(platform.Event{
				Kind:        kind,
				WindowID:    w.id,
				X:           x,
				Y:           y,
				Button:      button,
				Modifiers:   mods,
				TimestampNs: time.Now().UnixNano(),
			})
		})
	}

	objc.AddMethod(cls, objc.RegisterSelector("mouseDown:"), dispatchMouse(platform.EventMouseDown, 0), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("mouseUp:"), dispatchMouse(platform.EventMouseUp, 0), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("rightMouseDown:"), dispatchMouse(platform.EventMouseDown, 2), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("rightMouseUp:"), dispatchMouse(platform.EventMouseUp, 2), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("mouseMoved:"), dispatchMouse(platform.EventMouseMove, 0), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("mouseDragged:"), dispatchMouse(platform.EventMouseMove, 0), "v@:@")

	objc.AddMethod(cls, objc.RegisterSelector("scrollWheel:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		view := objc.ID(f.X[0])
		nsEv := objc.ID(f.X[2])
		winRegistryMu.RLock()
		w := winByNSView[view]
		winRegistryMu.RUnlock()
		if w == nil || nsEv == 0 {
			return
		}
		x, y := flippedLocation(w, nsEv)
		dx := objc.SendFloat64(nsEv, objc.RegisterSelector("scrollingDeltaX"))
		dy := objc.SendFloat64(nsEv, objc.RegisterSelector("scrollingDeltaY"))
		if !objc.SendBool(nsEv, objc.RegisterSelector("hasPreciseScrollingDeltas")) {
			dx *= 16.0
			dy *= 16.0
		}
		w.backend.pushEvent(platform.Event{
			Kind:        platform.EventScroll,
			WindowID:    w.id,
			X:           x,
			Y:           y,
			DeltaX:      -dx,
			DeltaY:      -dy,
			TimestampNs: time.Now().UnixNano(),
		})
	}), "v@:@")

	dispatchKey := func(kind platform.EventKind) uintptr {
		return ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
			view := objc.ID(f.X[0])
			nsEv := objc.ID(f.X[2])
			winRegistryMu.RLock()
			w := winByNSView[view]
			winRegistryMu.RUnlock()
			if w == nil || nsEv == 0 {
				return
			}
			keyCode := int32(objc.SendUint(nsEv, objc.RegisterSelector("keyCode")))
			mods := normalizeModifiers(objc.SendUint(nsEv, objc.RegisterSelector("modifierFlags")))
			chars := objc.GoStringFromNSString(objc.Send(nsEv, objc.RegisterSelector("characters")))
			w.backend.pushEvent(platform.Event{
				Kind:        kind,
				WindowID:    w.id,
				KeyCode:     keyCode,
				Modifiers:   mods,
				Text:        chars,
				TimestampNs: time.Now().UnixNano(),
			})
		})
	}
	objc.AddMethod(cls, objc.RegisterSelector("keyDown:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		view := objc.ID(f.X[0])
		nsEv := objc.ID(f.X[2])
		winRegistryMu.RLock()
		w := winByNSView[view]
		winRegistryMu.RUnlock()
		if w == nil || nsEv == 0 {
			return
		}
		keyCode := int32(objc.SendUint(nsEv, objc.RegisterSelector("keyCode")))
		mods := normalizeModifiers(objc.SendUint(nsEv, objc.RegisterSelector("modifierFlags")))
		chars := objc.GoStringFromNSString(objc.Send(nsEv, objc.RegisterSelector("characters")))

		w.mu.Lock()
		wasMarked := w.ime.markedUTF16 > 0
		w.mu.Unlock()

		// 正在 IME 组合态时，按键（如 Backspace/空格/回车/数字选词/ESC）完全交由系统 IME 处理，不误删已提交文本
		if wasMarked {
			evArr := objc.Send(objc.ID(objc.GetClass("NSArray")), objc.RegisterSelector("arrayWithObject:"), uintptr(nsEv))
			objc.Send(view, objc.RegisterSelector("interpretKeyEvents:"), uintptr(evArr))
			return
		}

		w.backend.pushEvent(platform.Event{
			Kind:        platform.EventKeyDown,
			WindowID:    w.id,
			KeyCode:     keyCode,
			Modifiers:   mods,
			Text:        chars,
			TimestampNs: time.Now().UnixNano(),
		})
		// 仅在非 Cmd/Ctrl 快捷键时交给系统 IME（触发 NSTextInputClient setMarkedText / insertText）
		if (mods & (2 | 8)) == 0 {
			evArr := objc.Send(objc.ID(objc.GetClass("NSArray")), objc.RegisterSelector("arrayWithObject:"), uintptr(nsEv))
			objc.Send(view, objc.RegisterSelector("interpretKeyEvents:"), uintptr(evArr))
		}
	}), "v@:@")
	objc.AddMethod(cls, objc.RegisterSelector("keyUp:"), dispatchKey(platform.EventKeyUp), "v@:@")
	// 吞掉未处理命令选择器的默认系统提示音（参考 Flutter / GPUI）
	objc.AddMethod(cls, objc.RegisterSelector("doCommandBySelector:"), ffi.RegisterCallback(func(*ffi.CallbackFrame) {}), "v@::")

	registerIMEInputClientMethods(cls)

	objc.RegisterClassPair(cls)
	metalViewCls = cls
}

// Window 封装一个原生 NSWindow + layer-backed CAMetalLayer 视图。
type Window struct {
	backend    *Backend
	id         platform.WindowID
	nsWindow   objc.ID
	nsView     objc.ID
	metalLayer objc.ID
	delegate   objc.ID
	pump       *framePump

	mu      sync.Mutex
	size    platform.Size
	scale   float64
	closed  bool
	handler func(platform.Event)
	ime     imeState
}

// CreateWindow 创建原生 macOS 窗口并绑定 CAMetalLayer 与按需 CADisplayLink。
func (b *Backend) CreateWindow(opts platform.WindowOptions) (platform.Window, error) {
	b.ensureInteractiveApp()
	ensureWindowClasses()
	if opts.Width <= 0 {
		opts.Width = 800
	}
	if opts.Height <= 0 {
		opts.Height = 600
	}

	var w *Window
	objc.WithAutoreleasePool(func() {
		style := uintptr(nsWindowStyleMaskTitled | nsWindowStyleMaskClosable | nsWindowStyleMaskMiniaturizable)
		if opts.Resizable {
			style |= nsWindowStyleMaskResizable
		}
		rect := objc.CGRect{
			Origin: objc.CGPoint{X: 120, Y: 120},
			Size:   objc.CGSize{Width: opts.Width, Height: opts.Height},
		}

		nsWin := objc.Send(objc.ID(objc.GetClass("NSWindow")), objc.RegisterSelector("alloc"))
		nsWin = objc.SendWithRect(
			nsWin,
			objc.RegisterSelector("initWithContentRect:styleMask:backing:defer:"),
			rect,
			style,
			nsBackingStoreBuffered,
			0,
		)
		objc.Send(nsWin, objc.RegisterSelector("setTitle:"), uintptr(objc.NSStringFromGo(opts.Title)))
		objc.Send(nsWin, objc.RegisterSelector("setAcceptsMouseMovedEvents:"), 1)
		objc.Send(nsWin, objc.RegisterSelector("center"))

		if opts.MinWidth > 0 || opts.MinHeight > 0 {
			objc.SendWithSize(nsWin, objc.RegisterSelector("setContentMinSize:"), objc.CGSize{
				Width:  opts.MinWidth,
				Height: opts.MinHeight,
			})
		}

		viewRect := objc.CGRect{Size: objc.CGSize{Width: opts.Width, Height: opts.Height}}
		nsView := objc.Send(objc.ID(metalViewCls), objc.RegisterSelector("alloc"))
		nsView = objc.SendWithRect(nsView, objc.RegisterSelector("initWithFrame:"), viewRect)
		objc.Send(nsView, objc.RegisterSelector("setWantsLayer:"), 1)
		// 禁止 CoreAnimation 在窗口缩放时拉伸旧纹理（NSViewLayerContentsPlacementTopLeft = 11，DuringViewResize = 3）
		objc.Send(nsView, objc.RegisterSelector("setLayerContentsPlacement:"), 11)
		objc.Send(nsView, objc.RegisterSelector("setLayerContentsRedrawPolicy:"), 3)
		layer := objc.Send(nsView, objc.RegisterSelector("layer"))

		scale := objc.SendFloat64(nsWin, objc.RegisterSelector("backingScaleFactor"))
		if scale <= 0 {
			scale = 1.0
		}
		if layer != 0 {
			objc.SendWithFloat64(layer, objc.RegisterSelector("setContentsScale:"), scale)
			objc.Send(layer, objc.RegisterSelector("setContentsGravity:"), uintptr(objc.NSStringFromGo("topLeft")))
		}

		del := objc.Send(objc.Send(objc.ID(winDelegateCls), objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
		objc.Send(nsWin, objc.RegisterSelector("setContentView:"), uintptr(nsView))
		objc.Send(nsWin, objc.RegisterSelector("setDelegate:"), uintptr(del))
		objc.Send(nsWin, objc.RegisterSelector("makeFirstResponder:"), uintptr(nsView))

		id := platform.WindowID(b.nextID.Add(1))
		w = &Window{
			backend:    b,
			id:         id,
			nsWindow:   nsWin,
			nsView:     nsView,
			metalLayer: layer,
			delegate:   del,
			size:       platform.Size{Width: opts.Width, Height: opts.Height},
			scale:      scale,
		}
		if opts.Visible {
			objc.Send(nsWin, objc.RegisterSelector("makeKeyAndOrderFront:"), 0)
		}

		w.pump = newFramePump(nsView, nsWin, func() {
			sz := w.ContentSize()
			b.pushEvent(platform.Event{
				Kind:        platform.EventFrameTick,
				WindowID:    w.id,
				Width:       sz.Width,
				Height:      sz.Height,
				Scale:       w.ScaleFactor(),
				TimestampNs: time.Now().UnixNano(),
			})
			b.wakeEventLoop()
		})

		winRegistryMu.Lock()
		winByNSWindow[nsWin] = w
		winByNSView[nsView] = w
		winRegistryMu.Unlock()

		b.mu.Lock()
		b.windows[id] = w
		b.mu.Unlock()
	})
	return w, nil
}

func (w *Window) ID() platform.WindowID { return w.id }

func (w *Window) SetTitle(title string) {
	objc.WithAutoreleasePool(func() {
		if w.nsWindow != 0 {
			objc.Send(w.nsWindow, objc.RegisterSelector("setTitle:"), uintptr(objc.NSStringFromGo(title)))
		}
	})
}

func (w *Window) Resize(width, height float64) {
	objc.WithAutoreleasePool(func() {
		if w.nsWindow != 0 {
			objc.SendWithSize(w.nsWindow, objc.RegisterSelector("setContentSize:"), objc.CGSize{Width: width, Height: height})
		}
	})
	w.mu.Lock()
	w.size = platform.Size{Width: width, Height: height}
	w.mu.Unlock()
}

func (w *Window) Show() {
	if w.nsWindow != 0 {
		objc.Send(w.nsWindow, objc.RegisterSelector("makeKeyAndOrderFront:"), 0)
	}
}

func (w *Window) Hide() {
	if w.nsWindow != 0 {
		objc.Send(w.nsWindow, objc.RegisterSelector("orderOut:"), 0)
	}
}

func (w *Window) Close() {
	if w.nsWindow != 0 {
		objc.Send(w.nsWindow, objc.RegisterSelector("close"))
	}
}

func (w *Window) ContentSize() platform.Size {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.size
}

func (w *Window) ScaleFactor() float64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.scale
}

func (w *Window) RequestFrame() {
	if w.pump != nil {
		w.pump.RequestFrame()
	}
}

func (w *Window) IsFrameLoopActive() bool {
	if w.pump == nil {
		return false
	}
	return w.pump.IsActive()
}

func (w *Window) ConsumeFrameRequest() bool {
	if w.pump == nil {
		return false
	}
	return w.pump.ConsumePollRequest()
}

func (w *Window) NativeLayer() uintptr { return uintptr(w.metalLayer) }

func (w *Window) SetEventHandler(fn func(platform.Event)) {
	w.mu.Lock()
	w.handler = fn
	w.mu.Unlock()
}

func (w *Window) dispatchEvent(ev platform.Event) {
	w.mu.Lock()
	h := w.handler
	w.mu.Unlock()
	if h != nil {
		h(ev)
	}
}

func (w *Window) setPresentsWithTransaction(enabled bool) {
	if w.metalLayer == 0 {
		return
	}
	var v uintptr
	if enabled {
		v = 1
	}
	objc.Send(w.metalLayer, objc.RegisterSelector("setPresentsWithTransaction:"), v)
}

func (w *Window) emitResize() {
	if w.nsView == 0 {
		return
	}
	bounds := objc.SendRect(w.nsView, objc.RegisterSelector("bounds"))
	w.mu.Lock()
	w.size = platform.Size{Width: bounds.Size.Width, Height: bounds.Size.Height}
	scale := w.scale
	layer := w.metalLayer
	w.mu.Unlock()

	// 在 AppKit live-resize 模态追踪循环内立即以新物理尺寸同步重绘一帧，彻底消除缩放拉伸
	physW := int(math.Round(bounds.Size.Width * scale))
	physH := int(math.Round(bounds.Size.Height * scale))
	if layer != 0 && physW > 0 && physH > 0 {
		platform.NotifyLiveResize(uintptr(layer), physW, physH, float32(scale))
	}

	w.backend.pushEvent(platform.Event{
		Kind:        platform.EventWindowResize,
		WindowID:    w.id,
		Width:       bounds.Size.Width,
		Height:      bounds.Size.Height,
		Scale:       scale,
		TimestampNs: time.Now().UnixNano(),
	})
}

func (w *Window) syncBackingScale() {
	if w.nsWindow == 0 {
		return
	}
	scale := objc.SendFloat64(w.nsWindow, objc.RegisterSelector("backingScaleFactor"))
	if scale <= 0 {
		scale = 1.0
	}
	if w.metalLayer != 0 {
		objc.SendWithFloat64(w.metalLayer, objc.RegisterSelector("setContentsScale:"), scale)
	}
	w.mu.Lock()
	w.scale = scale
	sz := w.size
	w.mu.Unlock()
	w.backend.pushEvent(platform.Event{
		Kind:        platform.EventWindowScaleChanged,
		WindowID:    w.id,
		Width:       sz.Width,
		Height:      sz.Height,
		Scale:       scale,
		TimestampNs: time.Now().UnixNano(),
	})
}

func (w *Window) handleWillClose() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.mu.Unlock()

	if w.pump != nil {
		w.pump.Invalidate()
	}
	winRegistryMu.Lock()
	delete(winByNSWindow, w.nsWindow)
	delete(winByNSView, w.nsView)
	winRegistryMu.Unlock()

	w.backend.mu.Lock()
	delete(w.backend.windows, w.id)
	w.backend.mu.Unlock()

	w.backend.pushEvent(platform.Event{
		Kind:        platform.EventWindowClose,
		WindowID:    w.id,
		TimestampNs: time.Now().UnixNano(),
	})
}
