package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestUnknownTopTypeAlgebra(t *testing.T) {
	eval := NewEvaluator(nil)
	unk := &frontend.Type{Kind: frontend.KindUnknown}
	num := &frontend.Type{Kind: frontend.KindNumber}
	str := &frontend.Type{Kind: frontend.KindString}
	boolT := &frontend.Type{Kind: frontend.KindBoolean}
	never := &frontend.Type{Kind: frontend.KindNever}
	obj := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: *num},
		},
	}
	arr := &frontend.Type{Kind: frontend.KindArray, Element: num}
	fn := &frontend.Type{Kind: frontend.KindFunction, Result: num}

	// 1. 任意类型均可赋值给 unknown
	for _, src := range []*frontend.Type{num, str, boolT, never, obj, arr, fn, unk} {
		if !eval.AssignableTo(src, unk) {
			t.Fatalf("%s 应可赋值给 unknown", src.String())
		}
	}

	// 2. unknown 不能直接赋值给任意具体类型（除 unknown 与 any 外）
	for _, dst := range []*frontend.Type{num, str, boolT, never, obj, arr, fn} {
		if eval.AssignableTo(unk, dst) {
			t.Fatalf("unknown 不应可直接赋值给 %s", dst.String())
		}
	}

	// 3. 联合吸收：unknown | T = unknown
	u, err := eval.Evaluate(&frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{*unk, *num}})
	if err != nil || u == nil || u.Kind != frontend.KindUnknown {
		t.Fatalf("unknown | number 应求值为 unknown，实际 %+v err=%v", u, err)
	}

	// 4. 交叉单位元：unknown & T = T，unknown & unknown = unknown
	inter, err := eval.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{*unk, *obj}})
	if err != nil || inter == nil || inter.Kind != frontend.KindObject {
		t.Fatalf("unknown & object 应求值为 object，实际 %+v err=%v", inter, err)
	}
	interUnk, err := eval.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{*unk, *unk}})
	if err != nil || interUnk == nil || interUnk.Kind != frontend.KindUnknown {
		t.Fatalf("unknown & unknown 应求值为 unknown，实际 %+v err=%v", interUnk, err)
	}

	// 5. 缩窄与差集代数
	if n := eval.Narrow(unk, str); n == nil || n.Kind != frontend.KindString {
		t.Fatalf("Narrow(unknown, string) 应为 string，实际 %+v", n)
	}
	if ex := eval.Exclude(unk, str); ex == nil || ex.Kind != frontend.KindUnknown {
		t.Fatalf("Exclude(unknown, string) 应保持 unknown，实际 %+v", ex)
	}
	if exAll := eval.Exclude(num, unk); exAll == nil || exAll.Kind != frontend.KindNever {
		t.Fatalf("Exclude(number, unknown) 应为 never，实际 %+v", exAll)
	}

	// 6. 条件类型：number extends unknown ? "yes" : "no" => "yes"；unknown extends number ? "yes" : "no" => "no"
	yesLit := frontend.StringLiteral("yes")
	noLit := frontend.StringLiteral("no")
	c1, err := eval.Evaluate(&frontend.Type{
		Kind:        frontend.KindConditional,
		CheckType:   num,
		ExtendsType: unk,
		TrueType:    &yesLit,
		FalseType:   &noLit,
	})
	if err != nil || c1 == nil || c1.Literal != "yes" {
		t.Fatalf("number extends unknown 应走 True 分支，实际 %+v err=%v", c1, err)
	}
	c2, err := eval.Evaluate(&frontend.Type{
		Kind:        frontend.KindConditional,
		CheckType:   unk,
		ExtendsType: num,
		TrueType:    &yesLit,
		FalseType:   &noLit,
	})
	if err != nil || c2 == nil || c2.Literal != "no" {
		t.Fatalf("unknown extends number 应走 False 分支，实际 %+v err=%v", c2, err)
	}
}

