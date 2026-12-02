package async

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestSleepAndYieldNow(t *testing.T) {
	start := time.Now()
	p := Sleep(25)
	if v := tynelrt.PromiseAwait(p); v != nil {
		t.Fatalf("Sleep 返回非 nil：%v", v)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond {
		t.Fatalf("Sleep(25) 耗时过短：%v", elapsed)
	}

	if v := tynelrt.PromiseAwait(YieldNow()); v != nil {
		t.Fatalf("YieldNow 返回非 nil：%v", v)
	}

	bad := Sleep(-5)
	<-bad.Done()
	_, err, settled := bad.Peek()
	if !settled || err == nil || tynelrt.ErrorName(err).ToUTF8() != "RangeError" {
		t.Fatalf("Sleep(-5) 应返回 RangeError，实际 settled=%v err=%v", settled, err)
	}
}

func TestWithTimeout(t *testing.T) {
	fast := tynelrt.PromiseGo(func() any {
		return float64(42)
	})
	got := tynelrt.PromiseAwait(WithTimeout(fast, 500))
	if got != float64(42) {
		t.Fatalf("WithTimeout 快速路径返回 %v，期望 42", got)
	}

	slow := Sleep(300)
	timed := WithTimeout(slow, 20)
	<-timed.Done()
	_, err, settled := timed.Peek()
	if !settled || err == nil || tynelrt.ErrorMessage(err).ToUTF8() != "timeout" {
		t.Fatalf("WithTimeout 慢任务应超时，实际 settled=%v err=%v", settled, err)
	}
}

func TestCancellationAndSleepCancellable(t *testing.T) {
	sig := CancelSourceNew()
	if CancelTokenIsCancelled(sig) {
		t.Fatal("新创建的取消令牌不应已取消")
	}
	if _, ok := CancelTokenReason(sig); ok {
		t.Fatal("未取消时 CancelTokenReason 应返回 false")
	}

	p := SleepCancellable(500, sig)
	go func() {
		time.Sleep(20 * time.Millisecond)
		CancelSourceCancel(sig, tynelrt.StringFromUTF8("user-stop"))
		CancelSourceCancel(sig, tynelrt.StringFromUTF8("second-reason"))
	}()

	start := time.Now()
	<-p.Done()
	if time.Since(start) > 250*time.Millisecond {
		t.Fatal("SleepCancellable 未在取消后提前退出")
	}
	_, err, _ := p.Peek()
	if err == nil || tynelrt.ErrorName(err).ToUTF8() != "AbortError" || tynelrt.ErrorMessage(err).ToUTF8() != "user-stop" {
		t.Fatalf("SleepCancellable 取消错误不符：err=%v", err)
	}
	if !CancelTokenIsCancelled(sig) {
		t.Fatal("取消后 IsCancelled 应为 true")
	}
	reason, ok := CancelTokenReason(sig)
	if !ok || reason.ToUTF8() != "user-stop" {
		t.Fatalf("CancelTokenReason 返回 (%q, %v)，期望 (user-stop, true)", reason.ToUTF8(), ok)
	}
}

func TestMapConcurrentBoundedAndOrdered(t *testing.T) {
	var inFlight int32
	var maxInFlight int32

	p := MapConcurrentRaw(12, 3, func(i int) *tynelrt.Promise {
		return tynelrt.PromiseGo(func() any {
			cur := atomic.AddInt32(&inFlight, 1)
			for {
				prev := atomic.LoadInt32(&maxInFlight)
				if cur <= prev || atomic.CompareAndSwapInt32(&maxInFlight, prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			atomic.AddInt32(&inFlight, -1)
			return float64(i * 10)
		})
	})

	raw := tynelrt.PromiseAwait(p).([]any)
	if len(raw) != 12 {
		t.Fatalf("长度 %d，期望 12", len(raw))
	}
	for i := 0; i < 12; i++ {
		if raw[i] != float64(i*10) {
			t.Fatalf("索引 %d 值 %v，期望 %v", i, raw[i], float64(i*10))
		}
	}
	if maxInFlight > 3 {
		t.Fatalf("并发度超过上限 3：maxInFlight=%d", maxInFlight)
	}

	pErr := MapConcurrentRaw(5, 2, func(i int) *tynelrt.Promise {
		if i == 3 {
			return tynelrt.PromiseRejected(tynelrt.ErrorNew(tynelrt.StringFromUTF8("boom-3")))
		}
		return tynelrt.PromiseResolved(float64(i))
	})
	<-pErr.Done()
	_, err, _ := pErr.Peek()
	if err == nil || tynelrt.ErrorMessage(err).ToUTF8() != "boom-3" {
		t.Fatalf("MapConcurrentRaw 失败传播不符：err=%v", err)
	}

	pBad := MapConcurrentRaw(3, 0, func(i int) *tynelrt.Promise {
		return tynelrt.PromiseResolved(float64(i))
	})
	<-pBad.Done()
	_, err, _ = pBad.Peek()
	if err == nil || tynelrt.ErrorName(err).ToUTF8() != "RangeError" {
		t.Fatalf("limit=0 应返回 RangeError，实际 %v", err)
	}
}
