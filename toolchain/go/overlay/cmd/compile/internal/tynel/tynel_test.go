//go:build tynelgc

package tynel

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestDecodeModuleVersionsAndLegacyTypeIDs(t *testing.T) {
	v1 := []byte(`{
		"schemaVersion": 1,
		"entry": "main",
		"functions": [
			{"name": "id", "params": [{"name": "x", "type": "number"}, {"name": "b", "type": "bool"}], "result": "number", "body": []},
			{"name": "main", "params": [], "result": "void", "body": []}
		]
	}`)
	m1, err := decodeModule(v1)
	if err != nil {
		t.Fatalf("schema 1 解码失败：%v", err)
	}
	if m1.Functions[0].Params[0].Type != typeNumber || m1.Functions[0].Params[1].Type != typeBool || m1.Functions[1].Result != typeVoid {
		t.Fatalf("旧版字符串类型名映射错误：%+v", m1.Functions)
	}

	v3 := []byte(`{
		"schemaVersion": 3,
		"entry": "main",
		"functions": [
			{"name": "main", "params": [], "result": 3, "body": [{"op": "return"}]}
		]
	}`)
	m3, err := decodeModule(v3)
	if err != nil {
		t.Fatalf("schema 3 解码失败：%v", err)
	}
	if m3.Functions[0].Result != typeVoid {
		t.Fatalf("schema 3 整数类型 ID 映射错误：%+v", m3.Functions[0])
	}

	v4 := []byte(`{
		"schemaVersion": 4,
		"globals": [
			{"name": "base", "type": 1}
		],
		"entry": "main",
		"functions": [
			{
				"name": "main",
				"params": [],
				"result": 3,
				"body": [
					{"op": "setGlobal", "name": "base", "value": {"op": "number", "bits": "0x4024000000000000"}},
					{"op": "print", "value": {"op": "global", "name": "base"}},
					{"op": "setField", "object": {"op": "local", "name": "p"}, "name": "x", "value": {"op": "number", "bits": "0x3ff0000000000000"}},
					{"op": "setIndex", "object": {"op": "local", "name": "xs"}, "index": {"op": "number", "bits": "0x0000000000000000"}, "value": {"op": "number", "bits": "0x4000000000000000"}},
					{"op": "return"}
				]
			}
		]
	}`)
	m4, err := decodeModule(v4)
	if err != nil {
		t.Fatalf("schema 4 解码失败：%v", err)
	}
	if len(m4.Globals) != 1 || m4.Globals[0].Name != "base" || m4.Globals[0].Type != typeNumber {
		t.Fatalf("schema 4 globals 字段解析错误：%+v", m4.Globals)
	}
	if len(m4.Functions[0].Body) != 5 || m4.Functions[0].Body[0].Op != "setGlobal" || m4.Functions[0].Body[1].Value.Op != "global" || m4.Functions[0].Body[2].Object == nil || m4.Functions[0].Body[3].Index == nil {
		t.Fatalf("schema 4 setGlobal/global/setField/setIndex 字段解析错误：%+v", m4.Functions[0].Body)
	}

	// 非法 schemaVersion 与空函数列表必须拒绝。
	if _, err := decodeModule([]byte(`{"schemaVersion": 99, "entry": "main", "functions": [{"name": "main"}]}`)); err == nil {
		t.Fatal("不支持的 schemaVersion 应被拒绝")
	}
	if _, err := decodeModule([]byte(`{"schemaVersion": 3, "entry": "main", "functions": []}`)); err == nil {
		t.Fatal("空函数列表应被拒绝")
	}
	if _, err := decodeModule([]byte(`{"schemaVersion": 3, "entry": "main", "functions": [{"name": "main", "result": "wat"}]}`)); err == nil {
		t.Fatal("非法类型字段应被拒绝")
	}
}

func TestExprLiteralExtractors(t *testing.T) {
	// false 与缺字段必须可区分。
	if v, ok := (&expr{Value: json.RawMessage("false")}).BoolValue(); !ok || v {
		t.Fatalf("false 字面量解析错误：v=%v ok=%v", v, ok)
	}
	if v, ok := (&expr{Value: json.RawMessage("true")}).BoolValue(); !ok || !v {
		t.Fatalf("true 字面量解析错误：v=%v ok=%v", v, ok)
	}
	if _, ok := (&expr{}).BoolValue(); ok {
		t.Fatal("缺失的 bool value 不应返回 ok=true")
	}

	// 空字符串与缺字段必须可区分。
	if s, ok := (&expr{Value: json.RawMessage(`""`)}).StringValue(); !ok || s != "" {
		t.Fatalf("空字符串字面量解析错误：s=%q ok=%v", s, ok)
	}
	if s, ok := (&expr{Value: json.RawMessage(`"你好😀"`)}).StringValue(); !ok || s != "你好😀" {
		t.Fatalf("UTF-8 字符串字面量解析错误：s=%q ok=%v", s, ok)
	}
	if _, ok := (&expr{}).StringValue(); ok {
		t.Fatal("缺失的 string value 不应返回 ok=true")
	}
}

