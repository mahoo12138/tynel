package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestConstructorTypeAssignabilityAndMutualExclusion(t *testing.T) {
	eval := NewEvaluator(&frontend.Facts{})

	baseObj := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "Animal",
		Properties: []frontend.Property{
			{Name: "name", Type: frontend.Type{Kind: frontend.KindString}},
		},
	}
	subObj := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "Dog",
		Properties: []frontend.Property{
			{Name: "name", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "breed", Type: frontend.Type{Kind: frontend.KindString}},
		},
	}

	ctorBase := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: []frontend.Field{{Name: "n", Type: frontend.Type{Kind: frontend.KindString}}},
			Result: baseObj,
		}},
	}
	ctorSub := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: []frontend.Field{{Name: "n", Type: frontend.Type{Kind: frontend.KindString}}},
			Result: subObj,
		}},
	}
	fnSame := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "n", Type: frontend.Type{Kind: frontend.KindString}}},
		Result: baseObj,
	}

	// 1. 返回类型协变：Dog 构造器可赋值给 Animal 构造器，反之不可。
	if !eval.AssignableTo(ctorSub, ctorBase) {
		t.Fatalf("expected Dog constructor to be assignable to Animal constructor")
	}
	if eval.AssignableTo(ctorBase, ctorSub) {
		t.Fatalf("expected Animal constructor NOT to be assignable to Dog constructor")
	}

	// 2. KindFunction 与 KindConstructor 严格互斥。
	if eval.AssignableTo(fnSame, ctorBase) {
		t.Fatalf("expected function type NOT to be assignable to constructor type")
	}
	if eval.AssignableTo(ctorBase, fnSame) {
		t.Fatalf("expected constructor type NOT to be assignable to function type")
	}

	// 3. 参数必填基数守卫：new (x: number) => U 不可赋值给 new (x?: number) => U（P1-1 修正）。
	ctorReq := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: []frontend.Field{{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}}},
			Result: baseObj,
		}},
	}
	ctorOpt := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: []frontend.Field{{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}, Optional: true}},
			Result: baseObj,
		}},
	}
	if eval.AssignableTo(ctorReq, ctorOpt) {
		t.Fatalf("expected new (x: number) => Animal NOT to be assignable to new (x?: number) => Animal")
	}
	if !eval.AssignableTo(ctorOpt, ctorReq) {
		t.Fatalf("expected new (x?: number) => Animal to be assignable to new (x: number) => Animal")
	}

	// 4. abstract new 方向性：具体构造器可赋值给 abstract new，反之禁止。
	ctorAbs := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Abstract: true,
			Params:   []frontend.Field{{Name: "n", Type: frontend.Type{Kind: frontend.KindString}}},
			Result:   baseObj,
		}},
	}
	if !eval.AssignableTo(ctorBase, ctorAbs) {
		t.Fatalf("expected concrete constructor to be assignable to abstract constructor")
	}
	if eval.AssignableTo(ctorAbs, ctorBase) {
		t.Fatalf("expected abstract constructor NOT to be assignable to concrete constructor")
	}

	// 5. 多重载构造接口兼容性与 KindConstructor <-> KindObject{ConstructSignatures} 互操作。
	multiFactory := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "Factory",
		ConstructSignatures: []frontend.Signature{
			{Params: nil, Result: baseObj},
			{Params: []frontend.Field{{Name: "n", Type: frontend.Type{Kind: frontend.KindString}}}, Result: baseObj},
		},
	}
	if !eval.AssignableTo(multiFactory, ctorBase) {
		t.Fatalf("expected multi-overload Factory to satisfy single-overload constructor")
	}
	if eval.AssignableTo(ctorBase, multiFactory) {
		t.Fatalf("expected single-arg constructor NOT to satisfy 0-arg overload in Factory")
	}
}

