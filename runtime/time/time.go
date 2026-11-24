// Package rttime 提供 Native ABI v1 @tynel/time 的时钟、同步休眠与严格 UTC 历法/RFC 3339 实现。
package rttime

import (
	"fmt"
	"math"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

var processStart = time.Now()

const (
	// MinUtcMs 与 MaxUtcMs 是 0000-01-01T00:00:00.000Z 与 9999-12-31T23:59:59.999Z 的 Unix 毫秒边界。
	MinUtcMs int64   = -62167219200000
	MaxUtcMs int64   = 253402300799999
	MaxSleep float64 = 9223372036854
)

func NowUnixMs() float64 {
	return float64(time.Now().UnixMilli())
}

func NowUnixSec() float64 {
	return float64(time.Now().Unix())
}

func MonotonicMs() float64 {
	return float64(time.Since(processStart).Nanoseconds()) / 1e6
}

func MonotonicNs() float64 {
	return float64(time.Since(processStart).Nanoseconds())
}

func SleepMs(ms float64) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		tynelrt.DataError("time.sleepMs: 休眠毫秒数必须是非负有限数字")
	}
	if ms > MaxSleep {
		tynelrt.DataError("time.sleepMs: 休眠毫秒数超出支持上限")
	}
	if ms == 0 {
		return
	}
	time.Sleep(time.Duration(ms * 1e6))
}

func clipUtcMs(unixMs float64) (int64, string) {
	if math.IsNaN(unixMs) || math.IsInf(unixMs, 0) {
		return 0, "时间戳必须是有限数字"
	}
	tr := math.Trunc(unixMs)
	if tr < float64(MinUtcMs) || tr > float64(MaxUtcMs) {
		return 0, "时间戳超出支持范围 [0000-01-01T00:00:00.000Z, 9999-12-31T23:59:59.999Z]"
	}
	return int64(tr), ""
}

func checkIntRange(name string, v float64, minV, maxV int) (int, string) {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
		return 0, name + " 必须是有限整数"
	}
	if v < float64(minV) || v > float64(maxV) {
		return 0, fmt.Sprintf("%s 超出允许范围 [%d, %d]", name, minV, maxV)
	}
	return int(v), ""
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (year%4 == 0 && year%100 != 0) || year%400 == 0 {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func ToUtcDateTime(unixMs float64) (bool, float64, float64, float64, float64, float64, float64, float64, float64, tynelrt.String) {
	ms, errText := clipUtcMs(unixMs)
	if errText != "" {
		return false, 0, 0, 0, 0, 0, 0, 0, 0, tynelrt.StringFromUTF8(errText)
	}
	t := time.UnixMilli(ms).UTC()
	return true,
		float64(t.Year()),
		float64(t.Month()),
		float64(t.Day()),
		float64(t.Hour()),
		float64(t.Minute()),
		float64(t.Second()),
		float64(t.Nanosecond() / 1_000_000),
		float64(t.Weekday()),
		tynelrt.String{}
}

func FromUtcDateTime(year, month, day, hour, minute, second, millisecond float64) (bool, float64, tynelrt.String) {
	y, errText := checkIntRange("year", year, 0, 9999)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	mo, errText := checkIntRange("month", month, 1, 12)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	d, errText := checkIntRange("day", day, 1, daysInMonth(y, mo))
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	h, errText := checkIntRange("hour", hour, 0, 23)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	mi, errText := checkIntRange("minute", minute, 0, 59)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	s, errText := checkIntRange("second", second, 0, 59)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	ms, errText := checkIntRange("millisecond", millisecond, 0, 999)
	if errText != "" {
		return false, 0, tynelrt.StringFromUTF8(errText)
	}
	t := time.Date(y, time.Month(mo), d, h, mi, s, ms*1_000_000, time.UTC)
	return true, float64(t.UnixMilli()), tynelrt.String{}
}

func FormatUtcIso(unixMs float64) (bool, tynelrt.String, tynelrt.String) {
	ms, errText := clipUtcMs(unixMs)
	if errText != "" {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errText)
	}
	t := time.UnixMilli(ms).UTC()
	iso := fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d.%03dZ",
		t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/1_000_000)
	return true, tynelrt.StringFromUTF8(iso), tynelrt.String{}
}

