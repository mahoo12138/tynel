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

type taskGroupState uint8

const (
	taskGroupOpen taskGroupState = iota
	taskGroupCancelled
	taskGroupWaiting
	taskGroupCompleted
)

type taskGroup struct {
	id       uint64
	sig      *tynelrt.Promise
	sem      chan struct{}
	stopLink chan struct{}

	mu       sync.Mutex
	state    taskGroupState
	firstErr *tynelrt.Error
	waitOut  *tynelrt.Promise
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
	initState := taskGroupOpen
	if CancelTokenIsCancelled(sig) {
		initState = taskGroupCancelled
	}
	g := &taskGroup{
		id:       id,
		sig:      sig,
		sem:      sem,
		stopLink: stopLink,
		state:    initState,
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

// TaskGroupCancel 线性化将任务组转入 Cancelled 状态并触发共享取消信号。
func TaskGroupCancel(id float64, reason tynelrt.String) {
	g := lookupTaskGroup(id)
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.state == taskGroupOpen {
		g.state = taskGroupCancelled
	}
	sig := g.sig
	g.mu.Unlock()
	CancelSourceCancel(sig, reason)
}

// TaskGroupSpawn 在结构化任务组内派发子任务。任一子任务失败后立即触发 fail-fast
// 取消同组取消令牌，并记录首个失败错误；若任务组已进入等待/完成则抛出 Error，
// 若已取消则拒绝启动新子任务。
func TaskGroupSpawn(id float64, invoke func(*tynelrt.Promise) *tynelrt.Promise) {
	g := lookupTaskGroup(id)
	if g == nil {
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("taskGroupSpawn: group already closed")))
	}
	g.mu.Lock()
	if g.state == taskGroupWaiting || g.state == taskGroupCompleted {
		g.mu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("taskGroupSpawn: group already closed")))
	}
	if g.state == taskGroupCancelled || CancelTokenIsCancelled(g.sig) {
		g.state = taskGroupCancelled
		g.mu.Unlock()
		return
	}
	g.wg.Add(1)
	g.mu.Unlock()

	go func() {
		defer g.wg.Done()
		if CancelTokenIsCancelled(g.sig) {
			return
		}
		if g.sem != nil {
			select {
			case <-g.sig.Done():
				return
			case g.sem <- struct{}{}:
				defer func() { <-g.sem }()
			}
			// 取消与信号量同时就绪时，select 可能随机选中信号量分支，此处二次确认取消状态。
			if CancelTokenIsCancelled(g.sig) {
				return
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
	if g.state == taskGroupOpen {
		g.state = taskGroupCancelled
	}
	g.mu.Unlock()
	tynelrt.PromiseReject(g.sig, err)
}

// TaskGroupWait 关闭任务组以拒绝新派发，所有并发调用共享同一个完成 Promise，
// 待全部在途子任务干净收尾后释放句柄并以首个错误（若有）拒绝。
func TaskGroupWait(id float64) *tynelrt.Promise {
	g := lookupTaskGroup(id)
	if g == nil {
		return tynelrt.PromiseResolved(nil)
	}
	g.mu.Lock()
	if g.waitOut != nil {
		out := g.waitOut
		g.mu.Unlock()
		return out
	}
	g.state = taskGroupWaiting
	out := tynelrt.PromiseNew()
	g.waitOut = out
	g.mu.Unlock()

	go func() {
		g.wg.Wait()
		if g.stopLink != nil {
			close(g.stopLink)
		}
		g.mu.Lock()
		g.state = taskGroupCompleted
		firstErr := g.firstErr
		g.mu.Unlock()

		groupMu.Lock()
		delete(groupTable, g.id)
		groupMu.Unlock()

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

// ChannelDestroy 幂等关闭并销毁通道：清空残留缓冲引用、唤醒所有等待者并从全局 chanTable 移除句柄。
func ChannelDestroy(id float64) {
	chanMu.Lock()
	c := lookupChannelLocked(id)
	if c == nil {
		chanMu.Unlock()
		return
	}
	delete(chanTable, c.id)
	c.closed = true
	for i := range c.buf {
		c.buf[i] = nil
	}
	c.buf = nil
	c.head = 0
	c.count = 0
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

const maxSyncPermits = 1 << 30

var (
	syncNextID atomic.Uint64
	syncMu     sync.Mutex

	mutexTable = make(map[uint64]*mutexState)
	rwTable    = make(map[uint64]*rwMutexState)
	wgTable    = make(map[uint64]*waitGroupState)
	onceTable  = make(map[uint64]*onceState)
	semTable   = make(map[uint64]*semaphoreState)
	condTable  = make(map[uint64]*condState)
)

func parseSyncHandleID(id float64) (uint64, bool) {
	if math.IsNaN(id) || math.IsInf(id, 0) || id < 1 || id != math.Trunc(id) {
		return 0, false
	}
	return uint64(id), true
}

func invalidSyncHandleErr(op, kind string) *tynelrt.Error {
	return tynelrt.ErrorNewNamed(
		tynelrt.StringFromUTF8("TypeError"),
		tynelrt.StringFromUTF8(op+": invalid "+kind+" handle"),
	)
}

func resolvePromises(list []*tynelrt.Promise) {
	for _, p := range list {
		tynelrt.PromiseResolve(p, nil)
	}
}

type mutexState struct {
	locked  bool
	waiters []*tynelrt.Promise
}

func (m *mutexState) unlockLocked() *tynelrt.Promise {
	if len(m.waiters) > 0 {
		next := m.waiters[0]
		m.waiters[0] = nil
		m.waiters = m.waiters[1:]
		return next
	}
	m.locked = false
	return nil
}

// MutexNew 创建一个未锁定的异步互斥锁并返回句柄 ID。
func MutexNew() float64 {
	id := syncNextID.Add(1)
	syncMu.Lock()
	mutexTable[id] = &mutexState{}
	syncMu.Unlock()
	return float64(id)
}

// MutexLock 异步获取互斥锁；若当前已被持有则按 FIFO 排队等待。
func MutexLock(id float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("mutexLock", "Mutex"))
	}
	syncMu.Lock()
	m := mutexTable[hid]
	if m == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("mutexLock", "Mutex"))
	}
	if !m.locked {
		m.locked = true
		syncMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	p := tynelrt.PromiseNew()
	m.waiters = append(m.waiters, p)
	syncMu.Unlock()
	return p
}

// MutexTryLock 非阻塞尝试获取互斥锁。
func MutexTryLock(id float64) bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("mutexTryLock", "Mutex"))
	}
	syncMu.Lock()
	m := mutexTable[hid]
	if m == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("mutexTryLock", "Mutex"))
	}
	if !m.locked {
		m.locked = true
		syncMu.Unlock()
		return true
	}
	syncMu.Unlock()
	return false
}

