package sema_test

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/sema"
)

// TestStage26TypeSoundnessRecursiveCoinduction 验证自递归与互递归类型在协归纳子类型算法下的健全性与终止性。
func TestStage26TypeSoundnessRecursiveCoinduction(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	nullT := frontend.Type{Kind: frontend.KindNull}

	// 自递归：type ListNode = { head: number; tail: ListNode | null }
	// 互递归：type EvenNode = { n: number; next: OddNode | null }
	//        type OddNode  = { s: string; next: EvenNode | null }
	// 伪同构（字段类型不兼容）：type BadEven = { n: string; next: OddNode | null }
	facts := &frontend.Facts{
		TypeTable: []frontend.TypeEntry{
			{
				ID: 1,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "ListNode",
					Properties: []frontend.Property{
						{Name: "head", Type: numT},
						{Name: "tail", Type: frontend.Type{
							Kind:    frontend.KindUnion,
							Members: []frontend.Type{{Kind: frontend.KindRef, Ref: 1}, nullT},
						}},
					},
				},
			},
			{
				ID: 2,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "EvenNode",
					Properties: []frontend.Property{
						{Name: "n", Type: numT},
						{Name: "next", Type: frontend.Type{
							Kind:    frontend.KindUnion,
							Members: []frontend.Type{{Kind: frontend.KindRef, Ref: 3}, nullT},
						}},
					},
				},
			},
			{
				ID: 3,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "OddNode",
					Properties: []frontend.Property{
						{Name: "s", Type: strT},
						{Name: "next", Type: frontend.Type{
							Kind:    frontend.KindUnion,
							Members: []frontend.Type{{Kind: frontend.KindRef, Ref: 2}, nullT},
						}},
					},
				},
			},
			{
				ID: 4,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "BadEven",
					Properties: []frontend.Property{
						{Name: "n", Type: strT},
						{Name: "next", Type: frontend.Type{
							Kind:    frontend.KindUnion,
							Members: []frontend.Type{{Kind: frontend.KindRef, Ref: 3}, nullT},
						}},
					},
				},
			},
		},
	}

	ev := sema.NewEvaluator(facts)
	listRef := &frontend.Type{Kind: frontend.KindRef, Ref: 1}
	evenRef := &frontend.Type{Kind: frontend.KindRef, Ref: 2}
	oddRef := &frontend.Type{Kind: frontend.KindRef, Ref: 3}
	badEvenRef := &frontend.Type{Kind: frontend.KindRef, Ref: 4}

	// 1. 自反性
	if !ev.AssignableTo(listRef, listRef) {
		t.Fatal("ListNode 必须可赋值给自身")
	}
	if !ev.AssignableTo(evenRef, evenRef) {
		t.Fatal("互递归 EvenNode 必须可赋值给自身")
	}

	// 2. 一步展开（equi-recursive unfolding）等价性
	unfoldedList := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "head", Type: numT},
			{Name: "tail", Type: frontend.Type{
				Kind:    frontend.KindUnion,
				Members: []frontend.Type{*listRef, nullT},
			}},
		},
	}
	if !ev.AssignableTo(unfoldedList, listRef) || !ev.AssignableTo(listRef, unfoldedList) {
		t.Fatal("递归类型 ListNode 与一步展开结构必须双向等价")
	}

	// 3. 互递归非兼容类型必须严格拒绝（防止协归纳假设短路误判）
	if ev.AssignableTo(evenRef, oddRef) {
		t.Fatal("EvenNode 不应可赋值给 OddNode")
	}
	if ev.AssignableTo(badEvenRef, evenRef) {
		t.Fatal("BadEven (n: string) 不应可赋值给 EvenNode (n: number)")
	}
}

