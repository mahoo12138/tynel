package tynelrt

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestASYNC001RaceDoesNotLeakGoroutinesWithNeverSettlingInputs(t *testing.T) {
	// 预热 GC 与运行时稳定基线
	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	const rounds = 50
	const neverCount = 200

	for r := 0; r < rounds; r++ {
		items := make([]*Promise, 0, neverCount+1)
		for i := 0; i < neverCount; i++ {
			items = append(items, PromiseNew()) // 永不落定
		}
		if r%2 == 0 {
			items = append(items, PromiseResolved(float64(r)))
		} else {
			items = append(items, PromiseRejected(ErrorNew(StringFromUTF8("fast-reject"))))
		}
		race := PromiseRaceRaw(items)
		if r%2 == 0 {
			got := PromiseAwait(race).(float64)
			if got != float64(r) {
				t.Fatalf("round %d: got %v, want %d", r, got, r)
			}
		} else {
			var caught *Error
			ErrorRunTry(func() {
				_ = PromiseAwait(race)
			}, true, func(e *Error) { caught = e }, false, nil)
			if caught == nil || ErrorMessage(caught).ToUTF8() != "fast-reject" {
				t.Fatalf("round %d: expected fast-reject, got %+v", r, caught)
			}
		}

		// 取消观察者不能取消调用方持有的原始 pending Promise
		if _, _, settled := items[0].Peek(); settled {
			t.Fatalf("round %d: original pending promise should remain unsettled after race settled", r)
		}
		// 验证已落定的 race 清理了 pending promise 上的观察者引用
		items[0].mu.Lock()
		wCount := len(items[0].watchers)
		items[0].mu.Unlock()
		if wCount != 0 {
			t.Fatalf("round %d: expected 0 watchers left on unsettled promise, got %d", r, wCount)
		}
	}

	runtime.GC()
	time.Sleep(10 * time.Millisecond)
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+4 {
		t.Fatalf("goroutine leak detected: before=%d, after=%d", baseGoroutines, afterGoroutines)
	}
}

func TestASYNC001AllAndAllSettledLargeInputAndConcurrentSettle(t *testing.T) {
	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	const n = 2000
	items := make([]*Promise, n)
	for i := 0; i < n; i++ {
		items[i] = PromiseNew()
	}

	allP := PromiseAllRaw(items)
	settledP := PromiseAllSettledRaw(items)

	// 大量输入注册不应产生大量阻塞 goroutine
	if cur := runtime.NumGoroutine(); cur > baseGoroutines+4 {
		t.Fatalf("PromiseAll/AllSettled spawned too many goroutines: base=%d, cur=%d", baseGoroutines, cur)
	}

	// 并发乱序 + 重复 resolve/reject 竞态压测
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			PromiseResolve(items[idx], float64(idx))
			PromiseReject(items[idx], ErrorNew(StringFromUTF8("dup-ignored")))
			PromiseResolve(items[idx], float64(-1))
		}(i)
	}
	wg.Wait()

	res := PromiseAwait(allP).([]any)
	if len(res) != n {
		t.Fatalf("all len = %d, want %d", len(res), n)
	}
	for i := 0; i < n; i++ {
		if res[i].(float64) != float64(i) {
			t.Fatalf("all[%d] = %v, want %d", i, res[i], i)
		}
	}

	settled := PromiseAwait(settledP).([]PromiseSettledItem)
	if len(settled) != n {
		t.Fatalf("allSettled len = %d, want %d", len(settled), n)
	}
}
