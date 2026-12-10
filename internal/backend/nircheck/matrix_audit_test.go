package nircheck_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/backend/c99"
	"github.com/Mahoo12138/tynel/internal/backend/gofork"
	"github.com/Mahoo12138/tynel/internal/backend/nircheck"
)

var canonicalTypeKinds = []string{
	nir.TypeKindObject,
	nir.TypeKindArray,
	nir.TypeKindList,
	nir.TypeKindMap,
	nir.TypeKindSet,
	nir.TypeKindStringBuilder,
	nir.TypeKindBytes,
	nir.TypeKindError,
	nir.TypeKindPromise,
	nir.TypeKindTuple,
	nir.TypeKindUnion,
	nir.TypeKindIntersect,
	nir.TypeKindFunction,
	nir.TypeKindConstructor,
}

var canonicalStmtOps = []string{
	nir.OpReturn,
	nir.OpPrint,
	nir.OpLet,
	nir.OpDiscard,
	nir.OpIf,
	nir.OpShort,
	nir.OpSelect,
	nir.OpSet,
	nir.OpSetGlobal,
	nir.OpSetField,
	nir.OpSetIndex,
	nir.OpAlloc,
	nir.OpObject,
	nir.OpArray,
	nir.OpTuple,
	nir.OpIndex,
	nir.OpWrap,
	nir.OpUnwrap,
	nir.OpClosure,
	nir.OpWhile,
	nir.OpBreak,
	nir.OpContinue,
	nir.OpThrow,
	nir.OpTry,
	nir.OpErrorAttach,
	nir.OpErrorSetName,
	nir.OpErrorUnwrap,
	nir.OpClass,
}

var canonicalExprOps = []string{
	nir.OpNumber,
	nir.OpBool,
	nir.OpString,
	nir.OpNull,
	nir.OpUndefined,
	nir.OpParam,
	nir.OpLocal,
	nir.OpGlobal,
	nir.OpCall,
	nir.OpFunc,
	nir.OpInvoke,
	nir.OpNative,
	nir.OpBinary,
	nir.OpConcat,
	nir.OpStrlen,
	nir.OpToString,
	nir.OpLen,
	nir.OpField,
	nir.OpIs,
	nir.OpCompare,
	nir.OpNot,
	nir.OpUnary,
	nir.OpNewError,
	nir.OpErrorClassID,
	nir.OpAwait,
	nir.OpPromiseResolve,
	nir.OpPromiseReject,
	nir.OpPromiseAll,
	nir.OpPromiseRace,
	nir.OpPromiseAllSettled,
	nir.OpConstruct,
	nir.OpInstanceOf,
}

var canonicalCoreFeatures = []string{
	"basic-types",
	"control-flow",
	"objects",
	"arrays",
	"tuples",
	"unions",
	"strings",
	"async",
	"closures",
	"exceptions",
	"native-abi",
	"collections",
}

func isValidSupportLevel(lvl backend.SupportLevel) bool {
	switch lvl {
	case backend.SupportFull, backend.SupportLimited, backend.SupportErased, backend.SupportUnsupported:
		return true
	}
	return false
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, item := range items {
		m[item] = true
	}
	return m
}

