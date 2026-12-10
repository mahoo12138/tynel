package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// TestSemaAlgebraicSubtypingProperties 验证 Stage 26.4 SEMA 类型系统的核心代数性质与负例：
// 1. 自反性 (Reflexivity): T <: T
// 2. 传递性 (Transitivity): A <: B && B <: C => A <: C
// 3. 函数型变 (Variance): 参数逆变、返回值协变 + 负例
// 4. 联合/交叉分配律与吸收律 + 负例
// 5. 递归类型结构等价与失配负例
func TestSemaAlgebraicSubtypingProperties(t *testing.T) {
	ev := NewEvaluator(nil)

	tNever := frontend.Type{Kind: frontend.KindNever}
	tNum := frontend.Type{Kind: frontend.KindNumber}
	tStr := frontend.Type{Kind: frontend.KindString}
	tBool := frontend.Type{Kind: frontend.KindBoolean}
	tUnknown := frontend.Type{Kind: frontend.KindUnknown}
	tLit1 := frontend.NumberLiteral("1")
	tLitA := frontend.StringLiteral("a")

	tNumOrStr := frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{tNum, tStr}}
	tObjA := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "a", Type: tNum}},
	}
	tObjB := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "b", Type: tStr}},
	}
	tObjC := frontend.Type{
		Kind:       frontend.KindObject,
		Properties: []frontend.Property{{Name: "c", Type: tBool}},
	}
	tObjAB := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: tNum},
			{Name: "b", Type: tStr},
		},
	}
	tObjABC := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "a", Type: tNum},
			{Name: "b", Type: tStr},
			{Name: "c", Type: tBool},
		},
	}
	tEmptyObj := frontend.Type{Kind: frontend.KindObject}

	// 1. 自反性
	reflexiveSamples := []frontend.Type{
		tNever, tNum, tStr, tBool, tUnknown, tLit1, tLitA,
		tNumOrStr, tObjA, tObjAB, tEmptyObj,
		{Kind: frontend.KindArray, Element: &tNum},
		{Kind: frontend.KindTuple, Elements: []frontend.Type{tNum, tStr}},
		{Kind: frontend.KindFunction, Params: []frontend.Field{{Name: "x", Type: tNum}}, Result: &tStr},
	}
	for _, tp := range reflexiveSamples {
		tp := tp
		if !ev.AssignableTo(&tp, &tp) {
			t.Fatalf("自反性破坏: %s <: %s 应为 true", tp.String(), tp.String())
		}
	}

	// 2. 传递性链
	chains := [][]frontend.Type{
		{tNever, tLit1, tNum, tNumOrStr, tUnknown},
		{tNever, tObjABC, tObjAB, tObjA, tEmptyObj, tUnknown},
	}
	for _, chain := range chains {
		for i := 0; i < len(chain); i++ {
			for j := i; j < len(chain); j++ {
				if !ev.AssignableTo(&chain[i], &chain[j]) {
					t.Fatalf("传递性破坏: %s <: %s 应为 true", chain[i].String(), chain[j].String())
				}
			}
			for j := 0; j < i; j++ {
				if ev.AssignableTo(&chain[i], &chain[j]) {
					t.Fatalf("严格偏序负例失败: %s <: %s 应为 false", chain[i].String(), chain[j].String())
				}
			}
		}
	}

	// 3. 函数型变：参数逆变、返回值协变 + 负例
	fnWideParam := frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: tNumOrStr}},
		Result: &tLit1,
	}
	fnNarrowParam := frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "x", Type: tNum}},
		Result: &tNum,
	}
	if !ev.AssignableTo(&fnWideParam, &fnNarrowParam) {
		t.Fatalf("函数型变失败: (number|string)=>1 <: (number)=>number 应为 true")
	}
	if ev.AssignableTo(&fnNarrowParam, &fnWideParam) {
		t.Fatalf("函数型变负例失败: (number)=>number <: (number|string)=>1 应为 false")
	}

	// 4. 联合/交叉分配律与吸收律 + 负例
	lhs := frontend.Type{
		Kind: frontend.KindIntersection,
		Members: []frontend.Type{
			{Kind: frontend.KindUnion, Members: []frontend.Type{tObjA, tObjB}},
			tObjC,
		},
	}
	rhs := frontend.Type{
		Kind: frontend.KindUnion,
		Members: []frontend.Type{
			{Kind: frontend.KindIntersection, Members: []frontend.Type{tObjA, tObjC}},
			{Kind: frontend.KindIntersection, Members: []frontend.Type{tObjB, tObjC}},
		},
	}
	lhsNorm, err := ev.Evaluate(&lhs)
	if err != nil {
		t.Fatalf("Evaluate(lhs) 失败: %v", err)
	}
	rhsNorm, err := ev.Evaluate(&rhs)
	if err != nil {
		t.Fatalf("Evaluate(rhs) 失败: %v", err)
	}
	if !ev.AssignableTo(lhsNorm, rhsNorm) || !ev.AssignableTo(rhsNorm, lhsNorm) {
		t.Fatalf("分配律等价性失败: lhs=%s rhs=%s", lhsNorm.String(), rhsNorm.String())
	}

	interAB := frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{tObjA, tObjB}}
	if !ev.AssignableTo(&interAB, &tObjA) || !ev.AssignableTo(&interAB, &tObjB) {
		t.Fatalf("交叉投影律失败: A & B <: A 且 A & B <: B")
	}
	if ev.AssignableTo(&tObjA, &interAB) {
		t.Fatalf("交叉负例失败: A <: A & B 应为 false")
	}
	if ev.AssignableTo(&tNumOrStr, &tNum) {
		t.Fatalf("联合负例失败: (number | string) <: number 应为 false")
	}

	// 5. 递归类型结构等价与负例
	nodeABody := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "val", Type: tNum},
			{Name: "next", Optional: true, Type: frontend.Type{Kind: frontend.KindNamed, Name: "NodeA"}},
		},
	}
	nodeBBody := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "val", Type: tNum},
			{Name: "next", Optional: true, Type: frontend.Type{Kind: frontend.KindNamed, Name: "NodeB"}},
		},
	}
	nodeStrBody := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "val", Type: tStr},
			{Name: "next", Optional: true, Type: frontend.Type{Kind: frontend.KindNamed, Name: "NodeStr"}},
		},
	}
	recFacts := &frontend.Facts{
		Aliases: []frontend.Alias{
			{Name: "NodeA", Kind: frontend.KindObject, Type: &nodeABody},
			{Name: "NodeB", Kind: frontend.KindObject, Type: &nodeBBody},
			{Name: "NodeStr", Kind: frontend.KindObject, Type: &nodeStrBody},
		},
	}
	recEv := NewEvaluator(recFacts)
	nodeA := frontend.Type{Kind: frontend.KindNamed, Name: "NodeA"}
	nodeB := frontend.Type{Kind: frontend.KindNamed, Name: "NodeB"}
	nodeStr := frontend.Type{Kind: frontend.KindNamed, Name: "NodeStr"}
	if !recEv.AssignableTo(&nodeA, &nodeB) || !recEv.AssignableTo(&nodeB, &nodeA) {
		t.Fatalf("递归类型结构等价性失败: NodeA <-> NodeB")
	}
	if recEv.AssignableTo(&nodeA, &nodeStr) || recEv.AssignableTo(&nodeStr, &nodeA) {
		t.Fatalf("递归类型负例失败: NodeA(number) 与 NodeStr(string) 不应互相兼容")
	}
}
