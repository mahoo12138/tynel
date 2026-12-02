package backend

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestCheckModuleSupportDiagnostics(t *testing.T) {
	limited := &FeatureMatrix{
		TypeKinds: map[string]SupportLevel{
			nir.TypeKindObject:  SupportFull,
			nir.TypeKindPromise: SupportUnsupported,
		},
		StmtOps: map[string]SupportLevel{
			nir.OpReturn:  SupportFull,
			nir.OpPrint:   SupportFull,
			nir.OpThrow:   SupportUnsupported,
			nir.OpClosure: SupportUnsupported,
		},
		ExprOps: map[string]SupportLevel{
			nir.OpNumber: SupportFull,
			nir.OpNative: SupportUnsupported,
		},
		Features: map[string]SupportLevel{
			"async": SupportUnsupported,
		},
	}

	// 1. 不支持的复合类型
	modType := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types:         []nir.TypeDef{{ID: 8, Kind: nir.TypeKindPromise, Element: nir.TypeNumber}},
		Entry:         "main",
		Functions:     []nir.Function{{Name: "main", Result: nir.TypeVoid}},
	}
	err := CheckModuleSupport("c99", limited, modType)
	var diag *diagnostic.Diagnostic
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-type" || diag.Category != diagnostic.Capability {
		t.Fatalf("unsupported type err = %v, want backend.unsupported-nir-type", err)
	}
	if !strings.Contains(diag.Error(), "c99") || !strings.Contains(diag.Error(), "promise") {
		t.Fatalf("diagnostic should mention backend and type kind: %s", diag.Error())
	}

	// 2. 不支持的 async 特性（含源码位置）
	modAsync := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Async:  true,
			Result: nir.TypeVoid,
			Pos:    &nir.Pos{File: "app.ts", Line: 12, Column: 3},
		}},
	}
	err = CheckModuleSupport("c99", limited, modAsync)
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-feature" {
		t.Fatalf("unsupported async err = %v, want backend.unsupported-nir-feature", err)
	}
	if diag.File != "app.ts" || diag.Line != 12 || diag.Column != 3 {
		t.Fatalf("diagnostic pos = %s:%d:%d, want app.ts:12:3", diag.File, diag.Line, diag.Column)
	}

	// 3. 不支持的语句操作码（含源码位置）
	num := nir.Number(1)
	modStmt := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Result: nir.TypeVoid,
			Body: []nir.Stmt{{
				Op:    nir.OpThrow,
				Value: &num,
				Pos:   &nir.Pos{File: "err.ts", Line: 5, Column: 9},
			}},
		}},
	}
	err = CheckModuleSupport("c99", limited, modStmt)
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-op" || !strings.Contains(diag.Error(), "throw") {
		t.Fatalf("unsupported stmt err = %v, want backend.unsupported-nir-op (throw)", err)
	}
	if diag.File != "err.ts" || diag.Line != 5 || diag.Column != 9 {
		t.Fatalf("diagnostic pos = %s:%d:%d, want err.ts:5:9", diag.File, diag.Line, diag.Column)
	}

	// 4. 不支持的表达式操作码（含源码位置）
	modExpr := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Result: nir.TypeVoid,
			Body: []nir.Stmt{{
				Op: nir.OpPrint,
				Value: &nir.Expr{
					Op:   nir.OpNative,
					Name: "math.sin",
					Pos:  &nir.Pos{File: "nat.ts", Line: 8, Column: 14},
				},
			}},
		}},
	}
	err = CheckModuleSupport("c99", limited, modExpr)
	if !errors.As(err, &diag) || diag.Code != "backend.unsupported-nir-op" || !strings.Contains(diag.Error(), "native") {
		t.Fatalf("unsupported expr err = %v, want backend.unsupported-nir-op (native)", err)
	}
	if diag.File != "nat.ts" || diag.Line != 8 || diag.Column != 14 {
		t.Fatalf("diagnostic pos = %s:%d:%d, want nat.ts:8:14", diag.File, diag.Line, diag.Column)
	}
}
