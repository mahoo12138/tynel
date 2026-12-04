package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestSEMA003GenericCallCheckingAndControlledDiagnostics(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	tpT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}

	// 1. 合法泛型调用：identity<T>(x: T): T 与 first<T>(xs: T[]): T
	t.Run("valid_generic_calls_pass", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "generic_ok.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "x", Type: &tpT},
				{ID: 2, Kind: frontend.DeclFunction, Name: "id", Parameters: []int{1}, Result: &tpT},
				{ID: 3, Kind: frontend.DeclParameter, Name: "xs", Type: &frontend.Type{Kind: frontend.KindArray, Element: &tpT}},
				{ID: 4, Kind: frontend.DeclFunction, Name: "first", Parameters: []int{3}, Result: &tpT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 2, Arguments: []frontend.Type{numT}, Result: numT},
				{Start: 20, Callee: 4, Arguments: []frontend.Type{{Kind: frontend.KindArray, Element: &strT}}, Result: strT},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected no findings for valid generic calls, got: %+v", findings)
		}
	})

	// 2. 泛型参数不统一 / 实参类型冲突（pair<T>(a: T, b: T) 传入 (number, string)）必须报 sema.type-mismatch
	t.Run("mismatched_generic_arguments_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "generic_mismatch.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "a", Type: &tpT},
				{ID: 2, Kind: frontend.DeclParameter, Name: "b", Type: &tpT},
				{ID: 3, Kind: frontend.DeclFunction, Name: "pair", Parameters: []int{1, 2}, Result: &tpT},
			},
			Calls: []frontend.Call{
				{Start: 15, Callee: 3, Arguments: []frontend.Type{numT, strT}, Result: numT},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("expected sema.type-mismatch for pair(number, string), got: %+v", findings)
		}
	})

	// 3. 泛型约束检查（T extends { id: number }）传入 { name: string } 必须报 sema.generic-constraint
	t.Run("generic_constraint_violation_rejected", func(t *testing.T) {
		constraintObj := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "id", Type: numT},
			},
		}
		constrainedT := frontend.Type{
			Kind:       frontend.KindTypeParameter,
			Name:       "T",
			Constraint: &constraintObj,
		}
		badArg := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "name", Type: strT},
			},
		}
		facts := &frontend.Facts{
			File: "generic_constraint.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "item", Type: &constrainedT},
				{ID: 2, Kind: frontend.DeclFunction, Name: "getId", Parameters: []int{1}, Result: &numT},
			},
			Calls: []frontend.Call{
				{Start: 25, Callee: 2, Arguments: []frontend.Type{badArg}, Result: numT},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.generic-constraint") {
			t.Fatalf("expected sema.generic-constraint, got: %+v", findings)
		}
	})

	// 4. 暂不支持的泛型场景（spread 参数或无法推断的仅返回值类型参数）不得静默跳过，必须报 sema.unsupported-generic
	t.Run("unsupported_generic_patterns_not_silently_skipped", func(t *testing.T) {
		tpU := frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"}
		facts := &frontend.Facts{
			File: "generic_unsupported.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "x", Type: &tpT},
				{ID: 2, Kind: frontend.DeclFunction, Name: "spreadFn", Parameters: []int{1}, Result: &tpT},
				{ID: 3, Kind: frontend.DeclParameter, Name: "flag", Type: &boolT},
				{ID: 4, Kind: frontend.DeclFunction, Name: "retOnly", Parameters: []int{3}, Result: &tpU},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 2, HasSpread: true, Arguments: []frontend.Type{numT}, Result: numT},
				{Start: 20, Callee: 4, Arguments: []frontend.Type{boolT}, Result: frontend.Type{Kind: frontend.KindAny}},
			},
		}
		findings := Check(nil, facts)
		count := 0
		for _, f := range findings {
			if f.Code == "sema.unsupported-generic" {
				count++
			}
		}
		if count != 2 {
			t.Fatalf("expected 2 sema.unsupported-generic diagnostics, got %d: %+v", count, findings)
		}
	})

	// 5. 泛型调用字面量拓宽：pair<T>(a: T, b: T) 传入 (3, 4) 时应将字面量 3 拓宽为 number
	t.Run("generic_literal_widening_and_constraint_preservation", func(t *testing.T) {
		lit3 := frontend.NumberLiteral("3")
		lit4 := frontend.NumberLiteral("4")
		litA := frontend.StringLiteral("a")
		litB := frontend.StringLiteral("b")
		litC := frontend.StringLiteral("c")
		litUnion := frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{litA, litB}}
		constrainedLitT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "K", Constraint: &litUnion}

		facts := &frontend.Facts{
			File: "generic_widen.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "a", Type: &tpT},
				{ID: 2, Kind: frontend.DeclParameter, Name: "b", Type: &tpT},
				{ID: 3, Kind: frontend.DeclFunction, Name: "pair", Parameters: []int{1, 2}, Result: &tpT},
				{ID: 4, Kind: frontend.DeclParameter, Name: "k", Type: &constrainedLitT},
				{ID: 5, Kind: frontend.DeclFunction, Name: "pickKey", Parameters: []int{4}, Result: &constrainedLitT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 3, Arguments: []frontend.Type{lit3, lit4}, Result: numT},
				{Start: 20, Callee: 5, Arguments: []frontend.Type{litA}, Result: litA},
				{Start: 30, Callee: 5, Arguments: []frontend.Type{litC}, Result: litC},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 1 || findings[0].Code != "sema.generic-constraint" {
			t.Fatalf("expected exactly 1 sema.generic-constraint for pickKey(\"c\"), got: %+v", findings)
		}
	})

	// 6. 递归泛型接口（KindRef 指向 TreeNode<T>）在 AssignableToWithSubst 下协归纳判定
	t.Run("recursive_generic_ref_coinductive_assignable", func(t *testing.T) {
		refGenericTree := frontend.Type{Kind: frontend.KindRef, Ref: 1}
		refNumTree := frontend.Type{Kind: frontend.KindRef, Ref: 2}
		genericTreeDef := frontend.Type{
			Kind: frontend.KindObject,
			Name: "TreeNode",
			Properties: []frontend.Property{
				{Name: "value", Type: tpT},
				{Name: "left", Optional: true, Type: refGenericTree},
			},
		}
		numTreeDef := frontend.Type{
			Kind: frontend.KindObject,
			Name: "TreeNode",
			Properties: []frontend.Property{
				{Name: "value", Type: numT},
				{Name: "left", Optional: true, Type: refNumTree},
			},
		}
		facts := &frontend.Facts{
			File: "generic_tree.ts",
			TypeTable: []frontend.TypeEntry{
				{ID: 1, Type: genericTreeDef},
				{ID: 2, Type: numTreeDef},
			},
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "node", Type: &refGenericTree},
				{ID: 2, Kind: frontend.DeclFunction, Name: "rootVal", Parameters: []int{1}, Result: &tpT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 2, Arguments: []frontend.Type{refNumTree}, Result: numT},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected recursive generic TreeNode<number> to match TreeNode<T>, got: %+v", findings)
		}
	})

	// 7. S17.5 高阶回调省略尾部未使用参数：mapItems<T, U>(xs: T[], fn: (x: T, idx: number) => U): U[]
	t.Run("contextual_callback_omitting_trailing_param", func(t *testing.T) {
		tpU := frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"}
		fnParam := frontend.Type{
			Kind: frontend.KindFunction,
			Params: []frontend.Field{
				{Name: "item", Type: tpT},
				{Name: "index", Type: numT},
			},
			Result: &tpU,
		}
		shortCallback := frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "x", Type: numT}},
			Result: &strT,
		}
		facts := &frontend.Facts{
			File: "generic_callback.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "xs", Type: &frontend.Type{Kind: frontend.KindArray, Element: &tpT}},
				{ID: 2, Kind: frontend.DeclParameter, Name: "fn", Type: &fnParam},
				{ID: 3, Kind: frontend.DeclFunction, Name: "mapItems", Parameters: []int{1, 2}, Result: &frontend.Type{Kind: frontend.KindArray, Element: &tpU}},
			},
			Calls: []frontend.Call{
				{
					Start:  10,
					Callee: 3,
					Arguments: []frontend.Type{
						{Kind: frontend.KindArray, Element: &numT},
						shortCallback,
					},
					Result: frontend.Type{Kind: frontend.KindArray, Element: &strT},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected callback omitting trailing param to pass, got: %+v", findings)
		}
	})

	// 8. S17.5 可空联合拆包（T | undefined）与多点最佳公共类型（BCT）合并
	t.Run("nullable_union_unwrap_and_bct_merge", func(t *testing.T) {
		optT := frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{tpT, {Kind: frontend.KindUndefined}},
		}
		baseObj := frontend.Type{
			Kind:       frontend.KindObject,
			Properties: []frontend.Property{{Name: "id", Type: numT}},
		}
		subObj := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "id", Type: numT},
				{Name: "name", Type: strT},
			},
		}
		numOrStr := frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{numT, strT},
		}
		facts := &frontend.Facts{
			File: "generic_bct.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "v", Type: &optT},
				{ID: 2, Kind: frontend.DeclParameter, Name: "fallback", Type: &tpT},
				{ID: 3, Kind: frontend.DeclFunction, Name: "unwrapOr", Parameters: []int{1, 2}, Result: &tpT},
				{ID: 4, Kind: frontend.DeclParameter, Name: "a", Type: &tpT},
				{ID: 5, Kind: frontend.DeclParameter, Name: "b", Type: &tpT},
				{ID: 6, Kind: frontend.DeclFunction, Name: "choose", Parameters: []int{4, 5}, Result: &tpT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 3, Arguments: []frontend.Type{numT, numT}, Result: numT},
				{Start: 20, Callee: 3, Arguments: []frontend.Type{{Kind: frontend.KindUndefined}, numT}, Result: numT},
				{Start: 30, Callee: 6, Arguments: []frontend.Type{subObj, baseObj}, Result: baseObj},
				{Start: 40, Callee: 6, Arguments: []frontend.Type{numT, strT}, Result: numOrStr},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected nullable unwrap and BCT merge calls to pass, got: %+v", findings)
		}
	})

	// 9. S17.5 可选对象属性省略与交叉约束模式（T & { id: number }）
	t.Run("optional_object_prop_and_intersection_pattern", func(t *testing.T) {
		boxParam := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "value", Type: tpT},
				{Name: "tag", Optional: true, Type: strT},
			},
		}
		interParam := frontend.Type{
			Kind: frontend.KindIntersection,
			Members: []frontend.Type{
				tpT,
				{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "id", Type: numT}}},
			},
		}
		validObj := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "id", Type: numT},
				{Name: "name", Type: strT},
			},
		}
		badObj := frontend.Type{
			Kind:       frontend.KindObject,
			Properties: []frontend.Property{{Name: "name", Type: strT}},
		}
		facts := &frontend.Facts{
			File: "generic_inter.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "b", Type: &boxParam},
				{ID: 2, Kind: frontend.DeclFunction, Name: "readBox", Parameters: []int{1}, Result: &tpT},
				{ID: 3, Kind: frontend.DeclParameter, Name: "x", Type: &interParam},
				{ID: 4, Kind: frontend.DeclFunction, Name: "withId", Parameters: []int{3}, Result: &tpT},
			},
			Calls: []frontend.Call{
				{Start: 10, Callee: 2, Arguments: []frontend.Type{{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "value", Type: numT}}}}, Result: numT},
				{Start: 20, Callee: 4, Arguments: []frontend.Type{validObj}, Result: validObj},
				{Start: 30, Callee: 4, Arguments: []frontend.Type{badObj}, Result: badObj},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 1 || findings[0].Code != "sema.type-mismatch" {
			t.Fatalf("expected exactly 1 sema.type-mismatch for badObj in withId, got: %+v", findings)
		}
	})
}
