package regex

import (
	"strings"
	"testing"
	"time"
)

func TestCompileAndFlags(t *testing.T) {
	ok, pat, errMsg := Compile(`(\w+)-(\d+)`)
	if !ok || pat != `(\w+)-(\d+)` || errMsg != "" {
		t.Fatalf("Compile failed: %v %q %q", ok, pat, errMsg)
	}
	if ok, _, _ := Compile(`[unclosed`); ok {
		t.Fatalf("invalid regex should fail")
	}
	ok, pat, _ = CompileWithFlags(`hello`, "im")
	if !ok || pat != `(?im)hello` {
		t.Fatalf("CompileWithFlags failed: %v %q", ok, pat)
	}
	if !Test(pat, "foo\nHELLO") {
		t.Fatalf("case-insensitive match should succeed")
	}
	if ok, _, _ := CompileWithFlags(`a`, "ii"); ok {
		t.Fatalf("duplicate flag should fail")
	}
	if ok, _, _ := CompileWithFlags(`a`, "x"); ok {
		t.Fatalf("unknown flag should fail")
	}
}

func TestFindFindAllUTF16Offsets(t *testing.T) {
	// "😀" 占 2 个 UTF-16 code unit，"你" 占 1 个 UTF-16 code unit。
	input := "😀你abc123def456"
	ok, pat, _ := Compile(`([a-z]+)(\d+)`)
	if !ok {
		t.Fatal("compile failed")
	}
	matched, text, start, end, groups := Find(pat, input)
	if !matched || text != "abc123" || start != 3 || end != 9 {
		t.Fatalf("Find = (%v, %q, %v, %v)", matched, text, start, end)
	}
	if len(groups) != 3 || groups[0] != "abc123" || groups[1] != "abc" || groups[2] != "123" {
		t.Fatalf("groups = %v", groups)
	}
	texts, starts, ends, flat, lens := FindAll(pat, input, -1)
	if len(texts) != 2 || texts[0] != "abc123" || texts[1] != "def456" || starts[1] != 9 || ends[1] != 15 {
		t.Fatalf("FindAll mismatch: %v %v %v", texts, starts, ends)
	}
	if len(lens) != 2 || lens[0] != 3 || lens[1] != 3 || len(flat) != 6 || flat[4] != "def" || flat[5] != "456" {
		t.Fatalf("FindAll groups mismatch: %v %v", lens, flat)
	}
	texts1, _, _, _, _ := FindAll(pat, input, 1)
	if len(texts1) != 1 {
		t.Fatalf("FindAll limit=1 got %d", len(texts1))
	}
}

func TestReplaceSplitEscapeAndLinearTime(t *testing.T) {
	_, pat, _ := Compile(`(\w+)=(\d+)`)
	if got := Replace(pat, "a=1 b=2", "$2:$1"); got != "1:a b=2" {
		t.Fatalf("Replace = %q", got)
	}
	if got := ReplaceAll(pat, "a=1 b=2", "$2:$1"); got != "1:a 2:b" {
		t.Fatalf("ReplaceAll = %q", got)
	}
	parts := Split(`,\s*`, "x, y,  z", 2)
	if len(parts) != 2 || parts[0] != "x" || parts[1] != "y,  z" {
		t.Fatalf("Split = %v", parts)
	}
	if got := Escape("a+b*(c)?"); got != `a\+b\*\(c\)\?` {
		t.Fatalf("Escape = %q", got)
	}
	// 经典 ReDoS 恶意模式 (a+)+$ 在线性时间引擎下应瞬间返回。
	_, evil, _ := Compile(`^(a+)+$`)
	t0 := time.Now()
	if Test(evil, strings.Repeat("a", 5000)+"!") {
		t.Fatalf("should not match")
	}
	if elapsed := time.Since(t0); elapsed > time.Second {
		t.Fatalf("RE2 took too long: %v", elapsed)
	}
}