func TestUnknownSoundnessRejectsUnnarrowedOperations(t *testing.T) {
	unk := frontend.Type{Kind: frontend.KindUnknown}
	num := frontend.Type{Kind: frontend.KindNumber}
	voidT := frontend.Type{Kind: frontend.KindVoid}

	makeFacts := func(body frontend.Node, ret *frontend.Type) *frontend.Facts {
		return &frontend.Facts{
			SchemaVersion: 1,
			Session:       "s",
			File:          "unknown.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclFunction, Name: "f", Start: 0, Length: 20, Result: ret, Parameters: []int{2}, Body: &body},
				{ID: 2, Kind: frontend.DeclParameter, Name: "x", Start: 10, Length: 1, Type: &unk},
			},
		}
	}

	hasCode := func(findings []Finding, code string) bool {
		for _, f := range findings {
			if f.Code == code {
				return true
			}
		}
		return false
	}

	// 1. 直接属性访问 x.foo 必须报错 sema.unknown-property
	propBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 10,
		Children: []frontend.Node{{
			Kind: "ExpressionStatement", Start: 1, Length: 5,
			Children: []frontend.Node{{
				Kind: "PropertyAccessExpression", Name: "foo", Start: 1, Length: 5,
				Children: []frontend.Node{{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 1, Length: 1}},
			}},
		}},
	}
	if fs := Check(nil, makeFacts(propBody, &voidT)); !hasCode(fs, "sema.unknown-property") {
		t.Fatalf("未缩窄 unknown 访问属性应报 sema.unknown-property，实际 %+v", fs)
	}

	// 2. 直接索引访问 x[0] 必须报错 sema.invalid-index
	idxBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 10,
		Children: []frontend.Node{{
			Kind: "ExpressionStatement", Start: 1, Length: 5,
			Children: []frontend.Node{{
				Kind: "ElementAccessExpression", Start: 1, Length: 5,
				Children: []frontend.Node{
					{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 1, Length: 1},
					{Kind: "NumericLiteral", Type: &num, Start: 3, Length: 1},
				},
			}},
		}},
	}
	if fs := Check(nil, makeFacts(idxBody, &voidT)); !hasCode(fs, "sema.invalid-index") {
		t.Fatalf("未缩窄 unknown 索引访问应报 sema.invalid-index，实际 %+v", fs)
	}

	// 3. 直接算术运算 x + 1 必须报错 sema.type-mismatch
	addBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 10,
		Children: []frontend.Node{{
			Kind: "ExpressionStatement", Start: 1, Length: 5,
			Children: []frontend.Node{{
				Kind: "BinaryExpression", Op: "+", Start: 1, Length: 5,
				Children: []frontend.Node{
					{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 1, Length: 1},
					{Kind: "NumericLiteral", Type: &num, Start: 5, Length: 1},
				},
			}},
		}},
	}
	if fs := Check(nil, makeFacts(addBody, &voidT)); !hasCode(fs, "sema.type-mismatch") {
		t.Fatalf("未缩窄 unknown 算术运算应报 sema.type-mismatch，实际 %+v", fs)
	}

	// 4. 直接返回 unknown 给 number 返回类型必须报错 sema.type-mismatch
	retBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 10,
		Children: []frontend.Node{{
			Kind: "ReturnStatement", Start: 1, Length: 8,
			Children: []frontend.Node{{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 8, Length: 1}},
		}},
	}
	if fs := Check(nil, makeFacts(retBody, &num)); !hasCode(fs, "sema.type-mismatch") {
		t.Fatalf("未缩窄 unknown 返回给 number 应报 sema.type-mismatch，实际 %+v", fs)
	}

	// 5. 经 typeof x === "number" 缩窄后，返回 x 给 number 与算术运算应通过！
	narrowedBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 30,
		Children: []frontend.Node{
			{
				Kind: "IfStatement", Start: 1, Length: 20,
				Children: []frontend.Node{
					{
						Kind: "BinaryExpression", Op: "===", Start: 4, Length: 15,
						Children: []frontend.Node{
							{Kind: "TypeOfExpression", Start: 4, Length: 8, Children: []frontend.Node{{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 11, Length: 1}}},
							{Kind: "StringLiteral", Name: "number", Start: 16, Length: 8},
						},
					},
					{
						Kind: "Block", Start: 20, Length: 10,
						Children: []frontend.Node{{
							Kind: "ReturnStatement", Start: 21, Length: 9,
							Children: []frontend.Node{{
								Kind: "BinaryExpression", Op: "+", Start: 28, Length: 5,
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "x", Target: 2, Type: &unk, Start: 28, Length: 1},
									{Kind: "NumericLiteral", Type: &num, Start: 32, Length: 1},
								},
							}},
						}},
					},
				},
			},
			{
				Kind: "ReturnStatement", Start: 35, Length: 8,
				Children: []frontend.Node{{Kind: "NumericLiteral", Type: &num, Start: 42, Length: 1}},
			},
		},
	}
	if fs := Check(nil, makeFacts(narrowedBody, &num)); len(fs) != 0 {
		t.Fatalf("经 typeof 缩窄后的 unknown 使用应通过，实际 %+v", fs)
	}
}

func TestSatisfiesIndependentSemaCheck(t *testing.T) {
	num := frontend.Type{Kind: frontend.KindNumber}
	str := frontend.Type{Kind: frontend.KindString}
	unk := frontend.Type{Kind: frontend.KindUnknown}
	objTarget := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: unk},
		},
	}
	objActual := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: num},
		},
	}
	badTarget := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: str},
		},
	}

	// 正向：({ a: 1 } satisfies { a: unknown }) 保留实际类型 { a: number }，返回给 { a: number } 合法
	okSat := frontend.Node{
		Kind: "SatisfiesExpression", Start: 10, Length: 20,
		Type:       &objActual,
		TargetType: &objTarget,
		Children:   []frontend.Node{{Kind: "ObjectLiteralExpression", Start: 10, Length: 8, Type: &objActual}},
	}
	okBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 30,
		Children: []frontend.Node{{Kind: "ReturnStatement", Start: 1, Length: 25, Children: []frontend.Node{okSat}}},
	}
	okFacts := &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "sat.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "f", Start: 0, Length: 30, Result: &objActual, Body: &okBody},
		},
	}
	if fs := Check(nil, okFacts); len(fs) != 0 {
		t.Fatalf("合法 satisfies 不应报错，实际 %+v", fs)
	}

	// 负向：({ a: 1 } satisfies { a: string }) 必须报 sema.type-mismatch
	badSat := okSat
	badSat.TargetType = &badTarget
	badBody := frontend.Node{
		Kind: "Block", Start: 0, Length: 30,
		Children: []frontend.Node{{Kind: "ReturnStatement", Start: 1, Length: 25, Children: []frontend.Node{badSat}}},
	}
	badFacts := &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "sat.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "f", Start: 0, Length: 30, Result: &objActual, Body: &badBody},
		},
	}
	fs := Check(nil, badFacts)
	found := false
	for _, f := range fs {
		if f.Code == "sema.type-mismatch" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("不满足约束的 satisfies 应报 sema.type-mismatch，实际 %+v", fs)
	}
}
