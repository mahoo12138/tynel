package async

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestTaskSpawnAwaitAndCancel(t *testing.T) {
	p, sig := TaskSpawnRaw(nil, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return tynelrt.PromiseGo(func() any {
			tynelrt.PromiseAwait(SleepCancellable(20, tok))
			return float64(77)
		})
	})
	if CancelTokenIsCancelled(sig) {
		t.Fatal("新任务取消令牌不应已取消")
	}
	got := tynelrt.PromiseAwait(p)
	if got != float64(77) {
		t.Fatalf("TaskSpawnRaw 返回 %v，期望 77", got)
	}
	if !TaskIsDone(p) {
		t.Fatal("任务完成后 TaskIsDone 应为 true")
	}

	// 取消路径
	p2, sig2 := TaskSpawnRaw(nil, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return SleepCancellable(500, tok)
	})
	CancelSourceCancel(sig2, tynelrt.StringFromUTF8("stop-task"))
	<-p2.Done()
	_, err, settled := p2.Peek()
	if !settled || err == nil || tynelrt.ErrorName(err).ToUTF8() != "AbortError" || tynelrt.ErrorMessage(err).ToUTF8() != "stop-task" {
		t.Fatalf("取消后的任务应以 AbortError(stop-task) 拒绝，实际 settled=%v err=%v", settled, err)
	}
	if !CancelTokenIsCancelled(sig2) {
		t.Fatal("取消后 TaskIsCancelled 应为 true")
	}
}

func TestTaskSpawnParentTokenPropagation(t *testing.T) {
	parent := CancelSourceNew()
	p, sig := TaskSpawnRaw(parent, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return SleepCancellable(500, tok)
	})
	go func() {
		time.Sleep(15 * time.Millisecond)
		CancelSourceCancel(parent, tynelrt.StringFromUTF8("parent-abort"))
	}()
	<-p.Done()
	_, err, _ := p.Peek()
	if err == nil || tynelrt.ErrorMessage(err).ToUTF8() != "parent-abort" {
		t.Fatalf("父令牌取消应传播至子任务，实际 err=%v", err)
	}
	if !CancelTokenIsCancelled(sig) {
		t.Fatal("父令牌取消后子任务令牌应为已取消")
	}
}

func TestTaskGroupBoundedAndFailFast(t *testing.T) {
	// 1. 有界并发
	gid, _ := TaskGroupNew(3, nil)
	var inFlight int32
	var maxInFlight int32
	var doneCount int32

	for i := 0; i < 9; i++ {
		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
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
				atomic.AddInt32(&doneCount, 1)
				return nil
			})
		})
	}
	tynelrt.PromiseAwait(TaskGroupWait(gid))
	if doneCount != 9 {
		t.Fatalf("完成数 %d，期望 9", doneCount)
	}
	if maxInFlight > 3 {
		t.Fatalf("TaskGroup 并发度超限：%d > 3", maxInFlight)
	}

	// 2. fail-fast 取消同组其他子任务
	gid2, sig2 := TaskGroupNew(0, nil)
	var siblingAborted atomic.Bool
	TaskGroupSpawn(gid2, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return tynelrt.PromiseGo(func() any {
			p := SleepCancellable(500, tok)
			<-p.Done()
			_, err, _ := p.Peek()
			if err != nil {
				siblingAborted.Store(true)
			}
			return nil
		})
	})
	TaskGroupSpawn(gid2, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return tynelrt.PromiseGo(func() any {
			time.Sleep(15 * time.Millisecond)
			tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("child-boom")))
			return nil
		})
	})
	w := TaskGroupWait(gid2)
	<-w.Done()
	_, err, _ := w.Peek()
	if err == nil || tynelrt.ErrorMessage(err).ToUTF8() != "child-boom" {
		t.Fatalf("TaskGroupWait 应以首个子任务错误拒绝，实际 err=%v", err)
	}
	if !CancelTokenIsCancelled(sig2) || !siblingAborted.Load() {
		t.Fatalf("fail-fast 未取消同组子任务：cancelled=%v siblingAborted=%v", CancelTokenIsCancelled(sig2), siblingAborted.Load())
	}
}