func parseDigits(u []uint16, start, count int) (int, bool) {
	if start+count > len(u) {
		return 0, false
	}
	v := 0
	for i := 0; i < count; i++ {
		c := u[start+i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

func ParseUtcIso(text tynelrt.String) (bool, float64, tynelrt.String) {
	bad := func(msg string) (bool, float64, tynelrt.String) {
		return false, 0, tynelrt.StringFromUTF8(msg)
	}
	u := text.Units()
	if len(u) < 20 {
		return bad("无效的 RFC 3339 / ISO-8601 时间字符串")
	}
	for _, c := range u {
		if c >= 0x80 {
			return bad("时间字符串只能包含 ASCII 字符")
		}
	}
	if u[4] != '-' || u[7] != '-' || u[10] != 'T' || u[13] != ':' || u[16] != ':' {
		return bad("时间字符串必须满足 YYYY-MM-DDTHH:MM:SS(.f)?(Z|±HH:MM) 格式")
	}
	y, ok := parseDigits(u, 0, 4)
	if !ok {
		return bad("年份必须是 4 位数字")
	}
	mo, ok := parseDigits(u, 5, 2)
	if !ok || mo < 1 || mo > 12 {
		return bad("月份超出 [01, 12]")
	}
	d, ok := parseDigits(u, 8, 2)
	if !ok || d < 1 || d > daysInMonth(y, mo) {
		return bad("日期超出该月有效天数")
	}
	h, ok := parseDigits(u, 11, 2)
	if !ok || h > 23 {
		return bad("小时超出 [00, 23]")
	}
	mi, ok := parseDigits(u, 14, 2)
	if !ok || mi > 59 {
		return bad("分钟超出 [00, 59]")
	}
	s, ok := parseDigits(u, 17, 2)
	if !ok || s > 59 {
		return bad("秒数超出 [00, 59]")
	}
	pos := 19
	ms := 0
	if pos < len(u) && u[pos] == '.' {
		pos++
		fracStart := pos
		for pos < len(u) && u[pos] >= '0' && u[pos] <= '9' {
			pos++
		}
		fracLen := pos - fracStart
		if fracLen < 1 || fracLen > 9 {
			return bad("小数秒必须包含 1 到 9 位数字")
		}
		mul := 100
		for i := 0; i < fracLen && i < 3; i++ {
			ms += int(u[fracStart+i]-'0') * mul
			mul /= 10
		}
	}
	if pos >= len(u) {
		return bad("缺少时区后缀（Z 或 ±HH:MM）")
	}
	var offsetSec int64
	switch u[pos] {
	case 'Z':
		if pos+1 != len(u) {
			return bad("时区 Z 后存在多余字符")
		}
	case '+', '-':
		if pos+6 != len(u) || u[pos+3] != ':' {
			return bad("时区偏移必须为 ±HH:MM 格式")
		}
		offH, okH := parseDigits(u, pos+1, 2)
		offM, okM := parseDigits(u, pos+4, 2)
		if !okH || !okM || offH > 23 || offM > 59 {
			return bad("时区偏移超出 [00:00, 23:59]")
		}
		offsetSec = int64(offH*3600 + offM*60)
		if u[pos] == '-' {
			offsetSec = -offsetSec
		}
	default:
		return bad("未知的时区后缀")
	}
	utcMs := time.Date(y, time.Month(mo), d, h, mi, s, ms*1_000_000, time.UTC).UnixMilli() - offsetSec*1000
	if utcMs < MinUtcMs || utcMs > MaxUtcMs {
		return bad("解析后的 UTC 时间戳超出 [0000..9999] 支持范围")
	}
	return true, float64(utcMs), tynelrt.String{}
}
