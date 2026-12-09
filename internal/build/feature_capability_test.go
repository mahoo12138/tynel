package build

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type restrictedStubBackend struct{}

func (restrictedStubBackend) Name() string { return "restricted-stub-test" }
func (restrictedStubBackend) Prepare(string) (*backend.Prepared, error) {
	return &backend.Prepared{Backend: "restricted-stub-test"}, nil
}
func (restrictedStubBackend) Build(context.Context, *backend.Prepared, backend.Request) (*backend.Result, error) {
	return nil, errors.New("should not reach Build after pre-build rejection")
}
func (restrictedStubBackend) VerifyPostBuild(*backend.Prepared) error { return nil }

func TestC99006PreBuildFeatureCapabilityDiagnostics(t *testing.T) {
	registerBuiltinBackends()

	// 1. 两个内置后端都必须声明非空的 FeatureMatrix，且均已对齐支持 async/Promise/OpToString
	for _, name := range []string{"gofork", "c99"} {
		caps, ok := backend.Describe(name)
		if !ok || caps.Features == nil {
			t.Fatalf("后端 %q 缺少 FeatureMatrix 声明", name)
		}
		if !caps.Features.Supports(caps.Features.Features, "async") {
			t.Fatalf("后端 %q 应支持 async", name)
		}
		if !caps.Features.Supports(caps.Features.TypeKinds, nir.TypeKindPromise) {
			t.Fatalf("后端 %q 应支持 promise 类型", name)
		}
		if !caps.Features.Supports(caps.Features.ExprOps, nir.OpToString) {
			t.Fatalf("后端 %q 应支持 OpToString", name)
		}
	}

	// 2. 注册受限后端验证 build.Run 在调用外部工具链之前拦截不支持的 NIR 特性与操作码
	const stubName = "restricted-stub-test"
	if _, ok := backend.Describe(stubName); !ok {
		backend.Register(backend.Capabilities{
			Name:        stubName,
			NIRContract: nir.ContractVersion,
			Features: &backend.FeatureMatrix{
				TypeKinds: map[string]backend.SupportLevel{
					nir.TypeKindPromise: backend.SupportUnsupported,
				},
				StmtOps: map[string]backend.SupportLevel{
					nir.OpReturn:  backend.SupportFull,
					nir.OpDiscard: backend.SupportFull,
				},
				ExprOps: map[string]backend.SupportLevel{
					nir.OpNumber:   backend.SupportFull,
					nir.OpToString: backend.SupportUnsupported,
				},
				Features: map[string]backend.SupportLevel{
					"async": backend.SupportUnsupported,
				},
			},
		}, func() backend.Backend {
			return restrictedStubBackend{}
		})
	}

	tmpRoot := t.TempDir()
	outDir := t.TempDir()

	// 2a. 含 async 函数与 Promise 类型的模块在受限后端下必须在构建前返回 Capability 诊断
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
		Output:      filepath.Join(outDir, "async_stub"),
		BackendName: stubName,
	}, toolchain.Exec{})
	var diag *diagnostic.Diagnostic
	if !errors.As(err, &diag) || diag.Category != diagnostic.Capability {
		t.Fatalf("受限后端构建含 Promise/async 模块应返回 Capability 诊断，实际：%v", err)
	}
	if !strings.Contains(diag.Error(), stubName) {
		t.Fatalf("诊断应包含后端名 %s，实际：%s", stubName, diag.Error())
	}

	// 2b. 含 OpToString 的模块在受限后端下必须在构建前拒绝并附带操作码与位置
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
		Output:      filepath.Join(outDir, "unsupported_stub"),
		BackendName: stubName,
	}, toolchain.Exec{})
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-op" || diag.Category != diagnostic.Capability {
		t.Fatalf("受限后端构建含未支持操作码模块应返回 backend.unsupported-nir-op，实际：%v", err)
	}
	if diag.File != "exc.ts" || diag.Line != 10 || diag.Column != 2 {
		t.Fatalf("诊断位置 = %s:%d:%d，期望 exc.ts:10:2", diag.File, diag.Line, diag.Column)
	}
}