// MutexUnlock 释放互斥锁并唤醒队首等待者；未锁定时抛出受控 Error。
func MutexUnlock(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("mutexUnlock", "Mutex"))
	}
	syncMu.Lock()
	m := mutexTable[hid]
	if m == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("mutexUnlock", "Mutex"))
	}
	if !m.locked {
		syncMu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("mutexUnlock: unlock of unlocked mutex")))
	}
	next := m.unlockLocked()
	syncMu.Unlock()
	if next != nil {
		tynelrt.PromiseResolve(next, nil)
	}
}

type rwMutexState struct {
	readers  int
	writer   bool
	rwaiters []*tynelrt.Promise
	wwaiters []*tynelrt.Promise
}

// RWMutexNew 创建一个新的读写锁并返回句柄 ID。
func RWMutexNew() float64 {
	id := syncNextID.Add(1)
	syncMu.Lock()
	rwTable[id] = &rwMutexState{}
	syncMu.Unlock()
	return float64(id)
}

// RWMutexRLock 异步获取读锁（写者优先避免写饿死）。
func RWMutexRLock(id float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("rwMutexRLock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("rwMutexRLock", "RWMutex"))
	}
	if !rw.writer && len(rw.wwaiters) == 0 {
		rw.readers++
		syncMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	p := tynelrt.PromiseNew()
	rw.rwaiters = append(rw.rwaiters, p)
	syncMu.Unlock()
	return p
}

// RWMutexTryRLock 非阻塞尝试获取读锁。
func RWMutexTryRLock(id float64) bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexTryRLock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexTryRLock", "RWMutex"))
	}
	if !rw.writer && len(rw.wwaiters) == 0 {
		rw.readers++
		syncMu.Unlock()
		return true
	}
	syncMu.Unlock()
	return false
}

