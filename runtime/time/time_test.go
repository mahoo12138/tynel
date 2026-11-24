package rttime

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestTimeClocksCalendarAndISO8601(t *testing.T) {
	if NowUnixMs() <= 0 || NowUnixSec() <= 0 {
		t.Fatal("墙上时钟应为正数")
	}
	m1 := MonotonicNs()
	SleepMs(0)
	m2 := MonotonicNs()
	if m2 < m1 || MonotonicMs() < 0 {
		t.Fatalf("单调时钟不应倒退：%v -> %v", m1, m2)
	}

	for _, bad := range []float64{-1, math.NaN(), math.Inf(1), MaxSleep + 1} {
		msg, trapped := tynelrt.CatchDataError(func() { SleepMs(bad) })
		if !trapped || !strings.Contains(msg, "time.sleepMs") {
			t.Errorf("SleepMs(%v) 应触发 DataError，trapped=%v msg=%q", bad, trapped, msg)
		}
	}

	// 历法与 RFC 3339 往返。
	ok, ms, errMsg := FromUtcDateTime(2026, 11, 19, 9, 5, 6, 789)
	if !ok || errMsg.Len() != 0 {
		t.Fatalf("FromUtcDateTime 失败：%v %q", ok, errMsg.ToUTF8())
	}
	ok, iso, _ := FormatUtcIso(ms)
	if !ok || iso.ToUTF8() != "2026-11-19T09:05:06.789Z" {
		t.Fatalf("FormatUtcIso=%v %q", ok, iso.ToUTF8())
	}
	ok, parsed, _ := ParseUtcIso(str("2026-11-19T17:05:06.789+08:00"))
	if !ok || parsed != ms {
		t.Fatalf("带时区偏移的 ParseUtcIso=%v %v，期望 %v", ok, parsed, ms)
	}
	ok, y, mo, d, h, mi, s, milli, wd, _ := ToUtcDateTime(ms)
	if !ok || y != 2026 || mo != 11 || d != 19 || h != 9 || mi != 5 || s != 6 || milli != 789 || wd != 4 {
		t.Fatalf("ToUtcDateTime 结果不符：%v %v-%v-%v %v:%v:%v.%v wd=%v", ok, y, mo, d, h, mi, s, milli, wd)
	}

	// 闰年边界与非法输入返回 ok=false，不触发 DataError。
	if ok, _, _ := FromUtcDateTime(2024, 2, 29, 0, 0, 0, 0); !ok {
		t.Error("2024-02-29 应为合法闰日")
	}
	if ok, _, _ := FromUtcDateTime(1900, 2, 29, 0, 0, 0, 0); ok {
		t.Error("1900-02-29 不是闰日，应返回 ok=false")
	}
	if ok, _, _ := ParseUtcIso(str("2026-02-29T00:00:00Z")); ok {
		t.Error("2026-02-29 应返回 ok=false")
	}
	if ok, _, _ := FormatUtcIso(float64(MaxUtcMs) + 1); ok {
		t.Error("超出 9999 年的时间戳应返回 ok=false")
	}
}
