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
	if !ok || caps.RequiresGoRuntime || caps.ABIVersion != abi.VersionV2String() {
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
	if res.BuildTag != "c99-abi-v2" {
		t.Fatalf("BuildTag = %q, want c99-abi-v2", res.BuildTag)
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
