package frontend

import "testing"

func TestFactsTypeTableValidateAndCoinductiveSameType(t *testing.T) {
	// 两个不同 Ref ID 但结构同构的递归链表节点（模拟多模块合并后的 TypeTable）。
	f := &Facts{
		SchemaVersion: 1,
		Session:       "s1",
		File:          "test.ts",
		TypeTable: []TypeEntry{
			{
				ID: 1,
				Type: Type{
					Kind: KindObject,
					Name: "ListNodeA",
					Properties: []Property{
						{Name: "value", Type: Type{Kind: KindNumber}},
						{Name: "next", Optional: true, Type: Type{
							Kind: KindUnion,
							Members: []Type{
								{Kind: KindRef, Ref: 1, Name: "ListNodeA"},
								{Kind: KindUndefined},
							},
						}},
					},
				},
			},
			{
				ID: 2,
				Type: Type{
					Kind: KindObject,
					Name: "ListNodeB",
					Properties: []Property{
						{Name: "next", Optional: true, Type: Type{
							Kind: KindUnion,
							Members: []Type{
								{Kind: KindUndefined},
								{Kind: KindRef, Ref: 2, Name: "ListNodeB"},
							},
						}},
						{Name: "value", Type: Type{Kind: KindNumber}},
					},
				},
			},
			{
				ID: 3,
				Type: Type{
					Kind: KindObject,
					Name: "TreeNode",
					Properties: []Property{
						{Name: "value", Type: Type{Kind: KindTypeParameter, Name: "T"}},
						{Name: "left", Optional: true, Type: Type{
							Kind: KindUnion,
							Members: []Type{
								{Kind: KindRef, Ref: 3, Name: "TreeNode"},
								{Kind: KindUndefined},
							},
						}},
					},
				},
			},
			{
				ID: 4,
				Type: Type{
					Kind: KindObject,
					Name: "TreeNode",
					Properties: []Property{
						{Name: "value", Type: Type{Kind: KindNumber}},
						{Name: "left", Optional: true, Type: Type{
							Kind: KindUnion,
							Members: []Type{
								{Kind: KindRef, Ref: 4, Name: "TreeNode"},
								{Kind: KindUndefined},
							},
						}},
					},
				},
			},
		},
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	ref1 := &Type{Kind: KindRef, Ref: 1}
	ref2 := &Type{Kind: KindRef, Ref: 2}
	if !f.SameType(ref1, ref2) {
		t.Fatalf("expected isomorphic recursive types ref1 and ref2 to be equal")
	}

	refGeneric := &Type{Kind: KindRef, Ref: 3}
	refConcrete := &Type{Kind: KindRef, Ref: 4}
	if !f.ContainsTypeParameter(refGeneric) {
		t.Fatalf("expected TreeNode<T> to contain type parameter")
	}
	if f.ContainsTypeParameter(refConcrete) {
		t.Fatalf("expected TreeNode<number> not to contain type parameter")
	}
	subst, ok := f.InferTypeParams([]Type{*refGeneric}, []Type{*refConcrete})
	if !ok {
		t.Fatalf("InferTypeParams failed on recursive TreeNode<T>")
	}
	if bound, ok := subst["T"]; !ok || bound.Kind != KindNumber {
		t.Fatalf("expected T=number, got %+v", bound)
	}
	if !f.SameTypeSubst(refConcrete, nil, refGeneric, subst) {
		t.Fatalf("expected SameTypeSubst(TreeNode<number>, TreeNode<T>[T=number]) to be true")
	}
}

func TestFactsValidateRejectsDanglingRef(t *testing.T) {
	f := &Facts{
		SchemaVersion: 1,
		Session:       "s1",
		File:          "test.ts",
		Aliases: []Alias{
			{
				Name:   "Broken",
				Start:  0,
				Length: 10,
				Kind:   KindObject,
				Type:   &Type{Kind: KindRef, Ref: 99},
			},
		},
	}
	if err := f.Validate(); err == nil {
		t.Fatalf("expected Validate to reject dangling Type.Ref")
	}
}
