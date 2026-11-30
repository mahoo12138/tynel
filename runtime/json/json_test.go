package json

import (
	"math"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestParseAndStringifyPrimitives(t *testing.T) {
	cases := []struct {
		input string
		want  string
		kind  int32
	}{
		{"null", "null", KindNull},
		{"  true \t\r\n", "true", KindBool},
		{"false", "false", KindBool},
		{"0", "0", KindNumber},
		{"-0", "0", KindNumber},
		{"42.5", "42.5", KindNumber},
		{"1e-5", "1e-05", KindNumber},
		{`"hello <world> & \"tynel\""`, `"hello <world> & \"tynel\""`, KindString},
		{`"中文🚀\u0041\u0001\b\f\n\r\t\/"`, `"中文🚀A\u0001\b\f\n\r\t/"`, KindString},
		{"[]", "[]", KindArray},
		{"{}", "{}", KindObject},
	}
	for _, tc := range cases {
		ok, val, errMsg, off, line, col := Parse(tynelrt.StringFromUTF8(tc.input))
		if !ok {
			t.Fatalf("Parse(%q) failed: %q at %v:%v:%v", tc.input, errMsg.ToUTF8(), off, line, col)
		}
		if KindOf(val) != tc.kind {
			t.Fatalf("Parse(%q) kind = %d, want %d", tc.input, KindOf(val), tc.kind)
		}
		sok, out, serr, _, _, _ := Stringify(val)
		if !sok {
			t.Fatalf("Stringify(%q) failed: %q", tc.input, serr.ToUTF8())
		}
		if got := out.ToUTF8(); got != tc.want {
			t.Fatalf("roundtrip(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestParseDuplicateKeysAndDeterministicSort(t *testing.T) {
	ok, val, errMsg, _, _, _ := Parse(tynelrt.StringFromUTF8(`{"z":1,"a":2,"z":3,"m":[true,null]}`))
	if !ok {
		t.Fatalf("Parse failed: %s", errMsg.ToUTF8())
	}
	sok, out, serr, _, _, _ := Stringify(val)
	if !sok {
		t.Fatalf("Stringify failed: %s", serr.ToUTF8())
	}
	want := `{"a":2,"m":[true,null],"z":3}`
	if got := out.ToUTF8(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStringifyPrettyAndInvalidIndent(t *testing.T) {
	ok, val, _, _, _, _ := Parse(tynelrt.StringFromUTF8(`{"b":[1,{}],"a":[]}`))
	if !ok {
		t.Fatal("Parse failed")
	}
	pok, pout, perr, _, _, _ := StringifyPretty(val, 2)
	if !pok {
		t.Fatalf("StringifyPretty failed: %s", perr.ToUTF8())
	}
	want := "{\n  \"a\": [],\n  \"b\": [\n    1,\n    {}\n  ]\n}"
	if got := pout.ToUTF8(); got != want {
		t.Fatalf("pretty mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	pok0, pout0, _, _, _, _ := StringifyPretty(val, 0)
	if !pok0 || pout0.ToUTF8() != `{"a":[],"b":[1,{}]}` {
		t.Fatalf("indent 0 unexpected: ok=%v out=%q", pok0, pout0.ToUTF8())
	}

	for _, bad := range []float64{-1, 1.5, 17, math.NaN(), math.Inf(1)} {
		if ok, _, _, _, _, _ := StringifyPretty(val, bad); ok {
			t.Fatalf("expected invalid indent %v to fail", bad)
		}
	}
}

func TestParseStrictRejectionsAndPositions(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantOff  float64
		wantLine float64
		wantCol  float64
	}{
		{"empty", "   ", 3, 1, 4},
		{"trailing_garbage", `{"a":1} trailing`, 8, 1, 9},
		{"leading_zero", `01`, 1, 1, 2},
		{"plus_number", `+1`, 0, 1, 1},
		{"trailing_dot", `1.`, 2, 1, 3},
		{"trailing_comma_array", "[1,\n]", 4, 2, 1},
		{"trailing_comma_object", "{\"a\":1,}", 7, 1, 8},
		{"unescaped_control", "\"a\nb\"", 2, 1, 3},
		{"bad_escape", `"\x"`, 1, 1, 2},
		{"overflow_number", `1e309`, 0, 1, 1},
		{"multiline_error", "{\n  \"a\": [\n    1,\n    ?\n  ]\n}", 22, 4, 5},
	}
	for _, tc := range cases {
		ok, _, errMsg, off, line, col := Parse(tynelrt.StringFromUTF8(tc.input))
		if ok {
			t.Fatalf("%s: expected Parse(%q) to fail", tc.name, tc.input)
		}
		if errMsg.Len() == 0 {
			t.Fatalf("%s: expected non-empty errorMessage", tc.name)
		}
		if off != tc.wantOff || line != tc.wantLine || col != tc.wantCol {
			t.Fatalf("%s: pos=(%v,%v,%v), want (%v,%v,%v) (err=%s)",
				tc.name, off, line, col, tc.wantOff, tc.wantLine, tc.wantCol, errMsg.ToUTF8())
		}
	}
}

func TestDepthLimitAndNonFiniteNumbers(t *testing.T) {
	deep := strings.Repeat("[", MaxDepth+1) + strings.Repeat("]", MaxDepth+1)
	if ok, _, _, _, _, _ := Parse(tynelrt.StringFromUTF8(deep)); ok {
		t.Fatal("expected depth > MaxDepth parse to fail")
	}

	okDeep := strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth)
	ok, val, errMsg, _, _, _ := Parse(tynelrt.StringFromUTF8(okDeep))
	if !ok {
		t.Fatalf("expected depth == MaxDepth parse to succeed, got %s", errMsg.ToUTF8())
	}
	if sok, _, serr, _, _, _ := Stringify(val); !sok {
		t.Fatalf("expected depth == MaxDepth stringify to succeed, got %s", serr.ToUTF8())
	}

	cyc := MakeArray(1)
	ArraySet(cyc, 0, cyc)
	if sok, _, _, _, _, _ := Stringify(cyc); sok {
		t.Fatal("expected cyclic array stringify to fail")
	}

	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if sok, _, _, _, _, _ := Stringify(MakeNumber(bad)); sok {
			t.Fatalf("expected non-finite %v stringify to fail", bad)
		}
	}
}

func TestUTF16SurrogateAndLoneSurrogatePreservation(t *testing.T) {
	ok, val, errMsg, _, _, _ := Parse(tynelrt.StringFromUTF8(`"\uD83D\uDE00\uD800"`))
	if !ok {
		t.Fatalf("Parse failed: %s", errMsg.ToUTF8())
	}
	units := StrOf(val).Units()
	if len(units) != 3 || units[0] != 0xD83D || units[1] != 0xDE00 || units[2] != 0xD800 {
		t.Fatalf("unexpected UTF-16 units: %#x", units)
	}
	sok, out, serr, _, _, _ := Stringify(val)
	if !sok {
		t.Fatalf("Stringify failed: %s", serr.ToUTF8())
	}
	outUnits := out.Units()
	if len(outUnits) != 5 || outUnits[0] != '"' || outUnits[1] != 0xD83D || outUnits[2] != 0xDE00 || outUnits[3] != 0xD800 || outUnits[4] != '"' {
		t.Fatalf("unexpected stringified UTF-16 units: %#x", outUnits)
	}
}
