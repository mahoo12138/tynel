package async

import (
	"math"
	"sync"
	"sync/atomic"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// TaskSpawnRaw 启动一个独立的受控异步任务，返回 (resultPromise, cancelSignal)。
// 若 parentSig 非空，则父取消信号会单向传播至子任务取消令牌；子任务结束后
// 自动停止监听父信号，保证零协程泄漏。
func TaskSpawnRaw(parentSig *tynelrt.Promise, invoke func(*tynelrt.Promise) *tynelrt.Promise) (*tynelrt.Promise, *tynelrt.Promise) {
	sig := tynelrt.PromiseNew()
	out := tynelrt.PromiseNew()

	stopLink := linkCancelSignal(parentSig, sig)

	go func() {
		if stopLink != nil {
			defer close(stopLink)
		}
		var p *tynelrt.Promise
		thrown, failed := tynelrt.RunProtected(func() {
			p = invoke(sig)
		})
		if failed {
			tynelrt.PromiseReject(out, thrown)
			return
		}
		if p == nil {
			tynelrt.PromiseReject(out, tynelrt.ErrorNewNamed(
				tynelrt.StringFromUTF8("TypeError"),
				tynelrt.StringFromUTF8("taskSpawn: callback returned nil Promise"),
			))
			return
		}
		<-p.Done()
		val, perr, _ := p.Peek()
		if perr != nil {
			tynelrt.PromiseReject(out, perr)
			return
		}
		tynelrt.PromiseResolve(out, val)
	}()

	return out, sig
}

// TaskIsDone 非阻塞检查任务结果 Promise 是否已落定。
func TaskIsDone(p *tynelrt.Promise) bool {
	if p == nil {
		return true
	}
	_, _, settled := p.Peek()
	return settled
}

func linkCancelSignal(parentSig, childSig *tynelrt.Promise) chan struct{} {
	if parentSig == nil || childSig == nil {
		return nil
	}
	if _, cerr, settled := parentSig.Peek(); settled {
		if cerr == nil {
			cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
		}
		tynelrt.PromiseReject(childSig, cerr)
		return nil
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-parentSig.Done():
			_, cerr, _ := parentSig.Peek()
			if cerr == nil {
				cerr = tynelrt.ErrorNewNamed(tynelrt.StringFromUTF8("AbortError"), tynelrt.StringFromUTF8("cancelled"))
			}
			tynelrt.PromiseReject(childSig, cerr)
		case <-childSig.Done():
		case <-stop:
		}
	}()
	return stop
}

type taskGroup struct {
	id       uint64
	sig      *tynelrt.Promise
	sem      chan struct{}
	stopLink chan struct{}

	mu       sync.Mutex
	closed   bool
	waited   bool
	firstErr *tynelrt.Error
	wg       sync.WaitGroup
}

var (
	groupNextID atomic.Uint64
	groupMu     sync.Mutex
	groupTable  = make(map[uint64]*taskGroup)
)

// TaskGroupNew 创建一个结构化并发任务组，返回 (groupID, sharedCancelSignal)。
// limit 为 0 表示不限并发，正整数表示最大并发子任务数；非法 limit 抛出 RangeError。
func TaskGroupNew(limit float64, parentSig *tynelrt.Promise) (float64, *tynelrt.Promise) {
	if math.IsNaN(limit) || math.IsInf(limit, 0) || limit < 0 || limit != math.Trunc(limit) || limit > 1<<20 {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("taskGroupNew: limit must be a non-negative integer"),
		))
	}
	sig := tynelrt.PromiseNew()
	var sem chan struct{}
	if limit > 0 {
		sem = make(chan struct{}, int(limit))
	}
	stopLink := linkCancelSignal(parentSig, sig)
	id := groupNextID.Add(1)
	g := &taskGroup{
		id:       id,
		sig:      sig,
		sem:      sem,
		stopLink: stopLink,
	}
	groupMu.Lock()
	groupTable[id] = g
	groupMu.Unlock()
	return float64(id), sig
}

func lookupTaskGroup(id float64) *taskGroup {
	if math.IsNaN(id) || math.IsInf(id, 0) || id < 1 || id != math.Trunc(id) {
		return nil
	}
	groupMu.Lock()
	g := groupTable[uint64(id)]
	groupMu.Unlock()
	return g
}

// TaskGroupSpawn 在结构化任务组内派发子任务。任一子任务失败后立即触发 fail-fast
// 取消同组取消令牌，并记录首个失败错误；若任务组已关闭则抛出 Error。
func TaskGroupSpawn(id float64, invoke func(*tynelrt.Promise) *tynelrt.Promise) {
	g := lookupTaskGroup(id)
	if g == nil {
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("taskGroupSpawn: group already closed")))
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("taskGroupSpawn: group already closed")))
	}
	g.wg.Add(1)
	g.mu.Unlock()

	go func() {
		defer g.wg.Done()
		if g.sem != nil {
			if CancelTokenIsCancelled(g.sig) {
				return
			}
			select {
			case <-g.sig.Done():
				return
			case g.sem <- struct{}{}:
				defer func() { <-g.sem }()
			}
		}
		var p *tynelrt.Promise
		thrown, failed := tynelrt.RunProtected(func() {
			p = invoke(g.sig)
		})
		if failed {
			g.recordError(thrown)
			return
		}
		if p == nil {
			g.recordError(tynelrt.ErrorNewNamed(
				tynelrt.StringFromUTF8("TypeError"),
				tynelrt.StringFromUTF8("taskGroupSpawn: callback returned nil Promise"),
			))
			return
		}
		<-p.Done()
		_, perr, _ := p.Peek()
		if perr != nil {
			g.recordError(perr)
		}
	}()
}

func (g *taskGroup) recordError(err *tynelrt.Error) {
	if err == nil {
		return
	}
	g.mu.Lock()
	if g.firstErr == nil {
		g.firstErr = err
	}
	g.mu.Unlock()
	tynelrt.PromiseReject(g.sig, err)
}

// TaskGroupWait 关闭任务组以拒绝新派发，等待全部在途子任务干净收尾后释放句柄，
// 若期间有子任务失败则以首个错误拒绝。
func TaskGroupWait(id float64) *tynelrt.Promise {
	g := lookupTaskGroup(id)
	if g == nil {
		return tynelrt.PromiseResolved(nil)
	}
	g.mu.Lock()
	if g.waited {
		firstErr := g.firstErr
		g.mu.Unlock()
		if firstErr != nil {
			return tynelrt.PromiseRejected(firstErr)
		}
		return tynelrt.PromiseResolved(nil)
	}
	g.closed = true
	g.waited = true
	g.mu.Unlock()

	out := tynelrt.PromiseNew()
	go func() {
		g.wg.Wait()
		if g.stopLink != nil {
			close(g.stopLink)
		}
		groupMu.Lock()
		delete(groupTable, g.id)
		groupMu.Unlock()

		g.mu.Lock()
		firstErr := g.firstErr
		g.mu.Unlock()
		if firstErr != nil {
			tynelrt.PromiseReject(out, firstErr)
			return
		}
		tynelrt.PromiseResolve(out, nil)
	}()
	return out
}
