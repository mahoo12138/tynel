package fake

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/platform"
)

func TestSettledWindowSleeps(t *testing.T) {
	b := New()
	w, err := b.CreateWindow(platform.WindowOptions{
		Title:   "Settled Probe",
		Width:   640,
		Height:  480,
		HighDPI: true,
	})
	if err != nil {
		t.Fatalf("CreateWindow failed: %v", err)
	}
	if w.IsFrameLoopActive() {
		t.Fatal("新创建的静止窗口不应激活帧循环")
	}

	// 请求一帧并执行一次 tick，之后不再请求新帧
	w.RequestFrame()
	if !w.IsFrameLoopActive() {
		t.Fatal("RequestFrame 后帧循环应处于活跃状态")
	}
	if ticks := b.StepFrames(); ticks != 1 {
		t.Fatalf("首次 StepFrames = %d, want 1", ticks)
	}
	// 静止后必须自动休眠，连续推进不得产生任何轮询 tick
	if w.IsFrameLoopActive() {
		t.Fatal("未继续 RequestFrame 的窗口在 tick 后必须自动休眠")
	}
	for i := 0; i < 10; i++ {
		if ticks := b.StepFrames(); ticks != 0 {
			t.Fatalf("第 %d 次空推进产生 %d 次意外 tick，违反零轮询约束", i, ticks)
		}
	}
	if got := b.TotalFrameTicks(); got != 1 {
		t.Fatalf("TotalFrameTicks = %d, want 1", got)
	}
}

func TestWindowLifecycleClipboardAndEvents(t *testing.T) {
	b := New()
	b.ClipboardWriteText("tynel-native-ui")
	if got := b.ClipboardReadText(); got != "tynel-native-ui" {
		t.Fatalf("clipboard = %q, want tynel-native-ui", got)
	}

	var action string
	b.SetMenu([]platform.MenuSpec{
		{Title: "File", Items: []platform.MenuItemSpec{{Title: "New", Shortcut: "n", ActionID: "file.new"}}},
	}, func(id string) { action = id })
	if err := b.TriggerMenuAction("file.new"); err != nil {
		t.Fatalf("TriggerMenuAction failed: %v", err)
	}
	if action != "file.new" {
		t.Fatalf("menu action = %q, want file.new", action)
	}

	w, err := b.CreateWindow(platform.WindowOptions{Title: "Main", Width: 800, Height: 600, HighDPI: true})
	if err != nil {
		t.Fatalf("CreateWindow failed: %v", err)
	}
	w.Resize(1024, 768)
	if sz := w.ContentSize(); sz.Width != 1024 || sz.Height != 768 {
		t.Fatalf("ContentSize = %+v, want 1024x768", sz)
	}
	w.Close()
	events := b.PollEvents()
	if len(events) != 2 || events[0].Kind != platform.EventWindowResize || events[1].Kind != platform.EventWindowClose {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestIMELifecycleAndCandidateRect(t *testing.T) {
	b := New()
	w, err := b.CreateWindow(platform.WindowOptions{Title: "IME", Width: 640, Height: 480})
	if err != nil {
		t.Fatalf("CreateWindow failed: %v", err)
	}
	fw := w.(*Window)

	w.SetIMECandidateRect(120, 84, 2, 20)
	x, y, rw, rh := fw.IMECandidateRect()
	if x != 120 || y != 84 || rw != 2 || rh != 20 {
		t.Fatalf("IMECandidateRect = (%.1f, %.1f, %.1f, %.1f), want (120, 84, 2, 20)", x, y, rw, rh)
	}

	b.InjectIMEPreedit(w.ID(), "nihao", 0, 5)
	b.InjectIMEPreedit(w.ID(), "ni'hao", 3, 6)
	b.InjectIMECommit(w.ID(), "你好")

	events := b.PollEvents()
	if len(events) != 3 {
		t.Fatalf("expected 3 IME events, got %d: %+v", len(events), events)
	}
	if events[0].Kind != platform.EventIMEPreedit || events[0].Text != "nihao" || events[0].PreeditStart != 0 || events[0].PreeditEnd != 5 {
		t.Fatalf("unexpected preedit[0]: %+v", events[0])
	}
	if events[1].Kind != platform.EventIMEPreedit || events[1].Text != "ni'hao" || events[1].PreeditStart != 3 || events[1].PreeditEnd != 6 {
		t.Fatalf("unexpected preedit[1]: %+v", events[1])
	}
	if events[2].Kind != platform.EventIMECommit || events[2].Text != "你好" {
		t.Fatalf("unexpected commit: %+v", events[2])
	}
}
