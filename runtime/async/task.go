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

const maxChannelCap = 1 << 20

// ChannelRecvItem 是异步接收 Promise 落定后的内部结果载荷。
type ChannelRecvItem struct {
	Ok     bool
	Closed bool
	Value  any
}

type chanWakeup struct {
	caseIdx    int
	val        any
	ok         bool
	closed     bool
	sendClosed bool
}

type chanWaiter struct {
	isSend  bool
	val     any
	claimed *atomic.Bool
	caseIdx int
	done    chan chanWakeup
}

func (w *chanWaiter) claim() bool {
	return w.claimed == nil || w.claimed.CompareAndSwap(false, true)
}

type channel struct {
	id     uint64
	cap    int
	buf    []any
	head   int
	count  int
	closed bool
	sendq  []*chanWaiter
	recvq  []*chanWaiter
}

var (
	chanNextID atomic.Uint64
	chanMu     sync.Mutex
	chanTable  = make(map[uint64]*channel)
)

func closedSendErr() *tynelrt.Error {
	return tynelrt.ErrorNew(tynelrt.StringFromUTF8("channel: send on closed channel"))
}

func invalidChannelErr(op string) *tynelrt.Error {
	return tynelrt.ErrorNewNamed(
		tynelrt.StringFromUTF8("TypeError"),
		tynelrt.StringFromUTF8(op+": invalid channel handle"),
	)
}

func lookupChannelLocked(id float64) *channel {
	if math.IsNaN(id) || math.IsInf(id, 0) || id < 1 || id != math.Trunc(id) {
		return nil
	}
	return chanTable[uint64(id)]
}

func (c *channel) popRecvWaiterLocked() *chanWaiter {
	for len(c.recvq) > 0 {
		w := c.recvq[0]
		c.recvq[0] = nil
		c.recvq = c.recvq[1:]
		if w.claim() {
			return w
		}
	}
	return nil
}

func (c *channel) popSendWaiterLocked() *chanWaiter {
	for len(c.sendq) > 0 {
		w := c.sendq[0]
		c.sendq[0] = nil
		c.sendq = c.sendq[1:]
		if w.claim() {
			return w
		}
	}
	return nil
}

func (c *channel) trySendLocked(val any) (sent bool, closed bool) {
	if c.closed {
		return false, true
	}
	if rw := c.popRecvWaiterLocked(); rw != nil {
		rw.done <- chanWakeup{caseIdx: rw.caseIdx, val: val, ok: true, closed: false}
		return true, false
	}
	if c.count < c.cap {
		c.buf[(c.head+c.count)%c.cap] = val
		c.count++
		return true, false
	}
	return false, false
}

func (c *channel) tryRecvLocked() (val any, ok bool, closed bool) {
	if c.count > 0 {
		v := c.buf[c.head]
		c.buf[c.head] = nil
		c.head = (c.head + 1) % c.cap
		c.count--
		if sw := c.popSendWaiterLocked(); sw != nil {
			c.buf[(c.head+c.count)%c.cap] = sw.val
			c.count++
			sw.done <- chanWakeup{caseIdx: sw.caseIdx}
		}
		return v, true, false
	}
	if sw := c.popSendWaiterLocked(); sw != nil {
		sw.done <- chanWakeup{caseIdx: sw.caseIdx}
		return sw.val, true, false
	}
	if c.closed {
		return nil, false, true
	}
	return nil, false, false
}

func pruneWaiters(q []*chanWaiter, claimed *atomic.Bool) []*chanWaiter {
	n := 0
	for _, w := range q {
		if w.claimed != claimed {
			q[n] = w
			n++
		}
	}
	for i := n; i < len(q); i++ {
		q[i] = nil
	}
	return q[:n]
}

// ChannelNew 创建一个新的有界（capacity > 0）或无缓冲（capacity == 0）通道并返回句柄 ID。
func ChannelNew(capacity float64) float64 {
	if math.IsNaN(capacity) || math.IsInf(capacity, 0) || capacity < 0 || capacity != math.Trunc(capacity) || capacity > maxChannelCap {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("channelNew: capacity must be a non-negative integer"),
		))
	}
	capInt := int(capacity)
	id := chanNextID.Add(1)
	c := &channel{
		id:  id,
		cap: capInt,
	}
	if capInt > 0 {
		c.buf = make([]any, capInt)
	}
	chanMu.Lock()
	chanTable[id] = c
	chanMu.Unlock()
	return float64(id)
}

