package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99RegexAllBindingsAndLinearTime(t *testing.T) {
	const (
		tStrArr    = 10
		tRegex     = 11
		tRegexRes  = 12
		tMatch     = 13
		tMatchArr  = 14
	)
	nat := func(id string, resType int, args ...nir.Expr) *nir.Expr {
		return &nir.Expr{Op: nir.OpNative, Function: id, Type: resType, Args: args}
	}
	loc := func(name string) nir.Expr { return nir.Expr{Op: nir.OpLocal, Name: name} }
	fld := func(obj nir.Expr, name string) *nir.Expr {
		return &nir.Expr{Op: nir.OpField, Operand: &obj, Name: name}
	}

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tStrArr, Kind: nir.TypeKindArray, Element: nir.TypeString},
			{ID: tRegex, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{
				{Name: "_regexBrand", Type: nir.TypeString},
				{Name: "_pattern", Type: nir.TypeString},
			}},
			{ID: tRegexRes, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{
				{Name: "ok", Type: nir.TypeBool},
				{Name: "value", Type: tRegex},
				{Name: "error", Type: nir.TypeString},
			}},
			{ID: tMatch, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{
				{Name: "matched", Type: nir.TypeBool},
				{Name: "text", Type: nir.TypeString},
				{Name: "start", Type: nir.TypeNumber},
				{Name: "end", Type: nir.TypeNumber},
				{Name: "groups", Type: tStrArr},
			}},
			{ID: tMatchArr, Kind: nir.TypeKindArray, Element: tMatch},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				// 1. compile & pattern & test & find with UTF-16 emoji offsets
				{Op: nir.OpLet, Name: "r1", Value: nat("tynel.regex.compile", tRegexRes, nir.String(`(\w+)=(\d+)`))},
				{Op: nir.OpPrint, Value: fld(loc("r1"), "ok")},
				{Op: nir.OpLet, Name: "re1", Value: fld(loc("r1"), "value")},
				{Op: nir.OpPrint, Value: nat("tynel.regex.pattern", nir.TypeString, loc("re1"))},
				{Op: nir.OpPrint, Value: nat("tynel.regex.test", nir.TypeBool, loc("re1"), nir.String("😀 a=12 b=34"))},
				{Op: nir.OpLet, Name: "m1", Value: nat("tynel.regex.find", tMatch, loc("re1"), nir.String("😀 a=12 b=34"))},
				{Op: nir.OpPrint, Value: fld(loc("m1"), "matched")},
				{Op: nir.OpPrint, Value: fld(loc("m1"), "text")},
				{Op: nir.OpPrint, Value: fld(loc("m1"), "start")},
				{Op: nir.OpPrint, Value: fld(loc("m1"), "end")},
				{Op: nir.OpLet, Name: "g1", Value: fld(loc("m1"), "groups")},
				{Op: nir.OpIndex, Name: "g1_1", Type: nir.TypeString, Value: &nir.Expr{Op: nir.OpLocal, Name: "g1"}, Index: &nir.Expr{Op: nir.OpNumber, Bits: nir.Number(1).Bits}},
				{Op: nir.OpIndex, Name: "g1_2", Type: nir.TypeString, Value: &nir.Expr{Op: nir.OpLocal, Name: "g1"}, Index: &nir.Expr{Op: nir.OpNumber, Bits: nir.Number(2).Bits}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "g1_1"}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "g1_2"}},

				// 2. findAll with limit=-1, limit=1, limit=0
				{Op: nir.OpLet, Name: "all", Value: nat("tynel.regex.find_all", tMatchArr, loc("re1"), nir.String("a=1 b=2 c=3"), nir.Number(-1))},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLen, Operand: &nir.Expr{Op: nir.OpLocal, Name: "all"}}},
				{Op: nir.OpLet, Name: "one", Value: nat("tynel.regex.find_all", tMatchArr, loc("re1"), nir.String("a=1 b=2 c=3"), nir.Number(1))},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLen, Operand: &nir.Expr{Op: nir.OpLocal, Name: "one"}}},
				{Op: nir.OpLet, Name: "zero", Value: nat("tynel.regex.find_all", tMatchArr, loc("re1"), nir.String("a=1 b=2 c=3"), nir.Number(0))},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLen, Operand: &nir.Expr{Op: nir.OpLocal, Name: "zero"}}},

				// 3. replace & replaceAll with $2:${1}:$$
				{Op: nir.OpPrint, Value: nat("tynel.regex.replace", nir.TypeString, loc("re1"), nir.String("a=1 b=2"), nir.String("$2:${1}:$$"))},
				{Op: nir.OpPrint, Value: nat("tynel.regex.replace_all", nir.TypeString, loc("re1"), nir.String("a=1 b=2"), nir.String("$2:${1}"))},

				// 4. compileWithFlags (i, m, s) & invalid/duplicate flags
				{Op: nir.OpLet, Name: "rf", Value: nat("tynel.regex.compile_with_flags", tRegexRes, nir.String("^hello.world$"), nir.String("ims"))},
				{Op: nir.OpPrint, Value: fld(loc("rf"), "ok")},
				{Op: nir.OpPrint, Value: nat("tynel.regex.test", nir.TypeBool, *fld(loc("rf"), "value"), nir.String("xx\nHELLO\nWORLD"))},
				{Op: nir.OpLet, Name: "rbad1", Value: nat("tynel.regex.compile_with_flags", tRegexRes, nir.String("a"), nir.String("ii"))},
				{Op: nir.OpPrint, Value: fld(loc("rbad1"), "ok")},
				{Op: nir.OpLet, Name: "rbad2", Value: nat("tynel.regex.compile", tRegexRes, nir.String("(unclosed"))},
				{Op: nir.OpPrint, Value: fld(loc("rbad2"), "ok")},

				// 5. split & escape
				{Op: nir.OpLet, Name: "rs", Value: nat("tynel.regex.compile", tRegexRes, nir.String(`,\s*`))},
				{Op: nir.OpLet, Name: "sp", Value: nat("tynel.regex.split", tStrArr, *fld(loc("rs"), "value"), nir.String("x, y,  z"), nir.Number(2))},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLen, Operand: &nir.Expr{Op: nir.OpLocal, Name: "sp"}}},
				{Op: nir.OpIndex, Name: "sp1", Type: nir.TypeString, Value: &nir.Expr{Op: nir.OpLocal, Name: "sp"}, Index: &nir.Expr{Op: nir.OpNumber, Bits: nir.Number(1).Bits}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "sp1"}},
				{Op: nir.OpPrint, Value: nat("tynel.regex.escape", nir.TypeString, nir.String("a.b+c(d)?"))},

				// 6. ReDoS linear-time guard: ^(a+)+$ against "a"*30 + "!"
				{Op: nir.OpLet, Name: "redos", Value: nat("tynel.regex.compile", tRegexRes, nir.String("^(a+)+$"))},
				{Op: nir.OpPrint, Value: nat("tynel.regex.test", nir.TypeBool, *fld(loc("redos"), "value"), nir.String(strings.Repeat("a", 30)+"!"))},
				{Op: nir.OpReturn},
			},
		}},
	}

	if err := nir.Verify(mod); err != nil {
		t.Fatalf("nir.Verify failed: %v", err)
	}
	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	ccPath, err := lookupHostCC()
	if err != nil {
		t.Skip("找不到本机 C 编译器")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "regex_test.c")
	binFile := filepath.Join(dir, "regex_test")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, out)
	}

	start := time.Now()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ReDoS linear-time guard failed: took %v", elapsed)
	}

	want := strings.Join([]string{
		"true",
		`(\w+)=(\d+)`,
		"true",
		"true",
		"a=12",
		"3",
		"7",
		"a",
		"12",
		"3",
		"1",
		"0",
		"1:a:$ b=2",
		"1:a 2:b",
		"true",
		"true",
		"false",
		"false",
		"2",
		"y,  z",
		`a\.b\+c\(d\)\?`,
		"false",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), want)
	}
}
