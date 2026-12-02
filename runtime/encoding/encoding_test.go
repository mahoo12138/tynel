package encoding

import (
	"bytes"
	"testing"
)

func TestBase64RoundTripAndErrors(t *testing.T) {
	cases := []struct {
		raw []byte
		std string
		url string
	}{
		{[]byte{}, "", ""},
		{[]byte("f"), "Zg==", "Zg"},
		{[]byte("fo"), "Zm8=", "Zm8"},
		{[]byte("foo"), "Zm9v", "Zm9v"},
		{[]byte{0xfb, 0xff, 0xfe}, "+//+", "-__-"},
		{[]byte("你好, Tynel!"), "5L2g5aW9LCBUeW5lbCE=", "5L2g5aW9LCBUeW5lbCE"},
	}
	for _, tc := range cases {
		if got := Base64Encode(tc.raw); got != tc.std {
			t.Fatalf("Base64Encode(%x) = %q, want %q", tc.raw, got, tc.std)
		}
		ok, dec, errMsg := Base64Decode(tc.std)
		if !ok || errMsg != "" || !bytes.Equal(dec, tc.raw) {
			t.Fatalf("Base64Decode(%q) = (%v, %x, %q), want (true, %x, \"\")", tc.std, ok, dec, errMsg, tc.raw)
		}
		if got := Base64UrlEncode(tc.raw); got != tc.url {
			t.Fatalf("Base64UrlEncode(%x) = %q, want %q", tc.raw, got, tc.url)
		}
		ok, dec, errMsg = Base64UrlDecode(tc.url)
		if !ok || errMsg != "" || !bytes.Equal(dec, tc.raw) {
			t.Fatalf("Base64UrlDecode(%q) = (%v, %x, %q), want (true, %x, \"\")", tc.url, ok, dec, errMsg, tc.raw)
		}
	}
	// URL-safe padded input should also decode cleanly.
	if ok, dec, _ := Base64UrlDecode("Zg=="); !ok || string(dec) != "f" {
		t.Fatalf("Base64UrlDecode padded failed: ok=%v dec=%q", ok, dec)
	}
	// Invalid inputs must fail strictly.
	for _, bad := range []string{"Zg", "Zg===", "Zm\n9v", "!!!!", "Zh=="} {
		if ok, _, _ := Base64Decode(bad); ok {
			t.Fatalf("Base64Decode(%q) unexpectedly succeeded", bad)
		}
	}
	for _, bad := range []string{"+//+", "Zm\r9v", "Zg=", "Zh=="} {
		if ok, _, _ := Base64UrlDecode(bad); ok {
			t.Fatalf("Base64UrlDecode(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestHexAndUtf8(t *testing.T) {
	raw := []byte{0x00, 0x0a, 0xde, 0xad, 0xbe, 0xef}
	if got := HexEncode(raw); got != "000adeadbeef" {
		t.Fatalf("HexEncode = %q", got)
	}
	ok, dec, _ := HexDecode("000aDEADBEEF")
	if !ok || !bytes.Equal(dec, raw) {
		t.Fatalf("HexDecode failed: ok=%v dec=%x", ok, dec)
	}
	if ok, _, _ := HexDecode("abc"); ok {
		t.Fatalf("odd hex length should fail")
	}
	if ok, _, _ := HexDecode("zz"); ok {
		t.Fatalf("invalid hex chars should fail")
	}

	u := Utf8Encode("Tynel🚀中文")
	ok, s, _ := Utf8Decode(u)
	if !ok || s != "Tynel🚀中文" {
		t.Fatalf("Utf8 roundtrip failed: ok=%v s=%q", ok, s)
	}
	if ok, _, _ := Utf8Decode([]byte{0xff, 0xfe}); ok {
		t.Fatalf("invalid utf8 should fail")
	}
}

func TestUrlAndQuery(t *testing.T) {
	if got := UrlEncodeComponent("a b+c/d~e-f_g.h! 你好"); got != "a%20b%2Bc%2Fd~e-f_g.h%21%20%E4%BD%A0%E5%A5%BD" {
		t.Fatalf("UrlEncodeComponent = %q", got)
	}
	ok, s, _ := UrlDecodeComponent("a%20b+c%2Fd%E4%BD%A0%E5%A5%BD")
	if !ok || s != "a b+c/d你好" {
		t.Fatalf("UrlDecodeComponent = (%v, %q)", ok, s)
	}
	if got := UrlEncodeQuery("hello world+1&2=3"); got != "hello+world%2B1%262%3D3" {
		t.Fatalf("UrlEncodeQuery = %q", got)
	}
	ok, s, _ = UrlDecodeQuery("hello+world%2B1%262%3D3")
	if !ok || s != "hello world+1&2=3" {
		t.Fatalf("UrlDecodeQuery = (%v, %q)", ok, s)
	}
	for _, bad := range []string{"%", "%2", "%GG", "%FF"} {
		if ok, _, _ := UrlDecodeComponent(bad); ok {
			t.Fatalf("UrlDecodeComponent(%q) should fail", bad)
		}
		if ok, _, _ := UrlDecodeQuery(bad); ok {
			t.Fatalf("UrlDecodeQuery(%q) should fail", bad)
		}
	}

	ok, keys, vals, errMsg := QueryParse("?a=1&b=hello+world&a=2&flag&&empty=")
	if !ok || errMsg != "" {
		t.Fatalf("QueryParse failed: %q", errMsg)
	}
	wantK := []string{"a", "b", "a", "flag", "empty"}
	wantV := []string{"1", "hello world", "2", "", ""}
	if len(keys) != len(wantK) || len(vals) != len(wantV) {
		t.Fatalf("QueryParse len mismatch: %v / %v", keys, vals)
	}
	for i := range wantK {
		if keys[i] != wantK[i] || vals[i] != wantV[i] {
			t.Fatalf("entry %d = (%q, %q), want (%q, %q)", i, keys[i], vals[i], wantK[i], wantV[i])
		}
	}
	if got := QueryStringify(keys, vals); got != "a=1&b=hello+world&a=2&flag=&empty=" {
		t.Fatalf("QueryStringify = %q", got)
	}
	if ok, _, _, _ := QueryParse("a=%ZZ"); ok {
		t.Fatalf("QueryParse invalid escape should fail")
	}
}