func TestBitsAndBridgeIndex(t *testing.T) {
	negZeroBits, err := parseBits("0x8000000000000000")
	if err != nil {
		t.Fatalf("解析负零位模式失败：%v", err)
	}
	if !needsBits(math.Float64frombits(negZeroBits)) {
		t.Error("负零必须走按位构造路径")
	}
	if !needsBits(math.NaN()) || !needsBits(math.Inf(1)) || !needsBits(math.Inf(-1)) {
		t.Error("NaN 与正负无穷必须走按位构造路径")
	}
	if needsBits(0.0) || needsBits(42.5) {
		t.Error("普通有限正值与正零不需要按位构造")
	}
	if _, err := parseBits("0x1234"); err == nil {
		t.Error("非 16 位十六进制 bits 应被拒绝")
	}

	// bridgeIndex 只接受非负整数数字字面量。
	if slot, ok := bridgeIndex(&expr{Op: "number", Bits: "0x4008000000000000"}); !ok || slot != 3 {
		t.Fatalf("bridgeIndex(3)=%d,%v，期望 3,true", slot, ok)
	}
	if _, ok := bridgeIndex(&expr{Op: "number", Bits: "0x3ff8000000000000"}); ok {
		t.Error("小数 1.5 不应被当作元组索引")
	}
	if _, ok := bridgeIndex(&expr{Op: "number", Bits: "0xbff0000000000000"}); ok {
		t.Error("负数 -1 不应被当作元组索引")
	}
}

func TestControlFlowHelpers(t *testing.T) {
	bothReturn := stmt{
		Op:   "if",
		Then: []stmt{{Op: "return"}},
		Else: []stmt{{Op: "return"}},
	}
	if !stmtReturns(bothReturn) {
		t.Error("两臂均返回的 if 应判定为返回")
	}
	oneArm := stmt{
		Op:   "if",
		Then: []stmt{{Op: "return"}},
	}
	if stmtReturns(oneArm) {
		t.Error("单臂 if 不应判定为必然返回")
	}

	targets := make(map[int]bool)
	collectJumpTargets([]stmt{
		{
			Op: "while",
			ID: 1,
			Body: []stmt{
				{
					Op: "while",
					ID: 2,
					Body: []stmt{
						{Op: "if", Then: []stmt{{Op: "break", Target: 1}}, Else: []stmt{{Op: "continue", Target: 2}}},
					},
				},
			},
		},
	}, targets)
	if !targets[1] || !targets[2] || len(targets) != 2 {
		t.Fatalf("collectJumpTargets 收集结果不符：%+v", targets)
	}
}

func TestNativeABIDispatchCompletenessAndDisjointness(t *testing.T) {
	seen := make(map[string]string, 101)
	for id, fn := range nativeSupportMap {
		if fn == "" {
			t.Errorf("nativeSupportMap[%q] 为空", id)
		}
		seen[id] = "direct"
	}
	for id, fn := range objectNativeSupportMap {
		if fn == "" {
			t.Errorf("objectNativeSupportMap[%q] 为空", id)
		}
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 objectNativeSupportMap", id, prev)
		}
		seen[id] = "object"
	}
	for _, id := range polymorphicCollectionNatives {
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 polymorphicCollectionNatives", id, prev)
		}
		seen[id] = "collection"
	}
	for _, id := range jsonFactoryNatives {
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 jsonFactoryNatives", id, prev)
		}
		seen[id] = "jsonFactory"
	}
	for _, id := range asyncWrappedNatives {
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 asyncWrappedNatives", id, prev)
		}
		seen[id] = "async"
	}
	for id, fn := range netAsyncSupportMap {
		if fn == "" {
			t.Errorf("netAsyncSupportMap[%q] 为空", id)
		}
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 netAsyncSupportMap", id, prev)
		}
		seen[id] = "net"
	}
	for _, id := range syncWrappedNatives {
		if prev, dup := seen[id]; dup {
			t.Errorf("Native ID %q 同时出现在 %s 与 syncWrappedNatives", id, prev)
		}
		seen[id] = "sync"
	}
	if len(nativeSupportMap) != 124 || len(objectNativeSupportMap) != 56 || len(polymorphicCollectionNatives) != 37 || len(jsonFactoryNatives) != 6 || len(asyncWrappedNatives) != 24 || len(netAsyncSupportMap) != 14 || len(syncWrappedNatives) != 41 {
		t.Fatalf("分派表数量异常：direct=%d object=%d collection=%d jsonFactory=%d async=%d net=%d sync=%d",
			len(nativeSupportMap), len(objectNativeSupportMap), len(polymorphicCollectionNatives), len(jsonFactoryNatives), len(asyncWrappedNatives), len(netAsyncSupportMap), len(syncWrappedNatives))
	}
	if len(seen) != 302 {
		t.Fatalf("Native ABI v1 绑定总数为 %d，期望 302", len(seen))
	}
}

