//go:build tynelgc

package tynel

import (
	"encoding/json"
	"math"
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
	if len(nativeSupportMap) != 66 || len(objectNativeSupportMap) != 19 || len(polymorphicCollectionNatives) != 16 {
		t.Fatalf("分派表数量异常：direct=%d object=%d collection=%d",
			len(nativeSupportMap), len(objectNativeSupportMap), len(polymorphicCollectionNatives))
	}
	if len(seen) != 101 {
		t.Fatalf("Native ABI v1 绑定总数为 %d，期望 101", len(seen))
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
