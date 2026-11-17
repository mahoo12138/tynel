package modules

import (
	"errors"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func stdlibFacts(path string, imports []frontend.Import, deps []frontend.Dependency, exports []frontend.Export) *frontend.Facts {
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          path,
		ModulePath:    path,
		Imports:       imports,
		Dependencies:  deps,
		Exports:       exports,
	}
}

func TestBuildAndPlanStdlibMath(t *testing.T) {
	entry := stdlibFacts("/p/main.ts",
		[]frontend.Import{
			{Module: "/p/lib.ts", Imported: "area", Local: "area"},
			{Module: "@tynel/math", Imported: "sin", Local: "mSin"},
			{Module: "@tynel/math", Imported: "PI", Local: "P", TypeOnly: true},
		},
		[]frontend.Dependency{
			{Module: "/p/lib.ts", Start: 0, Length: 20},
			{Module: "@tynel/math", Start: 21, Length: 20},
			{Module: "@tynel/math", TypeOnly: true, Start: 42, Length: 20},
		},
		nil,
	)
	lib := stdlibFacts("/p/lib.ts",
		[]frontend.Import{
			{Module: "@tynel/math", Imported: "PI", Local: "PI"},
		},
		[]frontend.Dependency{
			{Module: "@tynel/math", Start: 0, Length: 20},
		},
		[]frontend.Export{
			{Name: "area", ID: 1},
		},
	)

	table, err := Build(entry, []*frontend.Facts{lib})
	if err != nil {
		t.Fatalf("Build 失败：%v", err)
	}
	if got := table.Imports["/p/main.ts"]["mSin"]; got.Module != "@tynel/math" || got.Name != "sin" || got.ID != 0 {
		t.Fatalf("重命名标准库导入绑定不对：%+v", got)
	}
	if _, hasTypeOnly := table.Imports["/p/main.ts"]["P"]; hasTypeOnly {
		t.Fatalf("type-only 导入不应生成值绑定：%+v", table.Imports["/p/main.ts"])
	}
	if got := table.Imports["/p/lib.ts"]["PI"]; got.Module != "@tynel/math" || got.Name != "PI" {
		t.Fatalf("依赖模块标准库绑定不对：%+v", got)
	}

	plan, err := Plan(table)
	if err != nil {
		t.Fatalf("Plan 失败：%v", err)
	}
	if len(plan.Order) != 2 || plan.Order[0] != "/p/lib.ts" || plan.Order[1] != "/p/main.ts" {
		t.Fatalf("@tynel/math 不应进入初始化执行顺序 Order：%v", plan.Order)
	}
	if len(plan.ValueEdges) != 3 || len(plan.TypeEdges) != 1 {
		t.Fatalf("标准库依赖边统计不对：value=%+v type=%+v", plan.ValueEdges, plan.TypeEdges)
	}
}

func TestBuildMissingStdlibExportRejected(t *testing.T) {
	entry := stdlibFacts("/p/main.ts",
		[]frontend.Import{{Module: "@tynel/math", Imported: "missing", Local: "missing"}},
		nil,
		nil,
	)
	_, err := Build(entry, nil)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "module.missing-export" {
		t.Fatalf("期望 module.missing-export，实际 %v", err)
	}
}
