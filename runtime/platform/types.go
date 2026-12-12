// Package platform 定义 Tynel 原生 UI 底座的跨平台抽象接口。
// 生产实现位于 runtime/platform/darwin（零 cgo AppKit/CoreFoundation），
// 确定性无头测试实现位于 runtime/platform/fake。
package platform

import "sync"

// WindowID 唯一标识一个原生窗口实例。
type WindowID int64

// Size 描述逻辑像素尺寸（points）。
type Size struct {
	Width  float64
	Height float64
}

// WindowOptions 描述创建窗口时的初始配置。
type WindowOptions struct {
	Title     string
	Width     float64
	Height    float64
	MinWidth  float64
	MinHeight float64
	Resizable bool
	Visible   bool
	HighDPI   bool
}

// EventKind 描述平台层向上派发的标准化事件类型，与 @tynel/app 契约严格对齐。
type EventKind int32

const (
	EventNone               EventKind = 0
	EventWindowResize       EventKind = 1
	EventWindowClose        EventKind = 2
	EventWindowFocus        EventKind = 3
	EventWindowBlur         EventKind = 4
	EventWindowScaleChanged EventKind = 5

	EventMouseDown EventKind = 10
	EventMouseUp   EventKind = 11
	EventMouseMove EventKind = 12
	EventScroll    EventKind = 13

	EventKeyDown    EventKind = 20
	EventKeyUp      EventKind = 21
	EventTextInput  EventKind = 22
	EventIMEPreedit EventKind = 23
	EventIMECommit  EventKind = 24

	EventFrameTick EventKind = 30
	EventAppQuit   EventKind = 40
)

// Event 是平台层派发给上层框架的统一事件结构。
type Event struct {
	Kind         EventKind
	WindowID     WindowID
	X            float64
	Y            float64
	DeltaX       float64
	DeltaY       float64
	Width        float64
	Height       float64
	Scale        float64
	Button       int32
	KeyCode      int32
	Modifiers    int32
	Text         string
	PreeditStart int32
	PreeditEnd   int32
	TimestampNs  int64
}

// MenuItemSpec 描述单个原生菜单项。
type MenuItemSpec struct {
	Title     string
	Shortcut  string
	ActionID  string
	Separator bool
}

// MenuSpec 描述一组顶层菜单。
type MenuSpec struct {
	Title string
	Items []MenuItemSpec
}

// Window 抽象一个原生渲染窗口。
type Window interface {
	ID() WindowID
	SetTitle(title string)
	Resize(width, height float64)
	Show()
	Hide()
	Close()
	ContentSize() Size
	ScaleFactor() float64
	// RequestFrame 唤醒按需帧驱动（如 CADisplayLink），仅在有脏帧时激活。
	RequestFrame()
	// IsFrameLoopActive 报告帧驱动当前是否处于活跃状态（静止窗口必须为 false）。
	IsFrameLoopActive() bool
	// NativeLayer 返回底层原生渲染层指针（macOS 上为 CAMetalLayer，fake 为 0）。
	NativeLayer() uintptr
	// SetIMECandidateRect 更新当前输入光标在窗口逻辑坐标系下的矩形，用于定位系统中文/日文 IME 候选框。
	SetIMECandidateRect(x, y, w, h float64)
	SetEventHandler(fn func(Event))
}

var (
	liveResizeMu   sync.RWMutex
	liveResizeHook func(layerPtr uintptr, physW, physH int, scale float32)
)

// RegisterLiveResizeHook 注册窗口实时拖拽缩放期间的同步重绘回调（由 runtime/gfx 注入）。
func RegisterLiveResizeHook(fn func(layerPtr uintptr, physW, physH int, scale float32)) {
	liveResizeMu.Lock()
	liveResizeHook = fn
	liveResizeMu.Unlock()
}

// NotifyLiveResize 在 AppKit live-resize 模态跟踪循环内同步触发 1:1 物理尺寸重绘，彻底消除缩放拉伸。
func NotifyLiveResize(layerPtr uintptr, physW, physH int, scale float32) {
	if layerPtr == 0 || physW <= 0 || physH <= 0 {
		return
	}
	liveResizeMu.RLock()
	fn := liveResizeHook
	liveResizeMu.RUnlock()
	if fn != nil {
		fn(layerPtr, physW, physH, scale)
	}
}

// Backend 抽象一个平台应用运行底座。
type Backend interface {
	Name() string
	Run(onReady func(Backend)) error
	Quit()
	PostMain(fn func())
	IsMainThread() bool
	CreateWindow(opts WindowOptions) (Window, error)
	ClipboardReadText() string
	ClipboardWriteText(text string)
	SetMenu(menus []MenuSpec, onAction func(actionID string))
	PollEvents() []Event
}
