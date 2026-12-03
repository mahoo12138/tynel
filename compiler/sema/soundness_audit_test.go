package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestS111NarrowingNeverExpandsImpossibleDomain(t *testing.T) {
	ev := NewEvaluator(nil)
	numT := &frontend.Type{Kind: frontend.KindNumber}
	strT := &frontend.Type{Kind: frontend.KindString}
	boolT := &frontend.Type{Kind: frontend.KindBoolean}
	strOrNum := &frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{*strT, *numT}}
	litOk := frontend.StringLiteral("ok")

	// 1. 联合与不相交目标缩窄必须返回 never，绝不能扩张为目标类型。
	if got := ev.Narrow(strOrNum, boolT); got.Kind != frontend.KindNever {
		t.Fatalf("Narrow(string|number, boolean) = %s, want never", got.String())
	}
	// 2. 单类型与不相交目标缩窄必须返回 never。
	if got := ev.Narrow(numT, strT); got.Kind != frontend.KindNever {
		t.Fatalf("Narrow(number, string) = %s, want never", got.String())
	}
	// 3. 子类型向父类型缩窄必须保持更窄的子类型，绝不反向拓宽。
	if got := ev.Narrow(&litOk, strT); !got.IsLiteral() || got.Literal != "ok" {
		t.Fatalf("Narrow(\"ok\", string) = %s, want \"ok\"", got.String())
	}
	// 4. 父类型向子类型缩窄应得到更窄的子类型。
	if got := ev.Narrow(strT, &litOk); !got.IsLiteral() || got.Literal != "ok" {
		t.Fatalf("Narrow(string, \"ok\") = %s, want \"ok\"", got.String())
	}
	// 5. never 缩窄必须保持 never。
	if got := ev.Narrow(&frontend.Type{Kind: frontend.KindNever}, strT); got.Kind != frontend.KindNever {
		t.Fatalf("Narrow(never, string) = %s, want never", got.String())
	}
}

func TestS111ZeroSilentPassthroughAudit(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	nullT := frontend.Type{Kind: frontend.KindNull}
	arrNumT := frontend.Type{Kind: frontend.KindArray, Element: &numT}
	fnNumToNum := frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "a", Type: numT}},
		Result: &numT,
	}

	t.Run("non_callable_var_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "not_callable.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclConst, Name: "x", Type: &numT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 1, Arguments: nil, Result: numT},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.not-callable") {
			t.Fatalf("expected sema.not-callable, got %+v", findings)
		}
	})

	t.Run("function_var_bad_arg_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "fn_var.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclConst, Name: "fn", Type: &fnNumToNum},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 1, Arguments: []frontend.Type{strT}, Result: numT},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("expected sema.type-mismatch for function variable call, got %+v", findings)
		}
	})

	t.Run("arithmetic_and_unary_type_mismatch_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "ops.ts",
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{
					{
						Kind: "BinaryExpression",
						Op:   "-",
						Children: []frontend.Node{
							{Kind: "StringLiteral", Type: &strT},
							{Kind: "NumericLiteral", Type: &numT},
						},
					},
					{
						Kind: "BinaryExpression",
						Op:   "+",
						Children: []frontend.Node{
							{Kind: "TrueKeyword", Type: &boolT},
							{Kind: "NumericLiteral", Type: &numT},
						},
					},
					{
						Kind: "PrefixUnaryExpression",
						Op:   "-",
						Children: []frontend.Node{
							{Kind: "StringLiteral", Type: &strT},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		count := 0
		for _, f := range findings {
			if f.Code == "sema.type-mismatch" {
				count++
			}
		}
		if count < 3 {
			t.Fatalf("expected at least 3 sema.type-mismatch findings, got %d: %+v", count, findings)
		}
	})

	t.Run("await_outside_async_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "bad_await.ts",
			Declarations: []frontend.Declaration{
				{
					ID:     1,
					Kind:   frontend.DeclFunction,
					Name:   "syncFn",
					Async:  false,
					Result: &numT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{
							{
								Kind: "ReturnStatement",
								Children: []frontend.Node{
									{Kind: "AwaitExpression", Start: 20, Type: &numT},
								},
							},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.invalid-await") {
			t.Fatalf("expected sema.invalid-await, got %+v", findings)
		}
	})

	t.Run("invalid_element_access_and_null_property_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "index_null.ts",
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{
					{
						Kind: "ElementAccessExpression",
						Children: []frontend.Node{
							{Kind: "NumericLiteral", Type: &numT},
							{Kind: "NumericLiteral", Type: &numT},
						},
					},
					{
						Kind: "ElementAccessExpression",
						Children: []frontend.Node{
							{Kind: "ArrayLiteralExpression", Type: &arrNumT},
							{Kind: "StringLiteral", Type: &strT},
						},
					},
					{
						Kind: "PropertyAccessExpression",
						Name: "foo",
						Children: []frontend.Node{
							{Kind: "NullKeyword", Type: &nullT},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.invalid-index") {
			t.Fatalf("expected sema.invalid-index, got %+v", findings)
		}
		if !hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("expected sema.type-mismatch for string array index, got %+v", findings)
		}
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property on null, got %+v", findings)
		}
	})

	t.Run("stdlib_spread_call_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "stdlib_spread.ts",
			Calls: []frontend.Call{
				{Start: 10, Callee: 0, CalleeModule: "@tynel/math", CalleeName: "sin", HasSpread: true, Arguments: []frontend.Type{numT}},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unsupported-spread") {
			t.Fatalf("expected sema.unsupported-spread, got %+v", findings)
		}
	})
}
