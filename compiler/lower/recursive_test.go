package lower

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestTypeTableLowersRecursiveAndGenericRecursiveTypes(t *testing.T) {
	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s1",
		File:          "test.ts",
		TypeTable: []frontend.TypeEntry{
			{
				ID: 1,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "ListNode",
					Properties: []frontend.Property{
						{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
						{Name: "next", Optional: true, Type: frontend.Type{
							Kind: frontend.KindUnion,
							Members: []frontend.Type{
								{Kind: frontend.KindRef, Ref: 1, Name: "ListNode"},
								{Kind: frontend.KindUndefined},
							},
						}},
					},
				},
			},
			{
				ID: 2,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "ListNodeCopy",
					Properties: []frontend.Property{
						{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
						{Name: "next", Optional: true, Type: frontend.Type{
							Kind: frontend.KindUnion,
							Members: []frontend.Type{
								{Kind: frontend.KindUndefined},
								{Kind: frontend.KindRef, Ref: 2, Name: "ListNodeCopy"},
							},
						}},
					},
				},
			},
			{
				ID: 3,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "TreeNode",
					Properties: []frontend.Property{
						{Name: "value", Type: frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}},
						{Name: "left", Optional: true, Type: frontend.Type{
							Kind: frontend.KindUnion,
							Members: []frontend.Type{
								{Kind: frontend.KindRef, Ref: 3, Name: "TreeNode"},
								{Kind: frontend.KindUndefined},
							},
						}},
					},
				},
			},
		},
	}

	tt := newTypeTable(facts)
	id1, err := tt.id(&frontend.Type{Kind: frontend.KindRef, Ref: 1})
	if err != nil {
		t.Fatalf("id(ref 1) failed: %v", err)
	}
	id2, err := tt.id(&frontend.Type{Kind: frontend.KindRef, Ref: 2})
	if err != nil {
		t.Fatalf("id(ref 2) failed: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("expected isomorphic recursive types to deduplicate to same NIR ID, got %d vs %d", id1, id2)
	}

	// 单态化泛型递归接口 TreeNode<number> 与 TreeNode<string> 应得到不同 NIR ID。
	tt.subst = map[string]frontend.Type{"T": {Kind: frontend.KindNumber}}
	treeNumID, err := tt.id(&frontend.Type{Kind: frontend.KindRef, Ref: 3})
	if err != nil {
		t.Fatalf("id(TreeNode<number>) failed: %v", err)
	}
	tt.subst = map[string]frontend.Type{"T": {Kind: frontend.KindString}}
	treeStrID, err := tt.id(&frontend.Type{Kind: frontend.KindRef, Ref: 3})
	if err != nil {
		t.Fatalf("id(TreeNode<string>) failed: %v", err)
	}
	tt.subst = nil
	if treeNumID == treeStrID {
		t.Fatalf("expected TreeNode<number> and TreeNode<string> to have distinct NIR IDs, both %d", treeNumID)
	}

	// 验证产出的带环 NIR 类型表能通过 nir.Verify。
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types:         tt.defs,
		Entry:         "main",
		Functions: []nir.Function{
			{Name: "main", Result: nir.TypeVoid, Body: []nir.Stmt{{Op: nir.OpReturn}}},
		},
	}
	if err := nir.Verify(mod); err != nil {
		t.Fatalf("nir.Verify rejected cyclic type table: %v", err)
	}
}

func TestTypeTableDeduplicatesInlineAndRefObject(t *testing.T) {
	inlineObj := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Signal",
		Properties: []frontend.Property{
			{Name: "id", Type: frontend.Type{Kind: frontend.KindNumber}},
			{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s2",
		File:          "test.ts",
		TypeTable: []frontend.TypeEntry{
			{ID: 1, Type: inlineObj},
		},
	}

	tt := newTypeTable(facts)
	inlineID, err := tt.id(&inlineObj)
	if err != nil {
		t.Fatalf("id(inlineObj) failed: %v", err)
	}
	refID, err := tt.id(&frontend.Type{Kind: frontend.KindRef, Ref: 1, Name: "Signal"})
	if err != nil {
		t.Fatalf("id(ref 1) failed: %v", err)
	}
	if inlineID != refID {
		t.Fatalf("expected inline object and TypeTable ref with identical layout to share NIR ID, got %d vs %d", inlineID, refID)
	}
	if len(tt.defs) != 1 {
		t.Fatalf("expected collapsed duplicate TypeDef to be removed, got %d defs", len(tt.defs))
	}
}
