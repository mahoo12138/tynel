package rtpath

import (
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestPathPOSIXLexicalSemantics(t *testing.T) {
	if !IsAbsolute(str("/a")) || IsAbsolute(str("a/b")) || IsAbsolute(str("")) {
		t.Fatal("IsAbsolute 异常")
	}
	if got := Normalize(str("/a/b/../c.txt")).ToUTF8(); got != "/a/c.txt" {
		t.Fatalf("Normalize=%q", got)
	}
	if got := Normalize(str("x/./y/")).ToUTF8(); got != "x/y/" {
		t.Fatalf("Normalize trailing=%q", got)
	}
	if got := Normalize(str("")).ToUTF8(); got != "." {
		t.Fatalf("Normalize empty=%q", got)
	}
	if got := Join(str("/a/b"), str("../c")).ToUTF8(); got != "/a/c" {
		t.Fatalf("Join=%q", got)
	}
	if got := JoinAll([]tynelrt.String{str("a"), str(""), str("b"), str("c.ts")}).ToUTF8(); got != "a/b/c.ts" {
		t.Fatalf("JoinAll=%q", got)
	}
	if Dirname(str("/a/b/demo.ts")).ToUTF8() != "/a/b" || Dirname(str("/demo.ts")).ToUTF8() != "/" || Dirname(str("demo.ts")).ToUTF8() != "." {
		t.Fatal("Dirname 异常")
	}
	if Basename(str("/a/b/demo.ts")).ToUTF8() != "demo.ts" || BasenameWithoutExt(str("/a/b/demo.ts"), str(".ts")).ToUTF8() != "demo" {
		t.Fatal("Basename 异常")
	}
	if Extname(str("demo.ts")).ToUTF8() != ".ts" || Extname(str(".bashrc")).ToUTF8() != "" || Extname(str("..")).ToUTF8() != "" {
		t.Fatal("Extname 异常")
	}
	if ResolveFrom(str("/a/b"), str("../c")).ToUTF8() != "/a/c" || ResolveFrom(str("/a"), str("/x")).ToUTF8() != "/x" {
		t.Fatal("ResolveFrom 异常")
	}
	if Relative(str("/a/b"), str("/a/c/d")).ToUTF8() != "../c/d" {
		t.Fatalf("Relative=%q", Relative(str("/a/b"), str("/a/c/d")).ToUTF8())
	}

	root, dir, base, ext, name := Parse(str("/a/b/demo.ts"))
	if root.ToUTF8() != "/" || dir.ToUTF8() != "/a/b" || base.ToUTF8() != "demo.ts" || ext.ToUTF8() != ".ts" || name.ToUTF8() != "demo" {
		t.Fatalf("Parse 结果异常：%q %q %q %q %q", root.ToUTF8(), dir.ToUTF8(), base.ToUTF8(), ext.ToUTF8(), name.ToUTF8())
	}
	if got := Format(root, dir, tynelrt.String{}, ext, name).ToUTF8(); got != "/a/b/demo.ts" {
		t.Fatalf("Format=%q", got)
	}
}
