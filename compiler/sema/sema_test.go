package sema

import (
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestStructuralSubtypingAndRecursiveTypes(t *testing.T) {
	facts := &frontend.Facts{
		TypeTable: []frontend.TypeEntry{
			{
				ID: 1,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Properties: []frontend.Property{
						{Name: "val", Type: frontend.Type{Kind: frontend.KindNumber}},
						{
							Name: "next",
							Type: frontend.Type{
								Kind: frontend.KindUnion,
								Members: []frontend.Type{
									{Kind: frontend.KindRef, Ref: 1},
									{Kind: frontend.KindNull},
								},
							},
						},
					},
				},
			},
		},
	}
	ev := NewEvaluator(facts)

	litA := &frontend.Type{Kind: frontend.KindString, Literal: "ok"}
	strT := &frontend.Type{Kind: frontend.KindString}
	numT := &frontend.Type{Kind: frontend.KindNumber}
	if !ev.AssignableTo(litA, strT) {
		t.Fatal("string literal should be assignable to string")
	}
	if ev.AssignableTo(strT, litA) {
		t.Fatal("wide string should not be assignable to string literal")
	}
	if !ev.AssignableTo(&frontend.Type{Kind: frontend.KindNever}, numT) {
		t.Fatal("never should be assignable to any type")
	}

	wideObj := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "id", Type: *numT},
			{Name: "name", Type: *strT},
			{Name: "extra", Type: frontend.Type{Kind: frontend.KindBoolean}},
		},
	}
	narrowObj := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "id", Type: *numT},
			{Name: "tag", Optional: true, Type: *strT},
		},
	}
	if !ev.AssignableTo(wideObj, narrowObj) {
		t.Fatal("wider object should satisfy narrower interface with optional field")
	}
	if ev.AssignableTo(narrowObj, wideObj) {
		t.Fatal("narrower object missing required fields should not satisfy wider interface")
	}

	ref1 := &frontend.Type{Kind: frontend.KindRef, Ref: 1}
	if !ev.AssignableTo(ref1, ref1) {
		t.Fatal("recursive type should be assignable to itself")
	}

	fnAcceptsUnion := &frontend.Type{
		Kind: frontend.KindFunction,
		Params: []frontend.Field{{
			Type: frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{*strT, *numT}},
		}},
		Result: litA,
	}
	fnExpectsStr := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Type: *strT}},
		Result: strT,
	}
	if !ev.AssignableTo(fnAcceptsUnion, fnExpectsStr) {
		t.Fatal("contravariant param + covariant return should be assignable")
	}
	if ev.AssignableTo(fnExpectsStr, fnAcceptsUnion) {
		t.Fatal("reverse function subtyping must fail")
	}
}

func TestAdvancedTypeEvaluation(t *testing.T) {
	ev := NewEvaluator(nil)
	objA := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "id", Type: frontend.Type{Kind: frontend.KindNumber}},
			{Name: "label", Optional: true, Type: frontend.Type{Kind: frontend.KindString}},
		},
	}
	objB := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "label", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "active", Type: frontend.Type{Kind: frontend.KindBoolean}},
		},
	}

	inter := &frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{objA, objB}}
	merged, err := ev.Evaluate(inter)
	if err != nil {
		t.Fatalf("Evaluate intersection failed: %v", err)
	}
	if merged.Kind != frontend.KindObject || len(merged.Properties) != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	for _, p := range merged.Properties {
		if p.Name == "label" && p.Optional {
			t.Fatal("label should become required after intersection")
		}
	}

	conflict := &frontend.Type{
		Kind: frontend.KindIntersection,
		Members: []frontend.Type{
			{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}}}},
			{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "x", Type: frontend.Type{Kind: frontend.KindString}}}},
		},
	}
	if _, err := ev.Evaluate(conflict); err == nil || !strings.Contains(err.Error(), "类型冲突") {
		t.Fatalf("expected intersection conflict error, got %v", err)
	}

	keys, err := ev.KeyOf(merged)
	if err != nil || keys.Kind != frontend.KindUnion || len(keys.Members) != 3 {
		t.Fatalf("KeyOf = (%+v, %v)", keys, err)
	}
	acc, err := ev.IndexAccess(merged, &frontend.Type{Kind: frontend.KindString, Literal: "active"})
	if err != nil || acc.Kind != frontend.KindBoolean {
		t.Fatalf("IndexAccess(active) = (%+v, %v)", acc, err)
	}

	partial, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindNamed, Name: "Partial", TypeArgs: []frontend.Type{*merged}})
	if err != nil || len(partial.Properties) != 3 || !partial.Properties[0].Optional {
		t.Fatalf("Partial failed: (%+v, %v)", partial, err)
	}
	picked, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Pick",
		TypeArgs: []frontend.Type{
			*merged,
			{Kind: frontend.KindString, Literal: "id"},
		},
	})
	if err != nil || len(picked.Properties) != 1 || picked.Properties[0].Name != "id" {
		t.Fatalf("Pick failed: (%+v, %v)", picked, err)
	}
	omitted, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Omit",
		TypeArgs: []frontend.Type{
			*merged,
			{Kind: frontend.KindString, Literal: "id"},
		},
	})
	if err != nil || len(omitted.Properties) != 2 {
		t.Fatalf("Omit failed: (%+v, %v)", omitted, err)
	}
	rec, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Record",
		TypeArgs: []frontend.Type{
			{Kind: frontend.KindUnion, Members: []frontend.Type{
				{Kind: frontend.KindString, Literal: "a"},
				{Kind: frontend.KindString, Literal: "b"},
			}},
			{Kind: frontend.KindNumber},
		},
	})
	if err != nil || len(rec.Properties) != 2 || rec.Properties[0].Name != "a" || rec.Properties[1].Type.Kind != frontend.KindNumber {
		t.Fatalf("Record failed: (%+v, %v)", rec, err)
	}

	u := &frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{{Kind: frontend.KindString}, {Kind: frontend.KindNumber}}}
	if got := ev.Narrow(u, &frontend.Type{Kind: frontend.KindString}); got.Kind != frontend.KindString {
		t.Fatalf("Narrow = %+v", got)
	}
	if got := ev.Exclude(u, &frontend.Type{Kind: frontend.KindString}); got.Kind != frontend.KindNumber {
		t.Fatalf("Exclude = %+v", got)
	}
}

