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

func TestC99AsyncPromiseAndToString(t *testing.T) {
	const (
		tErr          = 8
		tPromNum      = 9
		tPromVoid     = 10
		tArrPromNum   = 11
		tArrNum       = 12
		tPromArrNum   = 13
		tFulfilledObj = 14
		tRejectedObj  = 15
		tSettledUnion = 16
		tArrSettled   = 17
		tPromSettled  = 18
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tErr, Kind: nir.TypeKindError},
			{ID: tPromNum, Kind: nir.TypeKindPromise, Element: nir.TypeNumber},
			{ID: tPromVoid, Kind: nir.TypeKindPromise, Element: nir.TypeVoid},
			{ID: tArrPromNum, Kind: nir.TypeKindArray, Element: tPromNum},
			{ID: tArrNum, Kind: nir.TypeKindArray, Element: nir.TypeNumber},
			{ID: tPromArrNum, Kind: nir.TypeKindPromise, Element: tArrNum},
			{ID: tFulfilledObj, Kind: nir.TypeKindObject, Name: "Fulfilled", Properties: []nir.TypeProperty{
				{Name: "status", Type: nir.TypeString},
				{Name: "value", Type: nir.TypeNumber},
			}},
			{ID: tRejectedObj, Kind: nir.TypeKindObject, Name: "Rejected", Properties: []nir.TypeProperty{
				{Name: "status", Type: nir.TypeString},
				{Name: "reason", Type: tErr},
			}},
			{ID: tSettledUnion, Kind: nir.TypeKindUnion, Members: []int{tFulfilledObj, tRejectedObj}},
			{ID: tArrSettled, Kind: nir.TypeKindArray, Element: tSettledUnion},
			{ID: tPromSettled, Kind: nir.TypeKindPromise, Element: tArrSettled},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "addAsync",
				Async:  true,
				Params: []nir.Param{{Name: "a", Type: nir.TypeNumber}, {Name: "b", Type: nir.TypeNumber}},
				Result: tPromNum,
				Body: []nir.Stmt{
					{
						Op: nir.OpTry,
						Body: []nir.Stmt{
							{Op: nir.OpLet, Name: "x", Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeNumber, Operand: &nir.Expr{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: &nir.Expr{Op: nir.OpParam, Name: "a"}}}},
							{Op: nir.OpReturn, Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "x"}, Right: &nir.Expr{Op: nir.OpParam, Name: "b"}}},
						},
						HasFinally: true,
						Finally: []nir.Stmt{
							{Op: nir.OpPrint, Value: str("addAsync:finally")},
						},
					},
					{Op: nir.OpReturn, Value: num(0)},
				},
			},
			{
				Name:   "failAsync",
				Async:  true,
				Params: []nir.Param{},
				Result: tPromNum,
				Body: []nir.Stmt{
					{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpNewError, Name: "RangeError", Type: tErr, Operand: str("async-boom")}},
					{Op: nir.OpReturn, Value: num(0)},
				},
			},
			{
				Name:   "runAsync",
				Async:  true,
				Params: []nir.Param{},
				Result: tPromVoid,
				Body: []nir.Stmt{
					// 1. OpToString (template interpolation number semantics)
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: str("num="), Right: &nir.Expr{Op: nir.OpToString, Operand: num(42.5)}}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpToString, Operand: num(math.Copysign(0, -1))}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpToString, Operand: num(math.Inf(1))}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpToString, Operand: num(math.Inf(-1))}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpToString, Operand: num(math.NaN())}},

					// 2. async/await + finally
					{Op: nir.OpLet, Name: "sum", Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeNumber, Operand: &nir.Expr{Op: nir.OpCall, Function: "addAsync", Args: []nir.Expr{nir.Number(10), nir.Number(20)}}}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "sum"}},

					// 3. rejected async caught by try/catch
					{
						Op: nir.OpTry,
						Body: []nir.Stmt{
							{Op: nir.OpDiscard, Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeNumber, Operand: &nir.Expr{Op: nir.OpCall, Function: "failAsync"}}},
						},
						HasCatch:  true,
						CatchName: "err",
						Type:      tErr,
						Catch: []nir.Stmt{
							{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: &nir.Expr{Op: nir.OpField, Name: "name", Operand: &nir.Expr{Op: nir.OpLocal, Name: "err"}}, Right: &nir.Expr{Op: nir.OpConcat, Left: str(":"), Right: &nir.Expr{Op: nir.OpField, Name: "message", Operand: &nir.Expr{Op: nir.OpLocal, Name: "err"}}}}},
						},
					},

					// 4. Promise.all
					{Op: nir.OpArray, Name: "allItems", Type: tArrPromNum, Items: []nir.Expr{
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(1)},
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(2)},
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(3)},
					}},
					{Op: nir.OpLet, Name: "allRes", Value: &nir.Expr{Op: nir.OpAwait, Type: tArrNum, Operand: &nir.Expr{Op: nir.OpPromiseAll, Type: tPromArrNum, Operand: &nir.Expr{Op: nir.OpLocal, Name: "allItems"}}}},
					{Op: nir.OpIndex, Name: "a0", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "allRes"}, Index: num(0)},
					{Op: nir.OpIndex, Name: "a2", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "allRes"}, Index: num(2)},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "a0"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "a2"}}},

					// 5. Promise.race
					{Op: nir.OpArray, Name: "raceItems", Type: tArrPromNum, Items: []nir.Expr{
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(77)},
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(88)},
					}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeNumber, Operand: &nir.Expr{Op: nir.OpPromiseRace, Type: tPromNum, Operand: &nir.Expr{Op: nir.OpLocal, Name: "raceItems"}}}},

					// 6. Promise.allSettled
					{Op: nir.OpArray, Name: "settledItems", Type: tArrPromNum, Items: []nir.Expr{
						{Op: nir.OpPromiseResolve, Type: tPromNum, Operand: num(9)},
						{Op: nir.OpPromiseReject, Type: tPromNum, Operand: &nir.Expr{Op: nir.OpNewError, Name: "Error", Type: tErr, Operand: str("bad")}},
					}},
					{Op: nir.OpLet, Name: "settled", Value: &nir.Expr{Op: nir.OpAwait, Type: tArrSettled, Operand: &nir.Expr{Op: nir.OpPromiseAllSettled, Type: tPromSettled, Operand: &nir.Expr{Op: nir.OpLocal, Name: "settledItems"}}}},
					{Op: nir.OpIndex, Name: "s0", Type: tSettledUnion, Value: &nir.Expr{Op: nir.OpLocal, Name: "settled"}, Index: num(0)},
					{Op: nir.OpUnwrap, Name: "f0", Type: tFulfilledObj, Value: &nir.Expr{Op: nir.OpLocal, Name: "s0"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: &nir.Expr{Op: nir.OpField, Name: "status", Operand: &nir.Expr{Op: nir.OpLocal, Name: "f0"}}, Right: &nir.Expr{Op: nir.OpConcat, Left: str("="), Right: &nir.Expr{Op: nir.OpToString, Operand: &nir.Expr{Op: nir.OpField, Name: "value", Operand: &nir.Expr{Op: nir.OpLocal, Name: "f0"}}}}}},
					{Op: nir.OpIndex, Name: "s1", Type: tSettledUnion, Value: &nir.Expr{Op: nir.OpLocal, Name: "settled"}, Index: num(1)},
					{Op: nir.OpUnwrap, Name: "r1", Type: tRejectedObj, Value: &nir.Expr{Op: nir.OpLocal, Name: "s1"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: &nir.Expr{Op: nir.OpField, Name: "status", Operand: &nir.Expr{Op: nir.OpLocal, Name: "r1"}}, Right: &nir.Expr{Op: nir.OpConcat, Left: str("="), Right: &nir.Expr{Op: nir.OpField, Name: "message", Operand: &nir.Expr{Op: nir.OpField, Name: "reason", Operand: &nir.Expr{Op: nir.OpLocal, Name: "r1"}}}}}},
					{Op: nir.OpReturn},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpDiscard, Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeVoid, Operand: &nir.Expr{Op: nir.OpCall, Function: "runAsync"}}},
					{Op: nir.OpReturn},
				},
			},
		},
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
	srcFile := filepath.Join(dir, "async_test.c")
	binFile := filepath.Join(dir, "async_test")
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
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}
	want := strings.Join([]string{
		"num=42.5",
		"0",
		"Infinity",
		"-Infinity",
		"NaN",
		"addAsync:finally",
		"30",
		"RangeError:async-boom",
		"4",
		"77",
		"fulfilled=9",
		"rejected=bad",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), want)
	}

	// 验证顶层 async main 未捕获拒绝返回退出码 8 (abi.UncaughtExceptionExit)
	uncaughtMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tErr, Kind: nir.TypeKindError},
			{ID: tPromVoid, Kind: nir.TypeKindPromise, Element: nir.TypeVoid},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "boomAsync",
				Async:  true,
				Params: []nir.Param{},
				Result: tPromVoid,
				Body: []nir.Stmt{
					{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpNewError, Name: "Error", Type: tErr, Operand: str("top-reject")}},
					{Op: nir.OpReturn},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpDiscard, Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeVoid, Operand: &nir.Expr{Op: nir.OpCall, Function: "boomAsync"}}},
					{Op: nir.OpReturn},
				},
			},
		},
	}
	if err := nir.Verify(uncaughtMod); err != nil {
		t.Fatalf("nir.Verify uncaught failed: %v", err)
	}
	uSrc, err := EmitC99(uncaughtMod)
	if err != nil {
		t.Fatalf("EmitC99 uncaught failed: %v", err)
	}
	uSrcFile := filepath.Join(dir, "async_uncaught.c")
	uBinFile := filepath.Join(dir, "async_uncaught")
	if err := os.WriteFile(uSrcFile, []byte(uSrc), 0o600); err != nil {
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
		t.Fatal("expected exit code 8 for uncaught async rejection")
	}
	if exitErr, ok := uErr.(*exec.ExitError); !ok || exitErr.ExitCode() != abi.UncaughtExceptionExit {
		t.Fatalf("exit code = %v, want %d (stderr=%q)", uErr, abi.UncaughtExceptionExit, uStderr.String())
	}
	if !strings.Contains(uStderr.String(), "Error: top-reject") {
		t.Fatalf("stderr = %q, want Error: top-reject", uStderr.String())
	}
}
