package tynelrt

import "sync"

// Promise 是 Tynel 语言级 Promise<T> 的受控运行时表示。
// 全部字段（val / err / done）均对 Go GC 完全可见，单次落定后结果不可变，
// 不向公共语言面暴露 goroutine 或 Go channel。
//
// 组合原语（Promise.race / Promise.all / Promise.allSettled）通过可取消的
// 内部观察者列表订阅落定事件，不按输入数量派生阻塞 goroutine，避免输入永不
// 落定或大规模输入时遗留无效等待协程。
type Promise struct {
	done        chan struct{}
	mu          sync.Mutex
	settled     bool
	val         any
	err         *Error
	nextWatchID uint64
	watchers    map[uint64]func(val any, err *Error)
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
	p.settle(val, nil)
}

// PromiseReject 将 Promise 以受控 Error 落定（仅首次调用生效）。
func PromiseReject(p *Promise, err *Error) {
	if p == nil {
		return
	}
	if err == nil {
		err = ErrorNew(String{})
	}
	p.settle(nil, err)
}

func (p *Promise) settle(val any, err *Error) {
	p.mu.Lock()
	if p.settled {
		p.mu.Unlock()
		return
	}
	p.settled = true
	p.val = val
	p.err = err
	watchers := p.watchers
	p.watchers = nil
	close(p.done)
	p.mu.Unlock()

	for _, fn := range watchers {
		if fn != nil {
			fn(val, err)
		}
	}
}

// watch 注册一个内部落定观察者，并返回幂等的取消函数。
// 取消观察者只停止本次订阅，不会取消或改变原始 Promise 本身的状态。
func (p *Promise) watch(fn func(val any, err *Error)) func() {
	if p == nil || fn == nil {
		return func() {}
	}
	p.mu.Lock()
	if p.settled {
		val, err := p.val, p.err
		p.mu.Unlock()
		fn(val, err)
		return func() {}
	}
	if p.watchers == nil {
		p.watchers = make(map[uint64]func(val any, err *Error))
	}
	id := p.nextWatchID
	p.nextWatchID++
	p.watchers[id] = fn
	p.mu.Unlock()

	return func() {
		p.mu.Lock()
		if p.watchers != nil {
			delete(p.watchers, id)
		}
		p.mu.Unlock()
	}
}

// Done 返回在 Promise 落定后关闭的只读通知通道（仅限 runtime 内部使用）。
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
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.settled {
		return nil, nil, false
	}
	return p.val, p.err, true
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
// 任一项拒绝时立即以首个错误拒绝并取消其余观察者。
// 使用事件订阅而非 per-input goroutine，超大输入下不产生额外等待协程。
func PromiseAllRaw(items []*Promise) *Promise {
	n := len(items)
	if n == 0 {
		return PromiseResolved([]any{})
	}
	out := PromiseNew()
	results := make([]any, n)
	var (
		mu        sync.Mutex
		remaining = n
		done      bool
		cancels   = make([]func(), 0, n)
	)
	cancelAll := func() {
		mu.Lock()
		if done {
			mu.Unlock()
			return
		}
		done = true
		list := cancels
		cancels = nil
		mu.Unlock()
		for _, c := range list {
			if c != nil {
				c()
			}
		}
	}

	for i, item := range items {
		mu.Lock()
		alreadyDone := done
		mu.Unlock()
		if alreadyDone {
			break
		}
		idx := i
		p := item
		if p == nil {
			PromiseReject(out, ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.all")))
			cancelAll()
			return out
		}
		c := p.watch(func(val any, err *Error) {
			if err != nil {
				PromiseReject(out, err)
				cancelAll()
				return
			}
			mu.Lock()
			if done {
				mu.Unlock()
				return
			}
			results[idx] = val
			remaining--
			allDone := remaining == 0
			mu.Unlock()
			if allDone {
				PromiseResolve(out, results)
				cancelAll()
			}
		})
		mu.Lock()
		if done {
			mu.Unlock()
			c()
			break
		}
		cancels = append(cancels, c)
		mu.Unlock()
	}
	return out
}

// PromiseRaceRaw 以最先落定的 Promise 结果或错误落定。
// 首个输入落定后立即取消其余输入的观察者，不遗留任何阻塞等待 goroutine，
// 且不会取消或改变调用方持有的原始 Promise。
func PromiseRaceRaw(items []*Promise) *Promise {
	out := PromiseNew()
	if len(items) == 0 {
		return out
	}
	var (
		mu      sync.Mutex
		done    bool
		cancels = make([]func(), 0, len(items))
	)
	cancelAll := func() {
		mu.Lock()
		if done {
			mu.Unlock()
			return
		}
		done = true
		list := cancels
		cancels = nil
		mu.Unlock()
		for _, c := range list {
			if c != nil {
				c()
			}
		}
	}

	for _, item := range items {
		mu.Lock()
		alreadyDone := done
		mu.Unlock()
		if alreadyDone {
			break
		}
		p := item
		if p == nil {
			PromiseReject(out, ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.race")))
			cancelAll()
			return out
		}
		c := p.watch(func(val any, err *Error) {
			if err != nil {
				PromiseReject(out, err)
			} else {
				PromiseResolve(out, val)
			}
			cancelAll()
		})
		mu.Lock()
		if done {
			mu.Unlock()
			c()
			break
		}
		cancels = append(cancels, c)
		mu.Unlock()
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
// 使用事件订阅而非 per-input goroutine，超大输入下不产生额外等待协程。
func PromiseAllSettledRaw(items []*Promise) *Promise {
	n := len(items)
	if n == 0 {
		return PromiseResolved([]PromiseSettledItem{})
	}
	out := PromiseNew()
	results := make([]PromiseSettledItem, n)
	var (
		mu        sync.Mutex
		remaining = n
	)
	for i, item := range items {
		idx := i
		p := item
		if p == nil {
			mu.Lock()
			results[idx] = PromiseSettledItem{
				Fulfilled: false,
				Reason:    ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("nil Promise in Promise.allSettled")),
			}
			remaining--
			allDone := remaining == 0
			mu.Unlock()
			if allDone {
				PromiseResolve(out, results)
			}
			continue
		}
		p.watch(func(val any, err *Error) {
			mu.Lock()
			if err != nil {
				results[idx] = PromiseSettledItem{Fulfilled: false, Reason: err}
			} else {
				results[idx] = PromiseSettledItem{Fulfilled: true, Value: val}
			}
			remaining--
			allDone := remaining == 0
			mu.Unlock()
			if allDone {
				PromiseResolve(out, results)
			}
		})
	}
	return out
}