// TestS131BackendFeatureMatrixCompleteness 自动审计 gofork 与 c99 两个后端的
// FeatureMatrix 是否对 NIR Schema 6 全部复合类型、语句/表达式操作码与核心特性
// 给出显式且合法的支持等级声明，不允许遗漏或拼写漂移。
func TestS131BackendFeatureMatrixCompleteness(t *testing.T) {
	backends := []struct {
		name              string
		caps              backend.Capabilities
		requiresGoRuntime bool
	}{
		{name: gofork.Name, caps: gofork.Capabilities(), requiresGoRuntime: true},
		{name: c99.BackendName, caps: c99.Capabilities(), requiresGoRuntime: false},
	}

	typeSet := toSet(canonicalTypeKinds)
	stmtSet := toSet(canonicalStmtOps)
	exprSet := toSet(canonicalExprOps)

	for _, b := range backends {
		t.Run(b.name, func(t *testing.T) {
			if b.caps.Name != b.name {
				t.Fatalf("Capabilities.Name = %q, want %q", b.caps.Name, b.name)
			}
			if b.caps.NIRContract != nir.ContractVersion {
				t.Fatalf("Capabilities.NIRContract = %q, want %q", b.caps.NIRContract, nir.ContractVersion)
			}
			if b.caps.RequiresGoRuntime != b.requiresGoRuntime {
				t.Fatalf("Capabilities.RequiresGoRuntime = %v, want %v", b.caps.RequiresGoRuntime, b.requiresGoRuntime)
			}
			m := b.caps.Features
			if m == nil {
				t.Fatalf("backend %q returned nil FeatureMatrix", b.name)
			}

			for _, k := range canonicalTypeKinds {
				lvl, ok := m.TypeKinds[k]
				if !ok {
					t.Errorf("backend %q missing TypeKind %q", b.name, k)
				} else if !isValidSupportLevel(lvl) {
					t.Errorf("backend %q TypeKind %q has invalid level %q", b.name, k, lvl)
				}
			}
			for k := range m.TypeKinds {
				if !typeSet[k] {
					t.Errorf("backend %q declares unknown TypeKind %q", b.name, k)
				}
			}

			for _, op := range canonicalStmtOps {
				lvl, ok := m.StmtOps[op]
				if !ok {
					t.Errorf("backend %q missing StmtOp %q", b.name, op)
				} else if !isValidSupportLevel(lvl) {
					t.Errorf("backend %q StmtOp %q has invalid level %q", b.name, op, lvl)
				}
			}
			for op := range m.StmtOps {
				if !stmtSet[op] {
					t.Errorf("backend %q declares unknown StmtOp %q", b.name, op)
				}
			}

			for _, op := range canonicalExprOps {
				lvl, ok := m.ExprOps[op]
				if !ok {
					t.Errorf("backend %q missing ExprOp %q", b.name, op)
				} else if !isValidSupportLevel(lvl) {
					t.Errorf("backend %q ExprOp %q has invalid level %q", b.name, op, lvl)
				}
			}
			for op := range m.ExprOps {
				if !exprSet[op] {
					t.Errorf("backend %q declares unknown ExprOp %q", b.name, op)
				}
			}

			for _, feat := range canonicalCoreFeatures {
				lvl, ok := m.Features[feat]
				if !ok {
					t.Errorf("backend %q missing core Feature %q", b.name, feat)
				} else if !isValidSupportLevel(lvl) {
					t.Errorf("backend %q Feature %q has invalid level %q", b.name, feat, lvl)
				}
			}
		})
	}

	gf := gofork.FeatureMatrix()
	for _, op := range canonicalStmtOps {
		if !gf.Supports(gf.StmtOps, op) {
			t.Errorf("gofork should support StmtOp %q", op)
		}
	}
	for _, op := range canonicalExprOps {
		if !gf.Supports(gf.ExprOps, op) {
			t.Errorf("gofork should support ExprOp %q", op)
		}
	}
	for _, feat := range canonicalCoreFeatures {
		if !gf.Supports(gf.Features, feat) {
			t.Errorf("gofork should support Feature %q", feat)
		}
	}

	cm := c99.FeatureMatrix()
	for _, feat := range []string{"async", "exceptions", "closures"} {
		if !cm.Supports(cm.Features, feat) {
			t.Errorf("c99 should support feature %q", feat)
		}
	}
	if !cm.Supports(cm.TypeKinds, nir.TypeKindPromise) {
		t.Errorf("c99 should support promise type")
	}
	if !cm.Supports(cm.ExprOps, nir.OpNative) {
		t.Errorf("c99 should support native expr op")
	}
}