func TestBufferedChannelSendRecvDrainAndClose(t *testing.T) {
	id := ChannelNew(2)
	if ChannelCap(id) != 2 || ChannelLen(id) != 0 || ChannelIsClosed(id) {
		t.Fatalf("初始通道状态异常：cap=%v len=%v closed=%v", ChannelCap(id), ChannelLen(id), ChannelIsClosed(id))
	}
	if !ChannelTrySend(id, float64(10)) || !ChannelTrySend(id, float64(20)) {
		t.Fatal("缓冲未满时 TrySend 应返回 true")
	}
	if ChannelTrySend(id, float64(30)) {
		t.Fatal("缓冲已满时 TrySend 应返回 false")
	}
	if ChannelLen(id) != 2 {
		t.Fatalf("len=%v，期望 2", ChannelLen(id))
	}
	ChannelClose(id)
	ChannelClose(id)
	if !ChannelIsClosed(id) {
		t.Fatal("关闭后 ChannelIsClosed 应为 true")
	}
	r1 := tynelrt.PromiseAwait(ChannelRecvRaw(id)).(ChannelRecvItem)
	if !r1.Ok || r1.Closed || r1.Value != float64(10) {
		t.Fatalf("r1 不符：%+v", r1)
	}
	v2, ok2, closed2 := ChannelTryRecv(id)
	if !ok2 || closed2 || v2 != float64(20) {
		t.Fatalf("r2 不符：v=%v ok=%v closed=%v", v2, ok2, closed2)
	}
	r3 := tynelrt.PromiseAwait(ChannelRecvRaw(id)).(ChannelRecvItem)
	if r3.Ok || !r3.Closed {
		t.Fatalf("排空后应返回 ok=false closed=true，实际 %+v", r3)
	}
	p := ChannelSend(id, float64(99))
	<-p.Done()
	_, err, settled := p.Peek()
	if !settled || err == nil {
		t.Fatalf("向已关闭通道发送应拒绝，实际 settled=%v err=%v", settled, err)
	}
}

func TestUnbufferedChannelRendezvousAndCloseWakeup(t *testing.T) {
	id := ChannelNew(0)
	if ChannelCap(id) != 0 {
		t.Fatalf("无缓冲通道 cap=%v，期望 0", ChannelCap(id))
	}
	if _, ok, closed := ChannelTryRecv(id); ok || closed {
		t.Fatalf("空未关闭通道 TryRecv 应返回 (false, false)，实际 (%v, %v)", ok, closed)
	}
	sendP := ChannelSend(id, "hello")
	recvP := ChannelRecvRaw(id)
	item := tynelrt.PromiseAwait(recvP).(ChannelRecvItem)
	tynelrt.PromiseAwait(sendP)
	if !item.Ok || item.Closed || item.Value != "hello" {
		t.Fatalf("无缓冲交会结果不符：%+v", item)
	}
	blockedSend := ChannelSend(id, "late")
	go func() {
		time.Sleep(15 * time.Millisecond)
		ChannelClose(id)
	}()
	<-blockedSend.Done()
	_, err, _ := blockedSend.Peek()
	if err == nil {
		t.Fatal("通道关闭后阻塞中的发送应以 Error 拒绝")
	}
}

func TestSelectWaitAndSelectTry(t *testing.T) {
	ch1 := ChannelNew(1)
	ch2 := ChannelNew(0)

	// 1. SelectTry 无就绪分支返回 -1
	gotTry := SelectTry([]float64{
		SelectCaseRecvRaw(ch1, func(any, bool, bool) {}),
		SelectCaseRecvRaw(ch2, func(any, bool, bool) {}),
	})
	if gotTry != -1 {
		t.Fatalf("无就绪分支时 SelectTry 应返回 -1，实际 %v", gotTry)
	}

	// 2. SelectTry 命中就绪发送分支
	sentFlag := false
	gotSend := SelectTry([]float64{
		SelectCaseRecvRaw(ch2, func(any, bool, bool) {}),
		SelectCaseSendRaw(ch1, float64(88), func() { sentFlag = true }),
	})
	if gotSend != 1 || !sentFlag {
		t.Fatalf("SelectTry 应命中下标 1，实际 idx=%v sentFlag=%v", gotSend, sentFlag)
	}

	// 3. SelectWait 命中异步接收分支
	var recvVal any
	go func() {
		time.Sleep(15 * time.Millisecond)
		_ = ChannelSend(ch2, "from-ch2")
	}()
	// 先把 ch1 排空
	_, _, _ = ChannelTryRecv(ch1)
	wIdx := tynelrt.PromiseAwait(SelectWait([]float64{
		SelectCaseRecvRaw(ch1, func(v any, ok, closed bool) { recvVal = v }),
		SelectCaseRecvRaw(ch2, func(v any, ok, closed bool) { recvVal = v }),
		SelectCaseTimeoutRaw(300, func() { recvVal = "timeout" }),
	}))
	if wIdx != float64(1) || recvVal != "from-ch2" {
		t.Fatalf("SelectWait 应命中 ch2(1)，实际 idx=%v val=%v", wIdx, recvVal)
	}

	// 4. SelectWait 超时分支
	timedOut := false
	tIdx := tynelrt.PromiseAwait(SelectWait([]float64{
		SelectCaseRecvRaw(ch1, func(any, bool, bool) {}),
		SelectCaseTimeoutRaw(15, func() { timedOut = true }),
	}))
	if tIdx != float64(1) || !timedOut {
		t.Fatalf("SelectWait 应命中超时分支 1，实际 idx=%v timedOut=%v", tIdx, timedOut)
	}
}

