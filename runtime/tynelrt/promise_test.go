package tynelrt

import (
	"testing"
	"time"
)

func TestPromiseResolveRejectIdempotent(t *testing.T) {
	p := PromiseNew()
	PromiseResolve(p, float64(42))
	PromiseReject(p, ErrorNew(StringFromUTF8("ignored")))
	PromiseResolve(p, float64(99))

	got := PromiseAwait(p)
	if v, ok := got.(float64); !ok || v != 42 {
		t.Fatalf("期望 42，实际 %#v", got)
	}
	// 再次 await 返回相同值
	if v2 := PromiseAwait(p).(float64); v2 != 42 {
		t.Fatalf("二次 await 期望 42，实际 %v", v2)
	}
}

func TestPromiseGoCapturesThrowAndRethrowsOnAwait(t *testing.T) {
	p := PromiseGo(func() any {
		ErrorThrow(ErrorNewNamed(StringFromUTF8("RangeError"), StringFromUTF8("bad-async")))
		return nil
	})
	var caught *Error
	ErrorRunTry(func() {
		_ = PromiseAwait(p)
	}, true, func(e *Error) {
		caught = e
	}, false, nil)
	if caught == nil {
		t.Fatal("await rejected Promise 应抛出 Error")
	}
	if ErrorName(caught).ToUTF8() != "RangeError" || ErrorMessage(caught).ToUTF8() != "bad-async" {
		t.Fatalf("异常内容不符：name=%q msg=%q", ErrorName(caught).ToUTF8(), ErrorMessage(caught).ToUTF8())
	}
}

func TestPromiseAllRaceAndAllSettled(t *testing.T) {
	p1 := PromiseGo(func() any {
		time.Sleep(15 * time.Millisecond)
		return float64(10)
	})
	p2 := PromiseResolved(float64(20))
	p3 := PromiseGo(func() any {
		return float64(30)
	})

	allRes := PromiseAwait(PromiseAllRaw([]*Promise{p1, p2, p3})).([]any)
	if len(allRes) != 3 || allRes[0].(float64) != 10 || allRes[1].(float64) != 20 || allRes[2].(float64) != 30 {
		t.Fatalf("PromiseAllRaw 顺序或值错误：%#v", allRes)
	}

	// Promise.all 遇到拒绝时传播首个错误
	bad := PromiseRejected(ErrorNew(StringFromUTF8("fail-all")))
	var allErr *Error
	ErrorRunTry(func() {
		_ = PromiseAwait(PromiseAllRaw([]*Promise{p1, bad}))
	}, true, func(e *Error) {
		allErr = e
	}, false, nil)
	if allErr == nil || ErrorMessage(allErr).ToUTF8() != "fail-all" {
		t.Fatalf("PromiseAllRaw 应拒绝 fail-all，实际 %+v", allErr)
	}

	// Promise.race 返回最先落定项
	slow := PromiseGo(func() any {
		time.Sleep(40 * time.Millisecond)
		return float64(1)
	})
	fast := PromiseResolved(float64(7))
	raceRes := PromiseAwait(PromiseRaceRaw([]*Promise{slow, fast})).(float64)
	if raceRes != 7 {
		t.Fatalf("PromiseRaceRaw 期望 7，实际 %v", raceRes)
	}

	// Promise.allSettled 返回全部状态
	settled := PromiseAwait(PromiseAllSettledRaw([]*Promise{fast, bad})).([]PromiseSettledItem)
	if len(settled) != 2 || !settled[0].Fulfilled || settled[0].Value.(float64) != 7 || settled[1].Fulfilled || ErrorMessage(settled[1].Reason).ToUTF8() != "fail-all" {
		t.Fatalf("PromiseAllSettledRaw 结果不符：%+v", settled)
	}
}
