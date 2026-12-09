package nir

import (
	"bytes"
	"errors"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func TestNIRv7ConstructorAndClassOpsConformance(t *testing.T) {
	const (
		tEnv     = 8
		tStatics = 9
		tInst    = 10
		tCtor    = 11
		tAbsCtor = 12
		tNumArr  = 13
	)

	mod := &Module{
		SchemaVersion: SchemaVersion,
		Types: []TypeDef{
			{ID: tEnv, Kind: TypeKindObject, Name: "$cls_env$1", Properties: []TypeProperty{{Name: "step", Type: TypeNumber}}},
			{ID: tStatics, Kind: TypeKindObject, Name: "$cls_statics$1", Properties: []TypeProperty{{Name: "created", Type: TypeNumber}}},
			{ID: tInst, Kind: TypeKindObject, Name: "Counter", Properties: []TypeProperty{{Name: "$env", Type: tEnv}, {Name: "value", Type: TypeNumber}}},
			{ID: tNumArr, Kind: TypeKindArray, Element: TypeNumber},
			{
				ID:      tCtor,
				Kind:    TypeKindConstructor,
				Statics: tStatics,
				Signatures: []ConstructorSignature{
					{Params: nil, Result: tInst},
					{Params: []ConstructorParam{{Type: TypeNumber}, {Type: TypeNumber, Optional: true}}, Result: tInst},
					{Params: []ConstructorParam{{Type: TypeString}, {Type: tNumArr, Rest: true}}, Result: tInst},
				},
			},
			{
				ID:   tAbsCtor,
				Kind: TypeKindConstructor,
				Signatures: []ConstructorSignature{
					{Abstract: true, Params: nil, Result: tInst},
				},
			},
		},
		Entry: "main",
		Functions: []Function{
			{
				Name:   "$cls$1$Counter$ctor",
				Params: []Param{{Name: "$cap_env", Type: tEnv}},
				Result: tInst,
				Body: []Stmt{
					{Op: OpAlloc, Name: "$this", Type: tInst},
					{Op: OpSetField, Object: &Expr{Op: OpLocal, Name: "$this"}, Name: "$env", Value: &Expr{Op: OpParam, Name: "$cap_env"}},
					{Op: OpReturn, Value: &Expr{Op: OpLocal, Name: "$this"}},
				},
			},
			{
				Name:   "$cls$1$Counter$static_init",
				Params: []Param{{Name: "$self", Type: tCtor}, {Name: "$cap_env", Type: tEnv}},
				Result: TypeVoid,
				Body: []Stmt{
					{Op: OpSetField, Object: &Expr{Op: OpParam, Name: "$self"}, Name: "created", Value: ptrExpr(Number(1))},
					{Op: OpReturn},
				},
			},
			{
				Name:   "main",
				Params: []Param{},
				Result: TypeVoid,
				Body: []Stmt{
					{Op: OpClass, Name: "AbsBase", Type: tAbsCtor, ID: 100},
					{Op: OpObject, Name: "env", Type: tEnv, Fields: []ObjectField{{Name: "step", Value: Number(5)}}},
					// 在 OpSelect 准备块（prelude）中合法展开 OpClass（验证 P1-2 前置语句展开）
					{
						Op:   OpSelect,
						Name: "C",
						Type: tCtor,
						Cond: ptrExpr(Bool(true)),
						Then: []Stmt{
							{
								Op:         OpClass,
								Name:       "c1",
								Type:       tCtor,
								Function:   "$cls$1$Counter$ctor",
								StaticInit: "$cls$1$Counter$static_init",
								Parent:     &Expr{Op: OpLocal, Name: "AbsBase"},
								Items:      []Expr{{Op: OpLocal, Name: "env"}},
								ID:         0,
							},
						},
						ThenValue: &Expr{Op: OpLocal, Name: "c1"},
						Else: []Stmt{
							{
								Op:       OpClass,
								Name:     "c2",
								Type:     tCtor,
								Function: "$cls$1$Counter$ctor",
								Items:    []Expr{{Op: OpLocal, Name: "env"}},
								ID:       0,
							},
						},
						ElseValue: &Expr{Op: OpLocal, Name: "c2"},
					},
					// 构造重载 0（零参）、1（含可选参数）、2（含 rest 参数）
					{Op: OpLet, Name: "i0", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "C"}, Signature: 0, Type: tInst}},
					{Op: OpLet, Name: "i1", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "C"}, Signature: 1, Args: []Expr{Number(10)}, Type: tInst}},
					{Op: OpLet, Name: "i2", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "C"}, Signature: 2, Args: []Expr{String("a"), Number(1), Number(2)}, Type: tInst}},
					// 动态 instanceof（含抽象父类）
					{Op: OpLet, Name: "ok1", Value: &Expr{Op: OpInstanceOf, Left: &Expr{Op: OpLocal, Name: "i0"}, Right: &Expr{Op: OpLocal, Name: "C"}}},
					{Op: OpLet, Name: "ok2", Value: &Expr{Op: OpInstanceOf, Left: &Expr{Op: OpLocal, Name: "i1"}, Right: &Expr{Op: OpLocal, Name: "AbsBase"}}},
					// 构造器身份比较与静态字段读取
					{Op: OpLet, Name: "same", Value: &Expr{Op: OpCompare, Operator: "===", Left: &Expr{Op: OpLocal, Name: "C"}, Right: &Expr{Op: OpLocal, Name: "C"}}},
					{Op: OpPrint, Value: &Expr{Op: OpField, Name: "created", Operand: &Expr{Op: OpLocal, Name: "C"}}},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "ok1"}},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "ok2"}},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "same"}},
					{Op: OpReturn},
				},
			},
		},
	}

	if err := Verify(mod); err != nil {
		t.Fatalf("NIR Schema 7 构造器一致性模块 Verify 失败：%v", err)
	}
	enc1, err := EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes 失败：%v", err)
	}
	dec, err := DecodeBytes(enc1, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 失败：%v", err)
	}
	if err := Verify(dec); err != nil {
		t.Fatalf("往返后 Verify 失败：%v", err)
	}
	enc2, err := EncodeBytes(dec)
	if err != nil {
		t.Fatalf("二次 EncodeBytes 失败：%v", err)
	}
	if !bytes.Equal(enc1, enc2) {
		t.Fatal("NIR Schema 7 往返编码字节不一致")
	}
}

