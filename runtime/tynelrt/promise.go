package tynelrt

import "sync"

// Promise 是 Tynel 语言级 Promise<T> 的受控运行时表示。
// 全部字段（val / err / done）均对 Go GC 完全可见，单次落定后结果不可变，
// 不向公共语言面暴露 goroutine 或 Go channel。
type Promise struct {
	done chan struct{}
	val  any
	err  *Error
	once sync.Once
}

// PromiseNew 创建一个处于 pending 状态的 Promise。
func PromiseNew() *Promise {
	return &Promise{done: make(chan struct{})}
}

// PromiseResolve 将 Promise 以成功值落定（仅首次调用生效）。
func PromiseResolve(p *Promise, val any) {
	if p == nil {
		return
	}
	p.once.Do(func() {
		p.val = val
		close(p.done)
	})
}

// PromiseReject 将 Promise 以受控 Error 落定（仅首次调用生效）。
func PromiseReject(p *Promise, err *Error) {
	if p == nil {
		return
	}
	if err == nil {
		err = ErrorNew(String{})
	}
	p.once.Do(func() {
		p.err = err
		close(p.done)
	})
}

// Done 返回在 Promise 落定后关闭的只读通知通道（仅限 runtime 内部组合原语使用）。
func (p *Promise) Done() <-chan struct{} {
	if p == nil {
		return nil
	}
	return p.done
}

// Peek 非阻塞读取 Promise 当前落定状态：(val, err, settled)。
func (p *Promise) Peek() (any, *Error, bool) {
	if p == nil {
		return nil, nil, false
	}
	select {
	case <-p.done:
		return p.val, p.err, true
	default:
		return nil, nil, false
	}
}

// PromiseResolved 返回一个已成功落定的 Promise。
func PromiseResolved(val any) *Promise {
	p := PromiseNew()
	PromiseResolve(p, val)
	return p
}

// PromiseRejected 返回一个已拒绝落定的 Promise。
func PromiseRejected(err *Error) *Promise {
	p := PromiseNew()
	PromiseReject(p, err)
	return p
}

// PromiseGo 在受控后台任务中运行 fn 并返回对应的 Promise。
// 函数体内抛出的 Tynel 语言级 Error（throwSignal）被捕获并转为 rejected Promise；
// 非 throwSignal 的内部 Go panic 不被吞掉。
func PromiseGo(fn func() any) *Promise {
	p := PromiseNew()
	go func() {
		var res any
		thrown, failed := runProtected(func() {
			res = fn()
		})
		if failed {
			PromiseReject(p, thrown)
			return
		}
		PromiseResolve(p, res)
	}()
	return p
}

// PromiseAwait 阻塞等待 Promise 落定：成功时返回结果值，拒绝时重新抛出原始 Error。
func PromiseAwait(p *Promise) any {
	if p == nil {
		ErrorThrow(ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("cannot await nil Promise")))
		return nil
	}
	<-p.done
	if p.err != nil {
		ErrorThrow(p.err)
	}
	return p.val
}

// PromiseAllRaw 等待全部 Promise 落定并按输入顺序返回结果切片；
// 任一项拒绝时立即以首个错误拒绝。
func PromiseAllRaw(items []*Promise) *Promise {
	n := len(items)
	if n == 0 {
		return PromiseResolved([]any{})
	}
	out := PromiseNew()
	go func() {
		results := make([]any, n)
		var wg sync.WaitGroup
		wg.Add(n)
		for i, item := range items {
			idx := i
			p := item
			go func() {
				defer wg.Done()
				if p == nil {
					PromiseReject(out, ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.all")))
					return
				}
				<-p.done
				if p.err != nil {
					PromiseReject(out, p.err)
					return
				}
				results[idx] = p.val
			}()
		}
		wg.Wait()
		PromiseResolve(out, results)
	}()
	return out
}

// PromiseRaceRaw 以最先落定的 Promise 结果或错误落定。
func PromiseRaceRaw(items []*Promise) *Promise {
	out := PromiseNew()
	for _, item := range items {
		p := item
		go func() {
			if p == nil {
				PromiseReject(out, ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.race")))
				return
			}
			<-p.done
			if p.err != nil {
				PromiseReject(out, p.err)
				return
			}
			PromiseResolve(out, p.val)
		}()
	}
	return out
}

// PromiseSettledItem 表示 Promise.allSettled 单项的落定状态（运行时内部传输用）。
type PromiseSettledItem struct {
	Fulfilled bool
	Value     any
	Reason    *Error
}

// PromiseAllSettledRaw 等待全部 Promise 落定并返回每项状态，永不拒绝。
func PromiseAllSettledRaw(items []*Promise) *Promise {
	n := len(items)
	if n == 0 {
		return PromiseResolved([]PromiseSettledItem{})
	}
	out := PromiseNew()
	go func() {
		results := make([]PromiseSettledItem, n)
		var wg sync.WaitGroup
		wg.Add(n)
		for i, item := range items {
			idx := i
			p := item
			go func() {
				defer wg.Done()
				if p == nil {
					results[idx] = PromiseSettledItem{
						Fulfilled: false,
						Reason:    ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.allSettled")),
					}
					return
				}
				<-p.done
				if p.err != nil {
					results[idx] = PromiseSettledItem{Fulfilled: false, Reason: p.err}
					return
				}
				results[idx] = PromiseSettledItem{Fulfilled: true, Value: p.val}
			}()
		}
		wg.Wait()
		PromiseResolve(out, results)
	}()
	return out
}
