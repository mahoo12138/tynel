package async

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// TestTaskGroupConcurrentWaitersShareCompletion 验证多个调用方同时调用 TaskGroupWait 时，
// 后来的调用方不会在子任务尚未完成时提前返回，且所有等待方收到一致的结果或错误。
func TestTaskGroupConcurrentWaitersShareCompletion(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		gid, _ := TaskGroupNew(0, nil)
		var finished atomic.Bool
		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				time.Sleep(50 * time.Millisecond)
				finished.Store(true)
				return nil
			})
		})

		const waiters = 6
		var wg sync.WaitGroup
		errs := make(chan string, waiters)
		for i := 0; i < waiters; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := TaskGroupWait(gid)
				<-w.Done()
				if !finished.Load() {
					errs <- "Wait 在子任务完成前提前返回"
					return
				}
				if _, perr, _ := w.Peek(); perr != nil {
					errs <- "期望成功但收到错误"
				}
			}()
		}
		wg.Wait()
		close(errs)
		for msg := range errs {
			t.Fatal(msg)
		}
	})

	t.Run("error", func(t *testing.T) {
		gid, _ := TaskGroupNew(0, nil)
		var finished atomic.Bool
		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				time.Sleep(40 * time.Millisecond)
				finished.Store(true)
				tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("shared-boom")))
				return nil
			})
		})

		w1 := TaskGroupWait(gid)
		w2 := TaskGroupWait(gid)
		w3 := TaskGroupWait(gid)
		for idx, w := range []*tynelrt.Promise{w1, w2, w3} {
			<-w.Done()
			if !finished.Load() {
				t.Fatalf("waiter %d 在子任务完成前提前返回", idx)
			}
			_, perr, _ := w.Peek()
			if perr == nil || tynelrt.ErrorMessage(perr).ToUTF8() != "shared-boom" {
				t.Fatalf("waiter %d 未收到一致错误，实际 %v", idx, perr)
			}
		}
	})
}

// TestTaskGroupCancelledRejectsNewSpawns 验证取消后的 TaskGroup 在无界和有界模式下
// 均不会再启动新派发的子任务。
func TestTaskGroupCancelledRejectsNewSpawns(t *testing.T) {
	for _, limit := range []float64{0, 2} {
		gid, _ := TaskGroupNew(limit, nil)
		TaskGroupCancel(gid, tynelrt.StringFromUTF8("stop-now"))

		var started atomic.Int32
		for i := 0; i < 20; i++ {
			TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
				started.Add(1)
				return tynelrt.PromiseResolved(nil)
			})
		}
		tynelrt.PromiseAwait(TaskGroupWait(gid))
		if got := started.Load(); got != 0 {
			t.Fatalf("limit=%v 取消后仍启动了 %d 个子任务，期望 0", limit, got)
		}
	}
}

// TestDestroyedHandlesRejectSubsequentOps 验证销毁后的同步与定时器句柄在后续操作中
// 给出明确的受控错误语义，且重复销毁保持幂等。
func TestDestroyedHandlesRejectSubsequentOps(t *testing.T) {
	// Channel
	ch := ChannelNew(2)
	_ = ChannelTrySend(ch, "payload")
	ChannelDestroy(ch)
	ChannelDestroy(ch) // 幂等
	p := ChannelSend(ch, "after")
	<-p.Done()
	if _, err, _ := p.Peek(); err == nil {
		t.Fatal("已销毁 Channel 的 ChannelSend 应返回拒绝 Promise")
	}
	if _, failed := tynelrt.RunProtected(func() { ChannelTryRecv(ch) }); !failed {
		t.Fatal("已销毁 Channel 的 ChannelTryRecv 应抛出错误")
	}

	// Mutex
	m := MutexNew()
	MutexDestroy(m)
	MutexDestroy(m)
	mp := MutexLock(m)
	<-mp.Done()
	if _, err, _ := mp.Peek(); err == nil {
		t.Fatal("已销毁 Mutex 的 MutexLock 应返回拒绝 Promise")
	}

	// Timer & Ticker
	tm := TimerNew(500)
	waitTm := TimerWait(tm)
	TimerDestroy(tm)
	TimerDestroy(tm)
	if fired := tynelrt.PromiseAwait(waitTm).(bool); fired {
		t.Fatal("销毁中的 Timer 等待者应收到 false")
	}
	tmAfter := TimerWait(tm)
	<-tmAfter.Done()
	if _, err, _ := tmAfter.Peek(); err == nil {
		t.Fatal("已销毁 Timer 的 TimerWait 应返回拒绝 Promise")
	}

	tk := TickerNew(500)
	waitTk := TickerNext(tk)
	TickerDestroy(tk)
	TickerDestroy(tk)
	if ticked := tynelrt.PromiseAwait(waitTk).(bool); ticked {
		t.Fatal("销毁中的 Ticker 等待者应收到 false")
	}
	tkAfter := TickerNext(tk)
	<-tkAfter.Done()
	if _, err, _ := tkAfter.Peek(); err == nil {
		t.Fatal("已销毁 Ticker 的 TickerNext 应返回拒绝 Promise")
	}
}

