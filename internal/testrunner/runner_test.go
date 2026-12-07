package testrunner

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestDiscoverExtractFilterAndInjectDispatcher(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{
		"tests/b.test.ts",
		"tests/a.test.ts",
		"src/helper.ts",
		".work/skip.test.ts",
		"node_modules/pkg/skip.test.ts",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("export function testOk(): void {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := DiscoverFiles([]string{dir})
	if err != nil || len(files) != 2 || filepath.Base(files[0]) != "a.test.ts" || filepath.Base(files[1]) != "b.test.ts" {
		t.Fatalf("DiscoverFiles 异常：files=%v err=%v", files, err)
	}

	voidRes := &frontend.Type{Kind: frontend.KindVoid}
	numRes := &frontend.Type{Kind: frontend.KindNumber}
	goodFacts := &frontend.Facts{
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "helper", Start: 0, Result: voidRes},
			{ID: 2, Kind: frontend.DeclFunction, Name: "testSecond", Start: 80, Result: voidRes},
			{ID: 3, Kind: frontend.DeclFunction, Name: "testFirst", Start: 20, Result: voidRes},
		},
		Exports: []frontend.Export{
			{Name: "helper", ID: 1},
			{Name: "testSecond", ID: 2},
			{Name: "testFirst", ID: 3},
		},
	}
	cases, err := ExtractCases("a.test.ts", goodFacts)
	if err != nil || len(cases) != 2 || cases[0] != "testFirst" || cases[1] != "testSecond" {
		t.Fatalf("ExtractCases 顺序或内容异常：cases=%v err=%v", cases, err)
	}
	filtered := FilterCases("tests/a.test.ts", cases, "Second")
	if len(filtered) != 1 || filtered[0] != "testSecond" {
		t.Fatalf("FilterCases 异常：%v", filtered)
	}

	// 坏签名（非 void 返回）必须拒绝。
	badFacts := &frontend.Facts{
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "testBad", Start: 0, Result: numRes},
		},
		Exports: []frontend.Export{{Name: "testBad", ID: 1}},
	}
	if _, err := ExtractCases("bad.test.ts", badFacts); err == nil {
		t.Fatal("非 void 返回的测试函数应被拒绝")
	}

	// 合成 NIR 分派入口必须通过 nir.Verify。
	baseMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "__init",
		Functions: []nir.Function{
			{Name: "__init", Params: []nir.Param{}, Result: nir.TypeVoid, Body: []nir.Stmt{{Op: nir.OpReturn}}},
			{Name: "m0$testFirst", Params: []nir.Param{}, Result: nir.TypeVoid, Body: []nir.Stmt{{Op: nir.OpReturn}}},
			{Name: "m0$testSecond", Params: []nir.Param{}, Result: nir.TypeVoid, Body: []nir.Stmt{{Op: nir.OpReturn}}},
		},
	}
	injected, err := InjectDispatcher(baseMod, cases)
	if err != nil {
		t.Fatalf("InjectDispatcher 未通过 nir.Verify：%v", err)
	}
	if injected.Entry != "main" || len(injected.Functions) != 4 {
		t.Fatalf("InjectDispatcher 结构不符：%+v", injected)
	}
}

func TestRunCaseClassifiesUncaughtException(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-suite.sh")
	body := "#!/bin/sh\necho 'Uncaught RangeError: bad index' >&2\necho '    at testBoom (boom.test.ts:4)' >&2\nexit 8\n"
	if runtime.GOOS == "windows" {
		script = filepath.Join(dir, "fake-suite.cmd")
		body = "@echo off\r\necho Uncaught RangeError: bad index 1>&2\r\necho     at testBoom (boom.test.ts:4) 1>&2\r\nexit /b 8\r\n"
	}
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	res := RunCase(t.Context(), script, "testBoom", 0)
	if res.Status != StatusException {
		t.Fatalf("期望 StatusException，实际 %s（exit=%d msg=%q）", res.Status, res.ExitCode, res.Message)
	}
	if res.ExitCode != 8 {
		t.Fatalf("期望退出码 8，实际 %d", res.ExitCode)
	}
	if res.Message != "RangeError: bad index" {
		t.Fatalf("期望消息 'RangeError: bad index'，实际 %q", res.Message)
	}
}
