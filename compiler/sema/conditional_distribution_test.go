package sema_test

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/sema"
)

// TestConditionalTypeDistributionRules 验证 TypeScript 条件类型分布边界：
// 1. 裸类型参数 `T extends U ? X : Y` 在泛型实例化时对联合与 never 分布；
// 2. 非裸类型参数（直接联合 `("a" | "b") extends "a"`、元组包裹 `[T] extends [string]`、
//    直接 `never extends string`）不进行分布。
func TestConditionalTypeDistributionRules(t *testing.T) {
	yes := frontend.StringLiteral("yes")
	no := frontend.StringLiteral("no")
	litA := frontend.StringLiteral("a")
	litB := frontend.StringLiteral("b")

	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			// type Distributed<T> = T extends string ? "yes" : "no";
			{
				Name:       "Distributed",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindConditional,
					CheckType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{Kind: frontend.KindString},
					TrueType:    &yes,
					FalseType:   &no,
				},
			},
			// type TupleWrapped<T> = [T] extends [string] ? "yes" : "no";
			{
				Name:       "TupleWrapped",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindConditional,
					CheckType:   &frontend.Type{Kind: frontend.KindTuple, Elements: []frontend.Type{{Kind: frontend.KindTypeParameter, Name: "T"}}},
					ExtendsType: &frontend.Type{Kind: frontend.KindTuple, Elements: []frontend.Type{{Kind: frontend.KindString}}},
					TrueType:    &yes,
					FalseType:   &no,
				},
			},
		},
	}
	eval := sema.NewEvaluator(facts)

	// 1. 裸类型参数分布：Distributed<"a" | 1> -> "yes" | "no"
	distRes, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Distributed",
		TypeArgs: []frontend.Type{
			{
				Kind: frontend.KindUnion,
				Members: []frontend.Type{
					litA,
					frontend.NumberLiteral("1"),
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Distributed<\"a\" | 1> 求值失败：%v", err)
	}
	if !eval.AssignableTo(&yes, distRes) || !eval.AssignableTo(&no, distRes) {
		t.Fatalf("Distributed<\"a\" | 1> 期望 \"yes\" | \"no\"，实际 %s", distRes.String())
	}

	// 2. 裸类型参数分布 never：Distributed<never> -> never
	distNever, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Distributed",
		TypeArgs: []frontend.Type{{Kind: frontend.KindNever}},
	})
	if err != nil {
		t.Fatalf("Distributed<never> 求值失败：%v", err)
	}
	if distNever.Kind != frontend.KindNever {
		t.Fatalf("Distributed<never> 期望 never，实际 %s", distNever.String())
	}

	// 3. 直接联合（非裸类型参数）不分布：("a" | "b") extends "a" ? "yes" : "no" -> "no"
	nonDist, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindConditional,
		CheckType: &frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{litA, litB},
		},
		ExtendsType: &litA,
		TrueType:    &yes,
		FalseType:   &no,
	})
	if err != nil {
		t.Fatalf("(\"a\" | \"b\") extends \"a\" 求值失败：%v", err)
	}
	if nonDist.Kind != frontend.KindString || !nonDist.IsLiteral() || nonDist.Literal != "no" {
		t.Fatalf("(\"a\" | \"b\") extends \"a\" 期望字面量 \"no\"，实际 %s", nonDist.String())
	}

	// 4. 坍缩字面量联合（LiteralValues）同样不分布
	collapsedUnion := &frontend.Type{
		Kind:          frontend.KindString,
		LiteralValues: []string{"a", "b"},
	}
	nonDistCollapsed, err := eval.Evaluate(&frontend.Type{
		Kind:        frontend.KindConditional,
		CheckType:   collapsedUnion,
		ExtendsType: &litA,
		TrueType:    &yes,
		FalseType:   &no,
	})
	if err != nil {
		t.Fatalf("坍缩字面量联合条件求值失败：%v", err)
	}
	if nonDistCollapsed.Kind != frontend.KindString || !nonDistCollapsed.IsLiteral() || nonDistCollapsed.Literal != "no" {
		t.Fatalf("坍缩字面量联合期望字面量 \"no\"，实际 %s", nonDistCollapsed.String())
	}

	// 5. 元组包裹关闭分布：TupleWrapped<"a" | 1> -> "no"
	tupleWrapped, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "TupleWrapped",
		TypeArgs: []frontend.Type{
			{
				Kind:    frontend.KindUnion,
				Members: []frontend.Type{litA, frontend.NumberLiteral("1")},
			},
		},
	})
	if err != nil {
		t.Fatalf("TupleWrapped<\"a\" | 1> 求值失败：%v", err)
	}
	if tupleWrapped.Kind != frontend.KindString || !tupleWrapped.IsLiteral() || tupleWrapped.Literal != "no" {
		t.Fatalf("TupleWrapped<\"a\" | 1> 期望字面量 \"no\"，实际 %s", tupleWrapped.String())
	}

	// 6. 直接 never（非裸类型参数）不分布：never extends string ? "yes" : "no" -> "yes"
	neverDirect, err := eval.Evaluate(&frontend.Type{
		Kind:        frontend.KindConditional,
		CheckType:   &frontend.Type{Kind: frontend.KindNever},
		ExtendsType: &frontend.Type{Kind: frontend.KindString},
		TrueType:    &yes,
		FalseType:   &no,
	})
	if err != nil {
		t.Fatalf("never extends string 求值失败：%v", err)
	}
	if neverDirect.Kind != frontend.KindString || !neverDirect.IsLiteral() || neverDirect.Literal != "yes" {
		t.Fatalf("never extends string 期望字面量 \"yes\"，实际 %s", neverDirect.String())
	}
}
