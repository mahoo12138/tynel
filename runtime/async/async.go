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

// resolveAndLockSelectChannels 按 channel.id 严格升序加锁所有去重后的通道，保证多通道 select 绝不死锁。
func resolveAndLockSelectChannels(cases []*selectCase, op string) ([]*channel, []*channel, *tynelrt.Error) {
	caseChans := make([]*channel, len(cases))
	unique := make([]*channel, 0, len(cases))
	for i, sc := range cases {
		if sc.kind != selectKindRecv && sc.kind != selectKindSend {
			continue
		}
		c := lookupChannel(sc.chID)
		if c == nil {
			return nil, nil, invalidChannelErr(op)
		}
		caseChans[i] = c
		dup := false
		for _, u := range unique {
			if u == c {
				dup = true
				break
			}
		}
		if !dup {
			unique = append(unique, c)
		}
	}
	for i := 1; i < len(unique); i++ {
		cur := unique[i]
		j := i - 1
		for j >= 0 && unique[j].id > cur.id {
			unique[j+1] = unique[j]
			j--
		}
		unique[j+1] = cur
	}
	for _, c := range unique {
		c.mu.Lock()
	}
	return caseChans, unique, nil
}

func unlockSelectChannels(unique []*channel) {
	for i := len(unique) - 1; i >= 0; i-- {
		unique[i].mu.Unlock()
	}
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
	caseChans, locked, chErr := resolveAndLockSelectChannels(cases, "selectTry")
	if chErr != nil {
		tynelrt.ErrorThrow(chErr)
	}
	n := len(cases)
	start := int(selectSeq.Add(1) % uint64(n))

	for offset := 0; offset < n; offset++ {
		i := (start + offset) % n
		sc := cases[i]
		switch sc.kind {
		case selectKindRecv:
			c := caseChans[i]
			val, ok, closed := c.tryRecvLocked()
			if ok || closed {
				unlockSelectChannels(locked)
				if sc.onRecv != nil {
					sc.onRecv(val, ok, closed)
				}
				return float64(i)
			}
		case selectKindSend:
			c := caseChans[i]
			sent, closed := c.trySendLocked(sc.sendVal)
			if closed {
				unlockSelectChannels(locked)
				tynelrt.ErrorThrow(closedSendErr())
			}
			if sent {
				unlockSelectChannels(locked)
				if sc.onSent != nil {
					sc.onSent()
				}
				return float64(i)
			}
		case selectKindTimeout:
			if sc.timeout == 0 {
				unlockSelectChannels(locked)
				if sc.onTimeout != nil {
					sc.onTimeout()
				}
				return float64(i)
			}
		}
	}
	unlockSelectChannels(locked)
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
	caseChans, locked, chErr := resolveAndLockSelectChannels(cases, "selectWait")
	if chErr != nil {
		return tynelrt.PromiseRejected(chErr)
	}
	n := len(cases)
	start := int(selectSeq.Add(1) % uint64(n))

	shortestTimeoutIdx := -1
	var shortestTimeout time.Duration

	for offset := 0; offset < n; offset++ {
		i := (start + offset) % n
		sc := cases[i]
		switch sc.kind {
		case selectKindRecv:
			c := caseChans[i]
			val, ok, closed := c.tryRecvLocked()
			if ok || closed {
				unlockSelectChannels(locked)
				return runSelectCallback(i, func() {
					if sc.onRecv != nil {
						sc.onRecv(val, ok, closed)
					}
				})
			}
		case selectKindSend:
			c := caseChans[i]
			sent, closed := c.trySendLocked(sc.sendVal)
			if closed {
				unlockSelectChannels(locked)
				return tynelrt.PromiseRejected(closedSendErr())
			}
			if sent {
				unlockSelectChannels(locked)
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
		unlockSelectChannels(locked)
		sc := cases[shortestTimeoutIdx]
		return runSelectCallback(shortestTimeoutIdx, func() {
			if sc.onTimeout != nil {
				sc.onTimeout()
			}
		})
	}

	claimed := &atomic.Bool{}
	done := make(chan chanWakeup, 1)
	for i, sc := range cases {
		switch sc.kind {
		case selectKindRecv:
			c := caseChans[i]
			c.recvq.push(&chanWaiter{
				isSend:  false,
				claimed: claimed,
				caseIdx: i,
				done:    done,
			})
		case selectKindSend:
			c := caseChans[i]
			c.sendq.push(&chanWaiter{
				isSend:  true,
				val:     sc.sendVal,
				claimed: claimed,
				caseIdx: i,
				done:    done,
			})
		}
	}
	unlockSelectChannels(locked)

	cleanup := func() {
		keep := func(w *chanWaiter) bool { return w.claimed != claimed }
		for _, c := range locked {
			c.mu.Lock()
			c.recvq.filter(keep)
			c.sendq.filter(keep)
			c.mu.Unlock()
		}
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

// ---------- Timer / Ticker / RuntimeStats (S19.6) ----------

type timerState struct {
	mu        sync.Mutex
	timer     *time.Timer
	active    bool
	fired     bool
	stopped   bool
	destroyed bool
	gen       uint64
	waiters   []*tynelrt.Promise
}

func (t *timerState) onFire(gen uint64) {
	t.mu.Lock()
	if t.gen != gen || !t.active {
		t.mu.Unlock()
		return
	}
	t.active = false
	t.fired = true
	wake := t.waiters
	t.waiters = nil
	t.mu.Unlock()
	for _, p := range wake {
		tynelrt.PromiseResolve(p, true)
	}
}

type tickerState struct {
	mu           sync.Mutex
	interval     time.Duration
	timer        *time.Timer
	stopped      bool
	destroyed    bool
	pendingTicks int
	gen          uint64
	waiters      []*tynelrt.Promise
}

func (tk *tickerState) onTick(gen uint64) {
	tk.mu.Lock()
	if tk.stopped || tk.gen != gen {
		tk.mu.Unlock()
		return
	}
	tk.timer = time.AfterFunc(tk.interval, func() { tk.onTick(gen) })
	if len(tk.waiters) > 0 {
		p := tk.waiters[0]
		tk.waiters[0] = nil
		tk.waiters = tk.waiters[1:]
		tk.mu.Unlock()
		tynelrt.PromiseResolve(p, true)
		return
	}
	tk.pendingTicks = 1
	tk.mu.Unlock()
}

var (
	timerTable  shardedTable[*timerState]
	tickerTable shardedTable[*tickerState]
)

func lookupTimer(id float64, op string) (*timerState, *tynelrt.Error) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return nil, invalidSyncHandleErr(op, "Timer")
	}
	t, ok := timerTable.get(hid)
	if !ok || t == nil {
		return nil, invalidSyncHandleErr(op, "Timer")
	}
	return t, nil
}

func lookupTicker(id float64, op string) (*tickerState, *tynelrt.Error) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return nil, invalidSyncHandleErr(op, "Ticker")
	}
	tk, ok := tickerTable.get(hid)
	if !ok || tk == nil {
		return nil, invalidSyncHandleErr(op, "Ticker")
	}
	return tk, nil
}

