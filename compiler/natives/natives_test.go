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
	if len(all) != 67 {
		t.Fatalf("原生绑定总数应为 67（22 math + 21 text + 3 process + 4 io + 17 collections），实际 %d", len(all))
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
		if !SupportsTarget(b, DefaultTarget) {
			t.Errorf("%s 应声明支持 %s", b.ID, DefaultTarget)
		}
	}
	for _, e := range []Effect{EffectPure, EffectIO, EffectProcess, EffectAlloc, EffectRead, EffectMutate} {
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
	if len(Digest()) != 64 {
		t.Fatalf("摘要长度应为 64：%q", Digest())
	}
	if VersionString() != "tynel-native-abi/1" {
		t.Fatalf("版本串不对：%q", VersionString())
	}
}
