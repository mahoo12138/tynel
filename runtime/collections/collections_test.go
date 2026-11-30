package rtcollections

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestCollectionsBoundsAndRange(t *testing.T) {
	if Cap(0) != 0 || Cap(16) != 16 || Count(5) != 5 {
		t.Fatal("Cap/Count 合法值异常")
	}
	if CheckIndex(2, 5) != 2 || CheckLastIndex(3) != 2 || CheckConcatLen(3, 4) != 7 {
		t.Fatal("CheckIndex/CheckLastIndex/CheckConcatLen 合法值异常")
	}
	if SliceStart(5, -2) != 3 || SliceEnd(5, 3, 1) != 3 || SliceEnd(5, 1, 4) != 4 {
		t.Fatal("SliceStart/SliceEnd 异常")
	}

	got := ArrayRange(2, 5)
	if len(got) != 3 || got[0] != 2 || got[1] != 3 || got[2] != 4 {
		t.Fatalf("ArrayRange(2,5)=%v", got)
	}
	if empty := ArrayRange(5, 5); empty != nil {
		t.Fatalf("ArrayRange(5,5) 应为 nil，实际 %v", empty)
	}

	for _, tc := range []struct {
		name string
		fn   func()
		want string
	}{
		{"neg cap", func() { _ = Cap(-1) }, "列表容量"},
		{"huge count", func() { _ = Count(float64(MaxLength + 1)) }, "数组长度"},
		{"oob index", func() { _ = CheckIndex(3, 3) }, "越界"},
		{"empty pop", func() { _ = CheckLastIndex(0) }, "listPop"},
		{"concat overflow", func() { _ = CheckConcatLen(MaxLength, 1) }, "超过上限"},
		{"range nan", func() { _ = ArrayRange(math.NaN(), 5) }, "不是有效整数"},
		{"range overflow", func() { _ = ArrayRange(0, float64(MaxLength+1)) }, "超过上限"},
	} {
		msg, trapped := tynelrt.CatchDataError(tc.fn)
		if !trapped || !strings.Contains(msg, tc.want) {
			t.Errorf("%s：trapped=%v msg=%q，期望包含 %q", tc.name, trapped, msg, tc.want)
		}
	}
}

func TestSameValueZeroKeysAndStableSort(t *testing.T) {
	negZero := math.Copysign(0, -1)
	if KeyNumber(negZero) != KeyNumber(0) || KeyNumber(negZero) != 0 {
		t.Fatalf("KeyNumber(-0) 与 KeyNumber(+0) 应一致")
	}
	normZero := NormNumberKey(negZero)
	if normZero != 0 || math.Signbit(normZero) {
		t.Fatalf("NormNumberKey(-0) 应为 +0，实际 signbit=%v", math.Signbit(normZero))
	}
	nan1 := math.Float64frombits(0x7ff8000000000001)
	nan2 := math.Float64frombits(0x7ff8000000000123)
	if KeyNumber(nan1) != KeyNumber(nan2) {
		t.Fatalf("不同 NaN 位模式应归一化为同一键：%x vs %x", KeyNumber(nan1), KeyNumber(nan2))
	}
	if KeyNumber(math.Inf(1)) == KeyNumber(math.Inf(-1)) {
		t.Fatal("+Inf 与 -Inf 不应相同")
	}

	// UTF-16 键无损区分普通字符串、中文、emoji 与孤立代理项。
	if KeyString(tynelrt.StringFromUTF8("")) != "" {
		t.Fatal("空字符串键应为空")
	}
	s1 := tynelrt.StringFromUTF8("你好🚀")
	s2 := tynelrt.StringFromUTF8("你好🚀")
	s3 := tynelrt.StringFromUnits([]uint16{0xD800})
	s4 := tynelrt.StringFromUnits([]uint16{0xD801})
	if KeyString(s1) != KeyString(s2) {
		t.Fatal("相同字符串应产生相同键")
	}
	if KeyString(s3) == KeyString(s4) {
		t.Fatal("不同孤立代理项应产生不同键")
	}

	// StableSort 保持相等元素相对顺序。
	type item struct {
		key int
		id  int
	}
	xs := []item{{2, 1}, {1, 2}, {2, 3}, {1, 4}, {2, 5}}
	StableSort(len(xs),
		func(i, j int) bool { return xs[i].key < xs[j].key },
		func(i, j int) { xs[i], xs[j] = xs[j], xs[i] },
	)
	wantIDs := []int{2, 4, 1, 3, 5}
	for i, w := range wantIDs {
		if xs[i].id != w {
			t.Fatalf("StableSort 破坏稳定性：got=%+v wantIDs=%v", xs, wantIDs)
		}
	}
}
