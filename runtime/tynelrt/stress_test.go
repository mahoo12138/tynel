package tynelrt

import (
	"runtime"
	"sync"
	"testing"
)

// TestS124LongRunningGCAndConcurrencyStress 模拟长时间并发负载：
// 16 路并发交替执行 UTF-16 字符串拼接、PromiseGo/PromiseAwait、PromiseAll/Race、
// ErrorRunTry 异常展开与 ResourceScope 释放，并周期性触发 GC，验证零竞态、零崩溃与协程数稳定。
func TestS124LongRunningGCAndConcurrencyStress(t *testing.T) {
	runtime.GC()
	beforeG := runtime.NumGoroutine()

	const (
		workers    = 16
		iterations = 200
	)
	var wg sync.WaitGroup
	errCh := make(chan string, workers)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		wid := w
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				scope := NewResourceScope()
				cleaned := false
				scope.Defer(func() { cleaned = true })

				s1 := StringFromUTF8("worker-😀-")
				s2 := StringFromUTF8(FormatNumber(float64(wid*1000 + i)))
				joined := StringConcat(s1, s2)
				if joined.Len() <= s1.Len() {
					errCh <- "unexpected concat length"
					scope.Close()
					return
				}

				if i%10 == 0 {
					var caughtMsg string
					ErrorRunTry(
						func() {
							p := PromiseGo(func() any {
								if i%20 == 0 {
									ErrorThrow(ErrorNew(joined))
								}
								return joined
							})
							_ = PromiseAwait(p)
						},
						true, func(e *Error) {
							caughtMsg = ErrorMessage(e).ToUTF8()
						},
						true, func() bool {
							scope.Close()
							return false
						},
					)
					if i%20 == 0 && caughtMsg != joined.ToUTF8() {
						errCh <- "async exception message mismatch"
						return
					}
				} else {
					p1 := PromiseResolved(float64(i))
					p2 := PromiseResolved(float64(i + 1))
					all := PromiseAllRaw([]*Promise{p1, p2})
					<-all.Done()
					scope.Close()
				}
				if !cleaned {
					errCh <- "resource scope failed to clean up"
					return
				}
				if wid == 0 && i%50 == 0 {
					runtime.GC()
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}

	runtime.GC()
	afterG := runtime.NumGoroutine()
	if afterG > beforeG+4 {
		t.Fatalf("goroutine leak after stress test: before=%d after=%d", beforeG, afterG)
	}
}
