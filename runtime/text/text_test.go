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

func TestTextFormatAndParse(t *testing.T) {
	if FormatNumber(math.Copysign(0, -1)).ToUTF8() != "0" || FormatNumber(math.NaN()).ToUTF8() != "NaN" ||
		FormatNumber(math.Inf(1)).ToUTF8() != "Infinity" || FormatNumber(math.Inf(-1)).ToUTF8() != "-Infinity" ||
		FormatNumber(42.5).ToUTF8() != "42.5" {
		t.Fatal("FormatNumber 语义异常")
	}
	if FormatBool(true).ToUTF8() != "true" || FormatBool(false).ToUTF8() != "false" {
		t.Fatal("FormatBool 语义异常")
	}

	ok, v, errMsg := ParseNumber(str("  -12.5e2\u3000"))
	if !ok || v != -1250 || errMsg.Len() != 0 {
		t.Fatalf("ParseNumber 失败：ok=%v v=%v err=%q", ok, v, errMsg.ToUTF8())
	}
	if ok, v, _ := ParseNumber(str("+Infinity")); !ok || !math.IsInf(v, 1) {
		t.Fatalf("ParseNumber(+Infinity) 失败：ok=%v v=%v", ok, v)
	}
	for _, bad := range []string{"", "   ", "NaN", "0x10", "1_000", "12abc", "inf", "."} {
		if ok, _, msg := ParseNumber(str(bad)); ok || msg.Len() == 0 {
			t.Errorf("ParseNumber(%q) 应返回 ok=false，实际 ok=%v", bad, ok)
		}
	}

	if ok, v, _ := ParseIntRadix(str("  -0xFF "), 16); !ok || v != -255 {
		t.Fatalf("ParseIntRadix(-0xFF, 16) 失败：ok=%v v=%v", ok, v)
	}
	if ok, v, _ := ParseIntRadix(str("101101"), 2); !ok || v != 45 {
		t.Fatalf("ParseIntRadix(101101, 2) 失败：ok=%v v=%v", ok, v)
	}
	if ok, v, _ := ParseIntRadix(str("zz"), 36); !ok || v != 1295 {
		t.Fatalf("ParseIntRadix(zz, 36) 失败：ok=%v v=%v", ok, v)
	}
	if ok, v, _ := ParseIntRadix(str("9007199254740991"), 10); !ok || v != 9007199254740991 {
		t.Fatalf("ParseIntRadix(MAX_SAFE_INTEGER) 失败：ok=%v v=%v", ok, v)
	}
	for _, tc := range []struct {
		s     string
		radix float64
	}{
		{"9007199254740992", 10}, // 超过安全整数上限
		{"123", 1},
		{"123", 37},
		{"123", 10.5},
		{"123", math.NaN()},
		{"", 10},
		{"0x", 16},
		{"12g", 16},
		{"12 3", 10},
	} {
		if ok, _, msg := ParseIntRadix(str(tc.s), tc.radix); ok || msg.Len() == 0 {
			t.Errorf("ParseIntRadix(%q, %v) 应返回 ok=false", tc.s, tc.radix)
		}
	}
}

func TestTextEngineeringAlgorithms(t *testing.T) {
	parts := Split(str("a,,b,c"), str(","))
	if len(parts) != 4 || parts[0].ToUTF8() != "a" || parts[1].ToUTF8() != "" || parts[3].ToUTF8() != "c" {
		t.Fatalf("Split 异常：len=%d", len(parts))
	}
	chars := Split(str("A😀"), str(""))
	if len(chars) != 3 || chars[0].ToUTF8() != "A" || chars[1].Units()[0] != 0xD83D || chars[2].Units()[0] != 0xDE00 {
		t.Fatalf("Split 空分隔符应按 UTF-16 code unit 拆分：len=%d", len(chars))
	}
	if empty := Split(str(""), str("")); len(empty) != 0 {
		t.Fatalf("Split(\"\", \"\") 应返回空数组，实际 %d", len(empty))
	}
	lim := SplitN(str("a,b,c,d"), str(","), 2)
	if len(lim) != 2 || lim[0].ToUTF8() != "a" || lim[1].ToUTF8() != "b" {
		t.Fatalf("SplitN 异常：%v", lim)
	}
	if z := SplitN(str("a,b"), str(","), 0); len(z) != 0 {
		t.Fatalf("SplitN(0) 应返回空数组")
	}
	if _, trapped := tynelrt.CatchDataError(func() { _ = SplitN(str("a,b"), str(","), -1) }); !trapped {
		t.Fatal("SplitN(-1) 应触发 DataError")
	}
	if got := Join(parts, str("-")).ToUTF8(); got != "a--b-c" {
		t.Fatalf("Join=%q", got)
	}
	if got := Replace(str("foo foo"), str("foo"), str("$&")).ToUTF8(); got != "$& foo" {
		t.Fatalf("Replace 不应解释 $&：%q", got)
	}
	if got := ReplaceAll(str("foo foo"), str("foo"), str("$1")).ToUTF8(); got != "$1 $1" {
		t.Fatalf("ReplaceAll 不应解释 $1：%q", got)
	}
	if got := ReplaceAll(str("ab"), str(""), str("-")).ToUTF8(); got != "-a-b-" {
		t.Fatalf("ReplaceAll 空搜索串结果 %q", got)
	}
	// 大小写变换保留孤立代理项。
	withLone := tynelrt.StringFromUnits([]uint16{'a', 0xD800, 'Z', 0x00E9})
	up := ToUpperCase(withLone)
	if !tynelrt.UnitsEqual(up.Units(), []uint16{'A', 0xD800, 'Z', 0x00C9}) {
		t.Fatalf("ToUpperCase 异常：%x", up.Units())
	}
	low := ToLowerCase(up)
	if !tynelrt.UnitsEqual(low.Units(), []uint16{'a', 0xD800, 'z', 0x00E9}) {
		t.Fatalf("ToLowerCase 异常：%x", low.Units())
	}
	if got := PadStart(str("7"), 4, str("0")).ToUTF8(); got != "0007" {
		t.Fatalf("PadStart=%q", got)
	}
	if got := PadEnd(str("ab"), 5, str("12")).ToUTF8(); got != "ab121" {
		t.Fatalf("PadEnd=%q", got)
	}
	if got := PadStart(str("ab"), 5, str("")).ToUTF8(); got != "ab" {
		t.Fatalf("PadStart 空 padString 应返回原串：%q", got)
	}
}

