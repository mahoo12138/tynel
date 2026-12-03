package tynelrt

import (
	"math"
	"strconv"
	"testing"
	"unicode/utf8"
)

// FuzzStringUTF16Operations 对 UTF-16 字符串编解码、拼接、比较与切片做模糊测试，
// 验证零 panic、拼接码元长度可加性、自反性与合法 UTF-8 无损往返。
func FuzzStringUTF16Operations(f *testing.F) {
	f.Add("", "")
	f.Add("hello", " world")
	f.Add("你好", "😀🚀")
	f.Add("a\x00b", "\xff\xfe")

	f.Fuzz(func(t *testing.T, a, b string) {
		sa := StringFromUTF8(a)
		sb := StringFromUTF8(b)

		if !StringEqual(sa, sa) {
			t.Fatalf("StringEqual reflexivity failed for %q", a)
		}
		if !StringEqual(CopyUnits(sa.Units()), sa) {
			t.Fatalf("CopyUnits round-trip failed for %q", a)
		}

		sc := StringConcat(sa, sb)
		if sc.Len() != sa.Len()+sb.Len() {
			t.Fatalf("concat UTF-16 length mismatch: %d != %d + %d", sc.Len(), sa.Len(), sb.Len())
		}
		if utf8.ValidString(a) && sa.ToUTF8() != a {
			t.Fatalf("valid UTF-8 round-trip mismatch: got %q want %q", sa.ToUTF8(), a)
		}
		if sa.Len() > 0 {
			half := ClampSliceIndex(float64(sa.Len()/2), sa.Len())
			left := CopyRange(sa.Units(), 0, half)
			right := CopyRange(sa.Units(), half, sa.Len())
			if left.Len()+right.Len() != sa.Len() {
				t.Fatalf("slice split length mismatch: %d + %d != %d", left.Len(), right.Len(), sa.Len())
			}
			if !StringEqual(StringConcat(left, right), sa) {
				t.Fatalf("slice rejoin mismatch for %q", a)
			}
		}
	})
}

// FuzzFormatNumberRoundTrip 对任意 IEEE 754 binary64 位模式测试 FormatNumber，
// 验证零 panic、特殊值规范输出及有限数值可无损往返解析。
func FuzzFormatNumberRoundTrip(f *testing.F) {
	f.Add(uint64(0))
	f.Add(math.Float64bits(math.Copysign(0, -1)))
	f.Add(math.Float64bits(0.1))
	f.Add(math.Float64bits(0.1 + 0.2))
	f.Add(math.Float64bits(math.NaN()))
	f.Add(math.Float64bits(math.Inf(1)))
	f.Add(math.Float64bits(math.Inf(-1)))
	f.Add(math.Float64bits(1e-7))
	f.Add(math.Float64bits(1e21))

	f.Fuzz(func(t *testing.T, bits uint64) {
		v := math.Float64frombits(bits)
		s := FormatNumber(v)
		switch {
		case math.IsNaN(v):
			if s != "NaN" {
				t.Fatalf("FormatNumber(NaN) = %q, want NaN", s)
			}
		case math.IsInf(v, 1):
			if s != "+Inf" {
				t.Fatalf("FormatNumber(+Inf) = %q, want +Inf", s)
			}
		case math.IsInf(v, -1):
			if s != "-Inf" {
				t.Fatalf("FormatNumber(-Inf) = %q, want -Inf", s)
			}
		case v == 0:
			if math.Signbit(v) {
				if s != "-0" {
					t.Fatalf("FormatNumber(-0) = %q, want -0", s)
				}
			} else if s != "0" {
				t.Fatalf("FormatNumber(+0) = %q, want 0", s)
			}
		default:
			parsed, err := strconv.ParseFloat(s, 64)
			if err != nil {
				t.Fatalf("FormatNumber(%g) = %q failed ParseFloat: %v", v, s, err)
			}
			if parsed != v {
				t.Fatalf("FormatNumber(%g) = %q parsed back as %g", v, s, parsed)
			}
		}
	})
}