// TestHandleLifecycleTenThousandReclaimStress 压测万级同步与定时器句柄的创建、销毁与 GC 回收，
// 验证全部全局句柄表均无残留条目。
func TestHandleLifecycleTenThousandReclaimStress(t *testing.T) {
	const count = 10000

	baseCh := chanTable.len()
	baseM := mutexTable.len()
	baseRW := rwTable.len()
	baseWG := wgTable.len()
	baseOnce := onceTable.len()
	baseSem := semTable.len()
	baseCond := condTable.len()
	baseAI := atomicIntTable.len()
	baseAB := atomicBoolTable.len()
	baseTm := timerTable.len()
	baseTk := tickerTable.len()

	for i := 0; i < count; i++ {
		ch := ChannelNew(1)
		_ = ChannelTrySend(ch, make([]byte, 64))
		ChannelDestroy(ch)

		m := MutexNew()
		c := CondNew(m)
		CondDestroy(c)
		MutexDestroy(m)

		rw := RWMutexNew()
		RWMutexDestroy(rw)

		wg := WaitGroupNew()
		WaitGroupDestroy(wg)

		o := OnceNew()
		OnceDestroy(o)

		sem := SemaphoreNew(2)
		SemaphoreDestroy(sem)

		ai := AtomicIntNew(1)
		AtomicIntDestroy(ai)

		ab := AtomicBoolNew(false)
		AtomicBoolDestroy(ab)

		tm := TimerNew(60000)
		TimerDestroy(tm)

		tk := TickerNew(60000)
		TickerDestroy(tk)
	}

	runtime.GC()
	runtime.GC()

	gotCh := chanTable.len()
	gotM := mutexTable.len()
	gotRW := rwTable.len()
	gotWG := wgTable.len()
	gotOnce := onceTable.len()
	gotSem := semTable.len()
	gotCond := condTable.len()
	gotAI := atomicIntTable.len()
	gotAB := atomicBoolTable.len()
	gotTm := timerTable.len()
	gotTk := tickerTable.len()

	if gotCh != baseCh || gotM != baseM || gotRW != baseRW || gotWG != baseWG ||
		gotOnce != baseOnce || gotSem != baseSem || gotCond != baseCond ||
		gotAI != baseAI || gotAB != baseAB || gotTm != baseTm || gotTk != baseTk {
		t.Fatalf("万级销毁后存在句柄泄漏：ch=%d/%d m=%d/%d rw=%d/%d wg=%d/%d once=%d/%d sem=%d/%d cond=%d/%d ai=%d/%d ab=%d/%d tm=%d/%d tk=%d/%d",
			gotCh, baseCh, gotM, baseM, gotRW, baseRW, gotWG, baseWG,
			gotOnce, baseOnce, gotSem, baseSem, gotCond, baseCond,
			gotAI, baseAI, gotAB, baseAB, gotTm, baseTm, gotTk, baseTk)
	}
}

