package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func makePetTypes() (dogType, catType, petType frontend.Type) {
	dogType = frontend.Type{
		Kind: frontend.KindObject,
		Name: "Dog",
		Properties: []frontend.Property{
			{Name: "kind", Type: frontend.StringLiteral("dog")},
			{Name: "bark", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	catType = frontend.Type{
		Kind: frontend.KindObject,
		Name: "Cat",
		Properties: []frontend.Property{
			{Name: "kind", Type: frontend.StringLiteral("cat")},
			{Name: "meow", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	petType = frontend.Type{
		Kind:    frontend.KindUnion,
		Members: []frontend.Type{dogType, catType},
	}
	return dogType, catType, petType
}

func hasFindingCode(findings []Finding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestSEMA001FlowNarrowingInvalidationMatrix(t *testing.T) {
	dogType, catType, petType := makePetTypes()

	isDogDecl := frontend.Declaration{
		ID:         1,
		Kind:       frontend.DeclFunction,
		Name:       "isDog",
		Parameters: []int{2},
		Result:     &frontend.Type{Kind: frontend.KindBoolean},
		TypePredicate: &frontend.TypePredicate{
			Kind:           "identifier",
			ParameterIndex: 0,
			Type:           &dogType,
		},
	}
	isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
	mutateDecl := frontend.Declaration{ID: 3, Kind: frontend.DeclFunction, Name: "mutate", Parameters: []int{4}, Result: &frontend.Type{Kind: frontend.KindVoid}}
	mutateParam := frontend.Declaration{ID: 4, Kind: frontend.DeclParameter, Name: "p", Type: &petType}

	isDogCond := func(petID int) frontend.Node {
		return frontend.Node{
			Kind: "CallExpression",
			Children: []frontend.Node{
				{Kind: "Identifier", Name: "isDog", Target: 1},
				{Kind: "Identifier", Name: "pet", Target: petID, Type: &petType},
			},
		}
	}

	// 1. narrowing 后赋值为 union 另一分支（Dog -> Cat）：
	//    - 赋值本身合法（declared type 仍是 Dog | Cat，不报 type-mismatch）
	//    - 随后访问 pet.bark 必须报 sema.unknown-property
	t.Run("reassign_to_other_union_branch", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "reassign_other.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 11, Kind: frontend.DeclConst, Name: "cat", Type: &catType},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						isDogCond(10),
						{
							Kind: "Block",
							Children: []frontend.Node{
								{
									Kind: "BinaryExpression",
									Op:   "=",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
										{Kind: "Identifier", Name: "cat", Target: 11, Type: &catType},
									},
								},
								{
									Kind: "PropertyAccessExpression",
									Name: "bark",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
									},
								},
							},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if hasFindingCode(findings, "sema.type-mismatch") {
			t.Fatalf("assigning Cat to pet: Dog | Cat should not fail declared-type check: %+v", findings)
		}
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property after reassigning pet to Cat, got: %+v", findings)
		}
	})

	// 2. narrowing 后赋值为同一分支实例（Dog -> Dog）：保持精确类型，访问 pet.bark 合法
	t.Run("reassign_to_same_branch", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "reassign_same.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 12, Kind: frontend.DeclConst, Name: "dog2", Type: &dogType},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						isDogCond(10),
						{
							Kind: "Block",
							Children: []frontend.Node{
								{
									Kind: "BinaryExpression",
									Op:   "=",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
										{Kind: "Identifier", Name: "dog2", Target: 12, Type: &dogType},
									},
								},
								{
									Kind: "PropertyAccessExpression",
									Name: "bark",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
									},
								},
							},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("reassigning same branch Dog should preserve Dog narrowing, got: %+v", findings)
		}
	})

	// 3. narrowing 后通过属性路径写入（pet.kind = "cat"）：失效 pet 缩窄，访问 pet.bark 应报错
	t.Run("property_path_write_invalidates_narrowing", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "prop_write.ts",
			Declarations: []frontend.Declaration{
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						{
							Kind: "BinaryExpression",
							Op:   "===",
							Children: []frontend.Node{
								{
									Kind:     "PropertyAccessExpression",
									Name:     "kind",
									Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
								},
								{Kind: "StringLiteral", Name: "dog"},
							},
						},
						{
							Kind: "Block",
							Children: []frontend.Node{
								{
									Kind: "BinaryExpression",
									Op:   "=",
									Children: []frontend.Node{
										{
											Kind:     "PropertyAccessExpression",
											Name:     "kind",
											Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
										},
										{Kind: "StringLiteral", Name: "cat"},
									},
								},
								{
									Kind:     "PropertyAccessExpression",
									Name:     "bark",
									Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
								},
							},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property after property path write, got: %+v", findings)
		}
	})

	// 4. narrowing 后将对象传入可能修改状态的函数：保守失效缩窄
	t.Run("call_side_effect_invalidates_object_narrowing", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "call_mutate.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam, mutateDecl, mutateParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						isDogCond(10),
						{
							Kind: "Block",
							Children: []frontend.Node{
								{
									Kind: "CallExpression",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "mutate", Target: 3},
										{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
									},
								},
								{
									Kind:     "PropertyAccessExpression",
									Name:     "bark",
									Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
								},
							},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property after mutate(pet), got: %+v", findings)
		}
	})

	// 5. 分支合并：if 分支赋值为 Cat、else 未赋值，合并后类型为 Dog | Cat，访问 bark 必须报错
	t.Run("branch_merge_one_path_reassigns", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "branch_merge.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 11, Kind: frontend.DeclConst, Name: "cat", Type: &catType},
				{ID: 13, Kind: frontend.DeclConst, Name: "flag", Type: &frontend.Type{Kind: frontend.KindBoolean}},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						isDogCond(10),
						{
							Kind: "Block",
							Children: []frontend.Node{
								{
									Kind: "IfStatement",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "flag", Target: 13, Type: &frontend.Type{Kind: frontend.KindBoolean}},
										{
											Kind: "Block",
											Children: []frontend.Node{{
												Kind: "BinaryExpression",
												Op:   "=",
												Children: []frontend.Node{
													{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
													{Kind: "Identifier", Name: "cat", Target: 11, Type: &catType},
												},
											}},
										},
									},
								},
								{
									Kind:     "PropertyAccessExpression",
									Name:     "bark",
									Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
								},
							},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property after branch merge with reassignment, got: %+v", findings)
		}
	})

	// 6. 循环体在迭代间重新赋值：循环前缩窄在循环体内必须失效
	t.Run("loop_reassignment_invalidates_pre_loop_narrowing", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "loop_reassign.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 11, Kind: frontend.DeclConst, Name: "cat", Type: &catType},
				{ID: 13, Kind: frontend.DeclConst, Name: "flag", Type: &frontend.Type{Kind: frontend.KindBoolean}},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						isDogCond(10),
						{
							Kind: "Block",
							Children: []frontend.Node{{
								Kind: "WhileStatement",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "flag", Target: 13, Type: &frontend.Type{Kind: frontend.KindBoolean}},
									{
										Kind: "Block",
										Children: []frontend.Node{
											{
												Kind:     "PropertyAccessExpression",
												Name:     "bark",
												Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
											},
											{
												Kind: "BinaryExpression",
												Op:   "=",
												Children: []frontend.Node{
													{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
													{Kind: "Identifier", Name: "cat", Target: 11, Type: &catType},
												},
											},
										},
									},
								},
							}},
						},
					},
				}},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("expected sema.unknown-property inside loop that reassigns pet, got: %+v", findings)
		}
	})
}