// TestStage26TypeSoundnessIntersections 验证交叉类型的合并律、交换律、联合分配律与冲突检测。
func TestStage26TypeSoundnessIntersections(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	neverT := frontend.Type{Kind: frontend.KindNever}

	objA := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "a", Type: numT}},
	}
	objB := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "b", Type: strT}},
	}
	objC := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "c", Type: boolT}},
	}
	objAStr := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "a", Type: strT}},
	}

	ev := sema.NewEvaluator(nil)

	// 1. 交换律：A & B <-> B & A
	ab, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{objA, objB}})
	if err != nil {
		t.Fatalf("A & B 求值失败: %v", err)
	}
	ba, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{objB, objA}})
	if err != nil {
		t.Fatalf("B & A 求值失败: %v", err)
	}
	if !ev.AssignableTo(ab, ba) || !ev.AssignableTo(ba, ab) {
		t.Fatalf("交叉类型应满足交换律: ab=%s ba=%s", ab.String(), ba.String())
	}

	// 2. A & B 必须同时具备 a 与 b，缺任一字段都拒绝
	if ev.AssignableTo(&objA, ab) || ev.AssignableTo(&objB, ab) {
		t.Fatal("仅含单侧属性的对象不应可赋值给 A & B")
	}

	// 3. A & never 坍缩为 never
	aNever, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{objA, neverT}})
	if err == nil && aNever.Kind != frontend.KindNever {
		t.Fatalf("A & never 期望坍缩为 never，实际 %s", aNever.String())
	}

	// 4. 冲突属性交叉：{ a: number } & { a: string } 不可被 { a: number } 或 { a: string } 满足
	conflict, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{objA, objAStr}})
	if err == nil {
		if ev.AssignableTo(&objA, conflict) || ev.AssignableTo(&objAStr, conflict) {
			t.Fatalf("冲突交叉类型 {a:number}&{a:string} 绝不能接受单侧类型，实际求值=%s", conflict.String())
		}
	}

	// 5. 联合分配：(A | B) & C 允许 { a: number; c: boolean } 与 { b: string; c: boolean }，拒绝缺少 c 的对象
	unionInter, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindIntersection,
		Members: []frontend.Type{
			{Kind: frontend.KindUnion, Members: []frontend.Type{objA, objB}},
			objC,
		},
	})
	if err != nil {
		t.Fatalf("(A | B) & C 求值失败: %v", err)
	}
	ac := &frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "a", Type: numT}, {Name: "c", Type: boolT}},
	}
	bc := &frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "b", Type: strT}, {Name: "c", Type: boolT}},
	}
	if !ev.AssignableTo(ac, unionInter) || !ev.AssignableTo(bc, unionInter) {
		t.Fatalf("(A | B) & C 应同时接受 A&C 与 B&C，实际 %s", unionInter.String())
	}
	if ev.AssignableTo(&objA, unionInter) {
		t.Fatalf("(A | B) & C 不应接受缺少 c 的对象 A，实际 %s", unionInter.String())
	}
}

// TestStage26TypeSoundnessHigherOrderVariance 验证高阶函数双反转协变/逆变与 Map 键不变性。
func TestStage26TypeSoundnessHigherOrderVariance(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	litOk := frontend.StringLiteral("ok")
	voidT := frontend.Type{Kind: frontend.KindVoid}

	superObj := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "id", Type: numT}},
	}
	subObj := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "id", Type: numT},
			{Name: "tag", Type: strT},
		},
	}

	ev := sema.NewEvaluator(nil)

	// 1. 一阶函数：参数逆变、返回协变
	fnAcceptSuper := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: superObj}},
		Result: &subObj,
	}
	fnAcceptSub := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: subObj}},
		Result: &superObj,
	}
	if !ev.AssignableTo(fnAcceptSuper, fnAcceptSub) {
		t.Fatal("(Super => Sub) 必须可赋值给 (Sub => Super)")
	}
	if ev.AssignableTo(fnAcceptSub, fnAcceptSuper) {
		t.Fatal("(Sub => Super) 不得可赋值给 (Super => Sub)")
	}

	// 2. 二阶函数双反转（双重逆变 = 协变）：
	//    HSub   = (cb: (x: Sub) => void) => void
	//    HSuper = (cb: (x: Super) => void) => void
	//    因为 (Super => void) <: (Sub => void)，所以 HSub <: HSuper，反之不成立。
	cbSuper := frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: superObj}},
		Result: &voidT,
	}
	cbSub := frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: subObj}},
		Result: &voidT,
	}
	hSub := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "cb", Type: cbSub}},
		Result: &voidT,
	}
	hSuper := &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "cb", Type: cbSuper}},
		Result: &voidT,
	}
	if !ev.AssignableTo(hSub, hSuper) {
		t.Fatal("双重逆变：((Sub=>void)=>void) 必须可赋值给 ((Super=>void)=>void)")
	}
	if ev.AssignableTo(hSuper, hSub) {
		t.Fatal("双重逆变方向不可反转：((Super=>void)=>void) 不得可赋值给 ((Sub=>void)=>void)")
	}

	// 3. Map<K, V> 键不变性、值协变性
	mapLitKey := &frontend.Type{Kind: frontend.KindMap, Key: &litOk, Element: &subObj}
	mapStrKey := &frontend.Type{Kind: frontend.KindMap, Key: &strT, Element: &subObj}
	mapStrKeySuperVal := &frontend.Type{Kind: frontend.KindMap, Key: &strT, Element: &superObj}
	if ev.AssignableTo(mapLitKey, mapStrKey) || ev.AssignableTo(mapStrKey, mapLitKey) {
		t.Fatal("Map 键类型必须保持严格不变（\"ok\" 与 string 不可互相赋值）")
	}
	if !ev.AssignableTo(mapStrKey, mapStrKeySuperVal) {
		t.Fatal("Map<string, Sub> 应可协变赋值给 Map<string, Super>")
	}
	if ev.AssignableTo(mapStrKeySuperVal, mapStrKey) {
		t.Fatal("Map<string, Super> 不得逆向赋值给 Map<string, Sub>")
	}
}

