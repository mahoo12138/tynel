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

type selectCaseKind uint8

const (
	selectKindRecv selectCaseKind = iota + 1
	selectKindSend
	selectKindTimeout
)

type selectCase struct {
	kind      selectCaseKind
	chID      float64
	sendVal   any
	onRecv    func(any, bool, bool)
	onSent    func()
	timeout   time.Duration
	onTimeout func()
}

var (
	selectCaseNextID atomic.Uint64
	selectCaseMu     sync.Mutex
	selectCaseTable  = make(map[uint64]*selectCase)
	selectSeq        atomic.Uint64
)

func registerSelectCase(sc *selectCase) float64 {
	id := selectCaseNextID.Add(1)
	selectCaseMu.Lock()
	selectCaseTable[id] = sc
	selectCaseMu.Unlock()
	return float64(id)
}

func takeSelectCases(ids []float64, op string) ([]*selectCase, *tynelrt.Error) {
	cases := make([]*selectCase, len(ids))
	selectCaseMu.Lock()
	for i, raw := range ids {
		if math.IsNaN(raw) || math.IsInf(raw, 0) || raw < 1 || raw != math.Trunc(raw) {
			selectCaseMu.Unlock()
			return nil, tynelrt.ErrorNewNamed(
				tynelrt.StringFromUTF8("TypeError"),
				tynelrt.StringFromUTF8(op+": invalid SelectCase handle"),
			)
		}
		sc := selectCaseTable[uint64(raw)]
		if sc == nil {
			selectCaseMu.Unlock()
			return nil, tynelrt.ErrorNewNamed(
				tynelrt.StringFromUTF8("TypeError"),
				tynelrt.StringFromUTF8(op+": SelectCase handle already consumed or invalid"),
			)
		}
		cases[i] = sc
	}
	for _, raw := range ids {
		delete(selectCaseTable, uint64(raw))
	}
	selectCaseMu.Unlock()
	return cases, nil
}

// SelectCaseRecvRaw 注册一个通道接收分支并返回句柄 ID。
func SelectCaseRecvRaw(chID float64, onRecv func(any, bool, bool)) float64 {
	return registerSelectCase(&selectCase{
		kind:   selectKindRecv,
		chID:   chID,
		onRecv: onRecv,
	})
}

// SelectCaseSendRaw 注册一个通道发送分支并返回句柄 ID。
func SelectCaseSendRaw(chID float64, val any, onSent func()) float64 {
	return registerSelectCase(&selectCase{
		kind:    selectKindSend,
		chID:    chID,
		sendVal: val,
		onSent:  onSent,
	})
}

// SelectCaseTimeoutRaw 注册一个超时分支并返回句柄 ID。
func SelectCaseTimeoutRaw(ms float64, onTimeout func()) float64 {
	d, err := validateDurationMs(ms, "selectTimeout")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	return registerSelectCase(&selectCase{
		kind:      selectKindTimeout,
		timeout:   d,
		onTimeout: onTimeout,
	})
}

// SelectTry 非阻塞检查全部就绪分支，轮转起点选出一个立即执行其回调并返回下标；若无就绪分支返回 -1。
func SelectTry(caseIDs []float64) float64 {
	if len(caseIDs) == 0 {
		return -1
	}
	cases, err := takeSelectCases(caseIDs, "selectTry")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	n := len(cases)
	start := int(selectSeq.Add(1) % uint64(n))

	chanMu.Lock()
	for offset := 0; offset < n; offset++ {
		i := (start + offset) % n
		sc := cases[i]
		switch sc.kind {
		case selectKindRecv:
			c := lookupChannelLocked(sc.chID)
			if c == nil {
				chanMu.Unlock()
				tynelrt.ErrorThrow(invalidChannelErr("selectTry"))
			}
			val, ok, closed := c.tryRecvLocked()
			if ok || closed {
				chanMu.Unlock()
				if sc.onRecv != nil {
					sc.onRecv(val, ok, closed)
				}
				return float64(i)
			}
		case selectKindSend:
			c := lookupChannelLocked(sc.chID)
			if c == nil {
				chanMu.Unlock()
				tynelrt.ErrorThrow(invalidChannelErr("selectTry"))
			}
			sent, closed := c.trySendLocked(sc.sendVal)
			if closed {
				chanMu.Unlock()
				tynelrt.ErrorThrow(closedSendErr())
			}
			if sent {
				chanMu.Unlock()
				if sc.onSent != nil {
					sc.onSent()
				}
				return float64(i)
			}
		case selectKindTimeout:
			if sc.timeout == 0 {
				chanMu.Unlock()
				if sc.onTimeout != nil {
					sc.onTimeout()
				}
				return float64(i)
			}
		}
	}
	chanMu.Unlock()
	return -1
}