// TestS131C99PreBuildRejectionDiagnostics 验证对 C99 后端不支持的 NIR 特性、类型与操作码，
// nircheck.Module 与 c99.EmitC99 均会在调用外部 C 编译器之前产出结构化能力诊断。
func TestS131C99PreBuildRejectionDiagnostics(t *testing.T) {
	num := nir.Number(42)

	cases := []struct {
		name       string
		mod        *nir.Module
		wantCode   string
		wantSubstr string
		wantFile   string
		wantLine   int
		wantCol    int
	}{
		{
			name: "async-function",
			mod: &nir.Module{
				SchemaVersion: nir.SchemaVersion,
				Entry:         "main",
				Functions: []nir.Function{{
					Name:   "main",
					Async:  true,
					Result: nir.TypeVoid,
					Pos:    &nir.Pos{File: "async_entry.ts", Line: 3, Column: 1},
				}},
			},
			wantCode:   "backend.unsupported-nir-feature",
			wantSubstr: "async",
			wantFile:   "async_entry.ts",
			wantLine:   3,
			wantCol:    1,
		},
		{
			name: "promise-type",
			mod: &nir.Module{
				SchemaVersion: nir.SchemaVersion,
				Types:         []nir.TypeDef{{ID: 8, Kind: nir.TypeKindPromise, Element: nir.TypeNumber}},
				Entry:         "main",
				Functions:     []nir.Function{{Name: "main", Result: nir.TypeVoid}},
			},
			wantCode:   "backend.unsupported-nir-type",
			wantSubstr: "promise",
		},
		{
			name: "map-type",
			mod: &nir.Module{
				SchemaVersion: nir.SchemaVersion,
				Types:         []nir.TypeDef{{ID: 8, Kind: nir.TypeKindMap, Key: nir.TypeString, Element: nir.TypeNumber}},
				Entry:         "main",
				Functions:     []nir.Function{{Name: "main", Result: nir.TypeVoid}},
			},
			wantCode:   "backend.unsupported-nir-type",
			wantSubstr: "map",
		},
		{
			name: "native-expr",
			mod: &nir.Module{
				SchemaVersion: nir.SchemaVersion,
				Entry:         "main",
				Functions: []nir.Function{{
					Name:   "main",
					Result: nir.TypeVoid,
					Body: []nir.Stmt{{
						Op: nir.OpDiscard,
						Value: &nir.Expr{
							Op:   nir.OpNative,
							Name: "math.abs",
							Args: []nir.Expr{num},
							Pos:  &nir.Pos{File: "math_call.ts", Line: 7, Column: 5},
						},
					}},
				}},
			},
			wantCode:   "backend.unsupported-nir-op",
			wantSubstr: "native",
			wantFile:   "math_call.ts",
			wantLine:   7,
			wantCol:    5,
		},
		{
			name: "await-expr",
			mod: &nir.Module{
				SchemaVersion: nir.SchemaVersion,
				Entry:         "main",
				Functions: []nir.Function{{
					Name:   "main",
					Result: nir.TypeVoid,
					Body: []nir.Stmt{{
						Op: nir.OpDiscard,
						Value: &nir.Expr{
							Op:      nir.OpAwait,
							Operand: &num,
							Pos:     &nir.Pos{File: "await.ts", Line: 10, Column: 9},
						},
					}},
				}},
			},
			wantCode:   "backend.unsupported-nir-op",
			wantSubstr: "await",
			wantFile:   "await.ts",
			wantLine:   10,
			wantCol:    9,
		},
	}

	// 构造受限 FeatureMatrix 验证 nircheck.Module 的预检拒绝诊断（文件/行/列与诊断码），
	// 同时验证当前全能力 c99.FeatureMatrix() 接受全部 5 类已对齐特性。
	restricted := &backend.FeatureMatrix{
		TypeKinds: map[string]backend.SupportLevel{
			nir.TypeKindPromise: backend.SupportUnsupported,
			nir.TypeKindMap:     backend.SupportUnsupported,
		},
		StmtOps: map[string]backend.SupportLevel{
			nir.OpReturn:  backend.SupportFull,
			nir.OpDiscard: backend.SupportFull,
		},
		ExprOps: map[string]backend.SupportLevel{
			nir.OpNumber: backend.SupportFull,
			nir.OpNative: backend.SupportUnsupported,
			nir.OpAwait:  backend.SupportUnsupported,
		},
		Features: map[string]backend.SupportLevel{
			"async": backend.SupportUnsupported,
		},
	}
	cm := c99.FeatureMatrix()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := nircheck.Module(c99.BackendName, cm, tc.mod); err != nil {
				t.Fatalf("c99 当前已支持 %s，但 nircheck.Module 返回错误：%v", tc.name, err)
			}
			err := nircheck.Module("restricted-stub", restricted, tc.mod)
			var diag *diagnostic.Diagnostic
			if !errors.As(err, &diag) {
				t.Fatalf("nircheck.Module: err = %v, want *diagnostic.Diagnostic", err)
			}
			if diag.Category != diagnostic.Capability {
				t.Errorf("nircheck.Module: category = %q, want %q", diag.Category, diagnostic.Capability)
			}
			if diag.Stage != diagnostic.StageBuild {
				t.Errorf("nircheck.Module: stage = %q, want %q", diag.Stage, diagnostic.StageBuild)
			}
			if diag.Code != tc.wantCode {
				t.Errorf("nircheck.Module: code = %q, want %q", diag.Code, tc.wantCode)
			}
			if !strings.Contains(diag.Error(), tc.wantSubstr) {
				t.Errorf("nircheck.Module: message %q does not contain %q", diag.Error(), tc.wantSubstr)
			}
			if tc.wantFile != "" && (diag.File != tc.wantFile || diag.Line != tc.wantLine || diag.Column != tc.wantCol) {
				t.Errorf("nircheck.Module: pos = %s:%d:%d, want %s:%d:%d",
					diag.File, diag.Line, diag.Column, tc.wantFile, tc.wantLine, tc.wantCol)
			}
		})
	}
}

