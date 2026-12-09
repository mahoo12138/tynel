package nir

import "testing"

func TestSchema6PromiseAsyncAwaitVerifyAndRoundTrip(t *testing.T) {
	const (
		errTypeID     = FirstComposite
		promNumID     = FirstComposite + 1
		promVoidID    = FirstComposite + 2
		arrPromNumID  = FirstComposite + 3
		arrNumID      = FirstComposite + 4
		promArrNumID  = FirstComposite + 5
	)
	num42 := Number(42)
	msg := String("boom")
	newErr := Expr{Op: OpNewError, Type: errTypeID, Operand: &msg}
	pRes := Expr{Op: OpPromiseResolve, Type: promNumID, Operand: &num42}
	pRej := Expr{Op: OpPromiseReject, Type: promNumID, Operand: &newErr}
	pVoid := Expr{Op: OpPromiseResolve, Type: promVoidID}
	callCompute := Expr{Op: OpCall, Function: "compute", Args: []Expr{Number(10)}}
	awaitCompute := Expr{Op: OpAwait, Type: TypeNumber, Operand: &callCompute}
	awaitVoid := Expr{Op: OpAwait, Type: TypeVoid, Operand: &pVoid}
	arrExpr := Expr{Op: OpLocal, Name: "arr"}
	allExpr := Expr{Op: OpPromiseAll, Type: promArrNumID, Operand: &arrExpr}
	raceExpr := Expr{Op: OpPromiseRace, Type: promNumID, Operand: &arrExpr}
	awaitAll := Expr{Op: OpAwait, Type: arrNumID, Operand: &allExpr}
	awaitRace := Expr{Op: OpAwait, Type: TypeNumber, Operand: &raceExpr}

	mod := &Module{
		SchemaVersion: SchemaVersion,
		Types: []TypeDef{
			{ID: errTypeID, Kind: TypeKindError},
			{ID: promNumID, Kind: TypeKindPromise, Element: TypeNumber},
			{ID: promVoidID, Kind: TypeKindPromise, Element: TypeVoid},
			{ID: arrPromNumID, Kind: TypeKindArray, Element: promNumID},
			{ID: arrNumID, Kind: TypeKindArray, Element: TypeNumber},
			{ID: promArrNumID, Kind: TypeKindPromise, Element: arrNumID},
		},
		Entry: "main",
		Functions: []Function{
			{
				Name:   "compute",
				Params: []Param{{Name: "x", Type: TypeNumber}},
				Result: promNumID,
				Async:  true,
				Body: []Stmt{
					{Op: OpLet, Name: "p", Value: &pRes},
					{Op: OpReturn, Value: &Expr{Op: OpAwait, Type: TypeNumber, Operand: &Expr{Op: OpLocal, Name: "p"}}},
				},
			},
			{
				Name:   "noopAsync",
				Result: promVoidID,
				Async:  true,
				Body: []Stmt{
					{Op: OpDiscard, Value: &awaitVoid},
					{Op: OpReturn},
				},
			},
			{
				Name:   "main",
				Result: TypeVoid,
				Body: []Stmt{
					{Op: OpLet, Name: "v", Value: &awaitCompute},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "v"}},
					{Op: OpArray, Name: "arr", Type: arrPromNumID, Items: []Expr{pRes, pRej}},
					{Op: OpLet, Name: "all", Value: &awaitAll},
					{Op: OpLet, Name: "first", Value: &awaitRace},
					{Op: OpPrint, Value: &Expr{Op: OpLocal, Name: "first"}},
					{Op: OpDiscard, Value: &Expr{Op: OpLocal, Name: "all"}},
					{Op: OpReturn},
				},
			},
		},
	}

	if err := Verify(mod); err != nil {
		t.Fatalf("合法 Schema 6 模块应通过 Verify，实际：%v", err)
	}
	raw, err := EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes 失败：%v", err)
	}
	decoded, err := DecodeBytes(raw, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 失败：%v", err)
	}
	if err := Verify(decoded); err != nil {
		t.Fatalf("往返后 Verify 失败：%v", err)
	}

	// 验证 v5 → 当前 SchemaVersion 自动迁移
	v5 := &Module{
		SchemaVersion: 5,
		Types:         []TypeDef{},
		Entry:         "main",
		Functions:     []Function{{Name: "main", Result: TypeVoid, Body: []Stmt{{Op: OpReturn}}}},
	}
	if err := Migrate(v5); err != nil || v5.SchemaVersion != SchemaVersion || v5.OriginalSchemaVersion != 5 {
		t.Fatalf("v5 迁移失败：err=%v schema=%d orig=%d", err, v5.SchemaVersion, v5.OriginalSchemaVersion)
	}

	// 负向：async 函数返回非 promise 必须被拒绝
	badAsync := &Module{
		SchemaVersion: SchemaVersion,
		Types:         []TypeDef{},
		Entry:         "main",
		Functions: []Function{
			{Name: "bad", Result: TypeNumber, Async: true, Body: []Stmt{{Op: OpReturn, Value: &num42}}},
			{Name: "main", Result: TypeVoid, Body: []Stmt{{Op: OpReturn}}},
		},
	}
	if err := Verify(badAsync); err == nil {
		t.Fatal("async 函数返回非 promise 应被 Verify 拒绝")
	}
}
