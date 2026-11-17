package merge

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

func snap(t *testing.T, path string) *source.Snapshot {
	t.Helper()
	s, err := source.New(path, []byte("// synthetic module body placeholder\n"), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBuildMergesStdlibDeclsAndValidates(t *testing.T) {
	num := frontend.Type{Kind: frontend.KindNumber}

	mainCall := frontend.Node{
		Kind:   "CallExpression",
		Start:  10,
		Length: 7,
		Type:   &num,
		Children: []frontend.Node{
			{Kind: "Identifier", Name: "abs", Start: 10, Length: 3, Target: 0, Type: &num},
			{Kind: "NumericLiteral", Bits: "0x4008000000000000", Start: 14, Length: 1, Type: &num},
		},
	}
	mainPI := frontend.Node{Kind: "Identifier", Name: "PI", Start: 20, Length: 2, Target: 0, Type: &num}
	helperCall := frontend.Node{
		Kind:   "CallExpression",
		Start:  25,
		Length: 8,
		Type:   &num,
		Children: []frontend.Node{
			{Kind: "Identifier", Name: "helper", Start: 25, Length: 6, Target: 0, Type: &num},
		},
	}
	mainBody := frontend.Node{Kind: "Block", Start: 0, Length: 36, Children: []frontend.Node{mainCall, mainPI, helperCall}}

	mainFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/p/main.ts",
		ModulePath:    "/p/main.ts",
		Imports: []frontend.Import{
			{Module: "@tynel/math", Imported: "abs", Local: "abs", Start: 0, Length: 1},
			{Module: "@tynel/math", Imported: "PI", Local: "PI", Start: 1, Length: 1},
			{Module: "/p/lib.ts", Imported: "helper", Local: "helper", Start: 2, Length: 1},
		},
		References: []frontend.Reference{
			{Name: "PI", Start: 20, Length: 2, TargetModule: "@tynel/math", TargetName: "PI"},
		},
		Calls: []frontend.Call{
			{Start: 10, Length: 7, CalleeModule: "@tynel/math", CalleeName: "abs", Result: num, Arguments: []frontend.Type{num}},
			{Start: 25, Length: 8, CalleeModule: "/p/lib.ts", CalleeName: "helper", Result: num},
		},
		Module: &mainBody,
	}

	libPI := frontend.Node{Kind: "Identifier", Name: "myPI", Start: 5, Length: 4, Target: 0, Type: &num}
	libSqrt := frontend.Node{
		Kind:   "CallExpression",
		Start:  12,
		Length: 7,
		Type:   &num,
		Children: []frontend.Node{
			{Kind: "Identifier", Name: "sqrt", Start: 12, Length: 4, Target: 0, Type: &num},
			{Kind: "NumericLiteral", Bits: "0x4022000000000000", Start: 17, Length: 1, Type: &num},
		},
	}
	helperFnBody := frontend.Node{
		Kind:     "Block",
		Start:    4,
		Length:   20,
		Children: []frontend.Node{{Kind: "ReturnStatement", Start: 4, Length: 19, Children: []frontend.Node{libPI, libSqrt}}},
	}
	libBody := frontend.Node{Kind: "Block", Start: 0, Length: 30}
	libFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/p/lib.ts",
		ModulePath:    "/p/lib.ts",
		Imports: []frontend.Import{
			{Module: "@tynel/math", Imported: "PI", Local: "myPI", Start: 0, Length: 1},
			{Module: "@tynel/math", Imported: "sqrt", Local: "sqrt", Start: 1, Length: 1},
		},
		References: []frontend.Reference{
			{Name: "myPI", Start: 5, Length: 4, TargetModule: "@tynel/math", TargetName: "PI"},
		},
		Calls: []frontend.Call{
			{Start: 12, Length: 7, CalleeModule: "@tynel/math", CalleeName: "sqrt", Result: num, Arguments: []frontend.Type{num}},
		},
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "helper", Start: 0, Length: 24, Result: &num, Body: &helperFnBody},
		},
		Exports: []frontend.Export{{Name: "helper", ID: 1, Start: 0, Length: 6}},
		Module:  &libBody,
	}

	merged, err := Build([]Unit{
		{Snapshot: snap(t, "/p/main.ts"), Facts: mainFacts},
		{Snapshot: snap(t, "/p/lib.ts"), Facts: libFacts},
	}, []string{"/p/lib.ts", "/p/main.ts"})
	if err != nil {
		t.Fatalf("merge.Build 失败：%v", err)
	}
	if err := merged.Facts.Validate(); err != nil {
		t.Fatalf("合并后 Facts.Validate 失败：%v", err)
	}

	stdlibCount := 0
	for _, decl := range merged.Facts.Declarations {
		if decl.Kind == frontend.DeclStdlib {
			stdlibCount++
		}
	}
	if stdlibCount != 3 {
		t.Fatalf("去重后的 DeclStdlib 应为 3（PI, abs, sqrt），实际 %d", stdlibCount)
	}
	if merged.Bodies["/p/main.ts"].Children[1].Target == 0 {
		t.Fatalf("入口 PI 引用未绑定到 DeclStdlib ID：%v", merged.Bodies["/p/main.ts"].Children[1])
	}
	if merged.Bodies["/p/main.ts"].Children[0].Children[0].Target == 0 {
		t.Fatalf("入口 abs 调用未绑定到 DeclStdlib ID：%v", merged.Bodies["/p/main.ts"].Children[0])
	}
}
