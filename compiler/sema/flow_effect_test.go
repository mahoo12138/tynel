package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestS112DefiniteAssignmentAnalysis(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}

	// 1. 读取未初始化的 let 变量必须报 sema.definite-assignment
	t.Run("read_uninitialized_local_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "uninit.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclLocal, Name: "x", Mutable: true, Type: &numT},
				{
					ID:     2,
					Kind:   frontend.DeclFunction,
					Name:   "f",
					Result: &numT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{
							{Kind: "VariableDeclaration", Decl: 1, Start: 10},
							{Kind: "ReturnStatement", Start: 20, Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 1, Start: 27, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment, got %+v", findings)
		}
	})

	// 2. if/else 两条分支都赋值后读取应合法通过
	t.Run("assigned_in_both_branches_allowed", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "both_branches.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "cond", Type: &boolT},
				{ID: 2, Kind: frontend.DeclLocal, Name: "x", Mutable: true, Type: &numT},
				{
					ID:         3,
					Kind:       frontend.DeclFunction,
					Name:       "f",
					Parameters: []int{1},
					Result:     &numT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{
							{Kind: "VariableDeclaration", Decl: 2, Start: 10},
							{
								Kind: "IfStatement",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "cond", Target: 1, Type: &boolT},
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected 0 findings when assigned in both branches, got %+v", findings)
		}
	})

	// 3. 仅在 if 分支赋值（无 else）后读取必须报 sema.definite-assignment
	t.Run("assigned_only_in_then_branch_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "one_branch.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "cond", Type: &boolT},
				{ID: 2, Kind: frontend.DeclLocal, Name: "x", Mutable: true, Type: &numT},
				{
					ID:         3,
					Kind:       frontend.DeclFunction,
					Name:       "f",
					Parameters: []int{1},
					Result:     &numT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{
							{Kind: "VariableDeclaration", Decl: 2, Start: 10},
							{
								Kind: "IfStatement",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "cond", Target: 1, Type: &boolT},
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Start: 40, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment when only assigned in then branch, got %+v", findings)
		}
	})
}

func TestS112EffectAnalysisAndPureCallPreservation(t *testing.T) {
	dogType, _, petType := makePetTypes()
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}

	isDogDecl := frontend.Declaration{
		ID:         1,
		Kind:       frontend.DeclFunction,
		Name:       "isDog",
		Parameters: []int{2},
		Result:     &boolT,
		TypePredicate: &frontend.TypePredicate{
			Kind:           "identifier",
			ParameterIndex: 0,
			Type:           &dogType,
		},
		Body: &frontend.Node{Kind: "Block", Children: []frontend.Node{{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "TrueKeyword", Type: &boolT}}}}},
	}
	isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}

	// 纯读取函数：不修改参数属性，不抛错，不做 I/O
	pureReadDecl := frontend.Declaration{
		ID:         3,
		Kind:       frontend.DeclFunction,
		Name:       "readPet",
		Parameters: []int{4},
		Result:     &numT,
		Body: &frontend.Node{
			Kind:     "Block",
			Children: []frontend.Node{{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "NumericLiteral", Type: &numT}}}},
		},
	}
	pureReadParam := frontend.Declaration{ID: 4, Kind: frontend.DeclParameter, Name: "p", Type: &petType}

	// 抛错函数与调用它的传递函数
	throwDecl := frontend.Declaration{
		ID:     5,
		Kind:   frontend.DeclFunction,
		Name:   "fail",
		Result: &frontend.Type{Kind: frontend.KindVoid},
		Body:   &frontend.Node{Kind: "Block", Children: []frontend.Node{{Kind: "ThrowStatement"}}},
	}
	callerDecl := frontend.Declaration{
		ID:     6,
		Kind:   frontend.DeclFunction,
		Name:   "callFail",
		Async:  true,
		Result: &frontend.Type{Kind: frontend.KindVoid},
		Body: &frontend.Node{
			Kind: "Block",
			Children: []frontend.Node{{
				Kind: "CallExpression",
				Children: []frontend.Node{
					{Kind: "Identifier", Name: "fail", Target: 5},
				},
			}},
		},
	}

	facts := &frontend.Facts{
		File: "effects.ts",
		Declarations: []frontend.Declaration{
			isDogDecl, isDogParam,
			pureReadDecl, pureReadParam,
			throwDecl, callerDecl,
			{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
		},
		Module: &frontend.Node{
			Kind: "Block",
			Children: []frontend.Node{{
				Kind: "IfStatement",
				Children: []frontend.Node{
					{
						Kind: "CallExpression",
						Children: []frontend.Node{
							{Kind: "Identifier", Name: "isDog", Target: 1},
							{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
						},
					},
					{
						Kind: "Block",
						Children: []frontend.Node{
							// 调用纯函数 readPet(pet) 不应破坏 Dog 缩窄
							{
								Kind: "CallExpression",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "readPet", Target: 3},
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

	effects := AnalyzeEffects(facts)
	if !effects[3].IsPure() {
		t.Fatalf("readPet should be pure, got %s", effects[3].String())
	}
	if !effects[5].Has(EffectThrow) {
		t.Fatalf("fail should have EffectThrow, got %s", effects[5].String())
	}
	if !effects[6].Has(EffectThrow) || !effects[6].Has(EffectAsync) {
		t.Fatalf("callFail should transitively have EffectThrow|EffectAsync, got %s", effects[6].String())
	}

	findings := Check(nil, facts)
	if len(findings) != 0 {
		t.Fatalf("pure call readPet(pet) should preserve Dog narrowing, got %+v", findings)
	}
}
