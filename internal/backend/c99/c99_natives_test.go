package c99

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99NativeStdlibMathIoTestProcessText(t *testing.T) {
	const tArrStr = 8
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }
	bl := func(v bool) *nir.Expr { e := nir.Bool(v); return &e }
	nat := func(id string, resType int, args ...nir.Expr) *nir.Expr {
		return &nir.Expr{Op: nir.OpNative, Function: id, Type: resType, Args: args}
	}

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tArrStr, Kind: nir.TypeKindArray, Element: nir.TypeString},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				// @tynel/math
				{Op: nir.OpPrint, Value: nat("tynel.math.pow", nir.TypeNumber, nir.Number(2), nir.Number(10))},
				{Op: nir.OpPrint, Value: nat("tynel.math.pow", nir.TypeNumber, nir.Number(math.NaN()), nir.Number(0))},
				{Op: nir.OpPrint, Value: nat("tynel.math.pow", nir.TypeNumber, nir.Number(1), nir.Number(math.Inf(1)))},
				{Op: nir.OpPrint, Value: nat("tynel.math.round", nir.TypeNumber, nir.Number(-2.5))},
				{Op: nir.OpPrint, Value: nat("tynel.math.round", nir.TypeNumber, nir.Number(-0.5))},
				{Op: nir.OpPrint, Value: nat("tynel.math.min", nir.TypeNumber, nir.Number(math.NaN()), nir.Number(5))},
				{Op: nir.OpPrint, Value: nat("tynel.math.hypot", nir.TypeNumber, nir.Number(3), nir.Number(4))},

				// @tynel/text
				{Op: nir.OpPrint, Value: nat("tynel.text.trim", nir.TypeString, nir.String("  hello \t\n"))},
				{Op: nir.OpPrint, Value: nat("tynel.text.slice", nir.TypeString, nir.String("abcdef"), nir.Number(1), nir.Number(-1))},
				{Op: nir.OpPrint, Value: nat("tynel.text.repeat", nir.TypeString, nir.String("ab"), nir.Number(3))},
				{Op: nir.OpPrint, Value: nat("tynel.text.index_of", nir.TypeNumber, nir.String("banana"), nir.String("na"))},
				{Op: nir.OpPrint, Value: nat("tynel.text.last_index_of", nir.TypeNumber, nir.String("banana"), nir.String("na"))},
				{Op: nir.OpPrint, Value: nat("tynel.text.utf8_byte_len", nir.TypeNumber, nir.String("a😀b"))},
				{Op: nir.OpArray, Name: "parts", Type: tArrStr, Items: []nir.Expr{nir.String("x"), nir.String("y"), nir.String("z")}},
				{Op: nir.OpPrint, Value: nat("tynel.text.join", nir.TypeString, nir.Expr{Op: nir.OpLocal, Name: "parts"}, nir.String("-"))},

				// @tynel/process (args)
				{Op: nir.OpPrint, Value: nat("tynel.process.arg_count", nir.TypeNumber)},
				{Op: nir.OpPrint, Value: nat("tynel.process.arg_at", nir.TypeString, nir.Number(0))},
				{Op: nir.OpPrint, Value: nat("tynel.process.arg_at", nir.TypeString, nir.Number(1))},

				// @tynel/io
				{Op: nir.OpDiscard, Value: nat("tynel.io.write_stdout", nir.TypeVoid, nir.String("io:"))},
				{Op: nir.OpDiscard, Value: nat("tynel.io.write_stdout_line", nir.TypeVoid, nir.String("ok"))},
				{Op: nir.OpDiscard, Value: nat("tynel.io.write_stderr_line", nir.TypeVoid, nir.String("err-line"))},

				// @tynel/test (passing)
				{Op: nir.OpDiscard, Value: nat("tynel.test.assert_true", nir.TypeVoid, *bl(true))},
				{Op: nir.OpDiscard, Value: nat("tynel.test.assert_approx", nir.TypeVoid, *num(0.1 + 0.2), *num(0.3), *num(1e-12))},
				{Op: nir.OpDiscard, Value: nat("tynel.test.assert_equal_string", nir.TypeVoid, *str("ok"), *str("ok"))},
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
	srcFile := filepath.Join(dir, "natives_test.c")
	binFile := filepath.Join(dir, "natives_test")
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
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile, "alpha", "你好😀")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}
	wantStdout := strings.Join([]string{
		"1024",
		"1",
		"NaN",
		"-2",
		"-0",
		"NaN",
		"5",
		"hello",
		"bcde",
		"ababab",
		"2",
		"4",
		"6",
		"x-y-z",
		"2",
		"alpha",
		"你好😀",
		"io:ok",
	}, "\n") + "\n"
	if stdout.String() != wantStdout {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), wantStdout)
	}
	if stderr.String() != "err-line\n" {
		t.Fatalf("stderr = %q, want %q", stderr.String(), "err-line\n")
	}

	// 验证 @tynel/test 断言失败以退出码 7 终止
	failMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpDiscard, Value: nat("tynel.test.assert_equal_number", nir.TypeVoid, nir.Number(1), nir.Number(2))},
				{Op: nir.OpReturn},
			},
		}},
	}
	failSrc, err := EmitC99(failMod)
	if err != nil {
		t.Fatalf("EmitC99 failMod failed: %v", err)
	}
	fSrcFile := filepath.Join(dir, "fail_assert.c")
	fBinFile := filepath.Join(dir, "fail_assert")
	if err := os.WriteFile(fSrcFile, []byte(failSrc), 0o600); err != nil {
		t.Fatalf("write fail_assert.c failed: %v", err)
	}
	if out, err := exec.Command(ccPath, "-std=c99", "-pedantic-errors", "-O2", "-o", fBinFile, fSrcFile, "-lm").CombinedOutput(); err != nil {
		t.Fatalf("compile fail_assert failed: %v\n%s", err, out)
	}
	var fStderr bytes.Buffer
	fCmd := exec.Command(fBinFile)
	fCmd.Stderr = &fStderr
	fErr := fCmd.Run()
	if fErr == nil {
		t.Fatal("expected exit code 7 for failed test assertion")
	}
	if exitErr, ok := fErr.(*exec.ExitError); !ok || exitErr.ExitCode() != abi.TestAssertExit {
		t.Fatalf("exit code = %v, want %d (stderr=%q)", fErr, abi.TestAssertExit, fStderr.String())
	}

	// 验证未实现的 Native ID 仍在构建前被显式拒绝
	unsupportedMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpDiscard, Value: nat("tynel.unknown.not_exists", nir.TypeNumber, nir.String("localhost"))},
				{Op: nir.OpReturn},
			},
		}},
	}
	if _, err := EmitC99(unsupportedMod); err == nil || !strings.Contains(err.Error(), "backend.unsupported-nir-op") {
		t.Fatalf("expected backend.unsupported-nir-op for unsupported native ID, got: %v", err)
	}
}
