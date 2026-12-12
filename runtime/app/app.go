// Package app 提供 @tynel/app 标准库的运行时桥接层，
// 将 Tynel 源码对窗口、事件、帧驱动与剪贴板的调用安全路由到底层平台后端。
package app

import (
	"os"
	"sync"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/fake"
)

var (
	mu             sync.Mutex
	activeBackend  platform.Backend
	windows        = map[platform.WindowID]platform.Window{}
	polledEvents   []platform.Event
	defaultFactory func() platform.Backend
)

// RegisterDefaultBackend 由平台专属 init 注册默认后端构造器（如 darwin/arm64）。
func RegisterDefaultBackend(fn func() platform.Backend) {
	mu.Lock()
	defaultFactory = fn
	mu.Unlock()
}

// SetBackend 显式替换当前活动平台后端（供测试或无头环境使用）。
func SetBackend(b platform.Backend) {
	mu.Lock()
	activeBackend = b
	windows = map[platform.WindowID]platform.Window{}
	polledEvents = nil
	mu.Unlock()
}

// Backend 返回当前活动的平台后端；支持通过 TYNEL_PLATFORM=fake 强制启用无头确定性后端。
func Backend() platform.Backend {
	mu.Lock()
	defer mu.Unlock()
	if activeBackend != nil {
		return activeBackend
	}
	if os.Getenv("TYNEL_PLATFORM") == "fake" || defaultFactory == nil {
		activeBackend = fake.New()
	} else {
		activeBackend = defaultFactory()
	}
	return activeBackend
}

func AppBackendName() string { return Backend().Name() }

func AppIsMainThread() bool { return Backend().IsMainThread() }

func AppQuit() { Backend().Quit() }

func AppCreateWindow(title string, width, height float64, resizable, highDPI bool) int64 {
	w, err := Backend().CreateWindow(platform.WindowOptions{
		Title:     title,
		Width:     width,
		Height:    height,
		Resizable: resizable,
		Visible:   true,
		HighDPI:   highDPI,
	})
	if err != nil || w == nil {
		return 0
	}
	id := w.ID()
	mu.Lock()
	windows[id] = w
	mu.Unlock()
	return int64(id)
}

func getWindow(id int64) platform.Window {
	mu.Lock()
	defer mu.Unlock()
	return windows[platform.WindowID(id)]
}

func AppWindowSetTitle(windowID int64, title string) {
	if w := getWindow(windowID); w != nil {
		w.SetTitle(title)
	}
}

func AppWindowResize(windowID int64, width, height float64) {
	if w := getWindow(windowID); w != nil {
		w.Resize(width, height)
	}
}

func AppWindowShow(windowID int64) {
	if w := getWindow(windowID); w != nil {
		w.Show()
	}
}

func AppWindowHide(windowID int64) {
	if w := getWindow(windowID); w != nil {
		w.Hide()
	}
}

func AppWindowClose(windowID int64) {
	if w := getWindow(windowID); w != nil {
		w.Close()
		mu.Lock()
		delete(windows, platform.WindowID(windowID))
		mu.Unlock()
	}
}

func AppWindowWidth(windowID int64) float64 {
	if w := getWindow(windowID); w != nil {
		return w.ContentSize().Width
	}
	return 0
}

func AppWindowHeight(windowID int64) float64 {
	if w := getWindow(windowID); w != nil {
		return w.ContentSize().Height
	}
	return 0
}

func AppWindowScale(windowID int64) float64 {
	if w := getWindow(windowID); w != nil {
		return w.ScaleFactor()
	}
	return 1.0
}

func AppWindowRequestFrame(windowID int64) {
	if w := getWindow(windowID); w != nil {
		w.RequestFrame()
	}
}

func AppWindowIsFrameLoopActive(windowID int64) bool {
	if w := getWindow(windowID); w != nil {
		return w.IsFrameLoopActive()
	}
	return false
}

func AppWindowNativeLayer(windowID int64) int64 {
	if w := getWindow(windowID); w != nil {
		return int64(w.NativeLayer())
	}
	return 0
}

func AppWindowSetIMERect(windowID int64, x, y, width, height float64) {
	if w := getWindow(windowID); w != nil {
		w.SetIMECandidateRect(x, y, width, height)
	}
}

func AppPollEventCount() int64 {
	events := Backend().PollEvents()
	mu.Lock()
	polledEvents = events
	mu.Unlock()
	return int64(len(events))
}

func eventAt(index int64) (platform.Event, bool) {
	mu.Lock()
	defer mu.Unlock()
	if index < 0 || int(index) >= len(polledEvents) {
		return platform.Event{}, false
	}
	return polledEvents[index], true
}

func AppPollEventKind(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.Kind)
	}
	return 0
}

func AppPollEventWindowID(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.WindowID)
	}
	return 0
}

func AppPollEventX(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.X
	}
	return 0
}

func AppPollEventY(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.Y
	}
	return 0
}

func AppPollEventDeltaX(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.DeltaX
	}
	return 0
}

func AppPollEventDeltaY(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.DeltaY
	}
	return 0
}

func AppPollEventWidth(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.Width
	}
	return 0
}

func AppPollEventHeight(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.Height
	}
	return 0
}

func AppPollEventScale(index int64) float64 {
	if ev, ok := eventAt(index); ok {
		return ev.Scale
	}
	return 0
}

func AppPollEventButton(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.Button)
	}
	return 0
}

func AppPollEventKeyCode(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.KeyCode)
	}
	return 0
}

func AppPollEventModifiers(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.Modifiers)
	}
	return 0
}

func AppPollEventText(index int64) string {
	if ev, ok := eventAt(index); ok {
		return ev.Text
	}
	return ""
}

func AppPollEventPreeditStart(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.PreeditStart)
	}
	return 0
}

func AppPollEventPreeditEnd(index int64) int64 {
	if ev, ok := eventAt(index); ok {
		return int64(ev.PreeditEnd)
	}
	return 0
}

func AppClipboardReadText() string {
	return Backend().ClipboardReadText()
}

func AppClipboardWriteText(text string) {
	Backend().ClipboardWriteText(text)
}
