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

	chanMu.Lock()
	baseCh := len(chanTable)
	chanMu.Unlock()
	syncMu.Lock()
	baseM := len(mutexTable)
	baseRW := len(rwTable)
	baseWG := len(wgTable)
	baseOnce := len(onceTable)
	baseSem := len(semTable)
	baseCond := len(condTable)
	baseAI := len(atomicIntTable)
	baseAB := len(atomicBoolTable)
	baseTm := len(timerTable)
	baseTk := len(tickerTable)
	syncMu.Unlock()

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

	chanMu.Lock()
	gotCh := len(chanTable)
	chanMu.Unlock()
	syncMu.Lock()
	gotM := len(mutexTable)
	gotRW := len(rwTable)
	gotWG := len(wgTable)
	gotOnce := len(onceTable)
	gotSem := len(semTable)
	gotCond := len(condTable)
	gotAI := len(atomicIntTable)
	gotAB := len(atomicBoolTable)
	gotTm := len(timerTable)
	gotTk := len(tickerTable)
	syncMu.Unlock()

	if gotCh != baseCh || gotM != baseM || gotRW != baseRW || gotWG != baseWG ||
		gotOnce != baseOnce || gotSem != baseSem || gotCond != baseCond ||
		gotAI != baseAI || gotAB != baseAB || gotTm != baseTm || gotTk != baseTk {
		t.Fatalf("万级销毁后存在句柄泄漏：ch=%d/%d m=%d/%d rw=%d/%d wg=%d/%d once=%d/%d sem=%d/%d cond=%d/%d ai=%d/%d ab=%d/%d tm=%d/%d tk=%d/%d",
			gotCh, baseCh, gotM, baseM, gotRW, baseRW, gotWG, baseWG,
			gotOnce, baseOnce, gotSem, baseSem, gotCond, baseCond,
			gotAI, baseAI, gotAB, baseAB, gotTm, baseTm, gotTk, baseTk)
	}
}