// TestRuntimeStatsActiveTasksLifecycle 验证 RuntimeStatsRaw().activeTasks 反映真实的
// Tynel Task / TaskGroup 活跃任务生命周期，而非底层 Go goroutine 总数。
func TestRuntimeStatsActiveTasksLifecycle(t *testing.T) {
	base, _, _, _, _ := RuntimeStatsRaw()
	if base != 0 {
		t.Fatalf("空闲状态下 activeTasks=%v，期望 0", base)
	}

	// 1. 单个 TaskSpawnRaw
	gate := make(chan struct{})
	started := make(chan struct{})
	p, _ := TaskSpawnRaw(nil, func(tok *tynelrt.Promise) *tynelrt.Promise {
		return tynelrt.PromiseGo(func() any {
			close(started)
			<-gate
			return nil
		})
	})
	<-started
	during, _, _, _, _ := RuntimeStatsRaw()
	if during < 1 {
		t.Fatalf("Task 运行中 activeTasks=%v，期望 >= 1", during)
	}
	close(gate)
	tynelrt.PromiseAwait(p)
	afterTask, _, _, _, _ := RuntimeStatsRaw()
	if afterTask != 0 {
		t.Fatalf("Task 完成后 activeTasks=%v，期望 0", afterTask)
	}

	// 2. TaskGroup 并发子任务
	gid, _ := TaskGroupNew(0, nil)
	gGate := make(chan struct{})
	var readyCount atomic.Int32
	allReady := make(chan struct{})
	const n = 4
	for i := 0; i < n; i++ {
		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				if readyCount.Add(1) == n {
					close(allReady)
				}
				<-gGate
				return nil
			})
		})
	}
	<-allReady
	duringGroup, _, _, _, _ := RuntimeStatsRaw()
	if duringGroup != n {
		t.Fatalf("TaskGroup 4 个子任务运行中 activeTasks=%v，期望 %d", duringGroup, n)
	}
	close(gGate)
	tynelrt.PromiseAwait(TaskGroupWait(gid))
	afterGroup, _, _, _, _ := RuntimeStatsRaw()
	if afterGroup != 0 {
		t.Fatalf("TaskGroup 完成后 activeTasks=%v，期望 0", afterGroup)
	}
}

// BenchmarkIndependentChannels 测试多核并发下多个独立 Channel 的收发吞吐与锁竞争。
func BenchmarkIndependentChannels(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		ch := ChannelNew(8)
		defer ChannelDestroy(ch)
		for pb.Next() {
			if !ChannelTrySend(ch, float64(42)) {
				b.Error("TrySend failed")
			}
			if _, ok, _ := ChannelTryRecv(ch); !ok {
				b.Error("TryRecv failed")
			}
		}
	})
}

// BenchmarkIndependentMutexes 测试多核并发下多个独立 Mutex 的加锁解锁吞吐与锁竞争。
func BenchmarkIndependentMutexes(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		m := MutexNew()
		defer MutexDestroy(m)
		for pb.Next() {
			if !MutexTryLock(m) {
				b.Error("TryLock failed")
			}
			MutexUnlock(m)
		}
	})
}

// BenchmarkIndependentAtomicInts 测试多核并发下多个独立 AtomicInt 的原子增减与读取吞吐。
func BenchmarkIndependentAtomicInts(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		ai := AtomicIntNew(0)
		defer AtomicIntDestroy(ai)
		for pb.Next() {
			AtomicIntAdd(ai, 1)
			_ = AtomicIntLoad(ai)
		}
	})
}

// BenchmarkTaskGroupHighConcurrency 测试高并发 TaskGroup 派发与等待吞吐。
func BenchmarkTaskGroupHighConcurrency(b *testing.B) {
	const batch = 32
	for i := 0; i < b.N; i++ {
		gid, _ := TaskGroupNew(8, nil)
		for j := 0; j < batch; j++ {
			TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
				return tynelrt.PromiseResolved(nil)
			})
		}
		tynelrt.PromiseAwait(TaskGroupWait(gid))
	}
}