// RWMutexRUnlock 释放一个读锁；无活跃读锁时抛出受控 Error。
func RWMutexRUnlock(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexRUnlock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexRUnlock", "RWMutex"))
	}
	if rw.readers <= 0 {
		syncMu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("rwMutexRUnlock: unlock of unlocked RWMutex")))
	}
	rw.readers--
	var wakeWriter *tynelrt.Promise
	if rw.readers == 0 && len(rw.wwaiters) > 0 {
		wakeWriter = rw.wwaiters[0]
		rw.wwaiters[0] = nil
		rw.wwaiters = rw.wwaiters[1:]
		rw.writer = true
	}
	syncMu.Unlock()
	if wakeWriter != nil {
		tynelrt.PromiseResolve(wakeWriter, nil)
	}
}

// RWMutexLock 异步获取独占写锁。
func RWMutexLock(id float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("rwMutexLock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("rwMutexLock", "RWMutex"))
	}
	if !rw.writer && rw.readers == 0 {
		rw.writer = true
		syncMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	p := tynelrt.PromiseNew()
	rw.wwaiters = append(rw.wwaiters, p)
	syncMu.Unlock()
	return p
}

// RWMutexTryLock 非阻塞尝试获取独占写锁。
func RWMutexTryLock(id float64) bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexTryLock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexTryLock", "RWMutex"))
	}
	if !rw.writer && rw.readers == 0 {
		rw.writer = true
		syncMu.Unlock()
		return true
	}
	syncMu.Unlock()
	return false
}

// RWMutexUnlock 释放独占写锁并唤醒等待读者批次或下一个写者；未写锁定时抛出受控 Error。
func RWMutexUnlock(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexUnlock", "RWMutex"))
	}
	syncMu.Lock()
	rw := rwTable[hid]
	if rw == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("rwMutexUnlock", "RWMutex"))
	}
	if !rw.writer {
		syncMu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("rwMutexUnlock: unlock of unlocked RWMutex")))
	}
	rw.writer = false
	var wakeReaders []*tynelrt.Promise
	var wakeWriter *tynelrt.Promise
	if len(rw.rwaiters) > 0 {
		wakeReaders = rw.rwaiters
		rw.rwaiters = nil
		rw.readers = len(wakeReaders)
	} else if len(rw.wwaiters) > 0 {
		wakeWriter = rw.wwaiters[0]
		rw.wwaiters[0] = nil
		rw.wwaiters = rw.wwaiters[1:]
		rw.writer = true
	}
	syncMu.Unlock()
	if len(wakeReaders) > 0 {
		resolvePromises(wakeReaders)
	} else if wakeWriter != nil {
		tynelrt.PromiseResolve(wakeWriter, nil)
	}
}

type waitGroupState struct {
	counter int64
	waiters []*tynelrt.Promise
}

// WaitGroupNew 创建一个计数为 0 的 WaitGroup 并返回句柄 ID。
func WaitGroupNew() float64 {
	id := syncNextID.Add(1)
	syncMu.Lock()
	wgTable[id] = &waitGroupState{}
	syncMu.Unlock()
	return float64(id)
}

// WaitGroupAdd 按整数增量调整 WaitGroup 计数；计数归零时唤醒全部等待者，为负时抛出 RangeError。
func WaitGroupAdd(id, delta float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("waitGroupAdd", "WaitGroup"))
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) || delta != math.Trunc(delta) || math.Abs(delta) > maxSyncPermits {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("waitGroupAdd: delta must be a finite integer"),
		))
	}
	syncMu.Lock()
	wg := wgTable[hid]
	if wg == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("waitGroupAdd", "WaitGroup"))
	}
	next := wg.counter + int64(delta)
	if next < 0 {
		syncMu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("waitGroupAdd: negative WaitGroup counter"),
		))
	}
	wg.counter = next
	var wake []*tynelrt.Promise
	if wg.counter == 0 && len(wg.waiters) > 0 {
		wake = wg.waiters
		wg.waiters = nil
	}
	syncMu.Unlock()
	resolvePromises(wake)
}

// WaitGroupDone 将 WaitGroup 计数减 1。
func WaitGroupDone(id float64) {
	WaitGroupAdd(id, -1)
}

// WaitGroupWait 异步等待 WaitGroup 计数归零。
func WaitGroupWait(id float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("waitGroupWait", "WaitGroup"))
	}
	syncMu.Lock()
	wg := wgTable[hid]
	if wg == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("waitGroupWait", "WaitGroup"))
	}
	if wg.counter == 0 {
		syncMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	p := tynelrt.PromiseNew()
	wg.waiters = append(wg.waiters, p)
	syncMu.Unlock()
	return p
}

