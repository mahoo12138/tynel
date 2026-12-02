package build

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestC99006PreBuildFeatureCapabilityDiagnostics(t *testing.T) {
	registerBuiltinBackends()

	// 1. 两个内置后端都必须声明非空的 FeatureMatrix
	for _, name := range []string{"gofork", "c99"} {
		caps, ok := backend.Describe(name)
		if !ok || caps.Features == nil {
			t.Fatalf("后端 %q 缺少 FeatureMatrix 声明", name)
		}
	}

	tmpRoot := t.TempDir()
	outDir := t.TempDir()

	// 2. 构造含 async 函数与 Promise 类型的合法 NIR 模块：C99 必须在构建前拒绝
	num := nir.Number(7)
	asyncMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: 8, Kind: nir.TypeKindPromise, Element: nir.TypeNumber},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "compute",
				Async:  true,
				Params: []nir.Param{},
				Result: 8,
				Pos:    &nir.Pos{File: "async_demo.ts", Line: 3, Column: 1},
				Body:   []nir.Stmt{{Op: nir.OpReturn, Value: &num}},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body:   []nir.Stmt{{Op: nir.OpReturn}},
			},
		},
	}
	asyncBytes, err := nir.EncodeBytes(asyncMod)
	if err != nil {
		t.Fatalf("EncodeBytes failed: %v", err)
	}
	_, err = Run(Options{
		Root:        tmpRoot,
		InputData:   asyncBytes,
		Output:      filepath.Join(outDir, "async_c99"),
		BackendName: "c99",
	}, toolchain.Exec{})
	var diag *diagnostic.Diagnostic
	if !errors.As(err, &diag) || diag.Category != diagnostic.Capability {
		t.Fatalf("C99 构建含 Promise/async 模块应返回 Capability 诊断，实际：%v", err)
	}
	if !strings.Contains(diag.Error(), "c99") {
		t.Fatalf("诊断应包含后端名 c99，实际：%s", diag.Error())
	}

	// 3. 构造含 OpToString 的合法 NIR 模块：C99 必须在构建前拒绝并附带操作码与位置
	numExpr := nir.Number(42)
	unsupportedMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{
						Op: nir.OpDiscard,
						Value: &nir.Expr{
							Op:      nir.OpToString,
							Operand: &numExpr,
							Pos: &nir.Pos{
								File:   "exc.ts",
								Line:   10,
								Column: 2,
							},
						},
					},
					{Op: nir.OpReturn},
				},
			},
		},
	}
	unsupportedBytes, err := nir.EncodeBytes(unsupportedMod)
	if err != nil {
		t.Fatalf("EncodeBytes failed: %v", err)
	}
	_, err = Run(Options{
		Root:        tmpRoot,
		InputData:   unsupportedBytes,
		Output:      filepath.Join(outDir, "unsupported_c99"),
		BackendName: "c99",
	}, toolchain.Exec{})
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-op" || diag.Category != diagnostic.Capability {
		t.Fatalf("C99 构建含未支持操作码模块应返回 backend.unsupported-nir-op，实际：%v", err)
	}
	if diag.File != "exc.ts" || diag.Line != 10 || diag.Column != 2 {
		t.Fatalf("诊断位置 = %s:%d:%d，期望 exc.ts:10:2", diag.File, diag.Line, diag.Column)
	}
}
