package testrt

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestAssertionsPassAndTrapFailures(t *testing.T) {
	// 正向通过路径
	if _, trapped := CatchAssertionFailure(func() {
		Assert(true, tynelrt.StringFromUTF8("ok"))
		AssertTrue(true)
		AssertFalse(false)
		AssertEqualNumber(42, 42)
		AssertEqualNumber(-0.0, 0.0)
		AssertNotEqualNumber(1, 2)
		AssertNotEqualNumber(math.NaN(), math.NaN())
		AssertApprox(0.1+0.2, 0.3, 1e-12)
		AssertEqualString(tynelrt.StringFromUTF8("你好😀"), tynelrt.StringFromUTF8("你好😀"))
		AssertNotEqualString(tynelrt.StringFromUTF8("a"), tynelrt.StringFromUTF8("b"))
		AssertEqualBool(true, true)
		AssertEqualBool(false, false)
	}); trapped {
		t.Fatal("合法断言不应触发失败")
	}

	// 负向断言捕获路径
	cases := []struct {
		name string
		fn   func()
		sub  string
	}{
		{"fail", func() { Fail(tynelrt.StringFromUTF8("boom")) }, "boom"},
		{"assert", func() { Assert(false, tynelrt.StringFromUTF8("must hold")) }, "must hold"},
		{"assertTrue", func() { AssertTrue(false) }, "期望 true"},
		{"assertFalse", func() { AssertFalse(true) }, "期望 false"},
		{"equalNumber", func() { AssertEqualNumber(3, 4) }, "实际 3，期望 4"},
		{"equalNumberNaN", func() { AssertEqualNumber(math.NaN(), math.NaN()) }, "NaN"},
		{"notEqualNumber", func() { AssertNotEqualNumber(5, 5) }, "均为 5"},
		{"approxExceed", func() { AssertApprox(1.0, 2.0, 0.5) }, "近似比较超出误差上限"},
		{"approxNegTol", func() { AssertApprox(1.0, 1.0, -0.1) }, "tolerance 非法"},
		{"equalString", func() { AssertEqualString(tynelrt.StringFromUTF8("foo"), tynelrt.StringFromUTF8("bar")) }, `"foo"`},
		{"notEqualString", func() { AssertNotEqualString(tynelrt.StringFromUTF8("x"), tynelrt.StringFromUTF8("x")) }, `"x"`},
		{"equalBool", func() { AssertEqualBool(true, false) }, "实际 true，期望 false"},
	}
	for _, tc := range cases {
		msg, trapped := CatchAssertionFailure(tc.fn)
		if !trapped || !strings.Contains(msg, tc.sub) {
			t.Errorf("%s 期望捕获包含 %q 的消息，实际 trapped=%v msg=%q", tc.name, tc.sub, trapped, msg)
		}
	}
}