// SelectWait 异步等待任一分支就绪，公平轮转起始下标执行被选中分支回调并落定为分支下标。
func SelectWait(caseIDs []float64) *tynelrt.Promise {
	if len(caseIDs) == 0 {
		return tynelrt.PromiseRejected(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("selectWait: cases must not be empty"),
		))
	}
	cases, err := takeSelectCases(caseIDs, "selectWait")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	n := len(cases)
	start := int(selectSeq.Add(1) % uint64(n))

	shortestTimeoutIdx := -1
	var shortestTimeout time.Duration

	chanMu.Lock()
	for offset := 0; offset < n; offset++ {
		i := (start + offset) % n
		sc := cases[i]
		switch sc.kind {
		case selectKindRecv:
			c := lookupChannelLocked(sc.chID)
			if c == nil {
				chanMu.Unlock()
				return tynelrt.PromiseRejected(invalidChannelErr("selectWait"))
			}
			val, ok, closed := c.tryRecvLocked()
			if ok || closed {
				chanMu.Unlock()
				return runSelectCallback(i, func() {
					if sc.onRecv != nil {
						sc.onRecv(val, ok, closed)
					}
				})
			}
		case selectKindSend:
			c := lookupChannelLocked(sc.chID)
			if c == nil {
				chanMu.Unlock()
				return tynelrt.PromiseRejected(invalidChannelErr("selectWait"))
			}
			sent, closed := c.trySendLocked(sc.sendVal)
			if closed {
				chanMu.Unlock()
				return tynelrt.PromiseRejected(closedSendErr())
			}
			if sent {
				chanMu.Unlock()
				return runSelectCallback(i, func() {
					if sc.onSent != nil {
						sc.onSent()
					}
				})
			}
		case selectKindTimeout:
			if shortestTimeoutIdx == -1 || sc.timeout < shortestTimeout {
				shortestTimeoutIdx = i
				shortestTimeout = sc.timeout
			}
		}
	}

	if shortestTimeoutIdx != -1 && shortestTimeout == 0 {
		chanMu.Unlock()
		sc := cases[shortestTimeoutIdx]
		return runSelectCallback(shortestTimeoutIdx, func() {
			if sc.onTimeout != nil {
				sc.onTimeout()
			}
		})
	}

	claimed := &atomic.Bool{}
	done := make(chan chanWakeup, 1)
	var registered []*channel
	for i, sc := range cases {
		switch sc.kind {
		case selectKindRecv:
			c := lookupChannelLocked(sc.chID)
			c.recvq = append(c.recvq, &chanWaiter{
				isSend:  false,
				claimed: claimed,
				caseIdx: i,
				done:    done,
			})
			registered = append(registered, c)
		case selectKindSend:
			c := lookupChannelLocked(sc.chID)
			c.sendq = append(c.sendq, &chanWaiter{
				isSend:  true,
				val:     sc.sendVal,
				claimed: claimed,
				caseIdx: i,
				done:    done,
			})
			registered = append(registered, c)
		}
	}
	chanMu.Unlock()

	cleanup := func() {
		if len(registered) == 0 {
			return
		}
		chanMu.Lock()
		for _, c := range registered {
			c.recvq = pruneWaiters(c.recvq, claimed)
			c.sendq = pruneWaiters(c.sendq, claimed)
		}
		chanMu.Unlock()
	}

	out := tynelrt.PromiseNew()
	go func() {
		var timer *time.Timer
		var timerC <-chan time.Time
		if shortestTimeoutIdx != -1 {
			timer = time.NewTimer(shortestTimeout)
			defer timer.Stop()
			timerC = timer.C
		}
		select {
		case wk := <-done:
			cleanup()
			if wk.sendClosed {
				tynelrt.PromiseReject(out, closedSendErr())
				return
			}
			sc := cases[wk.caseIdx]
			thrown, failed := tynelrt.RunProtected(func() {
				switch sc.kind {
				case selectKindRecv:
					if sc.onRecv != nil {
						sc.onRecv(wk.val, wk.ok, wk.closed)
					}
				case selectKindSend:
					if sc.onSent != nil {
						sc.onSent()
					}
				}
			})
			if failed {
				tynelrt.PromiseReject(out, thrown)
				return
			}
			tynelrt.PromiseResolve(out, float64(wk.caseIdx))
		case <-timerC:
			if claimed.CompareAndSwap(false, true) {
				cleanup()
				sc := cases[shortestTimeoutIdx]
				thrown, failed := tynelrt.RunProtected(func() {
					if sc.onTimeout != nil {
						sc.onTimeout()
					}
				})
				if failed {
					tynelrt.PromiseReject(out, thrown)
					return
				}
				tynelrt.PromiseResolve(out, float64(shortestTimeoutIdx))
				return
			}
			wk := <-done
			cleanup()
			if wk.sendClosed {
				tynelrt.PromiseReject(out, closedSendErr())
				return
			}
			sc := cases[wk.caseIdx]
			thrown, failed := tynelrt.RunProtected(func() {
				switch sc.kind {
				case selectKindRecv:
					if sc.onRecv != nil {
						sc.onRecv(wk.val, wk.ok, wk.closed)
					}
				case selectKindSend:
					if sc.onSent != nil {
						sc.onSent()
					}
				}
			})
			if failed {
				tynelrt.PromiseReject(out, thrown)
				return
			}
			tynelrt.PromiseResolve(out, float64(wk.caseIdx))
		}
	}()
	return out
}

func runSelectCallback(idx int, fn func()) *tynelrt.Promise {
	thrown, failed := tynelrt.RunProtected(fn)
	if failed {
		return tynelrt.PromiseRejected(thrown)
	}
	return tynelrt.PromiseResolved(float64(idx))
}