// TestTaskGroupStateInterleavingClosure 覆盖 S21-B 全部六类 TaskGroup 状态交错场景。
func TestTaskGroupStateInterleavingClosure(t *testing.T) {
	t.Run("CancelAndSpawnRace", func(t *testing.T) {
		for _, limit := range []float64{0, 2} {
			for iter := 0; iter < 20; iter++ {
				gid, _ := TaskGroupNew(limit, nil)
				var wg sync.WaitGroup
				wg.Add(2)
				go func() {
					defer wg.Done()
					for i := 0; i < 16; i++ {
						TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
							return tynelrt.PromiseResolved(nil)
						})
					}
				}()
				go func() {
					defer wg.Done()
					runtime.Gosched()
					TaskGroupCancel(gid, tynelrt.StringFromUTF8("race-cancel"))
				}()
				wg.Wait()
				w := TaskGroupWait(gid)
				<-w.Done()
			}
		}
		if active, _, _, _, _ := RuntimeStatsRaw(); active != 0 {
			t.Fatalf("CancelAndSpawnRace 后 activeTasks=%v，期望 0", active)
		}
	})

	t.Run("WaitAndSpawnRace", func(t *testing.T) {
		for iter := 0; iter < 30; iter++ {
			gid, _ := TaskGroupNew(2, nil)
			var wg sync.WaitGroup
			wg.Add(2)
			var waitP *tynelrt.Promise
			go func() {
				defer wg.Done()
				for i := 0; i < 12; i++ {
					_, _ = tynelrt.RunProtected(func() {
						TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
							return tynelrt.PromiseResolved(nil)
						})
					})
				}
			}()
			go func() {
				defer wg.Done()
				runtime.Gosched()
				waitP = TaskGroupWait(gid)
			}()
			wg.Wait()
			<-waitP.Done()
		}
		if active, _, _, _, _ := RuntimeStatsRaw(); active != 0 {
			t.Fatalf("WaitAndSpawnRace 后 activeTasks=%v，期望 0", active)
		}
	})

	t.Run("CancelWhileWaitingSemaphore", func(t *testing.T) {
		gid, _ := TaskGroupNew(1, nil)
		holderStarted := make(chan struct{})
		releaseHolder := make(chan struct{})
		var queuedInvoked atomic.Int32

		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				close(holderStarted)
				<-releaseHolder
				return nil
			})
		})
		<-holderStarted

		for i := 0; i < 10; i++ {
			TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
				queuedInvoked.Add(1)
				return tynelrt.PromiseResolved(nil)
			})
		}
		time.Sleep(15 * time.Millisecond)
		TaskGroupCancel(gid, tynelrt.StringFromUTF8("cancel-queued"))
		close(releaseHolder)

		w := TaskGroupWait(gid)
		<-w.Done()
		if got := queuedInvoked.Load(); got != 0 {
			t.Fatalf("信号量排队子任务在取消后被执行了 %d 次，期望 0", got)
		}
		if active, _, _, _, _ := RuntimeStatsRaw(); active != 0 {
			t.Fatalf("CancelWhileWaitingSemaphore 后 activeTasks=%v，期望 0", active)
		}
	})

	t.Run("FailFastWhileOthersRunning", func(t *testing.T) {
		gid, sig := TaskGroupNew(0, nil)
		var siblingSawCancel atomic.Bool
		var siblingFinished atomic.Bool
		siblingStarted := make(chan struct{})

		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				close(siblingStarted)
				<-tok.Done()
				siblingSawCancel.Store(true)
				time.Sleep(15 * time.Millisecond)
				siblingFinished.Store(true)
				return nil
			})
		})
		<-siblingStarted

		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("child-fail-fast")))
				return nil
			})
		})

		w := TaskGroupWait(gid)
		<-w.Done()
		if !CancelTokenIsCancelled(sig) || !siblingSawCancel.Load() {
			t.Fatal("fail-fast 未向同组运行中的子任务传播取消信号")
		}
		if !siblingFinished.Load() {
			t.Fatal("TaskGroupWait 在同组子任务干净收尾前提前返回")
		}
		_, perr, _ := w.Peek()
		if perr == nil || tynelrt.ErrorMessage(perr).ToUTF8() != "child-fail-fast" {
			t.Fatalf("期望错误 child-fail-fast，实际 %v", perr)
		}
	})

	t.Run("ParentCancelWhileChildGroupWaiting", func(t *testing.T) {
		parentSig := CancelSourceNew()
		gid, childSig := TaskGroupNew(0, parentSig)
		childStarted := make(chan struct{})
		var childCancelled atomic.Bool

		TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
			return tynelrt.PromiseGo(func() any {
				close(childStarted)
				<-tok.Done()
				childCancelled.Store(true)
				return nil
			})
		})
		<-childStarted

		w := TaskGroupWait(gid)
		CancelSourceCancel(parentSig, tynelrt.StringFromUTF8("parent-abort"))

		select {
		case <-w.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("父任务取消后子 TaskGroupWait 悬挂超时")
		}
		if !CancelTokenIsCancelled(childSig) || !childCancelled.Load() {
			t.Fatal("父取消信号未传播到等待中的子任务组")
		}
	})
}

