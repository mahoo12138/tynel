// Package async 提供 @tynel/async 标准库的纯 Go 受控异步与结构化并发运行时实现。
//
// 全部原语均通过 *tynelrt.Promise 暴露给 Tynel，不向公共语言面泄漏 goroutine 或 Go channel，
// 零 reflect、零 unsafe.Pointer，100% Go GC 可见并支持四目标 CGO_ENABLED=0 交叉编译。
package async

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

const maxSleepMs = 9223372036854.0 // 约 292 年，避免 time.Duration(int64) 溢出

func validateDurationMs(ms float64, op string) (time.Duration, *tynelrt.Error) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 || ms > maxSleepMs {
		return 0, tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8(op+": duration must be a finite non-negative number"),
		)
	}
	if ms == 0 {
		return 0, nil
	}
	return time.Duration(ms * float64(time.Millisecond)), nil
}

// Sleep 异步非阻塞休眠指定毫秒数。
func Sleep(ms float64) *tynelrt.Promise {
	d, err := validateDurationMs(ms, "sleep")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	if d == 0 {
		return YieldNow()
	}
	out := tynelrt.PromiseNew()
	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		<-timer.C
		tynelrt.PromiseResolve(out, nil)
	}()
	return out
}

// SleepCancellable 支持取消令牌的异步休眠。
func SleepCancellable(ms float64, cancelSig *tynelrt.Promise) *tynelrt.Promise {
	d, err := validateDurationMs(ms, "sleepCancellable")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	if cancelSig != nil {
		if _, cerr, settled := cancelSig.Peek(); settled {
			if cerr == nil {
				cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
			}
			return tynelrt.PromiseRejected(cerr)
		}
	}
	if d == 0 {
		return YieldNow()
	}
	out := tynelrt.PromiseNew()
	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		if cancelSig == nil {
			<-timer.C
			tynelrt.PromiseResolve(out, nil)
			return
		}
		select {
		case <-timer.C:
			tynelrt.PromiseResolve(out, nil)
		case <-cancelSig.Done():
			_, cerr, _ := cancelSig.Peek()
			if cerr == nil {
				cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
			}
			tynelrt.PromiseReject(out, cerr)
		}
	}()
	return out
}

// YieldNow 主动让出调度时间片一次并落定为 void。
func YieldNow() *tynelrt.Promise {
	out := tynelrt.PromiseNew()
	go func() {
		runtime.Gosched()
		tynelrt.PromiseResolve(out, nil)
	}()
	return out
}

// WithTimeout 为目标 Promise 附加超时上限；超时后以 Error("timeout") 拒绝。
func WithTimeout(p *tynelrt.Promise, ms float64) *tynelrt.Promise {
	d, err := validateDurationMs(ms, "withTimeout")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	if p == nil {
		return tynelrt.PromiseRejected(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("TypeError"),
			tynelrt.StringFromUTF8("withTimeout: nil promise"),
		))
	}
	if val, perr, settled := p.Peek(); settled {
		if perr != nil {
			return tynelrt.PromiseRejected(perr)
		}
		return tynelrt.PromiseResolved(val)
	}
	out := tynelrt.PromiseNew()
	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-p.Done():
			val, perr, _ := p.Peek()
			if perr != nil {
				tynelrt.PromiseReject(out, perr)
				return
			}
			tynelrt.PromiseResolve(out, val)
		case <-timer.C:
			tynelrt.PromiseReject(out, tynelrt.ErrorNew(tynelrt.StringFromUTF8("timeout")))
		}
	}()
	return out
}

// CancelSourceNew 创建新的取消信号 Promise（pending）。
func CancelSourceNew() *tynelrt.Promise {
	return tynelrt.PromiseNew()
}

// CancelSourceCancel 幂等触发取消，构造 AbortError 并拒绝信号 Promise。
func CancelSourceCancel(sig *tynelrt.Promise, reason tynelrt.String) {
	if sig == nil {
		return
	}
	if reason.Len() == 0 {
		reason = tynelrt.StringFromUTF8("cancelled")
	}
	tynelrt.PromiseReject(sig, tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), reason))
}

// CancelTokenIsCancelled 非阻塞检查取消令牌是否已取消。
func CancelTokenIsCancelled(sig *tynelrt.Promise) bool {
	if sig == nil {
		return false
	}
	_, _, settled := sig.Peek()
	return settled
}

