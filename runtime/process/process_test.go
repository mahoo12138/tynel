package rtprocess

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestProcessArgsAndExit(t *testing.T) {
	testMu.Lock()
	prevArgs, prevExit := argsFunc, exitFunc
	defer func() {
		argsFunc = prevArgs
		exitFunc = prevExit
		testMu.Unlock()
	}()

	argsFunc = func() []string { return []string{"prog", "alpha", "中文😀"} }
	if got := ArgCount(); got != 2 {
		t.Fatalf("ArgCount=%v，期望 2", got)
	}
	if got := ArgAt(0).ToUTF8(); got != "alpha" {
		t.Fatalf("ArgAt(0)=%q", got)
	}
	if got := ArgAt(1).ToUTF8(); got != "中文😀" {
		t.Fatalf("ArgAt(1)=%q", got)
	}
	for _, bad := range []float64{-1, 2, 1.5, math.NaN()} {
		msg, trapped := tynelrt.CatchDataError(func() { _ = ArgAt(bad) })
		if !trapped || !strings.Contains(msg, "参数索引") {
			t.Errorf("ArgAt(%v) 应触发 DataError，trapped=%v msg=%q", bad, trapped, msg)
		}
	}

	gotCode := -1
	exitFunc = func(code int) { gotCode = code }
	Exit(42)
	if gotCode != 42 {
		t.Fatalf("Exit(42) 调用退出码 %d", gotCode)
	}
	for _, bad := range []float64{-1, 256, 3.5, math.Inf(1)} {
		msg, trapped := tynelrt.CatchDataError(func() { Exit(bad) })
		if !trapped || !strings.Contains(msg, "退出状态码") {
			t.Errorf("Exit(%v) 应触发 DataError，trapped=%v msg=%q", bad, trapped, msg)
		}
	}
}
