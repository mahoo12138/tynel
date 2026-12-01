package tynelrt

import (
	"strings"
	"testing"
)

func TestErrorNewFieldsAndStack(t *testing.T) {
	e := ErrorNew(StringFromUTF8("boom"))
	if got := ErrorName(e).ToUTF8(); got != "Error" {
		t.Fatalf("ErrorName() = %q, want %q", got, "Error")
	}
	if got := ErrorMessage(e).ToUTF8(); got != "boom" {
		t.Fatalf("ErrorMessage() = %q, want %q", got, "boom")
	}
	stack := ErrorStack(e).ToUTF8()
	if !strings.HasPrefix(stack, "Error: boom") {
		t.Fatalf("ErrorStack() = %q, want prefix %q", stack, "Error: boom")
	}
	e2 := ErrorNew(StringFromUTF8("boom"))
	if e == e2 {
		t.Fatal("distinct ErrorNew() calls must return distinct *Error pointers")
	}
}

func TestErrorRunTryCatchAndFinally(t *testing.T) {
	var trace []string
	ErrorRunTry(
		func() {
			trace = append(trace, "try")
			ErrorThrow(ErrorNew(StringFromUTF8("bad")))
			trace = append(trace, "unreachable")
		},
		true,
		func(e *Error) {
			trace = append(trace, "catch:"+ErrorMessage(e).ToUTF8())
		},
		true,
		func() bool {
			trace = append(trace, "finally")
			return false
		},
	)
	got := strings.Join(trace, ",")
	want := "try,catch:bad,finally"
	if got != want {
		t.Fatalf("trace = %q, want %q", got, want)
	}
}

func TestErrorRunTryFinallyRethrowsWhenNormal(t *testing.T) {
	var trace []string
	var caught *Error
	ErrorRunTry(
		func() {
			ErrorRunTry(
				func() {
					trace = append(trace, "inner-try")
					ErrorThrow(ErrorNew(StringFromUTF8("inner-err")))
				},
				false,
				nil,
				true,
				func() bool {
					trace = append(trace, "inner-finally")
					return false
				},
			)
		},
		true,
		func(e *Error) {
			caught = e
			trace = append(trace, "outer-catch")
		},
		false,
		nil,
	)
	if caught == nil || ErrorMessage(caught).ToUTF8() != "inner-err" {
		t.Fatalf("outer catch got %v, want inner-err", caught)
	}
	if got := strings.Join(trace, ","); got != "inner-try,inner-finally,outer-catch" {
		t.Fatalf("trace = %q", got)
	}
}

func TestErrorRunTryFinallyOverrideSuppressesPendingThrow(t *testing.T) {
	var trace []string
	ErrorRunTry(
		func() {
			trace = append(trace, "try")
			ErrorThrow(ErrorNew(StringFromUTF8("suppressed")))
		},
		false,
		nil,
		true,
		func() bool {
			trace = append(trace, "finally-return")
			return true
		},
	)
	if got := strings.Join(trace, ","); got != "try,finally-return" {
		t.Fatalf("trace = %q", got)
	}
}

func TestErrorRunTryFinallyThrowOverridesCatchThrow(t *testing.T) {
	var caught *Error
	ErrorRunTry(
		func() {
			ErrorRunTry(
				func() {
					ErrorThrow(ErrorNew(StringFromUTF8("e1")))
				},
				true,
				func(_ *Error) {
					ErrorThrow(ErrorNew(StringFromUTF8("e2")))
				},
				true,
				func() bool {
					ErrorThrow(ErrorNew(StringFromUTF8("e3")))
					return false
				},
			)
		},
		true,
		func(e *Error) {
			caught = e
		},
		false,
		nil,
	)
	if caught == nil || ErrorMessage(caught).ToUTF8() != "e3" {
		t.Fatalf("outer catch got %v, want e3", caught)
	}
}

func TestErrorRunTryDoesNotCatchGoPanic(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected Go panic to propagate past ErrorRunTry")
		}
		if s, ok := r.(string); !ok || s != "raw-go-panic" {
			t.Fatalf("unexpected panic value: %v", r)
		}
	}()
	ErrorRunTry(
		func() {
			panic("raw-go-panic")
		},
		true,
		func(_ *Error) {
			t.Fatal("catch must not intercept raw Go panic")
		},
		false,
		nil,
	)
}

func TestErrorRunMainCapturesUncaughtError(t *testing.T) {
	testHookMu.Lock()
	defer testHookMu.Unlock()

	var gotErr *Error
	var gotText string
	prev := uncaughtErrorHook
	uncaughtErrorHook = func(err *Error, formatted string) {
		gotErr = err
		gotText = formatted
	}
	defer func() {
		uncaughtErrorHook = prev
	}()

	ErrorRunMain(func() {
		ErrorThrow(ErrorNew(StringFromUTF8("fatal")))
	})
	if gotErr == nil || ErrorMessage(gotErr).ToUTF8() != "fatal" {
		t.Fatalf("gotErr = %v, want fatal", gotErr)
	}
	if !strings.HasPrefix(gotText, "Uncaught Error: fatal") {
		t.Fatalf("gotText = %q", gotText)
	}
}

func TestErrorNewNamedAndFrameFormatting(t *testing.T) {
	e := ErrorNewNamed(StringFromUTF8("TypeError"), StringFromUTF8("bad arg"))
	if got := ErrorName(e).ToUTF8(); got != "TypeError" {
		t.Fatalf("ErrorName() = %q, want TypeError", got)
	}
	if got := ErrorMessage(e).ToUTF8(); got != "bad arg" {
		t.Fatalf("ErrorMessage() = %q, want bad arg", got)
	}
	if stack := ErrorStack(e).ToUTF8(); !strings.HasPrefix(stack, "TypeError: bad arg") {
		t.Fatalf("ErrorStack() = %q", stack)
	}
	cases := map[string]string{
		"main._tynel_entry_main":  "main",
		"main.m0$run":             "run",
		"main.m2$leafThrow.func1": "leafThrow",
		"main.m1$mid.func2.func1": "mid",
	}
	for in, want := range cases {
		if got := formatErrorFrameFunc(in); got != want {
			t.Fatalf("formatErrorFrameFunc(%q) = %q, want %q", in, got, want)
		}
	}
}