// TestStage26TypeSoundnessInferAndComplexGenerics 验证条件分布 infer、映射键重映射与模板字面量展开预算。
func TestStage26TypeSoundnessInferAndComplexGenerics(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	strT := frontend.Type{Kind: frontend.KindString}
	boolT := frontend.Type{Kind: frontend.KindBoolean}

	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			// type Elem<T> = T extends (infer E)[] ? E : never;
			{
				Name:       "Elem",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindConditional,
					CheckType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{Kind: frontend.KindArray, Element: &frontend.Type{Kind: frontend.KindInfer, Name: "E"}},
					TrueType:    &frontend.Type{Kind: frontend.KindTypeParameter, Name: "E"},
					FalseType:   &frontend.Type{Kind: frontend.KindNever},
				},
			},
			// type HigherArgAndRet<F> = F extends (cb: (x: infer A) => infer R) => void ? [A, R] : never;
			{
				Name:       "HigherArgAndRet",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"F"},
				Type: &frontend.Type{
					Kind:      frontend.KindConditional,
					CheckType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "F"},
					ExtendsType: &frontend.Type{
						Kind: frontend.KindFunction,
						Params: []frontend.Field{{
							Name: "cb",
							Type: frontend.Type{
								Kind:   frontend.KindFunction,
								Params: []frontend.Field{{Name: "x", Type: frontend.Type{Kind: frontend.KindInfer, Name: "A"}}},
								Result: &frontend.Type{Kind: frontend.KindInfer, Name: "R"},
							},
						}},
						Result: &frontend.Type{Kind: frontend.KindVoid},
					},
					TrueType: &frontend.Type{
						Kind: frontend.KindTuple,
						Elements: []frontend.Type{
							{Kind: frontend.KindTypeParameter, Name: "A"},
							{Kind: frontend.KindTypeParameter, Name: "R"},
						},
					},
					FalseType: &frontend.Type{Kind: frontend.KindNever},
				},
			},
		},
	}

	ev := sema.NewEvaluator(facts)

	// 1. 联合分布 + infer：Elem<number[] | string[]> -> number | string
	elemUnion, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Elem",
		TypeArgs: []frontend.Type{{
			Kind: frontend.KindUnion,
			Members: []frontend.Type{
				{Kind: frontend.KindArray, Element: &numT},
				{Kind: frontend.KindArray, Element: &strT},
			},
		}},
	})
	if err != nil {
		t.Fatalf("Elem<number[] | string[]> 求值失败: %v", err)
	}
	if !ev.AssignableTo(&numT, elemUnion) || !ev.AssignableTo(&strT, elemUnion) || ev.AssignableTo(&boolT, elemUnion) {
		t.Fatalf("Elem<number[] | string[]> 期望 number | string，实际 %s", elemUnion.String())
	}

	// 2. 高阶回调参数与返回同时 infer：HigherArgAndRet<(cb: (x: string) => number) => void> -> [string, number]
	voidT := frontend.Type{Kind: frontend.KindVoid}
	higherRes, err := ev.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "HigherArgAndRet",
		TypeArgs: []frontend.Type{{
			Kind: frontend.KindFunction,
			Params: []frontend.Field{{
				Name: "cb",
				Type: frontend.Type{
					Kind:   frontend.KindFunction,
					Params: []frontend.Field{{Name: "x", Type: strT}},
					Result: &numT,
				},
			}},
			Result: &voidT,
		}},
	})
	if err != nil {
		t.Fatalf("HigherArgAndRet 求值失败: %v", err)
	}
	wantTuple := &frontend.Type{Kind: frontend.KindTuple, Elements: []frontend.Type{strT, numT}}
	if !ev.AssignableTo(higherRes, wantTuple) || !ev.AssignableTo(wantTuple, higherRes) {
		t.Fatalf("HigherArgAndRet 期望 [string, number]，实际 %s", higherRes.String())
	}

	// 3. 模板字面量笛卡尔展开超上限（>128）必须安全退化为 string，绝不 OOM 或超时
	fourA := frontend.Type{
		Kind: frontend.KindUnion,
		Members: []frontend.Type{
			frontend.StringLiteral("a"),
			frontend.StringLiteral("b"),
			frontend.StringLiteral("c"),
			frontend.StringLiteral("d"),
		},
	}
	// 4 * 4 * 4 * 4 = 256 > 128
	hugeTpl := &frontend.Type{
		Kind:          frontend.KindTemplateLiteral,
		TemplateTexts: []string{"", "-", "-", "-", ""},
		TemplateTypes: []frontend.Type{fourA, fourA, fourA, fourA},
	}
	tplRes, err := ev.Evaluate(hugeTpl)
	if err != nil {
		t.Fatalf("超限模板字面量应退化为 string 而非报错: %v", err)
	}
	if tplRes.Kind != frontend.KindString || tplRes.IsLiteral() || len(tplRes.LiteralValues) > 0 {
		t.Fatalf("超限模板字面量期望退化为宽 string，实际 %s", tplRes.String())
	}
}
