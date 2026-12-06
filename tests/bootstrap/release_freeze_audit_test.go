package bootstraptest

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/release"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS151ReleaseV1VersionFreezeAndCLIContract 核对正式发布基线的七维版本契约与
// ./bin/tynel version 输出完全一致，防止发布前发生静默漂移。
// 注：Stage 19/20 在保持 tynel-stdlib/1 兼容性主版本不变的前提下增量扩展了第 17 个模块（@tynel/sync）。
func TestS151ReleaseV1VersionFreezeAndCLIContract(t *testing.T) {
	if nir.SchemaVersion != 6 {
		t.Fatalf("nir.SchemaVersion = %d, want 6", nir.SchemaVersion)
	}
	if got := abi.VersionString(); got != "tynel-runtime-abi/1" {
		t.Fatalf("abi.VersionString() = %q, want tynel-runtime-abi/1", got)
	}
	if got := abi.VersionV2String(); got != "tynel-runtime-abi/2" {
		t.Fatalf("abi.VersionV2String() = %q, want tynel-runtime-abi/2", got)
	}
	if got := natives.VersionString(); got != "tynel-native-abi/1" {
		t.Fatalf("natives.VersionString() = %q, want tynel-native-abi/1", got)
	}
	if got := stdlib.VersionString(); got != "tynel-stdlib/1" {
		t.Fatalf("stdlib.VersionString() = %q, want tynel-stdlib/1", got)
	}
	if got := len(stdlib.Modules()); got != 17 {
		t.Fatalf("len(stdlib.Modules()) = %d, want 17", got)
	}
	if toolchain.ToolchainVersion != "tynel-toolchain/1" {
		t.Fatalf("toolchain.ToolchainVersion = %q, want tynel-toolchain/1", toolchain.ToolchainVersion)
	}
	if release.CurrentSchemaVersion != 3 {
		t.Fatalf("release.CurrentSchemaVersion = %d, want 3", release.CurrentSchemaVersion)
	}

	root := repoRoot(t)
	bin := ensureTynelBin(t, root)
	cmd := exec.Command(bin, "version")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tynel version 执行失败：%v\n%s", err, string(out))
	}
	text := string(out)
	for _, want := range []string{
		"tynel-toolchain/1",
		"tynel-stdlib/1",
		"17 个模块",
		"tynel-runtime-abi/1",
		"tynel-native-abi/1",
		"typescript-go",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("tynel version 输出缺少 %q：\n%s", want, text)
		}
	}
}