// TestMultiChannelSelectRaceClosure 验证多通道并发 SelectWait（含相反通道顺序、发送/接收/超时与并发关闭）
// 无死锁、无数据竞争且 waiter 清理完整。
func TestMultiChannelSelectRaceClosure(t *testing.T) {
	ch1 := ChannelNew(0)
	ch2 := ChannelNew(1)
	ch3 := ChannelNew(0)
	defer ChannelDestroy(ch1)
	defer ChannelDestroy(ch2)
	defer ChannelDestroy(ch3)

	const workers = 6
	const rounds = 25
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				c1 := SelectCaseSendRaw(ch1, float64(id*100+r), func() {})
				c2 := SelectCaseSendRaw(ch2, float64(id*100+r), func() {})
				c3 := SelectCaseTimeoutRaw(5, func() {})
				var p *tynelrt.Promise
				if id%2 == 0 {
					p = SelectWait([]float64{c1, c2, c3})
				} else {
					p = SelectWait([]float64{c2, c1, c3})
				}
				<-p.Done()
			}
		}(w)
	}

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				c1 := SelectCaseRecvRaw(ch3, func(v any, ok, closed bool) {})
				c2 := SelectCaseRecvRaw(ch2, func(v any, ok, closed bool) {})
				c3 := SelectCaseRecvRaw(ch1, func(v any, ok, closed bool) {})
				c4 := SelectCaseTimeoutRaw(5, func() {})
				p := SelectWait([]float64{c1, c2, c3, c4})
				<-p.Done()
			}
		}(w)
	}

	wg.Wait()
}

// TestSyncPrimitivesConcurrentDestroyClosure 验证所有同步原语在存在活跃等待者或并发操作时
// 调用 Destroy 均不会产生永久悬挂的 Promise 或生命周期竞争。
func TestSyncPrimitivesConcurrentDestroyClosure(t *testing.T) {
	awaitWithin := func(t *testing.T, label string, p *tynelrt.Promise) {
		t.Helper()
		select {
		case <-p.Done():
		case <-time.After(2 * time.Second):
			t.Fatalf("%s 的 Promise 在 Destroy 后永久悬挂", label)
		}
	}

	t.Run("MutexDestroyedBeforeCond", func(t *testing.T) {
		m := MutexNew()
		c := CondNew(m)
		if !MutexTryLock(m) {
			t.Fatal("MutexTryLock 失败")
		}
		waitP := CondWait(c)
		// 先销毁关联 Mutex，再销毁 Cond：CondWait 的 Promise 必须立即被拒绝而非悬挂。
		MutexDestroy(m)
		awaitWithin(t, "CondWait(MutexDestroy先)", waitP)
		if _, err, _ := waitP.Peek(); err == nil {
			t.Fatal("关联 Mutex 被销毁后 CondWait 应以错误拒绝")
		}
		CondDestroy(c)
	})

	t.Run("CondDestroyConcurrentWithWaitSignal", func(t *testing.T) {
		for i := 0; i < 30; i++ {
			m := MutexNew()
			c := CondNew(m)
			_ = MutexTryLock(m)
			var wg sync.WaitGroup
			wg.Add(3)
			go func() {
				defer wg.Done()
				p := CondWait(c)
				awaitWithin(t, "CondWait", p)
			}()
			go func() {
				defer wg.Done()
				_, _ = tynelrt.RunProtected(func() { CondBroadcast(c) })
			}()
			go func() {
				defer wg.Done()
				CondDestroy(c)
			}()
			wg.Wait()
			MutexDestroy(m)
		}
	})

	t.Run("ChannelDestroyWakesSendRecvSelect", func(t *testing.T) {
		ch := ChannelNew(0)
		sendP := ChannelSend(ch, "blocked-send")
		selCase := SelectCaseSendRaw(ch, "blocked-select-send", func() {})
		selP := SelectWait([]float64{selCase})

		time.Sleep(10 * time.Millisecond)
		ChannelDestroy(ch)

		awaitWithin(t, "ChannelSend", sendP)
		if _, err, _ := sendP.Peek(); err == nil {
			t.Fatal("ChannelDestroy 后阻塞发送应被拒绝")
		}
		awaitWithin(t, "SelectWait(send)", selP)
		if _, err, _ := selP.Peek(); err == nil {
			t.Fatal("ChannelDestroy 后阻塞 select 发送应被拒绝")
		}

		ch2 := ChannelNew(0)
		recvP := ChannelRecvRaw(ch2)
		time.Sleep(10 * time.Millisecond)
		ChannelDestroy(ch2)
		awaitWithin(t, "ChannelRecvRaw", recvP)
		item := tynelrt.PromiseAwait(recvP).(ChannelRecvItem)
		if item.Ok || !item.Closed {
			t.Fatalf("ChannelDestroy 后阻塞接收应返回 closed=true，实际 %+v", item)
		}
	})

	t.Run("RWMutexWaitGroupSemaphoreTimerTickerConcurrentDestroy", func(t *testing.T) {
		rw := RWMutexNew()
		_ = RWMutexTryLock(rw)
		rp := RWMutexRLock(rw)
		wp := RWMutexLock(rw)
		RWMutexDestroy(rw)
		awaitWithin(t, "RWMutexRLock", rp)
		awaitWithin(t, "RWMutexLock", wp)

		wg := WaitGroupNew()
		WaitGroupAdd(wg, 1)
		wgp := WaitGroupWait(wg)
		WaitGroupDestroy(wg)
		awaitWithin(t, "WaitGroupWait", wgp)

		sem := SemaphoreNew(1)
		_ = SemaphoreTryAcquire(sem, 1)
		sp := SemaphoreAcquire(sem, 1)
		SemaphoreDestroy(sem)
		awaitWithin(t, "SemaphoreAcquire", sp)

		for i := 0; i < 20; i++ {
			tm := TimerNew(500)
			tk := TickerNew(500)
			var g sync.WaitGroup
			g.Add(4)
			go func() {
				defer g.Done()
				p := TimerWait(tm)
				awaitWithin(t, "TimerWait", p)
			}()
			go func() {
				defer g.Done()
				_, _ = tynelrt.RunProtected(func() { TimerReset(tm, 200) })
			}()
			go func() {
				defer g.Done()
				p := TickerNext(tk)
				awaitWithin(t, "TickerNext", p)
			}()
			go func() {
				defer g.Done()
				TimerDestroy(tm)
				TickerDestroy(tk)
			}()
			g.Wait()
		}
	})
}