func TestNIRv7ConstructorNegativeCases(t *testing.T) {
	const (
		tInst    = 8
		tFn      = 9
		tCtor    = 10
		tAbsCtor = 11
	)
	baseTypes := []TypeDef{
		{ID: tInst, Kind: TypeKindObject, Name: "Box", Properties: []TypeProperty{{Name: "v", Type: TypeNumber}}},
		{ID: tFn, Kind: TypeKindFunction, Params: []int{TypeNumber}, Result: tInst},
		{ID: tCtor, Kind: TypeKindConstructor, Signatures: []ConstructorSignature{{Params: []ConstructorParam{{Type: TypeNumber}}, Result: tInst}}},
		{ID: tAbsCtor, Kind: TypeKindConstructor, Signatures: []ConstructorSignature{{Abstract: true, Params: nil, Result: tInst}}},
	}
	makeCtorFn := Function{
		Name:   "box_ctor",
		Params: []Param{{Name: "v", Type: TypeNumber}},
		Result: tInst,
		Body: []Stmt{
			{Op: OpObject, Name: "$this", Type: tInst, Fields: []ObjectField{{Name: "v", Value: Expr{Op: OpParam, Name: "v"}}}},
			{Op: OpReturn, Value: &Expr{Op: OpLocal, Name: "$this"}},
		},
	}

	cases := []struct {
		name     string
		mod      *Module
		wantCode string
	}{
		{
			name: "construct_abstract_signature",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         baseTypes,
				Entry:         "main",
				Functions: []Function{
					makeCtorFn,
					{
						Name:   "main",
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpClass, Name: "A", Type: tAbsCtor, ID: 100},
							{Op: OpLet, Name: "x", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "A"}, Signature: 0, Type: tInst}},
							{Op: OpReturn},
						},
					},
				},
			},
			wantCode: "nir.abstract-construct",
		},
		{
			name: "construct_on_function_type",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         baseTypes,
				Entry:         "main",
				Functions: []Function{
					makeCtorFn,
					{
						Name:   "main",
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpLet, Name: "f", Value: &Expr{Op: OpFunc, Function: "box_ctor", Type: tFn}},
							{Op: OpLet, Name: "x", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "f"}, Signature: 0, Args: []Expr{Number(1)}, Type: tInst}},
							{Op: OpReturn},
						},
					},
				},
			},
			wantCode: "nir.type-kind",
		},
		{
			name: "invoke_on_constructor_type",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         baseTypes,
				Entry:         "main",
				Functions: []Function{
					makeCtorFn,
					{
						Name:   "main",
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpClass, Name: "C", Type: tCtor, Function: "box_ctor", ID: 101},
							{Op: OpLet, Name: "x", Value: &Expr{Op: OpInvoke, Callee: &Expr{Op: OpLocal, Name: "C"}, Args: []Expr{Number(1)}, Type: tInst}},
							{Op: OpReturn},
						},
					},
				},
			},
			wantCode: "nir.type-kind",
		},
		{
			name: "instanceof_non_constructor_rhs",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         baseTypes,
				Entry:         "main",
				Functions: []Function{
					makeCtorFn,
					{
						Name:   "main",
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpObject, Name: "b", Type: tInst, Fields: []ObjectField{{Name: "v", Value: Number(1)}}},
							{Op: OpLet, Name: "f", Value: &Expr{Op: OpFunc, Function: "box_ctor", Type: tFn}},
							{Op: OpLet, Name: "ok", Value: &Expr{Op: OpInstanceOf, Left: &Expr{Op: OpLocal, Name: "b"}, Right: &Expr{Op: OpLocal, Name: "f"}}},
							{Op: OpReturn},
						},
					},
				},
			},
			wantCode: "nir.operand-type",
		},
		{
			name: "class_concrete_missing_function",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         baseTypes,
				Entry:         "main",
				Functions: []Function{
					{
						Name:   "main",
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpClass, Name: "C", Type: tCtor, ID: 102},
							{Op: OpReturn},
						},
					},
				},
			},
			wantCode: "nir.missing",
		},
		{
			name: "constructor_empty_signatures",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{{ID: 8, Kind: TypeKindConstructor}},
				Entry:         "main",
				Functions:     []Function{{Name: "main", Result: TypeVoid, Body: []Stmt{{Op: OpReturn}}}},
			},
			wantCode: "nir.type-shape",
		},
		{
			name: "constructor_required_after_optional",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types: []TypeDef{
					{ID: 8, Kind: TypeKindObject, Name: "Box"},
					{ID: 9, Kind: TypeKindConstructor, Signatures: []ConstructorSignature{{
						Params: []ConstructorParam{{Type: TypeNumber, Optional: true}, {Type: TypeString}},
						Result: 8,
					}}},
				},
				Entry:     "main",
				Functions: []Function{{Name: "main", Result: TypeVoid, Body: []Stmt{{Op: OpReturn}}}},
			},
			wantCode: "nir.type-shape",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.mod)
			var d *diagnostic.Diagnostic
			if !errors.As(err, &d) || d.Code != tc.wantCode {
				t.Fatalf("用例 %s 期望错误码 %q，实际为 %v", tc.name, tc.wantCode, err)
			}
		})
	}
}