// TestS131GoForkAcceptsFullNIRModule 验证 Go Fork 后端矩阵接受包含 async、Promise、
// 异常与原生调用在内的完整 NIR Schema 6 模块。
func TestS131GoForkAcceptsFullNIRModule(t *testing.T) {
	num := nir.Number(1)
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: 8, Kind: nir.TypeKindPromise, Element: nir.TypeNumber},
			{ID: 9, Kind: nir.TypeKindError},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Async:  true,
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{
					Op: nir.OpDiscard,
					Value: &nir.Expr{
						Op:   nir.OpNative,
						Name: "math.abs",
						Args: []nir.Expr{num},
					},
				},
				{
					Op: nir.OpDiscard,
					Value: &nir.Expr{
						Op:      nir.OpAwait,
						Operand: &nir.Expr{Op: nir.OpPromiseResolve, Operand: &num, Type: 8},
					},
				},
			},
		}},
	}
	if err := nircheck.Module(gofork.Name, gofork.FeatureMatrix(), mod); err != nil {
		t.Fatalf("gofork rejected valid NIR Schema 7 module: %v", err)
	}
}

// TestStage26BackendCapabilityMatrixParityAndStaticSeparation 审计 GoFork 与 C99 的能力矩阵完全对齐，
// 并明确区分“前端 SEMA/Lower 静态擦除类型（SupportErased）”与“后端运行时能力（SupportFull）”。
func TestStage26BackendCapabilityMatrixParityAndStaticSeparation(t *testing.T) {
	gfCaps := gofork.Capabilities()
	c99Caps := c99.Capabilities()

	if gfCaps.ABIVersion != c99Caps.ABIVersion {
		t.Fatalf("ABIVersion mismatch: gofork=%q c99=%q", gfCaps.ABIVersion, c99Caps.ABIVersion)
	}
	if gfCaps.NIRContract != c99Caps.NIRContract {
		t.Fatalf("NIRContract mismatch: gofork=%q c99=%q", gfCaps.NIRContract, c99Caps.NIRContract)
	}

	gf := gfCaps.Features
	cm := c99Caps.Features

	// 1. 静态类型能力（intersection）在前端擦除，双后端统一声明 SupportErased 且不应接受未擦除的原始 NIR 节点。
	if gf.TypeKinds[nir.TypeKindIntersect] != backend.SupportErased {
		t.Errorf("gofork TypeKindIntersect = %q, want %q", gf.TypeKinds[nir.TypeKindIntersect], backend.SupportErased)
	}
	if cm.TypeKinds[nir.TypeKindIntersect] != backend.SupportErased {
		t.Errorf("c99 TypeKindIntersect = %q, want %q", cm.TypeKinds[nir.TypeKindIntersect], backend.SupportErased)
	}
	for _, kind := range canonicalTypeKinds {
		if gf.TypeKinds[kind] != cm.TypeKinds[kind] {
			t.Errorf("TypeKind %q parity mismatch: gofork=%q c99=%q", kind, gf.TypeKinds[kind], cm.TypeKinds[kind])
		}
		if kind != nir.TypeKindIntersect && gf.TypeKinds[kind] != backend.SupportFull {
			t.Errorf("runtime TypeKind %q expected SupportFull on both backends, got %q", kind, gf.TypeKinds[kind])
		}
	}

	// 2. 双后端在全部 NIR 语句与表达式操作码上严格对齐为 SupportFull。
	for _, op := range canonicalStmtOps {
		if gf.StmtOps[op] != backend.SupportFull || cm.StmtOps[op] != backend.SupportFull {
			t.Errorf("StmtOp %q parity mismatch: gofork=%q c99=%q", op, gf.StmtOps[op], cm.StmtOps[op])
		}
	}
	for _, op := range canonicalExprOps {
		if gf.ExprOps[op] != backend.SupportFull || cm.ExprOps[op] != backend.SupportFull {
			t.Errorf("ExprOp %q parity mismatch: gofork=%q c99=%q", op, gf.ExprOps[op], cm.ExprOps[op])
		}
	}

	// 3. 共享高层运行时特性严格对齐（允许后端额外声明实现特有优化如 arena-short-lived）。
	sharedFeatures := append(append([]string{}, canonicalCoreFeatures...), "gc", "first-class-classes", "dynamic-class-gc")
	for _, feat := range sharedFeatures {
		if gf.Features[feat] != backend.SupportFull || cm.Features[feat] != backend.SupportFull {
			t.Errorf("shared feature %q parity mismatch: gofork=%q c99=%q", feat, gf.Features[feat], cm.Features[feat])
		}
	}

	// 4. 若人工构造了未在前端擦除的 TypeKindIntersect，双后端的 nircheck 必须一致拒绝。
	unerasedMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: 8, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "a", Type: nir.TypeNumber}}},
			{ID: 9, Kind: nir.TypeKindObject, Properties: []nir.TypeProperty{{Name: "b", Type: nir.TypeString}}},
			{ID: 10, Kind: nir.TypeKindIntersect, Members: []int{8, 9}},
		},
		Entry:     "main",
		Functions: []nir.Function{{Name: "main", Result: nir.TypeVoid}},
	}
	for _, tc := range []struct {
		name   string
		matrix *backend.FeatureMatrix
	}{
		{gofork.Name, gf},
		{c99.BackendName, cm},
	} {
		err := nircheck.Module(tc.name, tc.matrix, unerasedMod)
		var diag *diagnostic.Diagnostic
		if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-type" {
			t.Errorf("backend %s should reject unerased TypeKindIntersect with backend.unsupported-nir-type, got: %v", tc.name, err)
		}
	}
}
