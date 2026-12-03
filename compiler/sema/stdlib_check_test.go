package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestSEMA006StdlibImportsCallsAndVarInit(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	listNumT := frontend.Type{Kind: frontend.KindList, Element: &numT}
	emptyObjT := frontend.Type{Kind: frontend.KindObject}
	objKeyT := frontend.Type{
		Kind:       frontend.KindObject,
		Name:       "K",
		Properties: []frontend.Property{{Name: "id", Type: numT}},
	}
	badMapT := frontend.Type{Kind: frontend.KindMap, Key: &objKeyT, Element: &numT}

	t.Run("unknown_stdlib_module_and_export", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "stdlib_bad_import.ts",
			Imports: []frontend.Import{
				{Local: "x", Imported: "x", Module: "@tynel/nope", Start: 10},
				{Local: "y", Imported: "notDefined", Module: "@tynel/math", Start: 20},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unknown-module") {
			t.Fatalf("expected sema.unknown-module, got: %+v", findings)
		}
		if !hasFindingCode(findings, "sema.unknown-export") {
			t.Fatalf("expected sema.unknown-export, got: %+v", findings)
		}
	})

	t.Run("type_only_import_used_as_value", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "type_only_val.ts",
			Imports: []frontend.Import{
				{Local: "PI", Imported: "PI", Module: "@tynel/math", TypeOnly: true, Start: 10},
			},
			References: []frontend.Reference{
				{Name: "PI", Start: 40, Target: 0, TargetModule: "@tynel/math", TargetName: "PI"},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.type-only-value") {
			t.Fatalf("expected sema.type-only-value, got: %+v", findings)
		}
	})

	t.Run("stdlib_call_arg_mismatch_and_map_key_constraint", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "stdlib_calls.ts",
			Calls: []frontend.Call{
				{Start: 10, Callee: 0, CalleeModule: "@tynel/math", CalleeName: "sin", Arguments: []frontend.Type{strT}, Result: numT},
				{Start: 20, Callee: 0, CalleeModule: "@tynel/collections", CalleeName: "mapNew", Arguments: nil, Result: badMapT},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("expected sema.type-mismatch for sin(string), got: %+v", findings)
		}
		if !hasFindingCode(findings, "sema.generic-constraint") {
			t.Fatalf("expected sema.generic-constraint for mapNew<K, number>(), got: %+v", findings)
		}
	})

	t.Run("forged_opaque_handle_and_method_access_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "forged_list.ts",
			Declarations: []frontend.Declaration{
				{
					ID:   1,
					Kind: frontend.DeclConst,
					Name: "xs",
					Type: &listNumT,
					Body: &frontend.Node{Kind: "ObjectLiteralExpression", Type: &emptyObjT},
				},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{
					{
						Kind:     "PropertyAccessExpression",
						Name:     "push",
						Start:    30,
						Children: []frontend.Node{{Kind: "Identifier", Name: "xs", Target: 1, Type: &listNumT}},
					},
					{
						Kind:  "Identifier",
						Name:  "unknownIdent",
						Start: 50,
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("expected sema.type-mismatch for const xs: List<number> = {}, got: %+v", findings)
		}
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property for xs.push, got: %+v", findings)
		}
		if !hasFindingCode(findings, "sema.unresolved-identifier") {
			t.Fatalf("expected sema.unresolved-identifier for unknownIdent, got: %+v", findings)
		}
	})
}
