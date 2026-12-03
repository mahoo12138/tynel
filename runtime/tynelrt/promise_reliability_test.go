package tynelrt

import (
	"runtime"
	"sync"
	"testing"
)

func TestS121PromiseRaceAndAllZeroGoroutineLeak(t *testing.T) {
	runtime.GC()
	before := runtime.NumGoroutine()

	// 1. 500 个永不落定的 pending Promise 与 1 个立即落定的 Promise 竞速
	pending := make([]*Promise, 500)
	for i := range pending {
		pending[i] = PromiseNew()
	}
	winner := PromiseResolved(float64(99))
	items := append([]*Promise{winner}, pending...)

	raced := PromiseRaceRaw(items)
	<-raced.Done()
	val, err, settled := raced.Peek()
	if !settled || err != nil || val != float64(99) {
		t.Fatalf("race result = (%v, %v, %v), want (99, nil, true)", val, err, settled)
	}

	// 验证所有 pending Promise 的观察者均已被清理，且原始 Promise 仍保持 pending
	for i, p := range pending {
		p.mu.Lock()
		wCount := len(p.watchers)
		isSettled := p.settled
		p.mu.Unlock()
		if wCount != 0 || isSettled {
			t.Fatalf("pending[%d] watchers=%d settled=%v, want 0 and false", i, wCount, isSettled)
		}
	}

	// 2. Promise.all 快速失败应清理全部剩余 pending 观察者
	rejected := PromiseRejected(ErrorNew(StringFromUTF8("boom")))
	allItems := append([]*Promise{rejected}, pending...)
	all := PromiseAllRaw(allItems)
	<-all.Done()
	_, allErr, allSettled := all.Peek()
	if !allSettled || allErr == nil || ErrorMessage(allErr).ToUTF8() != "boom" {
		t.Fatalf("all result = (%v, %v), want boom", allErr, allSettled)
	}
	for i, p := range pending {
		p.mu.Lock()
		wCount := len(p.watchers)
		p.mu.Unlock()
		if wCount != 0 {
			t.Fatalf("after Promise.all reject, pending[%d] still has %d watchers", i, wCount)
		}
	}

	runtime.GC()
	after := runtime.NumGoroutine()
	if after > before+2 {
		t.Fatalf("goroutine leak detected: before=%d after=%d", before, after)
	}
}

func TestS121PromiseConcurrentSettleRaceSafety(t *testing.T) {
	for round := 0; round < 50; round++ {
		p := PromiseNew()
		var wg sync.WaitGroup
		for g := 0; g < 16; g++ {
			wg.Add(1)
			id := g
			go func() {
				defer wg.Done()
				if id%2 == 0 {
					PromiseResolve(p, float64(id))
				} else {
					PromiseReject(p, ErrorNew(StringFromUTF8("err")))
				}
			}()
		}
		wg.Wait()
		<-p.Done()
		if _, _, settled := p.Peek(); !settled {
			t.Fatalf("round %d: expected settled promise", round)
		}
	}
}