func TestTextStringBuilderAndUTF8Bridge(t *testing.T) {
	sb := SbWithCapacity(8)
	SbAppend(sb, str("hi "))
	SbAppendChar(sb, '!')
	if SbLen(sb) != 4 {
		t.Fatalf("SbLen=%v", SbLen(sb))
	}
	snap := SbToString(sb)
	SbAppend(sb, str(" more"))
	if snap.ToUTF8() != "hi !" {
		t.Fatalf("SbToString 快照应与后续追加隔离：%q", snap.ToUTF8())
	}
	SbClear(sb)
	if SbLen(sb) != 0 || SbToString(sb).ToUTF8() != "" {
		t.Fatal("SbClear 失败")
	}
	if _, trapped := tynelrt.CatchDataError(func() { _ = SbWithCapacity(-1) }); !trapped {
		t.Fatal("SbWithCapacity(-1) 应触发 DataError")
	}

	// "A" (1B, 1u) + "é" (2B, 1u) + "中" (3B, 1u) + "😀" (4B, 2u) + lone 0xD800 (3B, 1u) = 13B, 6u
	mixed := tynelrt.StringFromUnits([]uint16{'A', 0x00E9, 0x4E2D, 0xD83D, 0xDE00, 0xD800})
	if got := Utf8ByteLen(mixed); got != 13 {
		t.Fatalf("Utf8ByteLen=%v，期望 13", got)
	}
	pairs := [][2]float64{{0, 0}, {1, 1}, {3, 2}, {6, 3}, {10, 5}, {13, 6}}
	for _, p := range pairs {
		if ok, uOff, _ := Utf8OffsetToUtf16(mixed, p[0]); !ok || uOff != p[1] {
			t.Errorf("Utf8OffsetToUtf16(%v) = (%v, %v)，期望 (true, %v)", p[0], ok, uOff, p[1])
		}
		if ok, bOff, _ := Utf16OffsetToUtf8(mixed, p[1]); !ok || bOff != p[0] {
			t.Errorf("Utf16OffsetToUtf8(%v) = (%v, %v)，期望 (true, %v)", p[1], ok, bOff, p[0])
		}
	}
	// 切分多字节 UTF-8 或切分 UTF-16 代理对必须返回 ok=false。
	for _, badB := range []float64{-1, 1.5, 2, 4, 7, 8, 9, 11, 14} {
		if ok, _, _ := Utf8OffsetToUtf16(mixed, badB); ok {
			t.Errorf("Utf8OffsetToUtf16(%v) 应返回 ok=false", badB)
		}
	}
	for _, badU := range []float64{-1, 1.5, 4, 7} {
		if ok, _, _ := Utf16OffsetToUtf8(mixed, badU); ok {
			t.Errorf("Utf16OffsetToUtf8(%v) 应返回 ok=false", badU)
		}
	}
}

func TestIndexAndLastIndexKMPEdgeCases(t *testing.T) {
	// 构造触发 KMP 分支（len(needle) > 4 && len(haystack) > 64）的高重复病态输入。
	hay := make([]uint16, 4000)
	for i := range hay {
		hay[i] = 'a'
	}
	hay[1500] = 'b'
	hay[3999] = 'b'

	needle := make([]uint16, 200)
	for i := range needle {
		needle[i] = 'a'
	}
	needle[len(needle)-1] = 'b'

	if got := indexUnits(hay, needle, 0); got != 1301 {
		t.Fatalf("indexUnits(0) = %d，期望 1301", got)
	}
	if got := indexUnits(hay, needle, 1302); got != 3800 {
		t.Fatalf("indexUnits(1302) = %d，期望 3800", got)
	}
	if got := indexUnits(hay, needle, 3801); got != -1 {
		t.Fatalf("indexUnits(3801) = %d，期望 -1", got)
	}

	if got := lastIndexUnits(hay, needle, 0, false); got != 3800 {
		t.Fatalf("lastIndexUnits(end) = %d，期望 3800", got)
	}
	if got := lastIndexUnits(hay, needle, 3799, true); got != 1301 {
		t.Fatalf("lastIndexUnits(3799) = %d，期望 1301", got)
	}
	if got := lastIndexUnits(hay, needle, 1300, true); got != -1 {
		t.Fatalf("lastIndexUnits(1300) = %d，期望 -1", got)
	}
}