func TestSemaCheckDiagnostics(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	facts := &frontend.Facts{
		File: "sample.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclParameter, Name: "x", Type: &numT},
			{
				ID:         2,
				Kind:       frontend.DeclFunction,
				Name:       "addOne",
				Parameters: []int{1},
				Result:     &numT,
				Body: &frontend.Node{
					Kind: "Block",
					Children: []frontend.Node{
						{
							Kind: "IfStatement",
							Children: []frontend.Node{
								{Kind: "TrueKeyword"},
								{Kind: "ReturnStatement", Start: 10, Children: []frontend.Node{{Kind: "StringLiteral", Type: &strT}}},
							},
						},
					},
				},
			},
			{ID: 3, Kind: frontend.DeclConst, Name: "PI", Type: &numT},
		},
		Calls: []frontend.Call{
			{Start: 20, Callee: 2, Arguments: []frontend.Type{strT}, Result: numT},
			{Start: 30, Callee: 2, Arguments: []frontend.Type{numT, numT}, Result: numT},
		},
		Module: &frontend.Node{
			Kind: "SourceFile",
			Children: []frontend.Node{
				{
					Kind:  "BinaryExpression",
					Op:    "=",
					Start: 40,
					Children: []frontend.Node{
						{Kind: "Identifier", Name: "PI", Target: 3},
						{Kind: "NumericLiteral", Type: &numT},
					},
				},
			},
		},
	}

	findings := Check(nil, facts)
	codes := make(map[string]int)
	for _, f := range findings {
		codes[f.Code]++
	}
	for _, want := range []string{"sema.type-mismatch", "sema.arg-count", "sema.missing-return", "sema.immutable-assign"} {
		if codes[want] == 0 {
			t.Errorf("expected diagnostic %q, got findings=%+v", want, findings)
		}
	}
}

func TestSemaTypeGuardsAndFlowNarrowing(t *testing.T) {
	dogT := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Dog",
		Properties: []frontend.Property{
			{Name: "kind", Type: frontend.Type{Kind: frontend.KindString, Literal: "dog"}},
			{Name: "bark", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	catT := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Cat",
		Properties: []frontend.Property{
			{Name: "kind", Type: frontend.Type{Kind: frontend.KindString, Literal: "cat"}},
			{Name: "meow", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	petT := frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{dogT, catT}}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}

	facts := &frontend.Facts{
		File: "guards.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclParameter, Name: "p", Type: &petT},
			{
				ID:         2,
				Kind:       frontend.DeclFunction,
				Name:       "isDog",
				Parameters: []int{1},
				Result:     &boolT,
				TypePredicate: &frontend.TypePredicate{
					Kind:           "identifier",
					ParameterName:  "p",
					ParameterIndex: 0,
					Type:           &dogT,
				},
				Body: &frontend.Node{
					Kind:     "Block",
					Children: []frontend.Node{{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "TrueKeyword", Type: &boolT}}}},
				},
			},
			{ID: 3, Kind: frontend.DeclParameter, Name: "pet", Type: &petT},
			{
				ID:         4,
				Kind:       frontend.DeclFunction,
				Name:       "useGuard",
				Parameters: []int{3},
				Result:     &numT,
				Body: &frontend.Node{
					Kind: "Block",
					Children: []frontend.Node{
						{
							Kind: "IfStatement",
							Children: []frontend.Node{
								{
									Kind: "CallExpression",
									Type: &boolT,
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "isDog", Target: 2},
										{Kind: "Identifier", Name: "pet", Target: 3, Type: &petT},
									},
								},
								{
									Kind: "Block",
									Children: []frontend.Node{
										{
											Kind: "ReturnStatement",
											Children: []frontend.Node{
												{
													Kind: "PropertyAccessExpression",
													Name: "bark",
													Type: &numT,
													Children: []frontend.Node{
														{Kind: "Identifier", Name: "pet", Target: 3, Type: &petT},
													},
												},
											},
										},
									},
								},
							},
						},
						{
							Kind: "ReturnStatement",
							Children: []frontend.Node{
								{
									Kind: "PropertyAccessExpression",
									Name: "meow",
									Type: &numT,
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "pet", Target: 3, Type: &petT},
									},
								},
							},
						},
					},
				},
			},
			{ID: 5, Kind: frontend.DeclParameter, Name: "n", Type: &numT},
			{
				ID:         6,
				Kind:       frontend.DeclFunction,
				Name:       "badGuard",
				Parameters: []int{5},
				Result:     &boolT,
				TypePredicate: &frontend.TypePredicate{
					Kind:           "identifier",
					ParameterName:  "n",
					ParameterIndex: 0,
					Type:           &strT,
				},
				Body: &frontend.Node{
					Kind:     "Block",
					Children: []frontend.Node{{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "FalseKeyword", Type: &boolT}}}},
				},
			},
		},
	}

	findings := Check(nil, facts)
	if len(findings) != 1 || findings[0].Code != "sema.invalid-type-predicate" {
		t.Fatalf("expected exactly 1 sema.invalid-type-predicate finding, got %+v", findings)
	}
}