type onceState struct {
	mu   sync.Mutex
	done atomic.Bool
}

// OnceNew 创建一个新的单次执行控制对象并返回句柄 ID。
func OnceNew() float64 {
	id := syncNextID.Add(1)
	syncMu.Lock()
	onceTable[id] = &onceState{}
	syncMu.Unlock()
	return float64(id)
}

// OnceDo 保证回调 fn 在整个生命周期内最多执行一次。
func OnceDo(id float64, fn func()) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("onceDo", "Once"))
	}
	syncMu.Lock()
	o := onceTable[hid]
	syncMu.Unlock()
	if o == nil {
		tynelrt.ErrorThrow(invalidSyncHandleErr("onceDo", "Once"))
	}
	if o.done.Load() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.done.Load() {
		defer o.done.Store(true)
		if fn != nil {
			fn()
		}
	}
}

// OnceIsDone 查询 Once 是否已经执行完成。
func OnceIsDone(id float64) bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("onceIsDone", "Once"))
	}
	syncMu.Lock()
	o := onceTable[hid]
	syncMu.Unlock()
	if o == nil {
		tynelrt.ErrorThrow(invalidSyncHandleErr("onceIsDone", "Once"))
	}
	return o.done.Load()
}

type semWaiter struct {
	n int64
	p *tynelrt.Promise
}

type semaphoreState struct {
	max     int64
	avail   int64
	waiters []semWaiter
}

func validatePositivePermits(n float64, op string) (int64, *tynelrt.Error) {
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 1 || n != math.Trunc(n) || n > maxSyncPermits {
		return 0, tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8(op+": permits must be a positive integer"),
		)
	}
	return int64(n), nil
}

// SemaphoreNew 创建一个带容量上限的加权计数信号量并返回句柄 ID。
func SemaphoreNew(permits float64) float64 {
	if math.IsNaN(permits) || math.IsInf(permits, 0) || permits < 0 || permits != math.Trunc(permits) || permits > maxSyncPermits {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("semaphoreNew: permits must be a non-negative integer"),
		))
	}
	capInt := int64(permits)
	id := syncNextID.Add(1)
	syncMu.Lock()
	semTable[id] = &semaphoreState{max: capInt, avail: capInt}
	syncMu.Unlock()
	return float64(id)
}

// SemaphoreAcquire 异步获取 n 个许可；按 FIFO 排队避免大请求饿死。
func SemaphoreAcquire(id, n float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("semaphoreAcquire", "Semaphore"))
	}
	want, err := validatePositivePermits(n, "semaphoreAcquire")
	if err != nil {
		return tynelrt.PromiseRejected(err)
	}
	syncMu.Lock()
	s := semTable[hid]
	if s == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("semaphoreAcquire", "Semaphore"))
	}
	if want > s.max {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("semaphoreAcquire: requested permits exceed capacity"),
		))
	}
	if len(s.waiters) == 0 && s.avail >= want {
		s.avail -= want
		syncMu.Unlock()
		return tynelrt.PromiseResolved(nil)
	}
	p := tynelrt.PromiseNew()
	s.waiters = append(s.waiters, semWaiter{n: want, p: p})
	syncMu.Unlock()
	return p
}

// SemaphoreTryAcquire 非阻塞尝试获取 n 个许可。
func SemaphoreTryAcquire(id, n float64) bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreTryAcquire", "Semaphore"))
	}
	want, err := validatePositivePermits(n, "semaphoreTryAcquire")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	syncMu.Lock()
	s := semTable[hid]
	if s == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreTryAcquire", "Semaphore"))
	}
	if len(s.waiters) == 0 && s.avail >= want {
		s.avail -= want
		syncMu.Unlock()
		return true
	}
	syncMu.Unlock()
	return false
}

