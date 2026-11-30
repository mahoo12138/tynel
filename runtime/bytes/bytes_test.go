package rtbytes

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestBytesCoreAndCodecs(t *testing.T) {
	b := BytesNew(4)
	if BytesLen(b) != 4 || BytesGet(b, 0) != 0 {
		t.Fatalf("BytesNew 初始值异常：len=%v b[0]=%v", BytesLen(b), BytesGet(b, 0))
	}
	BytesWriteU32LE(b, 0, 0x12345678)
	if got := BytesReadU32LE(b, 0); got != 0x12345678 {
		t.Fatalf("U32LE 读回 %x，期望 12345678", uint32(got))
	}
	if got := BytesToHex(b).ToUTF8(); got != "78563412" {
		t.Fatalf("U32LE 十六进制为 %q，期望 78563412", got)
	}
	BytesWriteU32BE(b, 0, 0xCAFEBABE)
	if got := BytesReadU32BE(b, 0); got != 0xCAFEBABE {
		t.Fatalf("U32BE 读回 %x，期望 cafebabe", uint32(got))
	}
	if got := BytesToHex(b).ToUTF8(); got != "cafebabe" {
		t.Fatalf("U32BE 十六进制为 %q，期望 cafebabe", got)
	}

	BytesSet(b, 1, 0x00)
	if BytesAppend(b, 0xFF) != 5 || BytesGet(b, 4) != 0xFF {
		t.Fatalf("BytesAppend 异常")
	}

	sl := BytesSlice(b, 1, -1)
	if BytesLen(sl) != 3 || BytesGet(sl, 0) != 0x00 || BytesGet(sl, 2) != 0xBE {
		t.Fatalf("BytesSlice 异常：hex=%s", BytesToHex(sl).ToUTF8())
	}
	BytesSet(sl, 0, 0x99)
	if BytesGet(b, 1) != 0x00 {
		t.Fatal("BytesSlice 应返回独立副本，不应修改原缓冲")
	}

	u := BytesFromUtf8(str("hi世界😀"))
	ok, back, errMsg := BytesToUtf8(u)
	if !ok || errMsg.Len() != 0 || back.ToUTF8() != "hi世界😀" {
		t.Fatalf("UTF-8 往返失败：ok=%v back=%q err=%q", ok, back.ToUTF8(), errMsg.ToUTF8())
	}

	badUTF8 := FromSlice([]byte{0xff, 0xfe})
	if ok, _, errMsg := BytesToUtf8(badUTF8); ok || errMsg.Len() == 0 {
		t.Fatalf("非法 UTF-8 应返回 ok=false")
	}

	ok, parsed, errMsg := BytesFromHex(str("DEadBeEf"))
	if !ok || errMsg.Len() != 0 || BytesToHex(parsed).ToUTF8() != "deadbeef" {
		t.Fatalf("BytesFromHex 失败：ok=%v hex=%q err=%q", ok, BytesToHex(parsed).ToUTF8(), errMsg.ToUTF8())
	}
	if ok, _, _ := BytesFromHex(str("abc")); ok {
		t.Fatal("奇数长度 hex 应返回 ok=false")
	}
	if ok, _, _ := BytesFromHex(str("zz")); ok {
		t.Fatal("非法字符 hex 应返回 ok=false")
	}

	cat := BytesConcat(BytesFromUtf8(str("ab")), BytesFromUtf8(str("cd")))
	if !BytesEqual(cat, BytesFromUtf8(str("abcd"))) || BytesEqual(cat, BytesFromUtf8(str("abce"))) {
		t.Fatal("BytesConcat / BytesEqual 异常")
	}
}
