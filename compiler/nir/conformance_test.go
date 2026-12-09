package nir

import (
	"bytes"
	"strings"
	"testing"
)

func TestNIRv7ContractMetadata(t *testing.T) {
	if SchemaVersion != 7 {
		t.Fatalf("SchemaVersion=%d, 期望 7", SchemaVersion)
	}
	if !Frozen {
		t.Fatalf("Frozen=%v, Stage 24 冻结后应为 true", Frozen)
	}
	if FrozenSchemaVersion != 7 {
		t.Fatalf("FrozenSchemaVersion=%d, 期望 7", FrozenSchemaVersion)
	}
	if ContractVersion != "tynel-nir/7" {
		t.Fatalf("ContractVersion=%q, 期望 tynel-nir/7", ContractVersion)
	}
	if MinReadableSchemaVersion != 1 {
		t.Fatalf("MinReadableSchemaVersion=%d, 期望 1", MinReadableSchemaVersion)
	}
	for v := 1; v <= SchemaVersion; v++ {
		if !CanRead(v) {
			t.Errorf("CanRead(%d) 应为 true", v)
		}
	}
	for _, bad := range []int{0, -1, SchemaVersion + 1, 99} {
		if CanRead(bad) {
			t.Errorf("CanRead(%d) 应为 false", bad)
		}
	}
}