// CancelTokenReason 若已取消返回 (reason, true)，否则返回 (zero, false)。
func CancelTokenReason(sig *tynelrt.Promise) (tynelrt.String, bool) {
	if sig == nil {
		return tynelrt.String{}, false
	}
	_, err, settled := sig.Peek()
	if !settled {
		return tynelrt.String{}, false
	}
	if err == nil {
		return tynelrt.StringFromUTF8("cancelled"), true
	}
	return tynelrt.ErrorMessage(err), true
}

// CancelTokenThrowIfCancelled 若已取消则立即抛出取消对应的 AbortError。
func CancelTokenThrowIfCancelled(sig *tynelrt.Promise) {
	if sig == nil {
		return
	}
	_, err, settled := sig.Peek()
	if !settled {
		return
	}
	if err == nil {
		err = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
	}
	tynelrt.ErrorThrow(err)
}

// MapConcurrentRaw 以最大并发度 limit 运行 fn(i)（由 Go Fork 生成的类型化回调闭包负责取 items[i]），
// 保序返回 []any；任一项拒绝后停止派发后续新任务、等待在途任务干净收尾并以首个失败错误拒绝。
func MapConcurrentRaw(n int, limit float64, invoke func(int) *tynelrt.Promise) *tynelrt.Promise {
	return MapConcurrentCancellableRaw(n, limit, nil, invoke)
}

// MapConcurrentCancellableRaw 在 MapConcurrentRaw 基础上支持取消令牌：
// 取消或首个任务失败后停止派发后续任务，并等待已在途任务收尾后落定，杜绝协程泄漏。
func MapConcurrentCancellableRaw(n int, limit float64, cancelSig *tynelrt.Promise, invoke func(int) *tynelrt.Promise) *tynelrt.Promise {
	if math.IsNaN(limit) || math.IsInf(limit, 0) || limit < 1 || limit != math.Trunc(limit) || limit > 1<<20 {
		return tynelrt.PromiseRejected(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("mapConcurrent: limit must be a positive integer"),
		))
	}
	if cancelSig != nil {
		if _, cerr, settled := cancelSig.Peek(); settled {
			if cerr == nil {
				cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
			}
			return tynelrt.PromiseRejected(cerr)
		}
	}
	if n <= 0 {
		return tynelrt.PromiseResolved([]any{})
	}
	lim := int(limit)
	if lim > n {
		lim = n
	}
	out := tynelrt.PromiseNew()
	go func() {
		results := make([]any, n)
		errs := make([]*tynelrt.Error, n)
		sem := make(chan struct{}, lim)
		var (
			wg      sync.WaitGroup
			aborted atomic.Bool
		)
		var cancelErr *tynelrt.Error
		for i := 0; i < n; i++ {
			if aborted.Load() {
				break
			}
			if cancelSig != nil {
				select {
				case <-cancelSig.Done():
					_, cerr, _ := cancelSig.Peek()
					if cerr == nil {
						cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
					}
					cancelErr = cerr
					aborted.Store(true)
				case sem <- struct{}{}:
				}
			} else {
				sem <- struct{}{}
			}
			if aborted.Load() {
				break
			}
			wg.Add(1)
			idx := i
			go func() {
				defer func() {
					<-sem
					wg.Done()
				}()
				p := invokeSafe(invoke, idx)
				if p == nil {
					errs[idx] = tynelrt.ErrorNewNamed(
						tynelrt.StringFromUTF8("TypeError"),
						tynelrt.StringFromUTF8("mapConcurrent: callback returned nil Promise"),
					)
					aborted.Store(true)
					return
				}
				<-p.Done()
				val, perr, _ := p.Peek()
				if perr != nil {
					errs[idx] = perr
					aborted.Store(true)
					return
				}
				results[idx] = val
			}()
		}
		wg.Wait()
		for i := 0; i < n; i++ {
			if errs[i] != nil {
				tynelrt.PromiseReject(out, errs[i])
				return
			}
		}
		if cancelErr != nil {
			tynelrt.PromiseReject(out, cancelErr)
			return
		}
		tynelrt.PromiseResolve(out, results)
	}()
	return out
}

func invokeSafe(invoke func(int) *tynelrt.Promise, idx int) *tynelrt.Promise {
	var res *tynelrt.Promise
	thrown, failed := tynelrt.RunProtected(func() {
		res = invoke(idx)
	})
	if failed {
		return tynelrt.PromiseRejected(thrown)
	}
	return res
}