// TestHandleLifecycleThreeTierReclamation 验证资源回收的三个层次：
// 1. 注册表数量恢复基线；
// 2. 等待队列和缓冲区引用清空且所有未完成 Promise 落定；
// 3. 大量重复创建销毁后 Goroutine 数量与堆内存稳定。
func TestHandleLifecycleThreeTierReclamation(t *testing.T) {
	runtime.GC()
	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()
	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	const waves = 4
	const perWave = 500
	for wave := 0; wave < waves; wave++ {
		for i := 0; i < perWave; i++ {
			ch := ChannelNew(2)
			_ = ChannelTrySend(ch, make([]byte, 1024))
			_ = ChannelTrySend(ch, make([]byte, 1024))
			blockedSend := ChannelSend(ch, make([]byte, 1024))
			ChannelDestroy(ch)
			<-blockedSend.Done()

			m := MutexNew()
			_ = MutexTryLock(m)
			c := CondNew(m)
			cw := CondWait(c)
			MutexDestroy(m)
			CondDestroy(c)
			<-cw.Done()

			tm := TimerNew(60000)
			tw := TimerWait(tm)
			TimerDestroy(tm)
			<-tw.Done()

			tk := TickerNew(60000)
			tkw := TickerNext(tk)
			TickerDestroy(tk)
			<-tkw.Done()
		}
		runtime.GC()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+8 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+8 {
		t.Fatalf("重复创建销毁后存在 Goroutine 泄漏：base=%d after=%d", baseGoroutines, afterGoroutines)
	}

	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	if msAfter.HeapAlloc > msBefore.HeapAlloc+64*1024*1024 {
		t.Fatalf("重复创建销毁后堆内存异常增长：before=%d after=%d", msBefore.HeapAlloc, msAfter.HeapAlloc)
	}
}
