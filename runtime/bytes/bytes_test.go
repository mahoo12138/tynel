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

func TestBytesPhase0Primitives(t *testing.T) {
	b := BytesNew(8)

	// U16LE
	BytesWriteU16LE(b, 0, 0x1234)
	BytesWriteU16LE(b, 2, 0xABCD)
	if got := BytesReadU16LE(b, 0); got != 0x1234 {
		t.Fatalf("U16LE(0) = %x, want 1234", uint16(got))
	}
	if got := BytesReadU16LE(b, 2); got != 0xABCD {
		t.Fatalf("U16LE(2) = %x, want abcd", uint16(got))
	}

	// F32LE（含常规小数、负零与特殊值）
	BytesWriteF32LE(b, 0, 1.5)
	BytesWriteF32LE(b, 4, -12.25)
	if got := BytesReadF32LE(b, 0); got != 1.5 {
		t.Fatalf("F32LE(0) = %v, want 1.5", got)
	}
	if got := BytesReadF32LE(b, 4); got != -12.25 {
		t.Fatalf("F32LE(4) = %v, want -12.25", got)
	}
	if got := BytesToHex(BytesSlice(b, 0, 4)).ToUTF8(); got != "0000c03f" {
		t.Fatalf("F32LE(1.5) hex = %q, want 0000c03f", got)
	}

	// EnsureCapacity 保留已有字节且扩容容量
	BytesEnsureCapacity(b, 256)
	if BytesLen(b) != 8 {
		t.Fatalf("BytesEnsureCapacity 后长度应保持 8，实际 %v", BytesLen(b))
	}
	if cap(b.Data()) < 256 {
		t.Fatalf("BytesEnsureCapacity 后容量应 >= 256，实际 %d", cap(b.Data()))
	}
	if got := BytesReadF32LE(b, 0); got != 1.5 {
		t.Fatalf("BytesEnsureCapacity 扩容后原数据丢失：got %v", got)
	}

	// Reset 清零长度但保留底层容量
	capBefore := cap(b.Data())
	BytesReset(b)
	if BytesLen(b) != 0 {
		t.Fatalf("BytesReset 后长度应为 0，实际 %v", BytesLen(b))
	}
	if cap(b.Data()) != capBefore {
		t.Fatalf("BytesReset 应保留容量 %d，实际 %d", capBefore, cap(b.Data()))
	}
	if BytesAppend(b, 0x42) != 1 || BytesGet(b, 0) != 0x42 {
		t.Fatal("BytesReset 后重新追加异常")
	}
}