// SemaphoreRelease 归还 n 个许可并按 FIFO 唤醒可满足的等待者；超出容量时抛出 RangeError。
func SemaphoreRelease(id, n float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreRelease", "Semaphore"))
	}
	rel, err := validatePositivePermits(n, "semaphoreRelease")
	if err != nil {
		tynelrt.ErrorThrow(err)
	}
	syncMu.Lock()
	s := semTable[hid]
	if s == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreRelease", "Semaphore"))
	}
	if s.avail+rel > s.max {
		syncMu.Unlock()
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8("semaphoreRelease: release exceeds semaphore capacity"),
		))
	}
	s.avail += rel
	var wake []*tynelrt.Promise
	for len(s.waiters) > 0 && s.avail >= s.waiters[0].n {
		w := s.waiters[0]
		s.waiters[0] = semWaiter{}
		s.waiters = s.waiters[1:]
		s.avail -= w.n
		wake = append(wake, w.p)
	}
	syncMu.Unlock()
	resolvePromises(wake)
}

// SemaphoreAvailable 返回信号量当前可用许可数。
func SemaphoreAvailable(id float64) float64 {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreAvailable", "Semaphore"))
	}
	syncMu.Lock()
	s := semTable[hid]
	if s == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("semaphoreAvailable", "Semaphore"))
	}
	avail := s.avail
	syncMu.Unlock()
	return float64(avail)
}

type condState struct {
	mutexID uint64
	waiters []*tynelrt.Promise
}

// CondNew 创建绑定到指定 Mutex 的条件变量并返回句柄 ID。
func CondNew(mutexID float64) float64 {
	mid, ok := parseSyncHandleID(mutexID)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("condNew", "Mutex"))
	}
	syncMu.Lock()
	if mutexTable[mid] == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("condNew", "Mutex"))
	}
	id := syncNextID.Add(1)
	condTable[id] = &condState{mutexID: mid}
	syncMu.Unlock()
	return float64(id)
}

// CondWait 原子释放关联 Mutex 并挂起等待通知；被唤醒且重新持有 Mutex 后落定。
func CondWait(id float64) *tynelrt.Promise {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return tynelrt.PromiseRejected(invalidSyncHandleErr("condWait", "Cond"))
	}
	syncMu.Lock()
	c := condTable[hid]
	if c == nil {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(invalidSyncHandleErr("condWait", "Cond"))
	}
	m := mutexTable[c.mutexID]
	if m == nil || !m.locked {
		syncMu.Unlock()
		return tynelrt.PromiseRejected(tynelrt.ErrorNew(tynelrt.StringFromUTF8("condWait: associated mutex is not locked")))
	}
	p := tynelrt.PromiseNew()
	c.waiters = append(c.waiters, p)
	nextLockOwner := m.unlockLocked()
	syncMu.Unlock()
	if nextLockOwner != nil {
		tynelrt.PromiseResolve(nextLockOwner, nil)
	}
	return p
}

// CondSignal 唤醒队首一个等待者，待其重新获取关联 Mutex 后恢复执行。
func CondSignal(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("condSignal", "Cond"))
	}
	syncMu.Lock()
	c := condTable[hid]
	if c == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("condSignal", "Cond"))
	}
	if len(c.waiters) == 0 {
		syncMu.Unlock()
		return
	}
	w := c.waiters[0]
	c.waiters[0] = nil
	c.waiters = c.waiters[1:]
	m := mutexTable[c.mutexID]
	var immediate *tynelrt.Promise
	if m != nil && !m.locked {
		m.locked = true
		immediate = w
	} else if m != nil {
		m.waiters = append(m.waiters, w)
	}
	syncMu.Unlock()
	if immediate != nil {
		tynelrt.PromiseResolve(immediate, nil)
	}
}

// CondBroadcast 唤醒全部等待者，使其按序重新获取关联 Mutex 后恢复执行。
func CondBroadcast(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr("condBroadcast", "Cond"))
	}
	syncMu.Lock()
	c := condTable[hid]
	if c == nil {
		syncMu.Unlock()
		tynelrt.ErrorThrow(invalidSyncHandleErr("condBroadcast", "Cond"))
	}
	if len(c.waiters) == 0 {
		syncMu.Unlock()
		return
	}
	all := c.waiters
	c.waiters = nil
	m := mutexTable[c.mutexID]
	var immediate *tynelrt.Promise
	for _, w := range all {
		if m != nil && !m.locked {
			m.locked = true
			immediate = w
		} else if m != nil {
			m.waiters = append(m.waiters, w)
		}
	}
	syncMu.Unlock()
	if immediate != nil {
		tynelrt.PromiseResolve(immediate, nil)
	}
}

const maxSafeAtomicInt = 9007199254740991 // 2^53 - 1

var (
	atomicIntTable  = make(map[uint64]*atomic.Int64)
	atomicBoolTable = make(map[uint64]*atomic.Bool)
)

