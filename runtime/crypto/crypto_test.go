package rtcrypto

import (
	"testing"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestSha256StandardVectors(t *testing.T) {
	const (
		emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
		abcHash   = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
		utf8Hash  = "670d9743542cae3ea7ebe36af56bd53648b0a1126162e78d81a32934a711302e"
	)

	if got := Sha256StringHex(str("")).ToUTF8(); got != emptyHash {
		t.Fatalf("Sha256StringHex(\"\")=%q，期望 %q", got, emptyHash)
	}
	if got := Sha256StringHex(str("abc")).ToUTF8(); got != abcHash {
		t.Fatalf("Sha256StringHex(\"abc\")=%q，期望 %q", got, abcHash)
	}
	if got := Sha256StringHex(str("你好")).ToUTF8(); got != utf8Hash {
		t.Fatalf("Sha256StringHex(\"你好\")=%q，期望 %q", got, utf8Hash)
	}

	emptyBuf := rtbytes.BytesNew(0)
	if got := Sha256Hex(emptyBuf).ToUTF8(); got != emptyHash {
		t.Fatalf("Sha256Hex(empty)=%q，期望 %q", got, emptyHash)
	}

	abcBuf := rtbytes.BytesFromUtf8(str("abc"))
	if got := Sha256Hex(abcBuf).ToUTF8(); got != abcHash {
		t.Fatalf("Sha256Hex(\"abc\")=%q，期望 %q", got, abcHash)
	}

	raw := Sha256Bytes(abcBuf)
	if rtbytes.BytesLen(raw) != 32 {
		t.Fatalf("Sha256Bytes 长度=%v，期望 32", rtbytes.BytesLen(raw))
	}
	if got := rtbytes.BytesToHex(raw).ToUTF8(); got != abcHash {
		t.Fatalf("bytesToHex(Sha256Bytes(\"abc\"))=%q，期望 %q", got, abcHash)
	}

	if got := Sha256Hex(nil).ToUTF8(); got != emptyHash {
		t.Fatalf("Sha256Hex(nil)=%q，期望 %q", got, emptyHash)
	}
}
