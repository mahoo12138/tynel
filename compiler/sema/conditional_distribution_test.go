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

// TestConditionalInferVarianceAndRecursionClosure 验证 S21-C 剩余条件类型维度：
// - 多 infer 变量与同名协变合并（联合）vs 同名逆变合并（交叉）；
// - 递归条件类型的正常终止与预算保护；
// - 联合与交叉类型中的条件判断。
func TestConditionalInferVarianceAndRecursionClosure(t *testing.T) {
	objA := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "a", Type: frontend.Type{Kind: frontend.KindString}}},
	}
	objB := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "b", Type: frontend.Type{Kind: frontend.KindNumber}}},
	}

	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			// type CovariantPair<T> = T extends { a: infer U; b: infer U } ? U : never;
			{
				Name:       "CovariantPair",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:      frontend.KindConditional,
					CheckType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{
						Kind: frontend.KindObject,
						Properties: []frontend.Property{
							{Name: "a", Type: frontend.Type{Kind: frontend.KindInfer, Name: "U"}},
							{Name: "b", Type: frontend.Type{Kind: frontend.KindInfer, Name: "U"}},
						},
					},
					TrueType:  &frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"},
					FalseType: &frontend.Type{Kind: frontend.KindNever},
				},
			},
			// type ContravariantPair<T> = T extends { f: (x: infer U) => void; g: (y: infer U) => void } ? U : never;
			{
				Name:       "ContravariantPair",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:      frontend.KindConditional,
					CheckType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{
						Kind: frontend.KindObject,
						Properties: []frontend.Property{
							{
								Name: "f",
								Type: frontend.Type{
									Kind:   frontend.KindFunction,
									Params: []frontend.Field{{Name: "x", Type: frontend.Type{Kind: frontend.KindInfer, Name: "U"}}},
									Result: &frontend.Type{Kind: frontend.KindVoid},
								},
							},
							{
								Name: "g",
								Type: frontend.Type{
									Kind:   frontend.KindFunction,
									Params: []frontend.Field{{Name: "y", Type: frontend.Type{Kind: frontend.KindInfer, Name: "U"}}},
									Result: &frontend.Type{Kind: frontend.KindVoid},
								},
							},
						},
					},
					TrueType:  &frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"},
					FalseType: &frontend.Type{Kind: frontend.KindNever},
				},
			},
			// type DeepUnwrap<T> = T extends Promise<infer U> ? DeepUnwrap<U> : T;
			{
				Name:       "DeepUnwrap",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:      frontend.KindConditional,
					CheckType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{
						Kind:    frontend.KindPromise,
						Element: &frontend.Type{Kind: frontend.KindInfer, Name: "U"},
					},
					TrueType: &frontend.Type{
						Kind:     frontend.KindNamed,
						Name:     "DeepUnwrap",
						TypeArgs: []frontend.Type{{Kind: frontend.KindTypeParameter, Name: "U"}},
					},
					FalseType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
				},
			},
			// type Loop<T> = T extends string ? Loop<T> : never;
			{
				Name:       "Loop",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindConditional,
					CheckType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{Kind: frontend.KindString},
					TrueType: &frontend.Type{
						Kind:     frontend.KindNamed,
						Name:     "Loop",
						TypeArgs: []frontend.Type{{Kind: frontend.KindTypeParameter, Name: "T"}},
					},
					FalseType: &frontend.Type{Kind: frontend.KindNever},
				},
			},
		},
	}
	eval := sema.NewEvaluator(facts)

	// 1. 协变重复 infer -> 联合 string | number
	covRes, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "CovariantPair",
		TypeArgs: []frontend.Type{{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "a", Type: frontend.Type{Kind: frontend.KindString}},
				{Name: "b", Type: frontend.Type{Kind: frontend.KindNumber}},
			},
		}},
	})
	if err != nil {
		t.Fatalf("CovariantPair 求值失败：%v", err)
	}
	if !eval.AssignableTo(&frontend.Type{Kind: frontend.KindString}, covRes) ||
		!eval.AssignableTo(&frontend.Type{Kind: frontend.KindNumber}, covRes) {
		t.Fatalf("CovariantPair 期望 string | number，实际 %s", covRes.String())
	}

	// 2. 逆变重复 infer -> 交叉 { a: string } & { b: number }
	contraRes, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "ContravariantPair",
		TypeArgs: []frontend.Type{{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{
					Name: "f",
					Type: frontend.Type{
						Kind:   frontend.KindFunction,
						Params: []frontend.Field{{Name: "x", Type: objA}},
						Result: &frontend.Type{Kind: frontend.KindVoid},
					},
				},
				{
					Name: "g",
					Type: frontend.Type{
						Kind:   frontend.KindFunction,
						Params: []frontend.Field{{Name: "y", Type: objB}},
						Result: &frontend.Type{Kind: frontend.KindVoid},
					},
				},
			},
		}},
	})
	if err != nil {
		t.Fatalf("ContravariantPair 求值失败：%v", err)
	}
	both := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "b", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	if !eval.AssignableTo(both, contraRes) {
		t.Fatalf("ContravariantPair 应接受 { a: string; b: number }，实际 %s", contraRes.String())
	}
	if eval.AssignableTo(&objA, contraRes) {
		t.Fatalf("ContravariantPair 应为交叉类型并拒绝仅含 a 的对象，实际 %s", contraRes.String())
	}

	// 3. 递归条件类型正常终止：DeepUnwrap<Promise<Promise<number>>> -> number
	unwrapped, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "DeepUnwrap",
		TypeArgs: []frontend.Type{{
			Kind: frontend.KindPromise,
			Element: &frontend.Type{
				Kind:    frontend.KindPromise,
				Element: &frontend.Type{Kind: frontend.KindNumber},
			},
		}},
	})
	if err != nil {
		t.Fatalf("DeepUnwrap 求值失败：%v", err)
	}
	if unwrapped.Kind != frontend.KindNumber {
		t.Fatalf("DeepUnwrap 期望 number，实际 %s", unwrapped.String())
	}

	// 4. 无限递归条件类型命中预算保护（循环或深度报错，绝不死循环）
	if _, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Loop",
		TypeArgs: []frontend.Type{{Kind: frontend.KindString}},
	}); err == nil {
		t.Fatal("无限递归条件类型 Loop<string> 应触发 EvalBudgetError")
	}
}
