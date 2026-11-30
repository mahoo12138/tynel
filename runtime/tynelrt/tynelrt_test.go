package tynelrt

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestStringUTF16AndIndependence(t *testing.T) {
	empty := StringFromUTF8("")
	if empty.Len() != 0 || empty.Units() != nil || empty.ToUTF8() != "" {
		t.Fatalf("空字符串异常：len=%d units=%v utf8=%q", empty.Len(), empty.Units(), empty.ToUTF8())
	}

	emoji := StringFromUTF8("😀")
	if emoji.Len() != 2 || StringLen(emoji) != 2 {
		t.Fatalf("代理对字符应占 2 个 UTF-16 code unit，实际 %d", emoji.Len())
	}
	zh := StringFromUTF8("世界")
	if zh.Len() != 2 {
		t.Fatalf("中文两字应占 2 个 code unit，实际 %d", zh.Len())
	}

	joined := StringConcat(emoji, zh)
	if joined.ToUTF8() != "😀世界" || joined.Len() != 4 {
		t.Fatalf("拼接结果不对：%q len=%d", joined.ToUTF8(), joined.Len())
	}
	if !StringEqual(joined, StringFromUTF8("😀世界")) || StringEqual(emoji, zh) {
		t.Fatal("StringEqual 语义错误")
	}

	// 保留孤立代理项码元，且 CopyRange / CopyUnits 拥有独立底层存储。
	lone := StringFromUnits([]uint16{0xD83D, 'a'})
	cp := CopyRange(lone.Units(), 0, 1)
	if cp.Len() != 1 || cp.Units()[0] != 0xD83D {
		t.Fatalf("孤立代理项未保留：%v", cp.Units())
	}
	raw := []uint16{'x', 'y'}
	copied := CopyUnits(raw)
	raw[0] = 'z'
	if copied.ToUTF8() != "xy" {
		t.Fatalf("CopyUnits 应独立复制存储，实际 %q", copied.ToUTF8())
	}
}

func TestFormatNumberAndPrints(t *testing.T) {
	a, b := 0.1, 0.2
	cases := []struct {
		v    float64
		want string
	}{
		{42, "42"},
		{0, "0"},
		{math.Copysign(0, -1), "-0"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "+Inf"},
		{math.Inf(-1), "-Inf"},
		{a + b, "0.30000000000000004"},
	}
	for _, tc := range cases {
		if got := FormatNumber(tc.v); got != tc.want {
			t.Errorf("FormatNumber(%v)=%q，期望 %q", tc.v, got, tc.want)
		}
	}
	negZero := NumberFromBits(0x8000000000000000)
	if negZero != 0 || !math.Signbit(negZero) {
		t.Fatalf("NumberFromBits 未保留负零位模式")
	}

	var stdout bytes.Buffer
	WithStreamsForTest(&stdout, nil, func() {
		PrintFloat64(negZero)
		PrintBool(true)
		PrintBool(false)
		PrintString(StringFromUTF8("你好😀"))
	})
	want := "-0\ntrue\nfalse\n你好😀\n"
	if stdout.String() != want {
		t.Fatalf("受控输出为 %q，期望 %q", stdout.String(), want)
	}
}

func TestNumberToString(t *testing.T) {
	a, b := 0.1, 0.2
	cases := []struct {
		v    float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{42, "42"},
		{-3.5, "-3.5"},
		{a + b, "0.30000000000000004"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{math.NaN(), "NaN"},
	}
	for _, tc := range cases {
		if got := NumberToString(tc.v).ToUTF8(); got != tc.want {
			t.Errorf("NumberToString(%v)=%q，期望 %q", tc.v, got, tc.want)
		}
	}
}

func TestDataErrorAndPanicIsolation(t *testing.T) {
	if IndexToInt(3) != 3 {
		t.Fatal("IndexToInt(3) 应返回 3")
	}
	CheckBounds(0, 2)
	CheckUnionTag(1, 1)
	if got := RequireIntInRange("测试", 5, 0, 10); got != 5 {
		t.Fatalf("RequireIntInRange=%d，期望 5", got)
	}

	for _, tc := range []struct {
		name string
		fn   func()
		want string
	}{
		{"nan index", func() { IndexToInt(math.NaN()) }, "不是有效整数"},
		{"float index", func() { IndexToInt(1.5) }, "不是有效整数"},
		{"oob index", func() { CheckBounds(2, 2) }, "越界"},
		{"neg index", func() { CheckBounds(-1, 2) }, "越界"},
		{"union tag", func() { CheckUnionTag(0, 1) }, "联合标签"},
		{"range out", func() { RequireIntInRange("退出码", 256, 0, 255) }, "超出允许范围"},
	} {
		msg, trapped := CatchDataError(tc.fn)
		if !trapped || !strings.Contains(msg, tc.want) {
			t.Errorf("%s：trapped=%v msg=%q，期望包含 %q", tc.name, trapped, msg, tc.want)
		}
	}

	// 普通 Go panic 不应被 CatchDataError 伪装成 DataError 吞没。
	var rePanicked any
	func() {
		defer func() { rePanicked = recover() }()
		_, _ = CatchDataError(func() { panic("real unexpected runtime fault") })
	}()
	if rePanicked != "real unexpected runtime fault" {
		t.Fatalf("普通 Go panic 必须原样透传，实际 %v", rePanicked)
	}
}

func TestRegisterAndRunExitHooksLIFOAndOnce(t *testing.T) {
	RunExitHooks() // 清理可能残留状态
	var order []string
	RegisterExitHook(nil)
	RegisterExitHook(func() { order = append(order, "first") })
	RegisterExitHook(func() { order = append(order, "second") })

	RunExitHooks()
	if len(order) != 2 || order[0] != "second" || order[1] != "first" {
		t.Fatalf("退出钩子应按 LIFO 顺序执行，实际：%v", order)
	}
	RunExitHooks()
	if len(order) != 2 {
		t.Fatalf("退出钩子不应重复触发，实际：%v", order)
	}
}