func TestNIRv6MigrationMatrix(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		orig int
	}{
		{
			name: "v1_to_v6",
			orig: 1,
			raw:  `{"schemaVersion":1,"entry":"main","functions":[{"name":"main","params":[],"result":"void","body":[{"op":"return"}]}]}`,
		},
		{
			name: "v2_to_v6",
			orig: 2,
			raw:  `{"schemaVersion":2,"entry":"main","functions":[{"name":"main","params":[],"result":"void","body":[{"op":"print","value":{"op":"number","bits":"0x4045000000000000"}},{"op":"return"}]}]}`,
		},
		{
			name: "v3_to_v6",
			orig: 3,
			raw:  `{"schemaVersion":3,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		},
		{
			name: "v4_to_v6",
			orig: 4,
			raw:  `{"schemaVersion":4,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		},
		{
			name: "v5_to_v6",
			orig: 5,
			raw:  `{"schemaVersion":5,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		},
		{
			name: "v6_to_v7",
			orig: 6,
			raw:  `{"schemaVersion":6,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		},
		{
			name: "v7_native",
			orig: 7,
			raw:  `{"schemaVersion":7,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mod, err := DecodeBytes([]byte(tc.raw), DefaultLimits())
			if err != nil {
				t.Fatalf("DecodeBytes 失败：%v", err)
			}
			if mod.SchemaVersion != SchemaVersion {
				t.Fatalf("迁移后 SchemaVersion=%d，期望 %d", mod.SchemaVersion, SchemaVersion)
			}
			if mod.OriginalSchemaVersion != tc.orig {
				t.Fatalf("OriginalSchemaVersion=%d，期望 %d", mod.OriginalSchemaVersion, tc.orig)
			}
			if err := Verify(mod); err != nil {
				t.Fatalf("迁移后 Verify 失败：%v", err)
			}
			enc1, err := EncodeBytes(mod)
			if err != nil {
				t.Fatalf("第一次 EncodeBytes 失败：%v", err)
			}
			mod2, err := DecodeBytes(enc1, DefaultLimits())
			if err != nil {
				t.Fatalf("往返 DecodeBytes 失败：%v", err)
			}
			enc2, err := EncodeBytes(mod2)
			if err != nil {
				t.Fatalf("第二次 EncodeBytes 失败：%v", err)
			}
			if !bytes.Equal(enc1, enc2) {
				t.Fatal("NIR Schema 7 JSON 往返编码字节不一致")
			}
		})
	}

	// 拒绝非法版本
	for _, bad := range []string{
		`{"schemaVersion":0,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
		`{"schemaVersion":8,"types":[],"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`,
	} {
		if _, err := DecodeBytes([]byte(bad), DefaultLimits()); err == nil {
			t.Fatalf("非法 schemaVersion 应被拒绝：%s", bad)
		}
	}
}

func TestNIRv6FullConformanceAndRoundTrip(t *testing.T) {
	// 构造覆盖全部复合类型（object/array/tuple/union/function/error/promise）
	// 与核心表达式/语句操作码的合法 NIR Schema 6 模块，校验 Verify 与确定性往返。
	const (
		tObj     = 8
		tArr     = 9
		tTuple   = 10
		tUnion   = 11
		tFn      = 12
		tErr     = 13
		tPromNum = 14
		tPromArr = 15
	)

	mod := &Module{
		SchemaVersion: SchemaVersion,
		Types: []TypeDef{
			{ID: tObj, Kind: TypeKindObject, Name: "Pair", Properties: []TypeProperty{{Name: "a", Type: TypeNumber}, {Name: "b", Type: TypeString}}},
			{ID: tArr, Kind: TypeKindArray, Element: TypeNumber},
			{ID: tTuple, Kind: TypeKindTuple, Elements: []int{TypeNumber, TypeBool}},
			{ID: tUnion, Kind: TypeKindUnion, Members: []int{TypeNumber, TypeNull}},
			{ID: tFn, Kind: TypeKindFunction, Params: []int{TypeNumber}, Result: TypeNumber},
			{ID: tErr, Kind: TypeKindError},
			{ID: tPromNum, Kind: TypeKindPromise, Element: TypeNumber},
			{ID: tPromArr, Kind: TypeKindArray, Element: tPromNum},
		},
		Globals: []Global{
			{Name: "g_init", Type: TypeNumber},
		},
		Entry: "main",
		Functions: []Function{
			{
				Name:   "inc",
				Params: []Param{{Name: "x", Type: TypeNumber}},
				Result: TypeNumber,
				Body: []Stmt{
					{Op: OpReturn, Value: &Expr{Op: OpBinary, Operator: "+", Left: &Expr{Op: OpParam, Name: "x"}, Right: ptrExpr(Number(1))}},
				},
			},
			{
				Name:   "asyncWork",
				Params: []Param{{Name: "v", Type: TypeNumber}},
				Result: tPromNum,
				Async:  true,
				Body: []Stmt{
					{Op: OpLet, Name: "p", Value: &Expr{Op: OpPromiseResolve, Type: tPromNum, Operand: &Expr{Op: OpParam, Name: "v"}}},
					{Op: OpLet, Name: "got", Value: &Expr{Op: OpAwait, Type: TypeNumber, Operand: &Expr{Op: OpLocal, Name: "p"}}},
					{Op: OpReturn, Value: &Expr{Op: OpLocal, Name: "got"}},
				},
			},
			{
				Name:   "main",
				Params: []Param{},
				Result: TypeVoid,
				Body: []Stmt{
					{Op: OpSetGlobal, Name: "g_init", Value: ptrExpr(Number(10))},
					{Op: OpLet, Name: "sum", Mutable: true, Value: &Expr{Op: OpGlobal, Name: "g_init"}},
					{Op: OpSet, Name: "sum", Value: &Expr{Op: OpUnary, Operator: "-", Operand: &Expr{Op: OpLocal, Name: "sum"}}},
					{Op: OpObject, Name: "obj", Type: tObj, Fields: []ObjectField{{Name: "a", Value: Number(1)}, {Name: "b", Value: String("hi")}}},
					{Op: OpSetField, Object: &Expr{Op: OpLocal, Name: "obj"}, Name: "a", Value: ptrExpr(Number(2))},
					{Op: OpArray, Name: "arr", Type: tArr, Items: []Expr{Number(3), Number(4)}},
					{Op: OpSetIndex, Object: &Expr{Op: OpLocal, Name: "arr"}, Index: ptrExpr(Number(0)), Value: ptrExpr(Number(5))},
					{Op: OpIndex, Name: "elem", Type: TypeNumber, Value: &Expr{Op: OpLocal, Name: "arr"}, Index: ptrExpr(Number(0))},
					{Op: OpTuple, Name: "tup", Type: tTuple, Items: []Expr{Number(7), Bool(true)}},
					{Op: OpWrap, Name: "u", Type: tUnion, Value: &Expr{Op: OpLocal, Name: "elem"}},
					{
						Op:   OpIf,
						Cond: &Expr{Op: OpNot, Operand: &Expr{Op: OpIs, Type: TypeNull, Operand: &Expr{Op: OpLocal, Name: "u"}}},
						Then: []Stmt{
							{Op: OpUnwrap, Name: "unwrapped", Type: TypeNumber, Value: &Expr{Op: OpLocal, Name: "u"}},
							{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "unwrapped"}},
						},
					},
					{
						Op:        OpSelect,
						Name:      "sel",
						Type:      TypeNumber,
						Cond:      ptrExpr(Bool(true)),
						ThenValue: ptrExpr(Number(1)),
						ElseValue: ptrExpr(Number(2)),
					},
					{
						Op:       OpShort,
						Name:     "sh",
						Operator: "&&",
						Left:     ptrExpr(Bool(true)),
						Value:    ptrExpr(Bool(false)),
					},
					{
						Op:   OpWhile,
						ID:   1,
						Cond: ptrExpr(Bool(false)),
						Body: []Stmt{
							{Op: OpBreak, Target: 1},
						},
					},
					{
						Op:        OpTry,
						Type:      tErr,
						HasCatch:  true,
						CatchName: "e",
						Body: []Stmt{
							{Op: OpThrow, Value: &Expr{Op: OpNewError, Name: "Error", Type: tErr, Operand: ptrExpr(String("boom"))}},
						},
						Catch: []Stmt{
							{Op: OpPrint, Value: &Expr{Op: OpField, Name: "message", Operand: &Expr{Op: OpLocal, Name: "e"}}},
						},
					},
					{Op: OpLet, Name: "fnVal", Value: &Expr{Op: OpFunc, Function: "inc", Type: tFn}},
					{Op: OpLet, Name: "res", Value: &Expr{Op: OpInvoke, Callee: &Expr{Op: OpLocal, Name: "fnVal"}, Args: []Expr{{Op: OpLocal, Name: "sel"}}, Type: TypeNumber}},
					{Op: OpPrint, Value: &Expr{Op: OpConcat, Left: ptrExpr(String("r=")), Right: &Expr{Op: OpToString, Operand: &Expr{Op: OpLocal, Name: "res"}}}},
					{Op: OpPrint, Value: &Expr{Op: OpStrlen, Operand: &Expr{Op: OpField, Name: "b", Operand: &Expr{Op: OpLocal, Name: "obj"}}}},
					{Op: OpPrint, Value: &Expr{Op: OpLen, Operand: &Expr{Op: OpLocal, Name: "arr"}}},
					{Op: OpReturn},
				},
			},
		},
	}

	if err := Verify(mod); err != nil {
		t.Fatalf("全特性一致性模块 Verify 失败：%v", err)
	}
	enc1, err := EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes 失败：%v", err)
	}
	decoded, err := DecodeBytes(enc1, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 失败：%v", err)
	}
	if err := Verify(decoded); err != nil {
		t.Fatalf("往返后 Verify 失败：%v", err)
	}
	enc2, err := EncodeBytes(decoded)
	if err != nil {
		t.Fatalf("二次 EncodeBytes 失败：%v", err)
	}
	if !bytes.Equal(enc1, enc2) {
		t.Fatal("全特性一致性模块 JSON 往返后字节漂移")
	}
}

func TestNIRv7FirstClassClassRoundTrip(t *testing.T) {
	const (
		tInst    = 8
		tStatics = 9
		tCtor    = 10
	)
	mod := &Module{
		SchemaVersion: SchemaVersion,
		Types: []TypeDef{
			{ID: tInst, Kind: TypeKindObject, Name: "Box", Properties: []TypeProperty{{Name: "v", Type: TypeNumber}, {Name: "$classDesc", Type: tCtor}}},
			{ID: tStatics, Kind: TypeKindObject, Properties: []TypeProperty{{Name: "count", Type: TypeNumber}}},
			{ID: tCtor, Kind: TypeKindConstructor, Signatures: []ConstructorSignature{{Params: []ConstructorParam{{Type: TypeNumber}}, Result: tInst}}, Statics: tStatics},
		},
		Entry: "main",
		Functions: []Function{
			{
				Name:   "Box$ctor",
				Params: []Param{{Name: "x", Type: TypeNumber}},
				Result: tInst,
				Body: []Stmt{
					{Op: OpAlloc, Name: "$this", Type: tInst},
					{Op: OpSetField, Object: &Expr{Op: OpLocal, Name: "$this"}, Name: "v", Value: &Expr{Op: OpParam, Name: "x"}},
					{Op: OpReturn, Value: &Expr{Op: OpLocal, Name: "$this"}},
				},
			},
			{
				Name:   "main",
				Params: []Param{},
				Result: TypeVoid,
				Body: []Stmt{
					{Op: OpClass, Name: "BoxCtor", Type: tCtor, ID: 1, Function: "Box$ctor"},
					{Op: OpSetField, Object: &Expr{Op: OpLocal, Name: "BoxCtor"}, Name: "count", Value: ptrExpr(Number(1))},
					{Op: OpLet, Name: "b", Value: &Expr{Op: OpConstruct, Callee: &Expr{Op: OpLocal, Name: "BoxCtor"}, Args: []Expr{Number(7)}, Type: tInst}},
					{Op: OpLet, Name: "ok", Value: &Expr{Op: OpInstanceOf, Left: &Expr{Op: OpLocal, Name: "b"}, Right: &Expr{Op: OpLocal, Name: "BoxCtor"}}},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "ok"}},
					{Op: OpReturn},
				},
			},
		},
	}
	if err := Verify(mod); err != nil {
		t.Fatalf("NIR v7 一等类模块 Verify 失败：%v", err)
	}
	enc1, err := EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes 失败：%v", err)
	}
	decoded, err := DecodeBytes(enc1, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 失败：%v", err)
	}
	if err := Verify(decoded); err != nil {
		t.Fatalf("往返后 Verify 失败：%v", err)
	}
	enc2, err := EncodeBytes(decoded)
	if err != nil {
		t.Fatalf("二次 EncodeBytes 失败：%v", err)
	}
	if !bytes.Equal(enc1, enc2) {
		t.Fatal("NIR v7 一等类模块往返编码字节漂移")
	}
}

