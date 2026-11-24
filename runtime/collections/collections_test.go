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
