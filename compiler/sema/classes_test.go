package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestSEMAP1GenericMethodCallsAndClassInheritance(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	voidT := frontend.Type{Kind: frontend.KindVoid}
	tpT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}
	tpU := frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"}

	boxClassType := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "val", Type: tpT},
		},
	}
	boxNumType := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "val", Type: numT},
		},
	}
	boxStrType := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "val", Type: strT},
		},
	}

	// 1. 泛型类方法调用：绑定接收者类型参数 T=number 后，b.set("bad") 与 b.map((x: string) => "ok") 均报 sema.type-mismatch
	t.Run("generic_class_method_receiver_binding", func(t *testing.T) {
		fnTStr := frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "x", Type: tpT}},
			Result: &tpU,
		}
		fnNumToStr := frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "x", Type: numT}},
			Result: &strT,
		}
		fnStrToStr := frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "x", Type: strT}},
			Result: &strT,
		}
		facts := &frontend.Facts{
			File: "generic_method.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclClass, Name: "Box", Type: &boxClassType},
				{ID: 2, Kind: frontend.DeclParameter, Name: "v", Type: &tpT},
				{ID: 3, Kind: frontend.DeclMethod, Owner: 1, Name: "set", Parameters: []int{2}, Result: &voidT},
				{ID: 4, Kind: frontend.DeclParameter, Name: "fn", Type: &fnTStr},
				{ID: 5, Kind: frontend.DeclMethod, Owner: 1, Name: "map", Parameters: []int{4}, Result: &tpU},
			},
			Calls: []frontend.Call{
				{Start: 100, Callee: 3, Arguments: []frontend.Type{numT}, Result: voidT},
				{Start: 120, Callee: 3, Arguments: []frontend.Type{strT}, Result: voidT},
				{Start: 140, Callee: 5, Arguments: []frontend.Type{fnNumToStr}, Result: strT},
				{Start: 160, Callee: 5, Arguments: []frontend.Type{fnStrToStr}, Result: strT},
			},
			Module: &frontend.Node{
				Kind: "SourceFile",
				Children: []frontend.Node{
					{
						Kind:  "CallExpression",
						Start: 100,
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "set", Children: []frontend.Node{{Kind: "Identifier", Name: "b", Type: &boxNumType}}},
							{Kind: "NumericLiteral", Type: &numT},
						},
					},
					{
						Kind:  "CallExpression",
						Start: 120,
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "set", Children: []frontend.Node{{Kind: "Identifier", Name: "b", Type: &boxNumType}}},
							{Kind: "StringLiteral", Type: &strT},
						},
					},
					{
						Kind:  "CallExpression",
						Start: 140,
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "map", Children: []frontend.Node{{Kind: "Identifier", Name: "b", Type: &boxNumType}}},
							{Kind: "ArrowFunction", Type: &fnNumToStr},
						},
					},
					{
						Kind:  "CallExpression",
						Start: 160,
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "map", Children: []frontend.Node{{Kind: "Identifier", Name: "b", Type: &boxNumType}}},
							{Kind: "ArrowFunction", Type: &fnStrToStr},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		mismatchCount := 0
		for _, f := range findings {
			if f.Code == "sema.type-mismatch" {
				mismatchCount++
			}
		}
		if mismatchCount != 2 {
			t.Fatalf("expected 2 sema.type-mismatch findings (at 120 and 160), got %d: %+v", mismatchCount, findings)
		}
	})

	// 2. 抽象类实例化、缺失抽象方法实现、覆写签名冲突、缺失 super(...)
	t.Run("class_inheritance_and_abstract_checks", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "classes.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclClass, Name: "Shape", Abstract: true},
				{ID: 2, Kind: frontend.DeclMethod, Owner: 1, Name: "area", Abstract: true, Result: &numT},
				{ID: 3, Kind: frontend.DeclMethod, Owner: 1, Name: "label", Result: &strT},
				// BadChild 未实现 area，且覆写 label 返回 number，且构造器未调用 super()
				{ID: 4, Kind: frontend.DeclClass, Name: "BadChild", BaseClass: 1},
				{ID: 5, Kind: frontend.DeclMethod, Owner: 4, Name: "label", Result: &numT},
				{ID: 6, Kind: frontend.DeclConstructor, Owner: 4, Body: &frontend.Node{Kind: "Block"}},
			},
			Module: &frontend.Node{
				Kind: "SourceFile",
				Children: []frontend.Node{
					{
						Kind:  "NewExpression",
						Start: 200,
						Children: []frontend.Node{
							{Kind: "Identifier", Name: "Shape", Target: 1},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		for _, want := range []string{
			"sema.abstract-instantiation",
			"sema.missing-abstract-impl",
			"sema.override-mismatch",
			"sema.missing-super-call",
		} {
			if !hasFindingCode(findings, want) {
				t.Fatalf("expected finding %q, got: %+v", want, findings)
			}
		}
	})

	// 3. 泛型类实例化约束检查（new Box<{ id: number }>() vs new Box<string>()）
	t.Run("generic_class_constraint_check", func(t *testing.T) {
		constraintObj := frontend.Type{
			Kind:       frontend.KindObject,
			Properties: []frontend.Property{{Name: "id", Type: numT}},
		}
		constrainedT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "T", Constraint: &constraintObj}
		constrainedBoxType := frontend.Type{
			Kind:       frontend.KindObject,
			Name:       "ConstrainedBox",
			Properties: []frontend.Property{{Name: "val", Type: constrainedT}},
		}
		facts := &frontend.Facts{
			File: "generic_class.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclClass, Name: "ConstrainedBox", Type: &constrainedBoxType},
				{ID: 2, Kind: frontend.DeclParameter, Name: "v", Type: &constrainedT},
				{ID: 3, Kind: frontend.DeclConstructor, Owner: 1, Parameters: []int{2}},
			},
			Module: &frontend.Node{
				Kind: "SourceFile",
				Children: []frontend.Node{
					{
						Kind:  "NewExpression",
						Start: 300,
						Type:  &boxStrType,
						Children: []frontend.Node{
							{Kind: "Identifier", Name: "ConstrainedBox", Target: 1},
							{Kind: "StringLiteral", Type: &strT},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.generic-constraint") {
			t.Fatalf("expected sema.generic-constraint, got: %+v", findings)
		}
	})
}