func TestSyncPrimitivesMutexRWMutexWaitGroupOnceSemCond(t *testing.T) {
	// 1. Mutex
	m := MutexNew()
	if !MutexTryLock(m) || MutexTryLock(m) {
		t.Fatal("Mutex TryLock 状态异常")
	}
	MutexUnlock(m)
	var counter int
	var g sync.WaitGroup
	for i := 0; i < 8; i++ {
		g.Add(1)
		go func() {
			defer g.Done()
			for j := 0; j < 25; j++ {
				tynelrt.PromiseAwait(MutexLock(m))
				counter++
				MutexUnlock(m)
			}
		}()
	}
	g.Wait()
	if counter != 200 {
		t.Fatalf("Mutex 计数=%d，期望 200", counter)
	}

	// 2. RWMutex 写者优先
	rw := RWMutexNew()
	if !RWMutexTryRLock(rw) || !RWMutexTryRLock(rw) || RWMutexTryLock(rw) {
		t.Fatal("RWMutex 读锁/写锁互斥异常")
	}
	wLock := RWMutexLock(rw)
	if RWMutexTryRLock(rw) {
		t.Fatal("有等待写者时 TryRLock 应返回 false")
	}
	rWait := RWMutexRLock(rw)
	RWMutexRUnlock(rw)
	RWMutexRUnlock(rw)
	tynelrt.PromiseAwait(wLock)
	RWMutexUnlock(rw)
	tynelrt.PromiseAwait(rWait)
	RWMutexRUnlock(rw)

	// 3. WaitGroup
	wg := WaitGroupNew()
	WaitGroupAdd(wg, 3)
	var done int32
	for i := 0; i < 3; i++ {
		go func() {
			time.Sleep(10 * time.Millisecond)
			atomic.AddInt32(&done, 1)
			WaitGroupDone(wg)
		}()
	}
	tynelrt.PromiseAwait(WaitGroupWait(wg))
	if atomic.LoadInt32(&done) != 3 {
		t.Fatalf("WaitGroup 完成数=%d，期望 3", done)
	}

	// 4. Once
	o := OnceNew()
	var calls int32
	for i := 0; i < 6; i++ {
		g.Add(1)
		go func() {
			defer g.Done()
			OnceDo(o, func() { atomic.AddInt32(&calls, 1) })
		}()
	}
	g.Wait()
	if atomic.LoadInt32(&calls) != 1 || !OnceIsDone(o) {
		t.Fatalf("Once 执行异常：calls=%d done=%v", calls, OnceIsDone(o))
	}

	// 5. Semaphore
	sem := SemaphoreNew(3)
	if !SemaphoreTryAcquire(sem, 2) || SemaphoreAvailable(sem) != 1 || SemaphoreTryAcquire(sem, 2) {
		t.Fatal("Semaphore TryAcquire 状态异常")
	}
	acq := SemaphoreAcquire(sem, 2)
	SemaphoreRelease(sem, 1)
	tynelrt.PromiseAwait(acq)
	if SemaphoreAvailable(sem) != 0 {
		t.Fatalf("Semaphore avail=%v，期望 0", SemaphoreAvailable(sem))
	}
	SemaphoreRelease(sem, 3)

	// 6. Cond
	cm := MutexNew()
	c := CondNew(cm)
	ready := false
	var woken int32
	for i := 0; i < 3; i++ {
		g.Add(1)
		go func() {
			defer g.Done()
			tynelrt.PromiseAwait(MutexLock(cm))
			for !ready {
				tynelrt.PromiseAwait(CondWait(c))
			}
			atomic.AddInt32(&woken, 1)
			MutexUnlock(cm)
		}()
	}
	time.Sleep(15 * time.Millisecond)
	tynelrt.PromiseAwait(MutexLock(cm))
	ready = true
	CondBroadcast(c)
	MutexUnlock(cm)
	g.Wait()
	if atomic.LoadInt32(&woken) != 3 {
		t.Fatalf("CondBroadcast 唤醒数=%d，期望 3", woken)
	}
}

