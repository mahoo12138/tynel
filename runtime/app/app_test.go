package app

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/fake"
)

func TestAppBridgeWithFakeBackend(t *testing.T) {
	fb := fake.New()
	SetBackend(fb)
	t.Cleanup(func() { SetBackend(nil) })

	if got := AppBackendName(); got != "fake" {
		t.Fatalf("AppBackendName = %q, want fake", got)
	}
	wid := AppCreateWindow("Demo", 800, 600, true, true)
	if wid <= 0 {
		t.Fatalf("AppCreateWindow returned invalid id %d", wid)
	}
	if AppWindowWidth(wid) != 800 || AppWindowHeight(wid) != 600 || AppWindowScale(wid) != 2.0 {
		t.Fatalf("unexpected window metrics: %vx%v@%v", AppWindowWidth(wid), AppWindowHeight(wid), AppWindowScale(wid))
	}

	AppWindowRequestFrame(wid)
	if !AppWindowIsFrameLoopActive(wid) {
		t.Fatal("expected active frame loop after RequestFrame")
	}
	fb.StepFrames()
	if AppWindowIsFrameLoopActive(wid) {
		t.Fatal("expected settled window to pause after tick")
	}

	AppWindowResize(wid, 1024, 768)
	AppClipboardWriteText("hello-tynel-app")
	if got := AppClipboardReadText(); got != "hello-tynel-app" {
		t.Fatalf("clipboard = %q", got)
	}

	n := AppPollEventCount()
	if n != 2 {
		t.Fatalf("AppPollEventCount = %d, want 2", n)
	}
	if AppPollEventKind(0) != int64(platform.EventFrameTick) || AppPollEventKind(1) != int64(platform.EventWindowResize) {
		t.Fatalf("unexpected event kinds: %d, %d", AppPollEventKind(0), AppPollEventKind(1))
	}
	if AppPollEventWidth(1) != 1024 || AppPollEventHeight(1) != 768 {
		t.Fatalf("unexpected resize payload: %vx%v", AppPollEventWidth(1), AppPollEventHeight(1))
	}
	AppWindowClose(wid)
}
