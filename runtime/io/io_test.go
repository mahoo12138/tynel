package rtio

import (
	"bytes"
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