func TestNIRv6NegativeConformanceMatrix(t *testing.T) {
	negCases := []struct {
		name     string
		mod      *Module
		wantText string
	}{
		{
			name: "await_non_promise",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{},
				Entry:         "main",
				Functions: []Function{
					{
						Name:   "main",
						Params: []Param{},
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpDiscard, Value: &Expr{Op: OpAwait, Type: TypeNumber, Operand: ptrExpr(Number(1))}},
							{Op: OpReturn},
						},
					},
				},
			},
			wantText: "promise",
		},
		{
			name: "missing_return_in_non_void",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{},
				Entry:         "main",
				Functions: []Function{
					{Name: "f", Params: []Param{}, Result: TypeNumber, Body: []Stmt{}},
					{Name: "main", Params: []Param{}, Result: TypeVoid, Body: []Stmt{{Op: OpReturn}}},
				},
			},
			wantText: "return",
		},
		{
			name: "break_outside_loop",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{},
				Entry:         "main",
				Functions: []Function{
					{Name: "main", Params: []Param{}, Result: TypeVoid, Body: []Stmt{{Op: OpBreak, Target: 1}, {Op: OpReturn}}},
				},
			},
			wantText: "break",
		},
		{
			name: "set_immutable_local",
			mod: &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{},
				Entry:         "main",
				Functions: []Function{
					{
						Name:   "main",
						Params: []Param{},
						Result: TypeVoid,
						Body: []Stmt{
							{Op: OpLet, Name: "c", Mutable: false, Value: ptrExpr(Number(1))},
							{Op: OpSet, Name: "c", Value: ptrExpr(Number(2))},
							{Op: OpReturn},
						},
					},
				},
			},
			wantText: "可变",
		},
	}

	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.mod)
			if err == nil {
				t.Fatalf("负面用例 %s 应被 Verify 拒绝", tc.name)
			}
			if tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("负面用例 %s 错误 %q 未包含期望片段 %q", tc.name, err.Error(), tc.wantText)
			}
		})
	}
}
