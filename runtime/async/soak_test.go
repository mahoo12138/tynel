package async

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func soakRounds(t *testing.T) int {
	t.Helper()
	if raw := os.Getenv("TYNEL_SOAK_ROUNDS"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
	}
	if testing.Short() {
		return 15
	}
	return 40
}

type handleSnapshot struct {
	ch, m, rw, wg, once, sem, cond, ai, ab, tm, tk int
}

func snapshotHandles() handleSnapshot {
	return handleSnapshot{
		ch:   chanTable.len(),
		m:    mutexTable.len(),
		rw:   rwTable.len(),
		wg:   wgTable.len(),
		once: onceTable.len(),
		sem:  semTable.len(),
		cond: condTable.len(),
		ai:   atomicIntTable.len(),
		ab:   atomicBoolTable.len(),
		tm:   timerTable.len(),
		tk:   tickerTable.len(),
	}
}

// TestLongRunningRuntimeSoak 长时间运行稳定性测试，持续叠加执行：
//   1. 有界/无界 TaskGroup 并发派发、fail-fast 异常传播与 CancellationSource 级联取消；
//   2. Channel / SelectWait 多通道并发收发、超时与并发 Destroy；
//   3. Mutex / Cond / RWMutex / WaitGroup / Semaphore / Once / AtomicInt / AtomicBool 并发竞争与销毁；
//   4. Timer / Ticker / SleepCancellable 创建、等待、取消与销毁；
// 并严格验证零句柄泄漏、零任务泄漏、零 Goroutine 泄漏以及预热后堆内存不单调增长。
// 可通过环境变量 TYNEL_SOAK_ROUNDS 调整长跑轮数（默认 40，-short 模式 15）。
func TestLongRunningRuntimeSoak(t *testing.T) {
	rounds := soakRounds(t)
	warmupEnd := rounds / 4
	if warmupEnd < 2 {
		warmupEnd = 2
	}

	runtime.GC()
	runtime.GC()
	baseHandles := snapshotHandles()
	baseGoroutines := runtime.NumGoroutine()

	var warmupHeap uint64
	var completedOps atomic.Int64

	for r := 0; r < rounds; r++ {
		var waveWG sync.WaitGroup

		// 1. TaskGroup + CancellationSource + SleepCancellable 并发波次
		waveWG.Add(1)
		go func(round int) {
			defer waveWG.Done()
			limit := float64(0)
			if round%2 == 0 {
				limit = 4
			}
			parentCS := CancelSourceNew()
			gid, _ := TaskGroupNew(limit, parentCS)
			for i := 0; i < 8; i++ {
				idx := i
				TaskGroupSpawn(gid, func(tok *tynelrt.Promise) *tynelrt.Promise {
					return tynelrt.PromiseGo(func() any {
						if round%3 == 0 && idx == 3 {
							tynelrt.ErrorThrow(tynelrt.ErrorNew(tynelrt.StringFromUTF8("soak-fail-fast")))
						}
						sp := SleepCancellable(50, tok)
						<-sp.Done()
						completedOps.Add(1)
						return nil
					})
				})
			}
			if round%3 == 1 {
				CancelSourceCancel(parentCS, tynelrt.StringFromUTF8("soak-parent-cancel"))
			}
			w := TaskGroupWait(gid)
			<-w.Done()
		}(r)

		// 2. Channel + SelectWait + 并发 Destroy 稳定性
		waveWG.Add(1)
		go func(round int) {
			defer waveWG.Done()
			chA := ChannelNew(2)
			chB := ChannelNew(0)
			var inner sync.WaitGroup
			inner.Add(2)
			go func() {
				defer inner.Done()
				for i := 0; i < 8; i++ {
					c1 := SelectCaseSendRaw(chA, make([]byte, 256), func() {})
					c2 := SelectCaseSendRaw(chB, float64(round*100+i), func() {})
					c3 := SelectCaseTimeoutRaw(2, func() {})
					p := SelectWait([]float64{c1, c2, c3})
					<-p.Done()
				}
			}()
			go func() {
				defer inner.Done()
				for i := 0; i < 8; i++ {
					c1 := SelectCaseRecvRaw(chA, func(v any, ok, closed bool) {})
					c2 := SelectCaseRecvRaw(chB, func(v any, ok, closed bool) {})
					c3 := SelectCaseTimeoutRaw(2, func() {})
					p := SelectWait([]float64{c1, c2, c3})
					<-p.Done()
				}
			}()
			inner.Wait()
			ChannelDestroy(chA)
			ChannelDestroy(chB)
			completedOps.Add(1)
		}(r)

		// 3. 同步原语与原子句柄高频创建/竞争/销毁
		waveWG.Add(1)
		go func() {
			defer waveWG.Done()
			for i := 0; i < 20; i++ {
				m := MutexNew()
				c := CondNew(m)
				rw := RWMutexNew()
				wg := WaitGroupNew()
				o := OnceNew()
				sem := SemaphoreNew(2)
				ai := AtomicIntNew(0)
				ab := AtomicBoolNew(false)

				if MutexTryLock(m) {
					MutexUnlock(m)
				}
				if RWMutexTryRLock(rw) {
					RWMutexRUnlock(rw)
				}
				WaitGroupAdd(wg, 1)
				WaitGroupDone(wg)
				<-WaitGroupWait(wg).Done()
				if SemaphoreTryAcquire(sem, 1) {
					SemaphoreRelease(sem, 1)
				}
				AtomicIntAdd(ai, 1)
				AtomicBoolStore(ab, true)

				CondDestroy(c)
				MutexDestroy(m)
				RWMutexDestroy(rw)
				WaitGroupDestroy(wg)
				OnceDestroy(o)
				SemaphoreDestroy(sem)
				AtomicIntDestroy(ai)
				AtomicBoolDestroy(ab)
			}
			completedOps.Add(1)
		}()

		// 4. Timer / Ticker 取消与销毁波次
		waveWG.Add(1)
		go func() {
			defer waveWG.Done()
			for i := 0; i < 12; i++ {
				tm := TimerNew(5000)
				tw := TimerWait(tm)
				TimerDestroy(tm)
				<-tw.Done()

				tk := TickerNew(5000)
				tkw := TickerNext(tk)
				TickerDestroy(tk)
				<-tkw.Done()
			}
			completedOps.Add(1)
		}()

		waveWG.Wait()

		if r == warmupEnd {
			runtime.GC()
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			warmupHeap = ms.HeapAlloc
		}
	}

	// 1. 零任务泄漏断言
	if active, _, _, _, _ := RuntimeStatsRaw(); active != 0 {
		t.Fatalf("长跑结束后存在任务泄漏：activeTasks=%v，期望 0", active)
	}

	// 2. 零句柄泄漏断言
	afterHandles := snapshotHandles()
	if afterHandles != baseHandles {
		t.Fatalf("长跑结束后存在句柄表泄漏：base=%+v after=%+v", baseHandles, afterHandles)
	}

	// 3. 零 Goroutine 泄漏断言（允许短暂调度收尾）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+6 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+6 {
		t.Fatalf("长跑结束后存在 Goroutine 泄漏：base=%d after=%d", baseGoroutines, afterGoroutines)
	}

	// 4. 堆内存稳定性断言（预热后不应出现单调内存泄漏）
	runtime.GC()
	runtime.GC()
	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	const maxGrowth = 32 * 1024 * 1024 // 32 MiB 宽裕阈值，捕获真实单调泄漏
	if msAfter.HeapAlloc > warmupHeap+maxGrowth {
		t.Fatalf("长跑后堆内存持续增长：warmup=%d bytes, after=%d bytes (rounds=%d, ops=%d)",
			warmupHeap, msAfter.HeapAlloc, rounds, completedOps.Load())
	}
}
