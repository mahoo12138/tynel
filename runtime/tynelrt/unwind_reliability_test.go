package tynelrt

import (
	"reflect"
	"sync"
	"testing"
)

func TestS122NestedExceptionPropagationAndFinallySemantics(t *testing.T) {
	// 1. 多层嵌套 try/catch/finally：内层抛错 -> 中层 finally 执行并透传 -> 外层 catch 捕获
	t.Run("nested_try_finally_rethrow_and_catch", func(t *testing.T) {
		var trace []string
		ErrorRunTry(
			func() {
				ErrorRunTry(
					func() {
						ErrorRunTry(
							func() {
								trace = append(trace, "inner-throw")
								ErrorThrow(ErrorNewNamed(StringFromUTF8("RangeError"), StringFromUTF8("deep-boom")))
							},
							false, nil,
							true, func() bool {
								trace = append(trace, "inner-finally")
								return false
							},
						)
					},
					false, nil,
					true, func() bool {
						trace = append(trace, "mid-finally")
						return false
					},
				)
			},
			true, func(e *Error) {
				trace = append(trace, "outer-catch:"+ErrorName(e).ToUTF8()+":"+ErrorMessage(e).ToUTF8())
			},
			true, func() bool {
				trace = append(trace, "outer-finally")
				return false
			},
		)
		want := []string{"inner-throw", "inner-finally", "mid-finally", "outer-catch:RangeError:deep-boom", "outer-finally"}
		if !reflect.DeepEqual(trace, want) {
			t.Fatalf("trace = %v, want %v", trace, want)
		}
	})

	// 2. finally 抛出新异常必须覆盖原挂起异常
	t.Run("finally_throw_overrides_pending_error", func(t *testing.T) {
		thrown, ok := RunProtected(func() {
			ErrorRunTry(
				func() { ErrorThrow(ErrorNew(StringFromUTF8("first"))) },
				false, nil,
				true, func() bool {
					ErrorThrow(ErrorNew(StringFromUTF8("from-finally")))
					return false
				},
			)
		})
		if !ok || thrown == nil || ErrorMessage(thrown).ToUTF8() != "from-finally" {
			t.Fatalf("expected from-finally, got (%v, %v)", thrown, ok)
		}
	})

	// 3. 跨 PromiseGo / PromiseAwait 异常传播保留子类 classID 与 payload
	t.Run("cross_async_error_propagation_preserves_metadata", func(t *testing.T) {
		p := PromiseGo(func() any {
			e := ErrorNewNamed(StringFromUTF8("CustomError"), StringFromUTF8("async-fail"))
			ErrorAttach(e, 105, "meta-payload")
			ErrorThrow(e)
			return nil
		})
		thrown, ok := RunProtected(func() {
			_ = PromiseAwait(p)
		})
		if !ok || thrown == nil {
			t.Fatal("expected PromiseAwait to rethrow CustomError")
		}
		if ErrorName(thrown).ToUTF8() != "CustomError" || ErrorMessage(thrown).ToUTF8() != "async-fail" ||
			ErrorClassID(thrown) != 105 || ErrorPayload(thrown) != "meta-payload" {
			t.Fatalf("lost error metadata across async boundary: name=%q msg=%q id=%v payload=%v",
				ErrorName(thrown).ToUTF8(), ErrorMessage(thrown).ToUTF8(), ErrorClassID(thrown), ErrorPayload(thrown))
		}
	})

	// 4. 非 throwSignal 的内部 Go panic 绝不能被 RunProtected 吞没
	t.Run("non_tynel_panic_not_swallowed", func(t *testing.T) {
		defer func() {
			r := recover()
			if r != "raw-go-bug" {
				t.Fatalf("expected raw-go-bug panic to propagate, got %v", r)
			}
		}()
		_, _ = RunProtected(func() {
			panic("raw-go-bug")
		})
	})
}

func TestS122ExitHooksAndResourceScopeLIFOResilience(t *testing.T) {
	// 1. RunExitHooks 在某个钩子 panic 时仍必须执行其余 LIFO 钩子
	var order []string
	RegisterExitHook(func() { order = append(order, "first") })
	RegisterExitHook(func() {
		order = append(order, "second-panic")
		panic("hook-boom")
	})
	RegisterExitHook(func() { order = append(order, "third") })
	RunExitHooks()
	want := []string{"third", "second-panic", "first"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("RunExitHooks order = %v, want %v", order, want)
	}

	// 2. ResourceScope 并发幂等关闭与 LIFO 顺序
	scope := NewResourceScope()
	var (
		mu       sync.Mutex
		released []string
	)
	scope.Defer(func() {
		mu.Lock()
		released = append(released, "r1")
		mu.Unlock()
	})
	scope.Defer(func() {
		mu.Lock()
		released = append(released, "r2-panic")
		mu.Unlock()
		panic("cleanup-boom")
	})
	scope.Defer(func() {
		mu.Lock()
		released = append(released, "r3")
		mu.Unlock()
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			scope.Close()
		}()
	}
	wg.Wait()

	wantRel := []string{"r3", "r2-panic", "r1"}
	if !reflect.DeepEqual(released, wantRel) {
		t.Fatalf("ResourceScope release order = %v, want %v", released, wantRel)
	}
	// 关闭后继续注册的回调应立即安全执行
	lateRan := false
	scope.Defer(func() { lateRan = true })
	if !lateRan {
		t.Fatal("expected Defer on closed ResourceScope to run immediately")
	}
}