// TimerNew 创建一个可停止、可重置的一次性异步定时器并返回句柄 ID。
func TimerNew(ms float64) float64 {
	d, err := validateDurationMs(ms, "timerNew")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	id := syncNextID.Add(1)
	t := &timerState{active: true, gen: 1}
	t.timer = time.AfterFunc(d, func() { t.onFire(1) })
	timerTable.set(id, t)
	return float64(id)
}

// TimerWait 异步等待定时器触发（返回 true）或被停止（返回 false）。
func TimerWait(id float64) *tynelrt.Promise {
	t, err := lookupTimer(id, "timerWait")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	t.mu.Lock()
	if t.destroyed {
		t.mu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("timerWait", "Timer"))
	}
	if t.fired {
		t.mu.Unlock()
		return tynelrt.PromiseResolved(true)
	}
	if t.stopped {
		t.mu.Unlock()
		return tynelrt.PromiseResolved(false)
	}
	p := tynelrt.PromiseNew()
	t.waiters = append(t.waiters, p)
	t.mu.Unlock()
	return p
}

// TimerReset 将定时器重置为 ms 毫秒，返回重置前定时器是否仍处于活动状态。
func TimerReset(id, ms float64) bool {
	d, err := validateDurationMs(ms, "timerReset")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	t, err := lookupTimer(id, "timerReset")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	t.mu.Lock()
	if t.destroyed {
		t.mu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("timerReset", "Timer"))
	}
	wasActive := t.active
	t.gen++
	gen := t.gen
	if t.timer != nil {
		t.timer.Stop()
	}
	t.active = true
	t.fired = false
	t.stopped = false
	t.timer = time.AfterFunc(d, func() { t.onFire(gen) })
	t.mu.Unlock()
	return wasActive
}