func TestAtomicsIntAndBoolHappensBefore(t *testing.T) {
	ai := AtomicIntNew(10)
	if AtomicIntLoad(ai) != 10 {
		t.Fatalf("初始值=%v，期望 10", AtomicIntLoad(ai))
	}
	if old := AtomicIntSwap(ai, 20); old != 10 || AtomicIntLoad(ai) != 20 {
		t.Fatalf("Swap 异常：old=%v cur=%v", old, AtomicIntLoad(ai))
	}
	if !AtomicIntCompareAndSwap(ai, 20, 30) || AtomicIntCompareAndSwap(ai, 20, 40) {
		t.Fatal("AtomicInt CAS 行为异常")
	}
	var g sync.WaitGroup
	for i := 0; i < 8; i++ {
		g.Add(1)
		go func() {
			defer g.Done()
			for j := 0; j < 50; j++ {
				AtomicIntAdd(ai, 1)
			}
		}()
	}
	g.Wait()
	if got := AtomicIntLoad(ai); got != 430 {
		t.Fatalf("并发 AtomicIntAdd 后值=%v，期望 430", got)
	}
	// 非整数/超范围应抛 RangeError
	err, failed := tynelrt.RunProtected(func() {
		AtomicIntStore(ai, 1.5)
	})
	if !failed || err == nil || tynelrt.ErrorName(err).ToUTF8() != "RangeError" {
		t.Fatalf("非整数 AtomicIntStore 应抛 RangeError，实际 failed=%v err=%v", failed, err)
	}

	// AtomicBool happens-before 验证（race detector 下零竞态）
	ab := AtomicBoolNew(false)
	payload := 0
	go func() {
		payload = 1234
		AtomicBoolStore(ab, true)
	}()
	for !AtomicBoolLoad(ab) {
		time.Sleep(time.Millisecond)
	}
	if payload != 1234 {
		t.Fatalf("happens-before 观测值=%d，期望 1234", payload)
	}
	if !AtomicBoolCompareAndSwap(ab, true, false) || AtomicBoolSwap(ab, true) != false || !AtomicBoolLoad(ab) {
		t.Fatal("AtomicBool CAS/Swap 行为异常")
	}
}

func TestTimerTickerAndRuntimeStats(t *testing.T) {
	// 1. Timer 正常触发 + Reset
	tm := TimerNew(15)
	if fired := tynelrt.PromiseAwait(TimerWait(tm)).(bool); !fired {
		t.Fatal("Timer 到期后应返回 true")
	}
	if wasActive := TimerReset(tm, 200); wasActive {
		t.Fatal("已触发的 Timer 重置前 wasActive 应为 false")
	}
	waitStopped := TimerWait(tm)
	if wasActive := TimerStop(tm); !wasActive {
		t.Fatal("活动中的 Timer 停止时 wasActive 应为 true")
	}
	if fired := tynelrt.PromiseAwait(waitStopped).(bool); fired {
		t.Fatal("被停止的 Timer 等待应返回 false")
	}

	// 2. Ticker 周期触发 + Stop 零泄漏
	tk := TickerNew(10)
	if !tynelrt.PromiseAwait(TickerNext(tk)).(bool) || !tynelrt.PromiseAwait(TickerNext(tk)).(bool) {
		t.Fatal("Ticker 前两次触发应返回 true")
	}
	TickerStop(tk)
	TickerStop(tk) // 幂等
	if tynelrt.PromiseAwait(TickerNext(tk)).(bool) {
		t.Fatal("已停止的 Ticker 调用 TickerNext 应返回 false")
	}

	// 3. RuntimeStatsRaw & RuntimeGC
	RuntimeGC()
	tasks, cpus, gcCount, heapBytes, heapObjs := RuntimeStatsRaw()
	if tasks < 0 || cpus < 1 || gcCount < 1 || heapBytes <= 0 || heapObjs <= 0 {
		t.Fatalf("RuntimeStatsRaw 数值异常：tasks=%v cpus=%v gc=%v bytes=%v objs=%v", tasks, cpus, gcCount, heapBytes, heapObjs)
	}
}

func TestWaitQueueFIFOCompactionAndFilter(t *testing.T) {
	var q waitQueue[int]
	for i := 0; i < 200; i++ {
		q.push(i)
	}
	for i := 0; i < 150; i++ {
		if got := q.pop(); got != i {
			t.Fatalf("pop #%d = %d，期望 %d", i, got, i)
		}
	}
	if q.len() != 50 {
		t.Fatalf("len = %d，期望 50", q.len())
	}
	if q.head >= 32 && q.head*2 >= len(q.items) {
		t.Fatalf("队列未按预期压缩：head=%d len(items)=%d", q.head, len(q.items))
	}
	q.filter(func(v int) bool { return v%2 == 0 })
	if q.len() != 25 {
		t.Fatalf("filter 后 len = %d，期望 25", q.len())
	}
	drained := q.drain()
	if len(drained) != 25 || q.len() != 0 {
		t.Fatalf("drain 结果异常：drained=%d rem=%d", len(drained), q.len())
	}
	for i, v := range drained {
		want := 150 + i*2
		if v != want {
			t.Fatalf("drained[%d] = %d，期望 %d", i, v, want)
		}
	}
}
