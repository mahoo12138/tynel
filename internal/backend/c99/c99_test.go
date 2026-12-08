package c99

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99BackendBuildsZeroGoNativeBinary(t *testing.T) {
	Register()
	be := New()
	prep, err := be.Prepare("")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if prep.Backend != BackendName {
		t.Fatalf("Backend = %q, want %q", prep.Backend, BackendName)
	}

	caps, ok := backend.Describe(BackendName)
	if !ok || caps.RequiresGoRuntime || caps.ABIVersion != abi.VersionV4String() {
		t.Fatalf("unexpected c99 capabilities: (%+v, %v)", caps, ok)
	}

	// 构造覆盖递归、循环、字符串 UTF-16、对象字段、数组与联合拆装箱的 NIR v6 模块
	const (
		tObj   = 8
		tArr   = 9
		tUnion = 10
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }
	bl := func(v bool) *nir.Expr { e := nir.Bool(v); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tObj, Kind: nir.TypeKindObject, Name: "Box", Properties: []nir.TypeProperty{{Name: "n", Type: nir.TypeNumber}}},
			{ID: tArr, Kind: nir.TypeKindArray, Element: nir.TypeNumber},
			{ID: tUnion, Kind: nir.TypeKindUnion, Members: []int{nir.TypeNumber, nir.TypeNull}},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "fact",
				Params: []nir.Param{{Name: "n", Type: nir.TypeNumber}},
				Result: nir.TypeNumber,
				Body: []nir.Stmt{
					{
						Op:   nir.OpIf,
						Cond: &nir.Expr{Op: nir.OpCompare, Operator: "<=", Left: &nir.Expr{Op: nir.OpParam, Name: "n"}, Right: num(1)},
						Then: []nir.Stmt{{Op: nir.OpReturn, Value: num(1)}},
					},
					{
						Op: nir.OpReturn,
						Value: &nir.Expr{
							Op:       nir.OpBinary,
							Operator: "*",
							Left:     &nir.Expr{Op: nir.OpParam, Name: "n"},
							Right: &nir.Expr{
								Op:       nir.OpCall,
								Function: "fact",
								Args: []nir.Expr{{
									Op:       nir.OpBinary,
									Operator: "-",
									Left:     &nir.Expr{Op: nir.OpParam, Name: "n"},
									Right:    num(1),
								}},
							},
						},
					},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCall, Function: "fact", Args: []nir.Expr{nir.Number(6)}}},
					{Op: nir.OpObject, Name: "b", Type: tObj, Fields: []nir.ObjectField{{Name: "n", Value: nir.Number(40)}}},
					{Op: nir.OpSetField, Object: &nir.Expr{Op: nir.OpLocal, Name: "b"}, Name: "n", Value: num(42)},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "n", Operand: &nir.Expr{Op: nir.OpLocal, Name: "b"}}},
					{Op: nir.OpArray, Name: "xs", Type: tArr, Items: []nir.Expr{nir.Number(10), nir.Number(20), nir.Number(30)}},
					{Op: nir.OpIndex, Name: "x1", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "xs"}, Index: num(1)},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "x1"}},
					{Op: nir.OpWrap, Name: "u", Type: tUnion, Value: &nir.Expr{Op: nir.OpLocal, Name: "x1"}},
					{Op: nir.OpUnwrap, Name: "v", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "u"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "v"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: str("你好 "), Right: str("Tynel")}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpStrlen, Operand: str("a😀b")}},
					{Op: nir.OpPrint, Value: bl(true)},
					{Op: nir.OpReturn},
				},
			},
		},
	}

	nirBytes, err := nir.EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes failed: %v", err)
	}
	dir := t.TempDir()
	snapPath := filepath.Join(dir, "mod.nir.json")
	outPath := filepath.Join(dir, "app")
	if err := os.WriteFile(snapPath, nirBytes, 0o600); err != nil {
		t.Fatalf("write snapshot failed: %v", err)
	}

	res, err := be.Build(context.Background(), prep, backend.Request{
		SnapshotPath: snapPath,
		OutputPath:   outPath,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if res.BuildTag != "c99-abi-v4" {
		t.Fatalf("BuildTag = %q, want c99-abi-v4", res.BuildTag)
	}
	if err := be.VerifyPostBuild(prep); err != nil {
		t.Fatalf("VerifyPostBuild failed: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(outPath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run native c99 binary failed: %v\nstderr=%s", err, stderr.String())
	}
	want := "720\n42\n20\n20\n你好 Tynel\n4\ntrue\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}

	// 验证产物不包含 Go 运行时符号（纯原生 C99 二进制）
	if runtime.GOOS == "darwin" {
		if nmOut, err := exec.Command("nm", outPath).Output(); err == nil {
			if strings.Contains(string(nmOut), "runtime.main") || strings.Contains(string(nmOut), "runtime.gcBgMarkWorker") {
				t.Fatal("c99 后端产物不应包含任何 Go runtime 符号")
			}
		}
	}
}

func TestC99003ArenaAllocationAndReleaseLoop(t *testing.T) {
	caps := Capabilities()
	if caps.Features.Features["gc"] != backend.SupportUnsupported {
		t.Fatalf("c99 should explicitly declare gc as unsupported, got %q", caps.Features.Features["gc"])
	}
	if caps.Features.Features["arena-short-lived"] != backend.SupportFull {
		t.Fatalf("c99 should explicitly declare arena-short-lived as supported, got %q", caps.Features.Features["arena-short-lived"])
	}

	const tObj = 8
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tObj, Kind: nir.TypeKindObject, Name: "Item", Properties: []nir.TypeProperty{{Name: "n", Type: nir.TypeNumber}}},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpLet, Name: "i", Mutable: true, Value: num(0)},
				{Op: nir.OpLet, Name: "sum", Mutable: true, Value: num(0)},
				{
					Op:   nir.OpWhile,
					ID:   1,
					Cond: &nir.Expr{Op: nir.OpCompare, Operator: "<", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(3000)},
					Body: []nir.Stmt{
						{Op: nir.OpObject, Name: "obj", Type: tObj, Fields: []nir.ObjectField{{Name: "n", Value: nir.Expr{Op: nir.OpLocal, Name: "i"}}}},
						{Op: nir.OpLet, Name: "s", Value: &nir.Expr{Op: nir.OpConcat, Left: str("item-"), Right: str("payload-1234567890")}},
						{Op: nir.OpSet, Name: "sum", Value: &nir.Expr{
							Op:       nir.OpBinary,
							Operator: "+",
							Left:     &nir.Expr{Op: nir.OpLocal, Name: "sum"},
							Right: &nir.Expr{
								Op:       nir.OpBinary,
								Operator: "+",
								Left:     &nir.Expr{Op: nir.OpField, Name: "n", Operand: &nir.Expr{Op: nir.OpLocal, Name: "obj"}},
								Right:    &nir.Expr{Op: nir.OpStrlen, Operand: &nir.Expr{Op: nir.OpLocal, Name: "s"}},
							},
						}},
						{Op: nir.OpSet, Name: "i", Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(1)}},
					},
				},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "sum"}},
				{Op: nir.OpReturn},
			},
		}},
	}

	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	if !strings.Contains(cSrc, "tynel_arena_alloc") || !strings.Contains(cSrc, "tynel_runtime_shutdown") {
		t.Fatal("generated C99 code should use TynelArena allocator and tynel_runtime_shutdown")
	}

	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "arena_loop.c")
	binFile := filepath.Join(dir, "arena_loop")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile with ASan failed: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}
	if want := "4.5675e+06\n"; stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestC99P2ExceptionControlFlowAndASan(t *testing.T) {
	const (
		tErr = 8
		tBox = 9
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	// 1. 覆盖 try/catch/finally、rethrow、finally 保留 return、break 跨 try/finally、ErrorAttach/Unwrap/SetName/ClassID
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tErr, Kind: nir.TypeKindError},
			{ID: tBox, Kind: nir.TypeKindObject, Name: "Payload", Properties: []nir.TypeProperty{{Name: "code", Type: nir.TypeNumber}}},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "retWithFinally",
				Params: []nir.Param{},
				Result: nir.TypeNumber,
				Body: []nir.Stmt{
					{
						Op: nir.OpTry,
						Body: []nir.Stmt{
							{Op: nir.OpReturn, Value: num(10)},
						},
						HasFinally: true,
						Finally: []nir.Stmt{
							{Op: nir.OpPrint, Value: str("fin-keep-ret")},
						},
					},
					{Op: nir.OpReturn, Value: num(0)},
				},
			},
			{
				Name:   "retOverrideFinally",
				Params: []nir.Param{},
				Result: nir.TypeNumber,
				Body: []nir.Stmt{
					{
						Op: nir.OpTry,
						Body: []nir.Stmt{
							{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpNewError, Type: tErr, Operand: str("boom")}},
						},
						HasFinally: true,
						Finally: []nir.Stmt{
							{Op: nir.OpReturn, Value: num(99)},
						},
					},
					{Op: nir.OpReturn, Value: num(0)},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCall, Function: "retWithFinally"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCall, Function: "retOverrideFinally"}},
					// attach / setName / classID / unwrap
					{
						Op: nir.OpTry,
						Body: []nir.Stmt{
							{Op: nir.OpLet, Name: "e", Value: &nir.Expr{Op: nir.OpNewError, Name: "TypeError", Type: tErr, Operand: str("bad-arg")}},
							{Op: nir.OpObject, Name: "p", Type: tBox, Fields: []nir.ObjectField{{Name: "code", Value: nir.Number(503)}}},
							{Op: nir.OpErrorAttach, Object: &nir.Expr{Op: nir.OpLocal, Name: "e"}, Value: &nir.Expr{Op: nir.OpLocal, Name: "p"}, ID: 101},
							{Op: nir.OpErrorSetName, Object: &nir.Expr{Op: nir.OpLocal, Name: "e"}, Value: str("CustomTypeError")},
							{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpLocal, Name: "e"}},
						},
						HasCatch:  true,
						CatchName: "caught",
						Type:      tErr,
						Catch: []nir.Stmt{
							{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "name", Operand: &nir.Expr{Op: nir.OpLocal, Name: "caught"}}},
							{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "message", Operand: &nir.Expr{Op: nir.OpLocal, Name: "caught"}}},
							{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpErrorClassID, Operand: &nir.Expr{Op: nir.OpLocal, Name: "caught"}}},
							{Op: nir.OpErrorUnwrap, Name: "unwrapped", Type: tBox, Value: &nir.Expr{Op: nir.OpLocal, Name: "caught"}},
							{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "code", Operand: &nir.Expr{Op: nir.OpLocal, Name: "unwrapped"}}},
						},
						HasFinally: true,
						Finally: []nir.Stmt{
							{Op: nir.OpPrint, Value: str("fin-after-catch")},
						},
					},
					// break across try/finally
					{Op: nir.OpLet, Name: "i", Mutable: true, Value: num(0)},
					{
						Op:   nir.OpWhile,
						ID:   1,
						Cond: &nir.Expr{Op: nir.OpCompare, Operator: "<", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(5)},
						Body: []nir.Stmt{
							{Op: nir.OpSet, Name: "i", Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(1)}},
							{
								Op: nir.OpTry,
								Body: []nir.Stmt{
									{
										Op:   nir.OpIf,
										Cond: &nir.Expr{Op: nir.OpCompare, Operator: "===", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(2)},
										Then: []nir.Stmt{{Op: nir.OpBreak, Target: 1}},
									},
								},
								HasFinally: true,
								Finally: []nir.Stmt{
									{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "i"}},
								},
							},
						},
					},
					{Op: nir.OpReturn},
				},
			},
		},
	}

	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "exc.c")
	binFile := filepath.Join(dir, "exc")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile with ASan failed: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}
	want := "fin-keep-ret\n10\n99\nCustomTypeError\nbad-arg\n101\n503\nfin-after-catch\n1\n2\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}

	// 2. 验证未捕获异常触发退出码 8 (abi.UncaughtExceptionExit)
	uncaughtMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types:         []nir.TypeDef{{ID: tErr, Kind: nir.TypeKindError}},
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpNewError, Name: "RangeError", Type: tErr, Operand: str("out of range")}},
				{Op: nir.OpReturn},
			},
		}},
	}
	uncaughtSrc, err := EmitC99(uncaughtMod)
	if err != nil {
		t.Fatalf("EmitC99 uncaught failed: %v", err)
	}
	uSrcFile := filepath.Join(dir, "uncaught.c")
	uBinFile := filepath.Join(dir, "uncaught")
	if err := os.WriteFile(uSrcFile, []byte(uncaughtSrc), 0o600); err != nil {
		t.Fatalf("write uncaught C file failed: %v", err)
	}
	if out, err := exec.Command(ccPath, "-std=c99", "-pedantic-errors", "-O2", "-o", uBinFile, uSrcFile, "-lm").CombinedOutput(); err != nil {
		t.Fatalf("compile uncaught failed: %v\n%s", err, out)
	}
	var uStderr bytes.Buffer
	uCmd := exec.Command(uBinFile)
	uCmd.Stderr = &uStderr
	uErr := uCmd.Run()
	if uErr == nil {
		t.Fatal("expected non-zero exit code 8 for uncaught exception")
	}
	if exitErr, ok := uErr.(*exec.ExitError); !ok || exitErr.ExitCode() != abi.UncaughtExceptionExit {
		t.Fatalf("exit code = %v, want %d (stderr=%q)", uErr, abi.UncaughtExceptionExit, uStderr.String())
	}
	if !strings.Contains(uStderr.String(), "RangeError: out of range") {
		t.Fatalf("stderr = %q, want RangeError: out of range", uStderr.String())
	}
}
