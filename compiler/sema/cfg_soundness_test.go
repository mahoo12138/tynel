package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestCFGSoundnessTryCatchFinally(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	dogType, catType, petType := makePetTypes()

	// 1. try 内赋值不能在 catch 内被当作必然已赋值（try 可能在赋值前抛错）
	t.Run("try_assign_not_visible_in_catch", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "try_catch_uninit.ts",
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
							{
								Kind: "TryStatement",
								Children: []frontend.Node{
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 1, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
									{
										Kind: "CatchClause",
										Children: []frontend.Node{{
											Kind: "Block",
											Children: []frontend.Node{{
												Kind: "ReturnStatement",
												Children: []frontend.Node{
													{Kind: "Identifier", Name: "x", Target: 1, Start: 50, Type: &numT},
												},
											}},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "NumericLiteral", Type: &numT}}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment in catch block, got %+v", findings)
		}
	})

	// 2. try 与 catch 两条路径都赋值后，try/catch 之后读取应合法
	t.Run("try_and_catch_both_assign_allowed", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "try_catch_both.ts",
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
							{
								Kind: "TryStatement",
								Children: []frontend.Node{
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 1, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
									{
										Kind: "CatchClause",
										Children: []frontend.Node{{
											Kind: "Block",
											Children: []frontend.Node{{
												Kind: "BinaryExpression",
												Op:   "=",
												Children: []frontend.Node{
													{Kind: "Identifier", Name: "x", Target: 1, Type: &numT},
													{Kind: "NumericLiteral", Type: &numT},
												},
											}},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 1, Start: 80, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected 0 findings when both try and catch assign x, got %+v", findings)
		}
	})

	// 3. 仅 try 赋值、catch 未赋值且不终止，try/catch 后读取必须报 sema.definite-assignment
	t.Run("try_only_assign_rejected_after_try_catch", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "try_only.ts",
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
							{
								Kind: "TryStatement",
								Children: []frontend.Node{
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 1, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
									{
										Kind:     "CatchClause",
										Children: []frontend.Node{{Kind: "Block"}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 1, Start: 80, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment after try-only assign, got %+v", findings)
		}
	})

	// 4. try 前缩窄为 Dog、try 内改写为 Cat，catch 中读取 pet.bark 必须报 sema.unknown-property
	t.Run("try_mutation_invalidates_narrowing_in_catch", func(t *testing.T) {
		isDogDecl := frontend.Declaration{
			ID: 1, Kind: frontend.DeclFunction, Name: "isDog", Parameters: []int{2},
			Result:        &frontend.Type{Kind: frontend.KindBoolean},
			TypePredicate: &frontend.TypePredicate{Kind: "identifier", ParameterIndex: 0, Type: &dogType},
		}
		isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
		facts := &frontend.Facts{
			File: "try_mutate_narrow.ts",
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
						{
							Kind: "CallExpression",
							Children: []frontend.Node{
								{Kind: "Identifier", Name: "isDog", Target: 1},
								{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
							},
						},
						{
							Kind: "Block",
							Children: []frontend.Node{{
								Kind: "TryStatement",
								Children: []frontend.Node{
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
									{
										Kind: "CatchClause",
										Children: []frontend.Node{{
											Kind: "Block",
											Children: []frontend.Node{{
												Kind:     "PropertyAccessExpression",
												Name:     "bark",
												Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
											}},
										}},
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
			t.Fatalf("expected sema.unknown-property in catch after try mutated pet, got %+v", findings)
		}
	})

	// 5. finally 内必然赋值后，try/catch/finally 之后读取应合法
	t.Run("finally_assign_satisfies_definite_assignment", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "finally_assign.ts",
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
							{
								Kind: "TryStatement",
								Children: []frontend.Node{
									{Kind: "Block"},
									{Kind: "CatchClause", Children: []frontend.Node{{Kind: "Block"}}},
									{
										Kind: "Block",
										Children: []frontend.Node{{
											Kind: "BinaryExpression",
											Op:   "=",
											Children: []frontend.Node{
												{Kind: "Identifier", Name: "x", Target: 1, Type: &numT},
												{Kind: "NumericLiteral", Type: &numT},
											},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 1, Start: 90, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected 0 findings when finally assigns x, got %+v", findings)
		}
	})
}

func TestCFGSoundnessUnreachableCodeIsolation(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	dogType, catType, petType := makePetTypes()

	// 1. return 后的不可达赋值不能把变量标记为已赋值
	t.Run("unreachable_assign_after_return_isolated", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "dead_assign.ts",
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
										Children: []frontend.Node{
											{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "NumericLiteral", Type: &numT}}},
											// 不可达赋值
											{
												Kind: "BinaryExpression",
												Op:   "=",
												Children: []frontend.Node{
													{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
													{Kind: "NumericLiteral", Type: &numT},
												},
											},
										},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Start: 70, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment because dead assign must not leak, got %+v", findings)
		}
	})

	// 2. throw 后的不可达重赋值不得破坏可达路径上的缩窄状态
	t.Run("unreachable_mutation_after_throw_preserves_live_narrowing", func(t *testing.T) {
		isDogDecl := frontend.Declaration{
			ID: 1, Kind: frontend.DeclFunction, Name: "isDog", Parameters: []int{2},
			Result:        &boolT,
			TypePredicate: &frontend.TypePredicate{Kind: "identifier", ParameterIndex: 0, Type: &dogType},
		}
		isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
		facts := &frontend.Facts{
			File: "dead_throw_mutate.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 11, Kind: frontend.DeclConst, Name: "cat", Type: &catType},
				{ID: 12, Kind: frontend.DeclConst, Name: "flag", Type: &boolT},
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
								{
									Kind: "IfStatement",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "flag", Target: 12, Type: &boolT},
										{
											Kind: "Block",
											Children: []frontend.Node{
												{Kind: "ThrowStatement", Children: []frontend.Node{{Kind: "StringLiteral", Name: "boom"}}},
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
		if len(findings) != 0 {
			t.Fatalf("expected 0 findings (dead mutation after throw must not invalidate Dog narrowing), got %+v", findings)
		}
	})
}

func TestCFGSoundnessSwitchBranchMerge(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	dogType, catType, petType := makePetTypes()

	// 1. switch 某一 case 内改写 pet = cat，switch 结束后 pet.bark 必须报 sema.unknown-property
	t.Run("switch_case_mutation_invalidates_narrowing_after_switch", func(t *testing.T) {
		isDogDecl := frontend.Declaration{
			ID: 1, Kind: frontend.DeclFunction, Name: "isDog", Parameters: []int{2},
			Result:        &boolT,
			TypePredicate: &frontend.TypePredicate{Kind: "identifier", ParameterIndex: 0, Type: &dogType},
		}
		isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
		facts := &frontend.Facts{
			File: "switch_mutate.ts",
			Declarations: []frontend.Declaration{
				isDogDecl, isDogParam,
				{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
				{ID: 11, Kind: frontend.DeclConst, Name: "cat", Type: &catType},
				{ID: 12, Kind: frontend.DeclConst, Name: "n", Type: &numT},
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
								{
									Kind: "SwitchStatement",
									Children: []frontend.Node{
										{Kind: "Identifier", Name: "n", Target: 12, Type: &numT},
										{
											Kind: "CaseBlock",
											Children: []frontend.Node{
												{
													Kind: "CaseClause",
													Children: []frontend.Node{
														{Kind: "NumericLiteral", Name: "1", Type: &numT},
														{
															Kind: "BinaryExpression",
															Op:   "=",
															Children: []frontend.Node{
																{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
																{Kind: "Identifier", Name: "cat", Target: 11, Type: &catType},
															},
														},
														{Kind: "BreakStatement"},
													},
												},
												{
													Kind:     "DefaultClause",
													Children: []frontend.Node{{Kind: "BreakStatement"}},
												},
											},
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
			t.Fatalf("expected sema.unknown-property after switch case mutated pet, got %+v", findings)
		}
	})

	// 2. 含 default 且每个非终止分支都赋值的 switch 结束后，变量视为必然已赋值
	t.Run("switch_with_default_all_branches_assign_allowed", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "switch_assign_ok.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "n", Type: &numT},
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
								Kind: "SwitchStatement",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "n", Target: 1, Type: &numT},
									{
										Kind: "CaseBlock",
										Children: []frontend.Node{
											{
												Kind: "CaseClause",
												Children: []frontend.Node{
													{Kind: "NumericLiteral", Name: "1", Type: &numT},
													{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "NumericLiteral", Type: &numT}}},
												},
											},
											{
												Kind: "DefaultClause",
												Children: []frontend.Node{
													{
														Kind: "BinaryExpression",
														Op:   "=",
														Children: []frontend.Node{
															{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
															{Kind: "NumericLiteral", Type: &numT},
														},
													},
													{Kind: "BreakStatement"},
												},
											},
										},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Start: 90, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("expected 0 findings when all non-terminating switch branches assign x, got %+v", findings)
		}
	})

	// 3. 无 default 且非穷尽 switch 中赋值后，外部读取必须报 sema.definite-assignment
	t.Run("non_exhaustive_switch_assign_rejected", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "switch_assign_partial.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "n", Type: &numT},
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
								Kind: "SwitchStatement",
								Children: []frontend.Node{
									{Kind: "Identifier", Name: "n", Target: 1, Type: &numT},
									{
										Kind: "CaseBlock",
										Children: []frontend.Node{{
											Kind: "CaseClause",
											Children: []frontend.Node{
												{Kind: "NumericLiteral", Name: "1", Type: &numT},
												{
													Kind: "BinaryExpression",
													Op:   "=",
													Children: []frontend.Node{
														{Kind: "Identifier", Name: "x", Target: 2, Type: &numT},
														{Kind: "NumericLiteral", Type: &numT},
													},
												},
												{Kind: "BreakStatement"},
											},
										}},
									},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Start: 90, Type: &numT},
							}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if !hasFindingCode(findings, "sema.definite-assignment") {
			t.Fatalf("expected sema.definite-assignment for non-exhaustive switch, got %+v", findings)
		}
	})
}

func TestCFGSoundnessMethodCallEffectPropagation(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	voidT := frontend.Type{Kind: frontend.KindVoid}
	dogType, _, petType := makePetTypes()

	baseObjType := frontend.Type{Kind: frontend.KindObject, Name: "Base"}
	helperObjType := frontend.Type{Kind: frontend.KindObject, Name: "Helper"}

	// 1. 类方法调用 + 虚方法子类覆写的效果传播 + 未知动态调用保守标记 EffectMutate
	t.Run("method_and_virtual_override_effect_propagation", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "method_effects.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclClass, Name: "Base", Type: &baseObjType},
				{
					ID: 2, Kind: frontend.DeclMethod, Name: "ping", Owner: 1, Result: &voidT,
					Body: &frontend.Node{Kind: "Block"}, // 基类方法本身是纯的
				},
				{ID: 3, Kind: frontend.DeclClass, Name: "Sub", BaseClass: 1},
				{
					ID: 4, Kind: frontend.DeclMethod, Name: "ping", Owner: 3, Result: &voidT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{
							{
								Kind: "BinaryExpression",
								Op:   "=",
								Children: []frontend.Node{
									{Kind: "PropertyAccessExpression", Name: "x", Children: []frontend.Node{{Kind: "ThisKeyword"}}},
									{Kind: "NumericLiteral", Type: &numT},
								},
							},
							{Kind: "ThrowStatement"},
						},
					},
				},
				{ID: 5, Kind: frontend.DeclParameter, Name: "b", Type: &baseObjType},
				{
					ID: 6, Kind: frontend.DeclFunction, Name: "invokeBase", Parameters: []int{5}, Result: &voidT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{{
							Kind:  "CallExpression",
							Start: 100,
							Children: []frontend.Node{{
								Kind:     "PropertyAccessExpression",
								Name:     "ping",
								Target:   2,
								Children: []frontend.Node{{Kind: "Identifier", Name: "b", Target: 5, Type: &baseObjType}},
							}},
						}},
					},
				},
				// 未知回调调用必须保守标为 EffectMutate
				{
					ID: 7, Kind: frontend.DeclFunction, Name: "callUnknown", Result: &voidT,
					Body: &frontend.Node{
						Kind: "Block",
						Children: []frontend.Node{{
							Kind: "CallExpression",
							Children: []frontend.Node{
								{Kind: "Identifier", Name: "cb", Target: 0},
							},
						}},
					},
				},
			},
		}
		eff := AnalyzeEffects(facts)
		if !eff[6].Has(EffectMutate) || !eff[6].Has(EffectThrow) {
			t.Fatalf("invokeBase should inherit Sub.ping EffectMutate|EffectThrow via virtual override, got %s", eff[6].String())
		}
		if !eff[7].Has(EffectMutate) || eff[7].IsPure() {
			t.Fatalf("callUnknown should conservatively have EffectMutate, got %s", eff[7].String())
		}
	})

	// 2. 纯方法调用保留缩窄，非纯方法调用失效对象实参缩窄
	t.Run("pure_vs_impure_method_call_narrowing", func(t *testing.T) {
		isDogDecl := frontend.Declaration{
			ID: 1, Kind: frontend.DeclFunction, Name: "isDog", Parameters: []int{2},
			Result:        &boolT,
			TypePredicate: &frontend.TypePredicate{Kind: "identifier", ParameterIndex: 0, Type: &dogType},
		}
		isDogParam := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
		helperCls := frontend.Declaration{ID: 20, Kind: frontend.DeclClass, Name: "Helper", Type: &helperObjType}
		pureMethod := frontend.Declaration{
			ID: 21, Kind: frontend.DeclMethod, Name: "inspect", Owner: 20, Parameters: []int{22}, Result: &numT,
			Body: &frontend.Node{Kind: "Block", Children: []frontend.Node{{Kind: "ReturnStatement", Children: []frontend.Node{{Kind: "NumericLiteral", Type: &numT}}}}},
		}
		pureParam := frontend.Declaration{ID: 22, Kind: frontend.DeclParameter, Name: "p", Type: &petType}
		impureMethod := frontend.Declaration{
			ID: 23, Kind: frontend.DeclMethod, Name: "corrupt", Owner: 20, Parameters: []int{24}, Result: &voidT,
			Body: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "BinaryExpression",
					Op:   "=",
					Children: []frontend.Node{
						{Kind: "PropertyAccessExpression", Name: "kind", Children: []frontend.Node{{Kind: "Identifier", Name: "p", Target: 24, Type: &petType}}},
						{Kind: "StringLiteral", Name: "cat"},
					},
				}},
			},
		}
		impureParam := frontend.Declaration{ID: 24, Kind: frontend.DeclParameter, Name: "p", Type: &petType}

		buildFacts := func(methodName string, methodID int) *frontend.Facts {
			return &frontend.Facts{
				File: "method_narrow_" + methodName + ".ts",
				Declarations: []frontend.Declaration{
					isDogDecl, isDogParam, helperCls, pureMethod, pureParam, impureMethod, impureParam,
					{ID: 10, Kind: frontend.DeclLocal, Name: "pet", Mutable: true, Type: &petType},
					{ID: 11, Kind: frontend.DeclConst, Name: "h", Type: &helperObjType},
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
									{
										Kind: "CallExpression",
										Children: []frontend.Node{
											{
												Kind:     "PropertyAccessExpression",
												Name:     methodName,
												Target:   methodID,
												Children: []frontend.Node{{Kind: "Identifier", Name: "h", Target: 11, Type: &helperObjType}},
											},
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
		}

		if findings := Check(nil, buildFacts("inspect", 21)); len(findings) != 0 {
			t.Fatalf("pure method call h.inspect(pet) should preserve Dog narrowing, got %+v", findings)
		}
		if findings := Check(nil, buildFacts("corrupt", 23)); !hasFindingCode(findings, "sema.unknown-property") {
			t.Fatalf("impure method call h.corrupt(pet) must invalidate Dog narrowing, got %+v", findings)
		}
	})
}

func TestCFGSoundnessInNarrowingAndDoWhileAssignment(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boolT := frontend.Type{Kind: frontend.KindBoolean}
	_, _, petType := makePetTypes()

	// 1. `"bark" in pet` 在 then 分支缩窄为 Dog（允许 pet.bark），else 分支缩窄为 Cat（允许 pet.meow，拒绝 pet.bark）
	t.Run("in_operator_narrows_then_and_else", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "in_narrow.ts",
			Declarations: []frontend.Declaration{
				{ID: 10, Kind: frontend.DeclParameter, Name: "pet", Type: &petType},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{{
					Kind: "IfStatement",
					Children: []frontend.Node{
						{
							Kind: "BinaryExpression",
							Op:   "in",
							Children: []frontend.Node{
								{Kind: "StringLiteral", Name: "bark"},
								{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType},
							},
						},
						{
							Kind: "Block",
							Children: []frontend.Node{{
								Kind:     "PropertyAccessExpression",
								Name:     "bark",
								Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
							}},
						},
						{
							Kind: "Block",
							Children: []frontend.Node{{
								Kind:     "PropertyAccessExpression",
								Name:     "meow",
								Children: []frontend.Node{{Kind: "Identifier", Name: "pet", Target: 10, Type: &petType}},
							}},
						},
					},
				}},
			},
		}
		if findings := Check(nil, facts); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid in-operator narrowing, got %+v", findings)
		}
	})

	// 2. do { x = 1; } while (flag); 至少执行一次循环体，循环后读取 x 视为必然已赋值
	t.Run("do_while_propagates_definite_assignment", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "do_while_assign.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclParameter, Name: "flag", Type: &boolT},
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
								Kind: "DoStatement",
								Children: []frontend.Node{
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
									{Kind: "Identifier", Name: "flag", Target: 1, Type: &boolT},
								},
							},
							{Kind: "ReturnStatement", Children: []frontend.Node{
								{Kind: "Identifier", Name: "x", Target: 2, Start: 80, Type: &numT},
							}},
						},
					},
				},
			},
		}
		if findings := Check(nil, facts); len(findings) != 0 {
			t.Fatalf("expected 0 findings after do-while definite assignment, got %+v", findings)
		}
	})
}

