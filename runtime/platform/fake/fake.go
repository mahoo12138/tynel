// Package fake 提供确定性、无窗口系统的平台底座实现，
// 用于 CI 自动化回归与静止窗口零轮询断言（TestSettledWindowSleeps）。
package fake

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mahoo12138/tynel/runtime/platform"
)

// Backend 是无头确定性平台实现。
type Backend struct {
	mu           sync.Mutex
	nextID       atomic.Int64
	windows      map[platform.WindowID]*Window
	events       []platform.Event
	mainQueue    []func()
	clipboard    string
	menus        []platform.MenuSpec
	menuAction   func(string)
	running      atomic.Bool
	quitCh       chan struct{}
	quitOnce     sync.Once
	frameTicks   atomic.Int64
}

// New 创建新的无头确定性平台后端。
func New() *Backend {
	return &Backend{
		windows: make(map[platform.WindowID]*Window),
		quitCh:  make(chan struct{}),
	}
}

func (b *Backend) Name() string { return "fake" }

func (b *Backend) IsMainThread() bool { return true }

func (b *Backend) Run(onReady func(platform.Backend)) error {
	b.running.Store(true)
	defer b.running.Store(false)
	if onReady != nil {
		onReady(b)
	}
	b.DrainMain()
	return nil
}

func (b *Backend) Quit() {
	b.quitOnce.Do(func() {
		b.running.Store(false)
		b.pushEvent(platform.Event{
			Kind:        platform.EventAppQuit,
			TimestampNs: time.Now().UnixNano(),
		})
		close(b.quitCh)
	})
}

func (b *Backend) PostMain(fn func()) {
	if fn == nil {
		return
	}
	b.mu.Lock()
	b.mainQueue = append(b.mainQueue, fn)
	b.mu.Unlock()
}

// DrainMain 同步排空所有待执行的主线程任务。
func (b *Backend) DrainMain() int {
	executed := 0
	for {
		b.mu.Lock()
		if len(b.mainQueue) == 0 {
			b.mu.Unlock()
			return executed
		}
		batch := b.mainQueue
		b.mainQueue = nil
		b.mu.Unlock()
		for _, fn := range batch {
			fn()
			executed++
		}
	}
}

func (b *Backend) CreateWindow(opts platform.WindowOptions) (platform.Window, error) {
	if opts.Width <= 0 {
		opts.Width = 800
	}
	if opts.Height <= 0 {
		opts.Height = 600
	}
	id := platform.WindowID(b.nextID.Add(1))
	scale := 1.0
	if opts.HighDPI {
		scale = 2.0
	}
	w := &Window{
		backend: b,
		id:      id,
		title:   opts.Title,
		size:    platform.Size{Width: opts.Width, Height: opts.Height},
		scale:   scale,
		visible: opts.Visible,
	}
	b.mu.Lock()
	b.windows[id] = w
	b.mu.Unlock()
	return w, nil
}

func (b *Backend) ClipboardReadText() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.clipboard
}

func (b *Backend) ClipboardWriteText(text string) {
	b.mu.Lock()
	b.clipboard = text
	b.mu.Unlock()
}

func (b *Backend) SetMenu(menus []platform.MenuSpec, onAction func(actionID string)) {
	b.mu.Lock()
	b.menus = append([]platform.MenuSpec(nil), menus...)
	b.menuAction = onAction
	b.mu.Unlock()
}

// TriggerMenuAction 在测试中模拟用户点击菜单项。
func (b *Backend) TriggerMenuAction(actionID string) error {
	b.mu.Lock()
	fn := b.menuAction
	b.mu.Unlock()
	if fn == nil {
		return errors.New("fake: menu action handler not set")
	}
	fn(actionID)
	return nil
}

func (b *Backend) pushEvent(ev platform.Event) {
	b.mu.Lock()
	b.events = append(b.events, ev)
	var handler func(platform.Event)
	if w, ok := b.windows[ev.WindowID]; ok {
		handler = w.handler
	}
	b.mu.Unlock()
	if handler != nil {
		handler(ev)
	}
}

// InjectEvent 在测试中向事件队列与对应窗口注入合成事件。
func (b *Backend) InjectEvent(ev platform.Event) {
	if ev.TimestampNs == 0 {
		ev.TimestampNs = time.Now().UnixNano()
	}
	b.pushEvent(ev)
}