// TimerStop 停止定时器并唤醒全部等待者返回 false，返回停止前是否处于活动状态。
func TimerStop(id float64) bool {
	t, err := lookupTimer(id, "timerStop")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	t.mu.Lock()
	if t.destroyed {
		t.mu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("timerStop", "Timer"))
	}
	wasActive := t.active
	t.gen++
	t.active = false
	t.stopped = true
	if t.timer != nil {
		t.timer.Stop()
	}
	wake := t.waiters
	t.waiters = nil
	t.mu.Unlock()
	for _, p := range wake {
		tynelrt.PromiseResolve(p, false)
	}
	return wasActive
}

// TimerDestroy 幂等停止并销毁定时器，同时从全局 timerTable 移除句柄以便 GC 回收。
func TimerDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	t, ok := timerTable.deleteAndGet(hid)
	if !ok || t == nil {
		return
	}
	t.mu.Lock()
	t.gen++
	t.active = false
	t.stopped = true
	t.destroyed = true
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	wake := t.waiters
	t.waiters = nil
	t.mu.Unlock()
	for _, p := range wake {
		tynelrt.PromiseResolve(p, false)
	}
}

// TickerNew 创建一个周期触发器（intervalMs 必须为有限正数）并返回句柄 ID。
func TickerNew(intervalMs float64) float64 {
	if math.IsNaN(intervalMs) || math.IsInf(intervalMs, 0) || intervalMs <= 0 || intervalMs > maxSleepMs {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("tickerNew: interval must be a finite positive number"),
		))
	}
	d := time.Duration(intervalMs * float64(time.Millisecond))
	if d <= 0 {
		d = time.Nanosecond
	}
	id := syncNextID.Add(1)
	tk := &tickerState{interval: d, gen: 1}
	tk.timer = time.AfterFunc(d, func() { tk.onTick(1) })
	tickerTable.set(id, tk)
	return float64(id)
}

// TickerNext 异步等待下一次周期触发（返回 true）或停止信号（返回 false）。
func TickerNext(id float64) *tynelrt.Promise {
	tk, err := lookupTicker(id, "tickerNext")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	tk.mu.Lock()
	if tk.destroyed {
		tk.mu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("tickerNext", "Ticker"))
	}
	if tk.stopped {
		tk.mu.Unlock()
		return tynelrt.PromiseResolved(false)
	}
	if tk.pendingTicks > 0 {
		tk.pendingTicks--
		tk.mu.Unlock()
		return tynelrt.PromiseResolved(true)
	}
	p := tynelrt.PromiseNew()
	tk.waiters = append(tk.waiters, p)
	tk.mu.Unlock()
	return p
}

// TickerStop 幂等停止周期触发器并唤醒全部等待者返回 false，保证零泄漏。
func TickerStop(id float64) {
	tk, err := lookupTicker(id, "tickerStop")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	tk.mu.Lock()
	if tk.destroyed {
		tk.mu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("tickerStop", "Ticker"))
	}
	if tk.stopped {
		tk.mu.Unlock()
		return
	}
	tk.stopped = true
	tk.gen++
	if tk.timer != nil {
		tk.timer.Stop()
	}
	wake := tk.waiters
	tk.waiters = nil
	tk.mu.Unlock()
	for _, p := range wake {
		tynelrt.PromiseResolve(p, false)
	}
}

// TickerDestroy 幂等停止并销毁周期触发器，同时从全局 tickerTable 移除句柄以便 GC 回收。
func TickerDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	tk, ok := tickerTable.deleteAndGet(hid)
	if !ok || tk == nil {
		return
	}
	tk.mu.Lock()
	tk.stopped = true
	tk.destroyed = true
	tk.gen++
	if tk.timer != nil {
		tk.timer.Stop()
		tk.timer = nil
	}
	wake := tk.waiters
	tk.waiters = nil
	tk.mu.Unlock()
	for _, p := range wake {
		tynelrt.PromiseResolve(p, false)
	}
}

// RuntimeStatsRaw 返回当前运行时的未完成 Tynel Task 数（含在有界 TaskGroup 信号量排队的任务）、逻辑 CPU 数、GC 次数、堆分配字节数与堆对象数。
func RuntimeStatsRaw() (float64, float64, float64, float64, float64) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(activeTaskCount.Load()),
		float64(runtime.NumCPU()),
		float64(ms.NumGC),
		float64(ms.HeapAlloc),
		float64(ms.HeapObjects)
}

// RuntimeGC 触发一次受控垃圾回收周期。
func RuntimeGC() {
	runtime.GC()
}