// ChannelSend 异步向通道发送一个值。
func ChannelSend(id float64, val any) *tynelrt.Promise {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return tynelrt.PromiseRejected(invalidChannelErr("channelSend"))
	}
	sent, closed := c.trySendLocked(val)
	if closed {
		chanMu.Unlock()
		return tynelrt.PromiseRejected(closedSendErr())
	}
	if sent {
		chanMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	w := &chanWaiter{
		isSend: true,
		val:    val,
		done:   make(chan chanWakeup, 1),
	}
	c.sendq = append(c.sendq, w)
	chanMu.Unlock()

	out := tynelrt.PromiseNew()
	go func() {
		wk := <-w.done
		if wk.sendClosed {
			tynelrt.PromiseReject(out, closedSendErr())
			return
		}
		tynelrt.PromiseResolve(out, nil)
	}()
	return out
}

// ChannelTrySend 非阻塞尝试向通道发送一个值。
func ChannelTrySend(id float64, val any) bool {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		tynelrt.ErrorThrow(invalidChannelErr("channelTrySend"))
	}
	sent, closed := c.trySendLocked(val)
	chanMu.Unlock()
	if closed {
		tynelrt.ErrorThrow(closedSendErr())
	}
	return sent
}

// ChannelRecvRaw 异步从通道接收下一个元素，Promise 落定为 ChannelRecvItem。
func ChannelRecvRaw(id float64) *tynelrt.Promise {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return tynelrt.PromiseRejected(invalidChannelErr("channelRecv"))
	}
	val, ok, closed := c.tryRecvLocked()
	if ok || closed {
		chanMu.Unlock()
		return tynelrt.PromiseResolved(ChannelRecvItem{Ok: ok, Closed: closed, Value: val})
	}
	w := &chanWaiter{
		isSend: false,
		done:   make(chan chanWakeup, 1),
	}
	c.recvq = append(c.recvq, w)
	chanMu.Unlock()

	out := tynelrt.PromiseNew()
	go func() {
		wk := <-w.done
		tynelrt.PromiseResolve(out, ChannelRecvItem{Ok: wk.ok, Closed: wk.closed, Value: wk.val})
	}()
	return out
}

// ChannelTryRecv 非阻塞尝试从通道接收一个元素，返回 (value, ok, closed)。
func ChannelTryRecv(id float64) (any, bool, bool) {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		tynelrt.ErrorThrow(invalidChannelErr("channelTryRecv"))
	}
	val, ok, closed := c.tryRecvLocked()
	chanMu.Unlock()
	return val, ok, closed
}

// ChannelClose 幂等关闭通道，并唤醒全部等待中的发送/接收者。
func ChannelClose(id float64) {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil || c.closed {
		chanMu.Unlock()
		return
	}
	c.closed = true
	for _, rw := range c.recvq {
		if rw.claim() {
			rw.done <- chanWakeup{caseIdx: rw.caseIdx, ok: false, closed: true}
		}
	}
	for _, sw := range c.sendq {
		if sw.claim() {
			sw.done <- chanWakeup{caseIdx: sw.caseIdx, sendClosed: true}
		}
	}
	c.recvq = nil
	c.sendq = nil
	chanMu.Unlock()
}

// ChannelIsClosed 非阻塞查询通道是否已关闭。
func ChannelIsClosed(id float64) bool {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return true
	}
	closed := c.closed
	chanMu.Unlock()
	return closed
}

// ChannelLen 返回通道当前缓冲区中的元素个数。
func ChannelLen(id float64) float64 {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return 0
	}
	n := c.count
	chanMu.Unlock()
	return float64(n)
}

// ChannelCap 返回通道的缓冲区容量。
func ChannelCap(id float64) float64 {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return 0
	}
	n := c.cap
	chanMu.Unlock()
	return float64(n)
}
