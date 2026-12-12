package natives

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotMatchesFixture(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "native-abi-v1.json"))
	if err != nil {
		t.Fatalf("读取 Native ABI 快照失败：%v", err)
	}
	got, err := Encode()
	if err != nil {
		t.Fatalf("编码 Native ABI 快照失败：%v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("Native ABI 快照与夹具不一致；契约变化需先更新版本或夹具。\n实际：\n%s", got)
	}
}

func TestAllBindingsWellFormed(t *testing.T) {
	all := All()
	if len(all) != 401 {
		t.Fatalf("原生绑定总数应为 401（22 math + 44 text + 8 process + 7 io + 38 collections + 12 path + 18 fs + 9 time + 10 test + 22 bytes + 3 crypto + 9 json + 38 async + 14 encoding + 10 regex + 14 net + 61 sync + 31 app + 9 gfx），实际 %d", len(all))
	}
	seen := make(map[string]bool, len(all))
	for _, b := range all {
		if b.ID == "" || !strings.HasPrefix(b.ID, "tynel.") {
			t.Errorf("非法 Native ID：%q", b.ID)
		}
		if seen[b.ID] {
			t.Errorf("重复 Native ID：%q", b.ID)
		}
		seen[b.ID] = true
		if _, err := b.ParamPatterns(); err != nil {
			t.Errorf("%s 参数模式不合法：%v", b.ID, err)
		}
		res, err := b.ResultPattern()
		if err != nil {
			t.Errorf("%s 返回值模式不合法：%v", b.ID, err)
		} else if res.Kind == PatternBuiltin && res.Builtin == 0 {
			t.Errorf("%s 缺少返回类型", b.ID)
		}
		if !b.Effect.Valid() {
			t.Errorf("%s 副作用标记不对：%q", b.ID, b.Effect)
		}
		for _, targetName := range SupportedTargetNames() {
			if !SupportsTarget(b, targetName) {
				t.Errorf("%s 应声明支持分级目标 %s", b.ID, targetName)
			}
		}
	}
	specs := SupportedTargets()
	if len(specs) != 4 {
		t.Fatalf("SupportedTargets 数量应为 4，实际 %d", len(specs))
	}
	for _, spec := range specs {
		if spec.CGOEnabled != "0" {
			t.Errorf("目标 %s cgoEnabled 应为 0，实际 %q", spec.Name, spec.CGOEnabled)
		}
		if spec.Name == DefaultTarget {
			if spec.Tier != TargetTier1 || spec.Status != StatusCompileAndRunVerified {
				t.Errorf("主目标 %s 分级或状态不对：%+v", spec.Name, spec)
			}
		} else {
			if spec.Tier != TargetTier2 || spec.Status != StatusCrossCompileVerified {
				t.Errorf("二级目标 %s 分级或状态不对：%+v", spec.Name, spec)
			}
		}
	}
	for _, e := range []Effect{EffectPure, EffectIO, EffectProcess, EffectAlloc, EffectRead, EffectMutate, EffectClock} {
		if !e.Valid() {
			t.Errorf("Effect %q 应有效", e)
		}
	}
	if Effect("unknown").Valid() {
		t.Error("未知 Effect 不应有效")
	}
	if _, err := ParsePattern("void", nil, false); err == nil {
		t.Error("非返回位置不应接受 void")
	}
	if _, err := ParsePattern("array<void>", nil, true); err == nil {
		t.Error("array<void> 不应有效")
	}
	if _, err := ParsePattern("T", nil, true); err == nil {
		t.Error("未声明的类型参数 T 不应有效")
	}
	if p, err := ParsePattern("object{code:string,ok:bool,value:object{size:number}}", nil, true); err != nil || p.Kind != PatternObject || len(p.Fields) != 3 {
		t.Fatalf("嵌套对象模式应解析成功：%v (%+v)", err, p)
	}
	if p, err := ParsePattern("map<K,V>", []string{"K", "V"}, true); err != nil || p.Kind != PatternMap || p.Key == nil || p.Element == nil {
		t.Fatalf("map<K,V> 模式应解析成功：%v (%+v)", err, p)
	}
	if p, err := ParsePattern("set<T>", []string{"T"}, true); err != nil || p.Kind != PatternSet || p.Element == nil {
		t.Fatalf("set<T> 模式应解析成功：%v (%+v)", err, p)
	}
	if p, err := ParsePattern("optional<V>", []string{"V"}, true); err != nil || p.Kind != PatternOptional || p.Element == nil {
		t.Fatalf("optional<V> 模式应解析成功：%v (%+v)", err, p)
	}
	if p, err := ParsePattern("fn(T,T)=>number", []string{"T"}, false); err != nil || p.Kind != PatternFunc || len(p.Params) != 2 || p.Result == nil {
		t.Fatalf("fn(T,T)=>number 模式应解析成功：%v (%+v)", err, p)
	}
	for _, bad := range []string{"object{}", "object{b:string,a:number}", "object{a:string,a:number}", "object{ok:void}"} {
		if _, err := ParsePattern(bad, nil, true); err == nil {
			t.Errorf("非法对象模式 %q 不应被接受", bad)
		}
	}
	if len(Digest()) != 64 {
		t.Fatalf("摘要长度应为 64：%q", Digest())
	}
	if VersionString() != "tynel-native-abi/1" {
		t.Fatalf("版本串不对：%q", VersionString())
	}
}