func validateSafeAtomicInt(v float64, op string) int64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || math.Abs(v) > maxSafeAtomicInt {
		tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
			tynelrt.StringFromUTF8("RangeError"),
			tynelrt.StringFromUTF8(op+": value must be a finite safe integer"),
		))
	}
	return int64(v)
}

func lookupAtomicInt(id float64, op string) *atomic.Int64 {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr(op, "AtomicInt"))
	}
	syncMu.Lock()
	a := atomicIntTable[hid]
	syncMu.Unlock()
	if a == nil {
		tynelrt.ErrorThrow(invalidSyncHandleErr(op, "AtomicInt"))
	}
	return a
}

func lookupAtomicBool(id float64, op string) *atomic.Bool {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		tynelrt.ErrorThrow(invalidSyncHandleErr(op, "AtomicBool"))
	}
	syncMu.Lock()
	a := atomicBoolTable[hid]
	syncMu.Unlock()
	if a == nil {
		tynelrt.ErrorThrow(invalidSyncHandleErr(op, "AtomicBool"))
	}
	return a
}

// AtomicIntNew 创建一个顺序一致的安全整数原子变量并返回句柄 ID。
func AtomicIntNew(initial float64) float64 {
	initVal := validateSafeAtomicInt(initial, "atomicIntNew")
	id := syncNextID.Add(1)
	a := &atomic.Int64{}
	a.Store(initVal)
	syncMu.Lock()
	atomicIntTable[id] = a
	syncMu.Unlock()
	return float64(id)
}

// AtomicIntLoad 顺序一致地读取 AtomicInt 当前值。
func AtomicIntLoad(id float64) float64 {
	return float64(lookupAtomicInt(id, "atomicIntLoad").Load())
}

// AtomicIntStore 顺序一致地写入 AtomicInt 新值。
func AtomicIntStore(id, value float64) {
	v := validateSafeAtomicInt(value, "atomicIntStore")
	lookupAtomicInt(id, "atomicIntStore").Store(v)
}

// AtomicIntAdd 无锁 CAS 原子增减并返回新值；若结果超出安全整数范围则不修改并抛出 RangeError。
func AtomicIntAdd(id, delta float64) float64 {
	d := validateSafeAtomicInt(delta, "atomicIntAdd")
	a := lookupAtomicInt(id, "atomicIntAdd")
	for {
		cur := a.Load()
		next := cur + d
		if next > maxSafeAtomicInt || next < -maxSafeAtomicInt {
			tynelrt.ErrorThrow(tynelrt.ErrorNewNamed(
				tynelrt.StringFromUTF8("RangeError"),
				tynelrt.StringFromUTF8("atomicIntAdd: result exceeds safe integer range"),
			))
		}
		if a.CompareAndSwap(cur, next) {
			return float64(next)
		}
	}
}

// AtomicIntSwap 顺序一致地将 AtomicInt 替换为 newVal 并返回旧值。
func AtomicIntSwap(id, newVal float64) float64 {
	v := validateSafeAtomicInt(newVal, "atomicIntSwap")
	return float64(lookupAtomicInt(id, "atomicIntSwap").Swap(v))
}

// AtomicIntCompareAndSwap 顺序一致地比较并交换 AtomicInt，成功返回 true。
func AtomicIntCompareAndSwap(id, oldVal, newVal float64) bool {
	ov := validateSafeAtomicInt(oldVal, "atomicIntCompareAndSwap")
	nv := validateSafeAtomicInt(newVal, "atomicIntCompareAndSwap")
	return lookupAtomicInt(id, "atomicIntCompareAndSwap").CompareAndSwap(ov, nv)
}

// AtomicBoolNew 创建一个顺序一致的布尔原子变量并返回句柄 ID。
func AtomicBoolNew(initial bool) float64 {
	id := syncNextID.Add(1)
	a := &atomic.Bool{}
	a.Store(initial)
	syncMu.Lock()
	atomicBoolTable[id] = a
	syncMu.Unlock()
	return float64(id)
}

// AtomicBoolLoad 顺序一致地读取 AtomicBool 当前值。
func AtomicBoolLoad(id float64) bool {
	return lookupAtomicBool(id, "atomicBoolLoad").Load()
}

// AtomicBoolStore 顺序一致地写入 AtomicBool 新值。
func AtomicBoolStore(id float64, value bool) {
	lookupAtomicBool(id, "atomicBoolStore").Store(value)
}

