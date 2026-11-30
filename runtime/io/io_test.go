package rtio

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestIOStandardStreams(t *testing.T) {
	var stdout, stderr bytes.Buffer
	tynelrt.WithStreamsForTest(&stdout, &stderr, func() {
		WriteStdout(tynelrt.StringFromUTF8("hello"))
		WriteStdoutLine(tynelrt.StringFromUTF8(" 世界"))
		WriteStderr(tynelrt.StringFromUTF8("warn:"))
		WriteStderrLine(tynelrt.StringFromUTF8("😀"))
	})
	if stdout.String() != "hello 世界\n" {
		t.Fatalf("stdout=%q，期望 hello 世界\\n", stdout.String())
	}
	if stderr.String() != "warn:😀\n" {
		t.Fatalf("stderr=%q，期望 warn:😀\\n", stderr.String())
	}
}

func TestReadStdinLineAllAndBytes(t *testing.T) {
	withStdinForTest(strings.NewReader("first\r\n中文😀\nlast"), func() {
		ok, v, eof, errStr := ReadStdinLine()
		if !ok || eof || errStr.Len() != 0 || v.ToUTF8() != "first" {
			t.Fatalf("line1: ok=%v v=%q eof=%v err=%q", ok, v.ToUTF8(), eof, errStr.ToUTF8())
		}
		ok, v, eof, errStr = ReadStdinLine()
		if !ok || eof || errStr.Len() != 0 || v.ToUTF8() != "中文😀" {
			t.Fatalf("line2: ok=%v v=%q eof=%v err=%q", ok, v.ToUTF8(), eof, errStr.ToUTF8())
		}
		ok, v, eof, errStr = ReadStdinLine()
		if !ok || eof || errStr.Len() != 0 || v.ToUTF8() != "last" {
			t.Fatalf("line3: ok=%v v=%q eof=%v err=%q", ok, v.ToUTF8(), eof, errStr.ToUTF8())
		}
		ok, v, eof, errStr = ReadStdinLine()
		if !ok || !eof || errStr.Len() != 0 || v.ToUTF8() != "" {
			t.Fatalf("eof: ok=%v v=%q eof=%v err=%q", ok, v.ToUTF8(), eof, errStr.ToUTF8())
		}
	})

	withStdinForTest(strings.NewReader("hello\n世界"), func() {
		ok, v, eof, errStr := ReadStdinAll()
		if !ok || !eof || errStr.Len() != 0 || v.ToUTF8() != "hello\n世界" {
			t.Fatalf("ReadStdinAll: ok=%v v=%q eof=%v err=%q", ok, v.ToUTF8(), eof, errStr.ToUTF8())
		}
	})

	raw := []byte{0x00, 0xde, 0xad, 0xbe, 0xef}
	withStdinForTest(bytes.NewReader(raw), func() {
		ok, buf, eof, errStr := ReadStdinBytes()
		if !ok || !eof || errStr.Len() != 0 || !bytes.Equal(buf.Data(), raw) {
			t.Fatalf("ReadStdinBytes: ok=%v data=%x eof=%v err=%q", ok, buf.Data(), eof, errStr.ToUTF8())
		}
	})
}