func (b *Backend) PollEvents() []platform.Event {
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

// StepFrames 推进一次按需帧刷新：仅对请求了 RequestFrame 的窗口触发 EventFrameTick，
// 若回调期间未再次调用 RequestFrame，则自动休眠（IsFrameLoopActive() == false）。
func (b *Backend) StepFrames() int {
	b.mu.Lock()
	active := make([]*Window, 0, len(b.windows))
	for _, w := range b.windows {
		if !w.closed && w.frameActive {
			w.frameActive = false
			active = append(active, w)
		}
	}
	b.mu.Unlock()

	ticks := 0
	for _, w := range active {
		b.frameTicks.Add(1)
		ticks++
		b.pushEvent(platform.Event{
			Kind:        platform.EventFrameTick,
			WindowID:    w.id,
			Width:       w.size.Width,
			Height:      w.size.Height,
			Scale:       w.scale,
			TimestampNs: time.Now().UnixNano(),
		})
	}
	return ticks
}

// TotalFrameTicks 返回累计执行的帧回调次数（用于验证静止窗口零轮询）。
func (b *Backend) TotalFrameTicks() int64 {
	return b.frameTicks.Load()
}

// InjectIMEPreedit 在无头测试中模拟中文/日文 IME 预编辑（拼音输入中）事件。
func (b *Backend) InjectIMEPreedit(winID platform.WindowID, text string, start, end int32) {
	b.InjectEvent(platform.Event{
		Kind:         platform.EventIMEPreedit,
		WindowID:     winID,
		Text:         text,
		PreeditStart: start,
		PreeditEnd:   end,
	})
}

// InjectIMECommit 在无头测试中模拟 IME 选词上屏事件。
func (b *Backend) InjectIMECommit(winID platform.WindowID, text string) {
	b.InjectEvent(platform.Event{
		Kind:     platform.EventIMECommit,
		WindowID: winID,
		Text:     text,
	})
}

// Window 是无头测试窗口实现。
type Window struct {
	backend     *Backend
	id          platform.WindowID
	title       string
	size        platform.Size
	scale       float64
	visible     bool
	closed      bool
	frameActive bool
	handler     func(platform.Event)
	imeRect     [4]float64
}

func (w *Window) ID() platform.WindowID { return w.id }

func (w *Window) SetTitle(title string) {
	w.backend.mu.Lock()
	w.title = title
	w.backend.mu.Unlock()
}

func (w *Window) Resize(width, height float64) {
	w.backend.mu.Lock()
	w.size = platform.Size{Width: width, Height: height}
	w.backend.mu.Unlock()
	w.backend.pushEvent(platform.Event{
		Kind:        platform.EventWindowResize,
		WindowID:    w.id,
		Width:       width,
		Height:      height,
		Scale:       w.scale,
		TimestampNs: time.Now().UnixNano(),
	})
}

func (w *Window) Show() {
	w.backend.mu.Lock()
	w.visible = true
	w.backend.mu.Unlock()
}

func (w *Window) Hide() {
	w.backend.mu.Lock()
	w.visible = false
	w.backend.mu.Unlock()
}

func (w *Window) Close() {
	w.backend.mu.Lock()
	if w.closed {
		w.backend.mu.Unlock()
		return
	}
	w.closed = true
	w.frameActive = false
	delete(w.backend.windows, w.id)
	w.backend.mu.Unlock()
	w.backend.pushEvent(platform.Event{
		Kind:        platform.EventWindowClose,
		WindowID:    w.id,
		TimestampNs: time.Now().UnixNano(),
	})
}

func (w *Window) ContentSize() platform.Size {
	w.backend.mu.Lock()
	defer w.backend.mu.Unlock()
	return w.size
}

func (w *Window) ScaleFactor() float64 {
	w.backend.mu.Lock()
	defer w.backend.mu.Unlock()
	return w.scale
}

func (w *Window) RequestFrame() {
	w.backend.mu.Lock()
	if !w.closed {
		w.frameActive = true
	}
	w.backend.mu.Unlock()
}

func (w *Window) IsFrameLoopActive() bool {
	w.backend.mu.Lock()
	defer w.backend.mu.Unlock()
	return w.frameActive
}

func (w *Window) NativeLayer() uintptr { return 0 }

func (w *Window) SetIMECandidateRect(x, y, width, height float64) {
	w.backend.mu.Lock()
	w.imeRect = [4]float64{x, y, width, height}
	w.backend.mu.Unlock()
}

// IMECandidateRect 返回最近一次设置的 IME 候选框矩形（供无头测试断言）。
func (w *Window) IMECandidateRect() (x, y, width, height float64) {
	w.backend.mu.Lock()
	defer w.backend.mu.Unlock()
	return w.imeRect[0], w.imeRect[1], w.imeRect[2], w.imeRect[3]
}

func (w *Window) SetEventHandler(fn func(platform.Event)) {
	w.backend.mu.Lock()
	w.handler = fn
	w.backend.mu.Unlock()
}
