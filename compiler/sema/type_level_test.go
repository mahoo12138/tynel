package sema_test

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
)

func TestTypeLevelConditionalAndInfer(t *testing.T) {
	// type Unwrap<T> = T extends Promise<infer U> ? U : T;
	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			{
				Name:       "Unwrap",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindConditional,
					CheckType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
					ExtendsType: &frontend.Type{Kind: frontend.KindPromise, Element: &frontend.Type{Kind: frontend.KindInfer, Name: "U"}},
					TrueType:    &frontend.Type{Kind: frontend.KindTypeParameter, Name: "U"},
					FalseType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
				},
			},
			// type ExtractGetterProp<S> = S extends `get${infer P}` ? Uncapitalize<P> : never;
			{
				Name:       "ExtractGetterProp",
				Kind:       frontend.KindConditional,
				TypeParams: []string{"S"},
				Type: &frontend.Type{
					Kind:      frontend.KindConditional,
					CheckType: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "S"},
					ExtendsType: &frontend.Type{
						Kind:          frontend.KindTemplateLiteral,
						TemplateTexts: []string{"get", ""},
						TemplateTypes: []frontend.Type{{Kind: frontend.KindInfer, Name: "P"}},
					},
					TrueType: &frontend.Type{
						Kind:     frontend.KindNamed,
						Name:     "Uncapitalize",
						TypeArgs: []frontend.Type{{Kind: frontend.KindTypeParameter, Name: "P"}},
					},
					FalseType: &frontend.Type{Kind: frontend.KindNever},
				},
			},
		},
	}
	eval := sema.NewEvaluator(facts)

	// Unwrap<Promise<number>> -> number
	got, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Unwrap",
		TypeArgs: []frontend.Type{
			{Kind: frontend.KindPromise, Element: &frontend.Type{Kind: frontend.KindNumber}},
		},
	})
	if err != nil {
		t.Fatalf("Unwrap<Promise<number>> 求值失败: %v", err)
	}
	if got.Kind != frontend.KindNumber {
		t.Fatalf("期望 number，实际 %s", got.String())
	}

	// Unwrap<string> -> string
	got, err = eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Unwrap",
		TypeArgs: []frontend.Type{{Kind: frontend.KindString}},
	})
	if err != nil {
		t.Fatalf("Unwrap<string> 求值失败: %v", err)
	}
	if got.Kind != frontend.KindString {
		t.Fatalf("期望 string，实际 %s", got.String())
	}

	// 分布条件类型：Unwrap<Promise<number> | string> -> number | string
	got, err = eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Unwrap",
		TypeArgs: []frontend.Type{
			{
				Kind: frontend.KindUnion,
				Members: []frontend.Type{
					{Kind: frontend.KindPromise, Element: &frontend.Type{Kind: frontend.KindNumber}},
					{Kind: frontend.KindString},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("分布条件类型求值失败: %v", err)
	}
	if got.Kind != frontend.KindUnion || len(got.Members) != 2 {
		t.Fatalf("期望 number | string，实际 %s", got.String())
	}

	// 模板字面量 infer：ExtractGetterProp<"getName" | "setName" | "getAge"> -> "name" | "age"
	got, err = eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "ExtractGetterProp",
		TypeArgs: []frontend.Type{
			{
				Kind: frontend.KindUnion,
				Members: []frontend.Type{
					frontend.StringLiteral("getName"),
					frontend.StringLiteral("setName"),
					frontend.StringLiteral("getAge"),
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("ExtractGetterProp 求值失败: %v", err)
	}
	if got.Kind != frontend.KindUnion || len(got.Members) != 2 {
		t.Fatalf("期望 \"name\" | \"age\"，实际 %s", got.String())
	}
	wantName := frontend.StringLiteral("name")
	wantAge := frontend.StringLiteral("age")
	if !eval.AssignableTo(&wantName, got) || !eval.AssignableTo(&wantAge, got) {
		t.Fatalf("推导结果应包含 \"name\" 和 \"age\"，实际 %s", got.String())
	}
}

func TestTypeLevelMappedKeyRemappingAndTemplateLiteral(t *testing.T) {
	// type User = { name: string; age: number };
	// type Getters<T> = { [K in keyof T as K extends string ? `get${Capitalize<K>}` : never]: () => T[K] };
	// type OmitNumbers<T> = { [K in keyof T as T[K] extends number ? never : K]: T[K] };
	userType := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "name", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "age", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			{Name: "User", Kind: frontend.KindObject, Type: &userType},
			{
				Name:       "Getters",
				Kind:       frontend.KindMapped,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:       frontend.KindMapped,
					TypeParam:  "K",
					Constraint: &frontend.Type{Kind: frontend.KindKeyOf, Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}},
					NameType: &frontend.Type{
						Kind:        frontend.KindConditional,
						CheckType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
						ExtendsType: &frontend.Type{Kind: frontend.KindString},
						TrueType: &frontend.Type{
							Kind:          frontend.KindTemplateLiteral,
							TemplateTexts: []string{"get", ""},
							TemplateTypes: []frontend.Type{
								{
									Kind:     frontend.KindNamed,
									Name:     "Capitalize",
									TypeArgs: []frontend.Type{{Kind: frontend.KindTypeParameter, Name: "K"}},
								},
							},
						},
						FalseType: &frontend.Type{Kind: frontend.KindNever},
					},
					Element: &frontend.Type{
						Kind: frontend.KindFunction,
						Result: &frontend.Type{
							Kind:    frontend.KindIndexedAccess,
							Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
							Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
						},
					},
				},
			},
			{
				Name:       "OmitNumbers",
				Kind:       frontend.KindMapped,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:       frontend.KindMapped,
					TypeParam:  "K",
					Constraint: &frontend.Type{Kind: frontend.KindKeyOf, Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}},
					NameType: &frontend.Type{
						Kind: frontend.KindConditional,
						CheckType: &frontend.Type{
							Kind:    frontend.KindIndexedAccess,
							Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
							Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
						},
						ExtendsType: &frontend.Type{Kind: frontend.KindNumber},
						TrueType:    &frontend.Type{Kind: frontend.KindNever},
						FalseType:   &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
					},
					Element: &frontend.Type{
						Kind:    frontend.KindIndexedAccess,
						Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
						Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
					},
				},
			},
		},
	}
	eval := sema.NewEvaluator(facts)

	// Getters<User> -> { getName: () => string; getAge: () => number }
	getters, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Getters",
		TypeArgs: []frontend.Type{{Kind: frontend.KindNamed, Name: "User"}},
	})
	if err != nil {
		t.Fatalf("Getters<User> 求值失败: %v", err)
	}
	if getters.Kind != frontend.KindObject || len(getters.Properties) != 2 {
		t.Fatalf("期望 2 个 getter 属性，实际 %+v", getters)
	}
	if getters.Properties[0].Name != "getName" || getters.Properties[0].Type.Kind != frontend.KindFunction || getters.Properties[0].Type.Result.Kind != frontend.KindString {
		t.Fatalf("getName 签名错误: %+v", getters.Properties[0])
	}
	if getters.Properties[1].Name != "getAge" || getters.Properties[1].Type.Kind != frontend.KindFunction || getters.Properties[1].Type.Result.Kind != frontend.KindNumber {
		t.Fatalf("getAge 签名错误: %+v", getters.Properties[1])
	}

	// OmitNumbers<User> -> { name: string }
	filtered, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "OmitNumbers",
		TypeArgs: []frontend.Type{{Kind: frontend.KindNamed, Name: "User"}},
	})
	if err != nil {
		t.Fatalf("OmitNumbers<User> 求值失败: %v", err)
	}
	if filtered.Kind != frontend.KindObject || len(filtered.Properties) != 1 || filtered.Properties[0].Name != "name" {
		t.Fatalf("期望过滤后仅保留 name 属性，实际 %+v", filtered)
	}

	// 模板字面量笛卡尔积：`on${Capitalize<"click" | "hover">}` -> "onClick" | "onHover"
	tpl, err := eval.Evaluate(&frontend.Type{
		Kind:          frontend.KindTemplateLiteral,
		TemplateTexts: []string{"on", ""},
		TemplateTypes: []frontend.Type{
			{
				Kind: frontend.KindNamed,
				Name: "Capitalize",
				TypeArgs: []frontend.Type{
					{
						Kind: frontend.KindUnion,
						Members: []frontend.Type{
							frontend.StringLiteral("click"),
							frontend.StringLiteral("hover"),
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("模板字面量笛卡尔积求值失败: %v", err)
	}
	onClick := frontend.StringLiteral("onClick")
	onHover := frontend.StringLiteral("onHover")
	onOther := frontend.StringLiteral("onFocus")
	if !eval.AssignableTo(&onClick, tpl) || !eval.AssignableTo(&onHover, tpl) || eval.AssignableTo(&onOther, tpl) {
		t.Fatalf("模板字面量求值结果不符合预期: %s", tpl.String())
	}
}

func TestTypeLevelRecursiveDeepReadonlyAndSemaEnforcement(t *testing.T) {
	// type DeepReadonly<T> = { readonly [K in keyof T]: T[K] extends object ? DeepReadonly<T[K]> : T[K] };
	configType := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "app", Type: frontend.Type{Kind: frontend.KindString}},
			{
				Name: "db",
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Properties: []frontend.Property{
						{Name: "host", Type: frontend.Type{Kind: frontend.KindString}},
						{Name: "port", Type: frontend.Type{Kind: frontend.KindNumber}},
					},
				},
			},
		},
	}
	facts := &frontend.Facts{
		Aliases: []frontend.Alias{
			{Name: "Config", Kind: frontend.KindObject, Type: &configType},
			{
				Name:       "DeepReadonly",
				Kind:       frontend.KindMapped,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind:        frontend.KindMapped,
					TypeParam:   "K",
					ReadonlyMod: "+",
					Constraint:  &frontend.Type{Kind: frontend.KindKeyOf, Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}},
					Element: &frontend.Type{
						Kind: frontend.KindConditional,
						CheckType: &frontend.Type{
							Kind:    frontend.KindIndexedAccess,
							Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
							Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
						},
						ExtendsType: &frontend.Type{Kind: frontend.KindNonPrimitive},
						TrueType: &frontend.Type{
							Kind: frontend.KindNamed,
							Name: "DeepReadonly",
							TypeArgs: []frontend.Type{
								{
									Kind:    frontend.KindIndexedAccess,
									Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
									Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
								},
							},
						},
						FalseType: &frontend.Type{
							Kind:    frontend.KindIndexedAccess,
							Element: &frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"},
							Key:     &frontend.Type{Kind: frontend.KindTypeParameter, Name: "K"},
						},
					},
				},
			},
		},
	}

	eval := sema.NewEvaluator(facts)
	roCfg, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "DeepReadonly",
		TypeArgs: []frontend.Type{{Kind: frontend.KindNamed, Name: "Config"}},
	})
	if err != nil {
		t.Fatalf("DeepReadonly<Config> 求值失败: %v", err)
	}
	if roCfg.Kind != frontend.KindObject || len(roCfg.Properties) != 2 {
		t.Fatalf("期望 2 个顶层属性，实际 %+v", roCfg)
	}
	if !roCfg.Properties[0].Readonly || !roCfg.Properties[1].Readonly {
		t.Fatalf("顶层属性应均为 readonly: %+v", roCfg.Properties)
	}
	dbProp := roCfg.Properties[1].Type
	if dbProp.Kind != frontend.KindObject || len(dbProp.Properties) != 2 {
		t.Fatalf("嵌套 db 属性应为对象，实际 %+v", dbProp)
	}
	if !dbProp.Properties[0].Readonly || !dbProp.Properties[1].Readonly {
		t.Fatalf("嵌套 db.host 与 db.port 应均为 readonly: %+v", dbProp.Properties)
	}

	// 验证 sema.Check 能够拒绝写入 DeepReadonly<Config> 嵌套属性 cfg.db.port = 1
	src := "function f(cfg: DeepReadonly<Config>) { cfg.db.port = 1; }"
	snap, err := source.New("deep_ro.ts", []byte(src), source.DefaultLimits())
	if err != nil {
		t.Fatalf("创建快照失败: %v", err)
	}
	facts.Declarations = []frontend.Declaration{
		{
			ID:         1,
			Kind:       frontend.DeclFunction,
			Name:       "f",
			Start:      0,
			Length:     len(src),
			Parameters: []int{2},
			Result:     &frontend.Type{Kind: frontend.KindVoid},
			Body: &frontend.Node{
				Kind:   "Block",
				Start:  38,
				Length: 18,
				Children: []frontend.Node{
					{
						Kind:   "ExpressionStatement",
						Start:  40,
						Length: 16,
						Children: []frontend.Node{
							{
								Kind:   "BinaryExpression",
								Op:     "=",
								Start:  40,
								Length: 15,
								Children: []frontend.Node{
									{
										Kind:   "PropertyAccessExpression",
										Name:   "port",
										Start:  40,
										Length: 11,
										Type:   &frontend.Type{Kind: frontend.KindNumber},
										Children: []frontend.Node{
											{
												Kind:   "PropertyAccessExpression",
												Name:   "db",
												Start:  40,
												Length: 6,
												Type:   &dbProp,
												Children: []frontend.Node{
													{
														Kind:   "Identifier",
														Name:   "cfg",
														Target: 2,
														Start:  40,
														Length: 3,
														Type:   roCfg,
													},
												},
											},
										},
									},
									{
										Kind:   "NumericLiteral",
										Start:  54,
										Length: 1,
										Type:   &frontend.Type{Kind: frontend.KindNumber},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			ID:     2,
			Kind:   frontend.DeclParameter,
			Name:   "cfg",
			Start:  11,
			Length: 3,
			Type:   roCfg,
		},
	}

	findings := sema.Check(snap, facts)
	foundReadonly := false
	for _, f := range findings {
		if f.Code == "sema.readonly-assign" {
			foundReadonly = true
		}
	}
	if !foundReadonly {
		t.Fatalf("期望 sema.Check 报 sema.readonly-assign，实际诊断: %+v", findings)
	}
}
