package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func compileAndRunC99WithStdin(t *testing.T, mod *nir.Module, stdinData string, args ...string) (string, string, int) {
	t.Helper()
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
	srcFile := filepath.Join(dir, "p4_test.c")
	binFile := filepath.Join(dir, "p4_test")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2", "-g"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile, args...)
	if stdinData != "" {
		cmd.Stdin = strings.NewReader(stdinData)
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
		}
	}
	return stdout.String(), stderr.String(), exitCode
}

func TestC99Phase4aIoStdinAndSysErrors(t *testing.T) {
	const (
		tBytes      = 8
		tIoResStr   = 9
		tIoResBytes = 10
		tFsStat     = 11
		tFsStatus   = 12
		tFsResStr   = 13
		tFsResStat  = 14
		tExecOpts   = 15
		tExecRes    = 16
		tArrStr     = 17
		tJsonVal    = 18
		tJsonResVal = 19
		tJsonNull   = 20
		tJsonBool   = 21
		tJsonNum    = 22
		tJsonStr    = 23
		tJsonArr    = 24
		tJsonObj    = 25
		tJsonList   = 26
		tJsonMap    = 27
	)
	nat := func(id string, resType int, args ...nir.Expr) *nir.Expr {
		return &nir.Expr{Op: nir.OpNative, Function: id, Type: resType, Args: args}
	}
	fld := func(local string, name string) *nir.Expr {
		return &nir.Expr{Op: nir.OpField, Operand: &nir.Expr{Op: nir.OpLocal, Name: local}, Name: name}
	}

	tmpDir := t.TempDir()
	missingPath := filepath.Join(tmpDir, "missing.txt")

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tBytes, Kind: nir.TypeKindBytes},
			{
				ID:   tIoResStr,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "value", Type: nir.TypeString},
					{Name: "eof", Type: nir.TypeBool},
					{Name: "error", Type: nir.TypeString},
				},
			},
			{
				ID:   tIoResBytes,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "value", Type: tBytes},
					{Name: "eof", Type: nir.TypeBool},
					{Name: "error", Type: nir.TypeString},
				},
			},
			{
				ID:   tFsStat,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "isFile", Type: nir.TypeBool},
					{Name: "isDir", Type: nir.TypeBool},
					{Name: "size", Type: nir.TypeNumber},
				},
			},
			{
				ID:   tFsStatus,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "code", Type: nir.TypeString},
					{Name: "error", Type: nir.TypeString},
				},
			},
			{
				ID:   tFsResStr,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "value", Type: nir.TypeString},
					{Name: "code", Type: nir.TypeString},
					{Name: "error", Type: nir.TypeString},
				},
			},
			{
				ID:   tFsResStat,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "value", Type: tFsStat},
					{Name: "code", Type: nir.TypeString},
					{Name: "error", Type: nir.TypeString},
				},
			},
			{
				ID:   tExecOpts,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "program", Type: nir.TypeString},
					{Name: "args", Type: tArrStr},
					{Name: "cwd", Type: nir.TypeString},
					{Name: "env", Type: tArrStr},
					{Name: "clearEnv", Type: nir.TypeBool},
					{Name: "stdin", Type: nir.TypeString},
					{Name: "timeoutMs", Type: nir.TypeNumber},
				},
			},
			{
				ID:   tExecRes,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "exitCode", Type: nir.TypeNumber},
					{Name: "stdout", Type: nir.TypeString},
					{Name: "stderr", Type: nir.TypeString},
					{Name: "timedOut", Type: nir.TypeBool},
					{Name: "errorMessage", Type: nir.TypeString},
				},
			},
			{ID: tArrStr, Kind: nir.TypeKindArray, Element: nir.TypeString},
			{ID: tJsonList, Kind: nir.TypeKindList, Element: tJsonVal},
			{ID: tJsonMap, Kind: nir.TypeKindMap, Key: nir.TypeString, Element: tJsonVal},
			{ID: tJsonNull, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}}},
			{ID: tJsonBool, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeBool}}},
			{ID: tJsonNum, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeNumber}}},
			{ID: tJsonStr, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeString}}},
			{ID: tJsonArr, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "items", Type: tJsonList}}},
			{ID: tJsonObj, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "entries", Type: tJsonMap}}},
			{ID: tJsonVal, Kind: nir.TypeKindUnion, Members: []int{tJsonNull, tJsonBool, tJsonNum, tJsonStr, tJsonArr, tJsonObj}},
			{
				ID:   tJsonResVal,
				Kind: nir.TypeKindObject,
				Properties: []nir.TypeProperty{
					{Name: "ok", Type: nir.TypeBool},
					{Name: "value", Type: tJsonVal},
					{Name: "errorMessage", Type: nir.TypeString},
					{Name: "offset", Type: nir.TypeNumber},
					{Name: "line", Type: nir.TypeNumber},
					{Name: "column", Type: nir.TypeNumber},
				},
			},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				// @tynel/io stdin: readStdinLine + readStdinAll
				{Op: nir.OpLet, Name: "ln", Value: nat("tynel.io.read_stdin_line", tIoResStr)},
				{Op: nir.OpPrint, Value: fld("ln", "ok")},
				{Op: nir.OpPrint, Value: fld("ln", "value")},
				{Op: nir.OpLet, Name: "all", Value: nat("tynel.io.read_stdin_all", tIoResStr)},
				{Op: nir.OpPrint, Value: fld("all", "value")},

				// @tynel/fs error codes: ENOENT & EISDIR
				{Op: nir.OpLet, Name: "fmiss", Value: nat("tynel.fs.read_text_file", tFsResStr, nir.String(missingPath))},
				{Op: nir.OpPrint, Value: fld("fmiss", "ok")},
				{Op: nir.OpPrint, Value: fld("fmiss", "code")},
				{Op: nir.OpLet, Name: "fdir", Value: nat("tynel.fs.read_text_file", tFsResStr, nir.String(tmpDir))},
				{Op: nir.OpPrint, Value: fld("fdir", "ok")},
				{Op: nir.OpPrint, Value: fld("fdir", "code")},

				// @tynel/process exec nonzero & stdin & env
				{Op: nir.OpArray, Name: "shArgs", Type: tArrStr, Items: []nir.Expr{nir.String("-c"), nir.String("cat; echo errline >&2; exit 3")}},
				{Op: nir.OpArray, Name: "shEnv", Type: tArrStr, Items: []nir.Expr{nir.String("TYNEL_P4=ok")}},
				{
					Op:   nir.OpObject,
					Name: "opts",
					Type: tExecOpts,
					Fields: []nir.ObjectField{
						{Name: "program", Value: nir.String("/bin/sh")},
						{Name: "args", Value: nir.Expr{Op: nir.OpLocal, Name: "shArgs"}},
						{Name: "cwd", Value: nir.String(tmpDir)},
						{Name: "env", Value: nir.Expr{Op: nir.OpLocal, Name: "shEnv"}},
						{Name: "clearEnv", Value: nir.Bool(false)},
						{Name: "stdin", Value: nir.String("from-stdin")},
						{Name: "timeoutMs", Value: nir.Number(2000)},
					},
				},
				{Op: nir.OpLet, Name: "ex", Value: nat("tynel.process.exec", tExecRes, nir.Expr{Op: nir.OpLocal, Name: "opts"})},
				{Op: nir.OpPrint, Value: fld("ex", "ok")},
				{Op: nir.OpPrint, Value: fld("ex", "exitCode")},
				{Op: nir.OpPrint, Value: fld("ex", "stdout")},
				{Op: nir.OpPrint, Value: fld("ex", "stderr")},

				// @tynel/json parse error offset/line/column
				{Op: nir.OpLet, Name: "jerr", Value: nat("tynel.json.parse", tJsonResVal, nir.String("{\n  \"a\": }"))},
				{Op: nir.OpPrint, Value: fld("jerr", "ok")},
				{Op: nir.OpPrint, Value: fld("jerr", "line")},
				{Op: nir.OpPrint, Value: fld("jerr", "column")},

				{Op: nir.OpReturn},
			},
		}},
	}

	stdout, stderr, code := compileAndRunC99WithStdin(t, mod, "line1\nrest-of-stdin")
	if code != 0 {
		t.Fatalf("exit=%d, stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"true",
		"line1",
		"rest-of-stdin",
		"false",
		"ENOENT",
		"false",
		"EISDIR",
		"false",
		"3",
		"from-stdin",
		"errline\n",
		"false",
		"2",
		"8",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout, want)
	}
}

func TestC99Phase4aConformanceASan(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("abs failed: %v", err)
	}
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("host.Ensure failed: %v", err)
	}
	entry := filepath.Join(root, "tests", "conformance", "stdlib", "phase4a-sys-stdlib-parity", "main.ts")
	res, err := h.Analyze(entry, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if res.NIR == nil {
		t.Fatalf("Analyze returned nil NIR: diag=%+v cap=%+v", res.Diagnostics, res.Capability)
	}
	stdout, stderr, code := compileAndRunC99WithStdin(t, res.NIR, "")
	if code != 0 {
		t.Fatalf("C99 ASan run failed: exit=%d\nstdout=%q\nstderr=%s", code, stdout, stderr)
	}
	t.Logf("C99 ASan stdout:\n%s", stdout)
}
