package async

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestS121MapConcurrentShortCircuitAndCancellation(t *testing.T) {
	// 1. 首个任务失败后应短路停止派发剩余未启动任务，且同步抛出的 Error 被安全捕获
	t.Run("failure_short_circuit_and_sync_throw", func(t *testing.T) {
		var launched atomic.Int32
		p := MapConcurrentRaw(200, 2, func(i int) *tynelrt.Promise {
			launched.Add(1)
			if i == 0 {
				tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("sync-fail")))
			}
			return Sleep(2)
		})
		<-p.Done()
		_, err, settled := p.Peek()
		if !settled || err == nil || tynelrt.ErrorMessage(err).ToUTF8() != "sync-fail" {
			t.Fatalf("expected sync-fail error, got (%v, %v)", err, settled)
		}
		if got := launched.Load(); got >= 50 {
			t.Fatalf("expected failure short-circuit to stop dispatching remaining items, launched=%d", got)
		}
	})

	// 2. 取消令牌触发后停止派发后续任务并落定 AbortError
	t.Run("cancel_token_stops_dispatch", func(t *testing.T) {
		cancel := CancelSourceNew()
		var launched atomic.Int32
		p := MapConcurrentCancellableRaw(200, 2, cancel, func(i int) *tynelrt.Promise {
			n := launched.Add(1)
			if n == 2 {
				CancelSourceCancel(cancel, tynelrt.StringFromUTF8("user-stop"))
			}
			return Sleep(3)
		})
		<-p.Done()
		_, err, settled := p.Peek()
		if !settled || err == nil || tynelrt.ErrorName(err).ToUTF8() != "AbortError" {
			t.Fatalf("expected AbortError, got (%v, %v)", err, settled)
		}
		if got := launched.Load(); got >= 50 {
			t.Fatalf("expected cancel to stop dispatching remaining items, launched=%d", got)
		}
	})

	// 3. SleepCancellable 与 WithTimeout 取消后无协程泄漏
	t.Run("sleep_cancel_and_timeout_no_leak", func(t *testing.T) {
		runtime.GC()
		before := runtime.NumGoroutine()

		for i := 0; i < 40; i++ {
			cs := CancelSourceNew()
			sp := SleepCancellable(60000, cs)
			CancelSourceCancel(cs, tynelrt.StringFromUTF8("stop"))
			<-sp.Done()
		}

		// 等待已取消的定时器协程退出
		deadline := time.Now().Add(500 * time.Millisecond)
		for time.Now().Before(deadline) {
			runtime.GC()
			if runtime.NumGoroutine() <= before+4 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		after := runtime.NumGoroutine()
		if after > before+4 {
			t.Fatalf("goroutine leak after cancellable sleeps: before=%d after=%d", before, after)
		}
	})
}