func TestGoIRAdapterOperatorMaps(t *testing.T) {
	for _, op := range []string{"+", "-", "*", "/"} {
		if binaryOps[op] == 0 {
			t.Errorf("binaryOps[%q] 未初始化", op)
		}
	}
	for _, op := range []string{"<", "<=", ">", ">=", "===", "!=="} {
		if compareOps[op] == 0 {
			t.Errorf("compareOps[%q] 未初始化", op)
		}
	}
	if irOpAdd == 0 || irOpSub == 0 || irOpLT == 0 || irOpGE == 0 || irOpEQ == 0 {
		t.Fatal("基础 irOp 常量未初始化")
	}
}

func TestSignaturePreservesParamSymbolsAndBlankFallback(t *testing.T) {
	table := irNewPosTable()
	dummyType := new(irType)
	posAlpha := (&posMapper{
		table:     table,
		fileNames: map[string]string{},
		bases:     map[string]*irPosBase{},
	}).resolve(&nirPos{File: "calc.ts", Line: 1, Column: 15}, irDefaultPos())

	fAlpha := irNewField(posAlpha, paramSymbol("alpha"), dummyType)
	if fAlpha.Sym == nil || fAlpha.Sym.Name != "alpha" {
		t.Fatalf("具名参数符号应保留 alpha，实际 %+v", fAlpha.Sym)
	}
	if got := table.Pos(fAlpha.Pos); got.Filename() != "calc.ts" || got.Line() != 1 || got.Col() != 15 {
		t.Fatalf("参数声明位置不符：%v", got)
	}
	if paramSymbol("_") != nil || paramSymbol("") != nil {
		t.Fatalf("空名或 _ 占位参数应回退为 nil Sym，实际 %+v / %+v", paramSymbol("_"), paramSymbol(""))
	}
}

func TestPosMapperNormalizationAndPosTableRoundTrip(t *testing.T) {
	// 1. 多文件嵌套绝对路径剥离公共目录前缀，不把宿主绝对目录写入 FileTable。
	m := &module{
		SchemaVersion: 3,
		Entry:         "main",
		Functions: []function{
			{
				Name: "m1$discount",
				Pos:  &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 4, Column: 1},
				Body: []stmt{
					{
						Op:    "return",
						Pos:   &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 5, Column: 3},
						Value: &expr{Op: "param", Name: "x", Pos: &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 5, Column: 10}},
					},
				},
			},
			{
				Name: "__init",
				Body: []stmt{
					{Op: "print", Pos: &nirPos{File: "/Users/alice/work/quote/main.ts", Line: 10, Column: 1}},
					{Op: "print", Pos: &nirPos{File: "/Users/alice/work/quote/main.ts", Line: 12, Column: 1}},
				},
			},
		},
		Debug: &debugInfo{
			Functions: []debugFunction{
				{
					Function: "m1$discount",
					Scopes: []debugScope{{
						ID: 1, Parent: 0, Kind: "function",
						Start: &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 4, Column: 1},
						End:   &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 6, Column: 2},
					}},
				},
				{
					// 模拟多文件合并中 __init 根作用域记录的是首个初始化模块而非主文件。
					Function: "__init",
					Scopes: []debugScope{{
						ID: 1, Parent: 0, Kind: "function",
						Start: &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 1, Column: 1},
						End:   &nirPos{File: "/Users/alice/work/quote/lib/discount.ts", Line: 7, Column: 1},
					}},
				},
			},
		},
	}

	table := irNewPosTable()
	pm := newPosMapperWithTable(m, table)

	fnPos := pm.funcPos(m.Functions[0])
	endPos := pm.funcEndPos(m.Functions[0], fnPos)
	stmtPos := pm.resolve(m.Functions[0].Body[0].Pos, fnPos)
	initPos := pm.funcPos(m.Functions[1])
	initEnd := pm.funcEndPos(m.Functions[1], initPos)

	pFn := table.Pos(fnPos)
	if pFn.Filename() != "lib/discount.ts" || pFn.AbsFilename() != "lib/discount.ts" || pFn.Line() != 4 || pFn.Col() != 1 {
		t.Fatalf("discount 函数位置不符：%v (abs=%q)", pFn, pFn.AbsFilename())
	}
	pEnd := table.Pos(endPos)
	if pEnd.Filename() != "lib/discount.ts" || pEnd.Line() != 6 || pEnd.Col() != 2 {
		t.Fatalf("discount 结束位置不符：%v", pEnd)
	}
	pStmt := table.Pos(stmtPos)
	if pStmt.Filename() != "lib/discount.ts" || pStmt.Line() != 5 || pStmt.Col() != 3 {
		t.Fatalf("discount 语句位置不符：%v", pStmt)
	}
	if pFn.Base() != pStmt.Base() || pFn.FileIndex() != pEnd.FileIndex() {
		t.Fatalf("同一文件应复用同一个 PosBase 与 FileIndex")
	}

	pInit := table.Pos(initPos)
	if pInit.Filename() != "main.ts" || pInit.Line() != 10 || pInit.Col() != 1 {
		t.Fatalf("__init 起始位置应回退至首条语句 main.ts:10:1，实际 %v", pInit)
	}
	pInitEnd := table.Pos(initEnd)
	if pInitEnd.Filename() != "main.ts" || pInitEnd.Line() != 12 || pInitEnd.Col() != 1 {
		t.Fatalf("__init 结束位置跨文件时应取末条语句 main.ts:12:1，实际 %v", pInitEnd)
	}

	fileTable := table.FileTable()
	if len(fileTable) != 2 || fileTable[0] != "lib/discount.ts" || fileTable[1] != "main.ts" {
		t.Fatalf("PosTable.FileTable 异常：%v", fileTable)
	}
	for _, f := range fileTable {
		if strings.Contains(f, "/Users/") || strings.HasPrefix(f, "/") {
			t.Errorf("FileTable 不应包含宿主绝对路径：%q", f)
		}
	}
}

