package capability

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

func TestAmbientDtsTypeOnlyAllowedAndValueImportRejected(t *testing.T) {
	// 1. .d.ts 声明文件包含 declare function / declare const 环境签名时，能力层放行（不进入运行时）。
	dtsSrc := "export interface User { id: number }\nexport declare function ext(x: number): number;\nexport declare const VER: string;\n"
	dtsSnap, err := source.New("types.d.ts", []byte(dtsSrc), source.DefaultLimits())
	if err != nil {
		t.Fatalf("source.New(types.d.ts): %v", err)
	}
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	dtsFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "dts-test",
		File:          "types.d.ts",
		Aliases: []frontend.Alias{
			{
				Name:   "User",
				Start:  0,
				Length: 36,
				Kind:   "interface",
				Type: &frontend.Type{
					Kind:       frontend.KindObject,
					Properties: []frontend.Property{{Name: "id", Type: numT}},
				},
			},
		},
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclParameter, Name: "x", Start: 65, Length: 9, Type: &numT},
			{ID: 2, Kind: frontend.DeclFunction, Name: "ext", Start: 37, Length: 47, Parameters: []int{1}, Result: &numT},
			{ID: 3, Kind: frontend.DeclConst, Name: "VER", Start: 85, Length: 33, Type: &strT},
		},
	}
	diags, err := Check(dtsSnap, dtsFacts)
	if err != nil {
		t.Fatalf("Check(types.d.ts) error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected .d.ts ambient declarations to be allowed, got: %+v", diags)
	}

	// 2. .ts 从 .d.ts 导入运行时值必须报 cap.ambient-value-import；import type 合法放行。
	tsSrc := "import { ext } from \"./types.d.ts\";\nimport type { User } from \"./types.d.ts\";\n"
	tsSnap, err := source.New("app.ts", []byte(tsSrc), source.DefaultLimits())
	if err != nil {
		t.Fatalf("source.New(app.ts): %v", err)
	}
	tsFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "dts-import-test",
		File:          "app.ts",
		Imports: []frontend.Import{
			{Local: "ext", Imported: "ext", Module: "./types.d.ts", TypeOnly: false, Start: 9, Length: 3},
			{Local: "User", Imported: "User", Module: "./types.d.ts", TypeOnly: true, Start: 50, Length: 4},
		},
	}
	diags, err = Check(tsSnap, tsFacts)
	if err != nil {
		t.Fatalf("Check(app.ts) error: %v", err)
	}
	if len(diags) != 1 || diags[0].Code != "cap.ambient-value-import" {
		t.Fatalf("expected exactly 1 cap.ambient-value-import diagnostic, got: %+v", diags)
	}
}