func TestDynamicNewCallInstanceofAndNewTarget(t *testing.T) {
	boxObj := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	ctorBox := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: []frontend.Field{{Name: "v", Type: frontend.Type{Kind: frontend.KindNumber}}},
			Result: boxObj,
		}},
	}
	absCtorBox := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Abstract: true,
			Params:   []frontend.Field{{Name: "v", Type: frontend.Type{Kind: frontend.KindNumber}}},
			Result:   boxObj,
		}},
	}
	fnType := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "v", Type: frontend.Type{Kind: frontend.KindNumber}}},
		Result: boxObj,
	}

	// 场景 A：动态 new 合法调用、抽象构造器拒绝、普通函数 new 拒绝、构造器直接当函数调用拒绝、顶层 new.target 拒绝。
	facts := &frontend.Facts{
		File: "test.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Name: "Ctor", Kind: frontend.DeclConst, Type: ctorBox},
			{ID: 2, Name: "AbsCtor", Kind: frontend.DeclConst, Type: absCtorBox},
			{ID: 3, Name: "fn", Kind: frontend.DeclConst, Type: fnType},
			{
				ID: 4, Name: "Base", Kind: frontend.DeclClass, Type: boxObj,
			},
			{
				ID: 5, Name: "constructor", Kind: frontend.DeclConstructor, Owner: 4,
				Body: &frontend.Node{
					Kind: "Block",
					Children: []frontend.Node{
						{Kind: "MetaProperty", Name: "new.target", Start: 10},
					},
				},
			},
		},
		Calls: []frontend.Call{
			// Ctor(1) -> 构造器不可直接调用
			{Callee: 1, Start: 50, Arguments: []frontend.Type{{Kind: frontend.KindNumber}}},
		},
		Module: &frontend.Node{
			Kind: "SourceFile",
			Children: []frontend.Node{
				// new Ctor(42) -> 合法
				{
					Kind:  "NewExpression",
					Start: 20,
					Children: []frontend.Node{
						{Kind: "Identifier", Name: "Ctor", Target: 1, Type: ctorBox},
						{Kind: "NumericLiteral", Name: "42", Type: &frontend.Type{Kind: frontend.KindNumber}},
					},
				},
				// new AbsCtor(42) -> sema.abstract-instantiation
				{
					Kind:  "NewExpression",
					Start: 30,
					Children: []frontend.Node{
						{Kind: "Identifier", Name: "AbsCtor", Target: 2, Type: absCtorBox},
						{Kind: "NumericLiteral", Name: "42", Type: &frontend.Type{Kind: frontend.KindNumber}},
					},
				},
				// new fn(42) -> sema.not-constructable
				{
					Kind:  "NewExpression",
					Start: 40,
					Children: []frontend.Node{
						{Kind: "Identifier", Name: "fn", Target: 3, Type: fnType},
						{Kind: "NumericLiteral", Name: "42", Type: &frontend.Type{Kind: frontend.KindNumber}},
					},
				},
				// 顶层 new.target -> sema.invalid-new-target
				{Kind: "MetaProperty", Name: "new.target", Start: 60},
			},
		},
	}

	findings := Check(nil, facts)
	codes := make(map[string]int)
	for _, f := range findings {
		codes[f.Code]++
	}
	for _, want := range []string{"sema.abstract-instantiation", "sema.not-constructable", "sema.not-callable", "sema.invalid-new-target"} {
		if codes[want] != 1 {
			t.Fatalf("expected 1 finding with code %q, got %d (all findings: %+v)", want, codes[want], findings)
		}
	}
}

func TestDynamicInstanceofNarrowing(t *testing.T) {
	boxObj := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	ctorBox := &frontend.Type{
		Kind: frontend.KindConstructor,
		ConstructSignatures: []frontend.Signature{{
			Params: nil,
			Result: boxObj,
		}},
	}
	unionBoxNum := &frontend.Type{
		Kind: frontend.KindUnion,
		Members: []frontend.Type{
			*boxObj,
			{Kind: frontend.KindNumber},
		},
	}

	// if (x instanceof Ctor) { x.value; } else { x.value; }
	// then 分支缩窄为 Box，访问 x.value 合法；else 分支缩窄为 number，访问 x.value 报 sema.unknown-property。
	facts := &frontend.Facts{
		File: "narrow.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Name: "Ctor", Kind: frontend.DeclConst, Type: ctorBox},
			{ID: 2, Name: "x", Kind: frontend.DeclConst, Type: unionBoxNum},
		},
		Module: &frontend.Node{
			Kind: "SourceFile",
			Children: []frontend.Node{
				{
					Kind: "IfStatement",
					Children: []frontend.Node{
						{
							Kind: "BinaryExpression",
							Op:   "instanceof",
							Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Type: unionBoxNum},
								{Kind: "Identifier", Name: "Ctor", Target: 1, Type: ctorBox},
							},
						},
						{
							Kind: "PropertyAccessExpression",
							Name: "value",
							Start: 10,
							Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Type: unionBoxNum},
							},
						},
						{
							Kind: "PropertyAccessExpression",
							Name: "value",
							Start: 20,
							Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Type: unionBoxNum},
							},
						},
					},
				},
			},
		},
	}

	findings := Check(nil, facts)
	if len(findings) != 1 || findings[0].Code != "sema.unknown-property" {
		t.Fatalf("expected exactly 1 sema.unknown-property in else branch, got %+v", findings)
	}
}