func TestPosMapperSingleFileRelativeAndInvalidFallbacks(t *testing.T) {
	// 单文件绝对路径应剥离为纯文件名；无效/负行列/空文件名不得污染公共前缀或导致崩溃。
	m := &module{
		SchemaVersion: 3,
		Entry:         "main",
		Functions: []function{
			{
				Name: "main",
				Pos:  &nirPos{File: "/tmp/build-dir-123/add.ts", Line: 2, Column: 1},
				Body: []stmt{
					{Op: "return", Pos: &nirPos{File: "/bogus/not-counted.ts", Line: -5, Column: 1}},
					{Op: "return", Pos: &nirPos{File: "./rel/sub/../util.ts", Line: 9, Column: 0}},
				},
			},
		},
	}

	table := irNewPosTable()
	pm := newPosMapperWithTable(m, table)
	fallback := pm.funcPos(m.Functions[0])

	if p := table.Pos(fallback); p.Filename() != "add.ts" || p.Line() != 2 || p.Col() != 1 {
		t.Fatalf("单文件绝对路径规范化失败：%v", p)
	}

	// 各类非法位置必须稳定回退至 fallback，且不得触发负数回绕或 panic。
	invalids := []*nirPos{
		nil,
		{File: "", Line: 1, Column: 1},
		{File: "   ", Line: 1, Column: 1},
		{File: ".", Line: 1, Column: 1},
		{File: "/", Line: 1, Column: 1},
		{File: "add.ts", Line: 0, Column: 1},
		{File: "add.ts", Line: -10, Column: 1},
		{File: "add.ts", Line: 3, Column: -1},
	}
	for i, bad := range invalids {
		if got := pm.resolve(bad, fallback); got != fallback {
			t.Errorf("非法位置 #%d (%+v) 未回退到 fallback：%v", i, bad, got)
		}
	}

	// 合法相对路径且 column=0 允许通过，且清理 ./ 与 ..；Windows 分隔符也规范化为 /。
	relPos := pm.resolve(&nirPos{File: `.\\rel\\sub\\..\\util.ts`, Line: 9, Column: 0}, fallback)
	if p := table.Pos(relPos); p.Filename() != "rel/util.ts" || p.Line() != 9 || p.Col() != 0 {
		t.Fatalf("相对路径/省略列号解析异常：%v", p)
	}

	// 超大行列号由 Go src.MakePos 安全饱和截断，不得崩溃。
	huge := pm.resolve(&nirPos{File: "huge.ts", Line: 9_999_999, Column: 9_999}, fallback)
	if p := table.Pos(huge); p.Filename() != "huge.ts" || p.Line() == 0 {
		t.Fatalf("超大行列号未安全饱和：%v", p)
	}

	// posError 保留最内层精确位置，外层 errAt 不覆盖。
	innerErr := errAtf(relPos, "inner boom")
	wrapped := errAt(fallback, innerErr)
	var pe *posError
	if !errors.As(wrapped, &pe) || pe.pos != relPos {
		t.Fatalf("errAt 应保留最内层 posError 位置：got=%v want=%v", pe, relPos)
	}
}
