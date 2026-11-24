package rttext

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestTextUTF16AndWhitespaceSemantics(t *testing.T) {
	s := str("hello, 世界😀")
	if got := Slice(s, 7, 9).ToUTF8(); got != "世界" {
		t.Fatalf("Slice=%q，期望 世界", got)
	}
	if got := SliceFrom(s, -2).ToUTF8(); got != "😀" {
		t.Fatalf("SliceFrom(-2)=%q，期望 😀", got)
	}
	// 切分代理对保留孤立代理项。
	if got := CharCodeAt(s, 9); got != 0xD83D {
		t.Fatalf("CharCodeAt(9)=%v，期望 55357", got)
	}
	if got := CharAt(str("abc"), 10).ToUTF8(); got != "" {
		t.Fatalf("越界 CharAt 应返回空串，实际 %q", got)
	}
	if !math.IsNaN(CharCodeAt(str("abc"), -1)) {
		t.Fatal("负索引 CharCodeAt 应返回 NaN")
	}
	if got := Substring(str("abcdef"), 4, 1).ToUTF8(); got != "bcd" {
		t.Fatalf("Substring(4,1)=%q，期望 bcd", got)
	}
	if got := SubstringFrom(str("abcdef"), 3).ToUTF8(); got != "def" {
		t.Fatalf("SubstringFrom=%q", got)
	}

	// IndexOf / LastIndexOf（含 NaN 规则）/ Includes / StartsWith / EndsWith。
	if IndexOf(str("ababa"), str("ba")) != 1 || IndexOfFrom(str("ababa"), str("ba"), 2) != 3 {
		t.Fatal("IndexOf 异常")
	}
	if LastIndexOf(str("ababa"), str("ba")) != 3 || LastIndexOfFrom(str("ababa"), str("ba"), math.NaN()) != 3 {
		t.Fatal("LastIndexOf(NaN) 必须从尾部查找")
	}
	if !Includes(str("hello"), str("ell")) || IncludesFrom(str("hello"), str("he"), 1) {
		t.Fatal("Includes 异常")
	}
	if !StartsWith(str("hello"), str("he")) || !StartsWithAt(str("hello"), str("ll"), 2) {
		t.Fatal("StartsWith 异常")
	}
	if !EndsWith(str("hello"), str("lo")) || !EndsWithAt(str("hello"), str("el"), 3) {
		t.Fatal("EndsWith 异常")
	}

	// ECMA-262 空白集：裁剪 \u0020/\u00A0/\u3000/\uFEFF，但显式保留 U+0085 与 U+180E。
	raw := tynelrt.StringFromUnits([]uint16{0x0020, 0xFEFF, 0x0085, 'A', 0x180E, 0x3000})
	trimmed := Trim(raw)
	if !tynelrt.UnitsEqual(trimmed.Units(), []uint16{0x0085, 'A', 0x180E}) {
		t.Fatalf("Trim 空白集不符合 ECMA-262：%x", trimmed.Units())
	}
	if TrimStart(str("  hi ")).ToUTF8() != "hi " || TrimEnd(str(" hi  ")).ToUTF8() != " hi" {
		t.Fatal("TrimStart/TrimEnd 异常")
	}
	if got := FromCharCode(65536 + 'A').ToUTF8(); got != "A" {
		t.Fatalf("FromCharCode 模 65536 结果 %q", got)
	}
}

func TestTextRepeatAndDataErrors(t *testing.T) {
	if got := Repeat(str("ab"), 3).ToUTF8(); got != "ababab" {
		t.Fatalf("Repeat=%q，期望 ababab", got)
	}
	if got := Repeat(str("ab"), 0).ToUTF8(); got != "" {
		t.Fatalf("Repeat(0)=%q", got)
	}
	if got := Repeat(str("ab"), math.NaN()).ToUTF8(); got != "" {
		t.Fatalf("Repeat(NaN)=%q", got)
	}

	for _, count := range []float64{-1, math.Inf(1), float64(1 << 29)} {
		msg, trapped := tynelrt.CatchDataError(func() { _ = Repeat(str("ab"), count) })
		if !trapped || !strings.Contains(msg, "repeat") {
			t.Errorf("Repeat(%v) 应触发 DataError，trapped=%v msg=%q", count, trapped, msg)
		}
	}
}