// AtomicBoolSwap 顺序一致地将 AtomicBool 替换为 newVal 并返回旧值。
func AtomicBoolSwap(id float64, newVal bool) bool {
	return lookupAtomicBool(id, "atomicBoolSwap").Swap(newVal)
}

// AtomicBoolCompareAndSwap 顺序一致地比较并交换 AtomicBool，成功返回 true。
func AtomicBoolCompareAndSwap(id float64, oldVal, newVal bool) bool {
	return lookupAtomicBool(id, "atomicBoolCompareAndSwap").CompareAndSwap(oldVal, newVal)
}

func rejectPromises(list []*tynelrt.Promise, err *tynelrt.Error) {
	for _, p := range list {
		tynelrt.PromiseReject(p, err)
	}
}

func destroyedHandleErr(op, kind string) *tynelrt.Error {
	return tynelrt.ErrorNew(tynelrt.StringFromUTF8(op + ": " + kind + " handle destroyed"))
}

// MutexDestroy 幂等销毁互斥锁句柄并拒绝队列中的等待者。
func MutexDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	m := mutexTable[hid]
	delete(mutexTable, hid)
	var waiters []*tynelrt.Promise
	if m != nil {
		waiters = m.waiters
		m.waiters = nil
		m.locked = false
	}
	syncMu.Unlock()
	if len(waiters) > 0 {
		rejectPromises(waiters, destroyedHandleErr("mutexDestroy", "Mutex"))
	}
}

// RWMutexDestroy 幂等销毁读写锁句柄并拒绝队列中的读写等待者。
func RWMutexDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	rw := rwTable[hid]
	delete(rwTable, hid)
	var rwaiters, wwaiters []*tynelrt.Promise
	if rw != nil {
		rwaiters = rw.rwaiters
		wwaiters = rw.wwaiters
		rw.rwaiters = nil
		rw.wwaiters = nil
		rw.readers = 0
		rw.writer = false
	}
	syncMu.Unlock()
	if len(rwaiters) > 0 || len(wwaiters) > 0 {
		err := destroyedHandleErr("rwMutexDestroy", "RWMutex")
		rejectPromises(rwaiters, err)
		rejectPromises(wwaiters, err)
	}
}

// WaitGroupDestroy 幂等销毁 WaitGroup 句柄并拒绝等待者。
func WaitGroupDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	wg := wgTable[hid]
	delete(wgTable, hid)
	var waiters []*tynelrt.Promise
	if wg != nil {
		waiters = wg.waiters
		wg.waiters = nil
	}
	syncMu.Unlock()
	if len(waiters) > 0 {
		rejectPromises(waiters, destroyedHandleErr("waitGroupDestroy", "WaitGroup"))
	}
}

// OnceDestroy 幂等销毁 Once 句柄。
func OnceDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	delete(onceTable, hid)
	syncMu.Unlock()
}

// SemaphoreDestroy 幂等销毁信号量句柄并拒绝队列中的等待者。
func SemaphoreDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	s := semTable[hid]
	delete(semTable, hid)
	var waiters []semWaiter
	if s != nil {
		waiters = s.waiters
		s.waiters = nil
	}
	syncMu.Unlock()
	if len(waiters) > 0 {
		err := destroyedHandleErr("semaphoreDestroy", "Semaphore")
		for _, w := range waiters {
			tynelrt.PromiseReject(w.p, err)
		}
	}
}

// CondDestroy 幂等销毁条件变量句柄并拒绝等待者。
func CondDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	c := condTable[hid]
	delete(condTable, hid)
	var waiters []*tynelrt.Promise
	if c != nil {
		waiters = c.waiters
		c.waiters = nil
	}
	syncMu.Unlock()
	if len(waiters) > 0 {
		rejectPromises(waiters, destroyedHandleErr("condDestroy", "Cond"))
	}
}

// AtomicIntDestroy 幂等销毁 AtomicInt 句柄。
func AtomicIntDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	delete(atomicIntTable, hid)
	syncMu.Unlock()
}

// AtomicBoolDestroy 幂等销毁 AtomicBool 句柄。
func AtomicBoolDestroy(id float64) {
	hid, ok := parseSyncHandleID(id)
	if !ok {
		return
	}
	syncMu.Lock()
	delete(atomicBoolTable, hid)
	syncMu.Unlock()
}
