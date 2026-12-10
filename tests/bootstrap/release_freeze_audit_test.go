package bootstraptest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/release"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS151ReleaseV1VersionFreezeAndCLIContract 核对：
//  1. 历史 Runtime ABI 版本（v1/v2/v3）仍可识别且保持向后兼容；
//  2. 当前编译器契约（NIR Schema 7 / tynel-nir/7、Runtime ABI v4、Native ABI、Stdlib 17 模块）与
//     docs/release-manifest.json 保持一致；
//  3. ./bin/tynel version 与 ./bin/tynel version --json 输出与当前编译器及 Release Manifest 完全一致。
func TestS151ReleaseV1VersionFreezeAndCLIContract(t *testing.T) {
	// 1. 历史 ABI 版本兼容性
	if got := abi.VersionString(); got != "tynel-runtime-abi/1" {
		t.Fatalf("abi.VersionString() = %q, want tynel-runtime-abi/1", got)
	}
	if got := abi.VersionV2String(); got != "tynel-runtime-abi/2" {
		t.Fatalf("abi.VersionV2String() = %q, want tynel-runtime-abi/2", got)
	}
	if got := abi.VersionV3String(); got != "tynel-runtime-abi/3" {
		t.Fatalf("abi.VersionV3String() = %q, want tynel-runtime-abi/3", got)
	}

	// 2. 当前冻结基线（NIR Schema 7 / Runtime ABI v4）
	if nir.SchemaVersion != 7 {
		t.Fatalf("nir.SchemaVersion = %d, want 7", nir.SchemaVersion)
	}
	if nir.ContractVersion != "tynel-nir/7" {
		t.Fatalf("nir.ContractVersion = %q, want tynel-nir/7", nir.ContractVersion)
	}
	if got := abi.VersionV4String(); got != "tynel-runtime-abi/4" {
		t.Fatalf("abi.VersionV4String() = %q, want tynel-runtime-abi/4", got)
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

	// 3. 与 docs/release-manifest.json 契约对齐
	root := repoRoot(t)
	manifestRaw, err := os.ReadFile(filepath.Join(root, "docs", "release-manifest.json"))
	if err != nil {
		t.Fatalf("读取 docs/release-manifest.json 失败：%v", err)
	}
	var manifest struct {
		NIR struct {
			SchemaVersion   int    `json:"schemaVersion"`
			ContractVersion string `json:"contractVersion"`
		} `json:"nir"`
		RuntimeABI struct {
			Latest    string `json:"latest"`
			NativeABI string `json:"nativeAbi"`
		} `json:"runtimeAbi"`
		StandardLibrary struct {
			Version     string `json:"version"`
			ModuleCount int    `json:"moduleCount"`
			Digest      string `json:"digest"`
		} `json:"standardLibrary"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("解析 docs/release-manifest.json 失败：%v", err)
	}
	if manifest.NIR.SchemaVersion != nir.SchemaVersion || manifest.NIR.ContractVersion != nir.ContractVersion {
		t.Fatalf("release-manifest NIR 契约 (%d / %q) 与编译器 (%d / %q) 不一致",
			manifest.NIR.SchemaVersion, manifest.NIR.ContractVersion, nir.SchemaVersion, nir.ContractVersion)
	}
	if manifest.RuntimeABI.Latest != abi.VersionV4String() {
		t.Fatalf("release-manifest RuntimeABI = %q, want %q", manifest.RuntimeABI.Latest, abi.VersionV4String())
	}
	if manifest.RuntimeABI.NativeABI != natives.VersionString() {
		t.Fatalf("release-manifest NativeABI = %q, want %q", manifest.RuntimeABI.NativeABI, natives.VersionString())
	}
	if manifest.StandardLibrary.Version != stdlib.VersionString() || manifest.StandardLibrary.ModuleCount != len(stdlib.Modules()) || manifest.StandardLibrary.Digest != stdlib.Digest() {
		t.Fatalf("release-manifest Stdlib (%q, %d, %s) 与编译器 (%q, %d, %s) 不一致",
			manifest.StandardLibrary.Version, manifest.StandardLibrary.ModuleCount, manifest.StandardLibrary.Digest,
			stdlib.VersionString(), len(stdlib.Modules()), stdlib.Digest())
	}

	// 4. 核对 tynel version 与 tynel version --json 输出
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

	jsonCmd := exec.Command(bin, "version", "--json")
	jsonCmd.Dir = root
	jsonOut, err := jsonCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tynel version --json 执行失败：%v\n%s", err, string(jsonOut))
	}
	var ver struct {
		NIRSchema     int    `json:"nirSchema"`
		NIRContract   string `json:"nirContract"`
		RuntimeABI    string `json:"runtimeABI"`
		RuntimeABIV2  string `json:"runtimeABIV2"`
		RuntimeABIV3  string `json:"runtimeABIV3"`
		RuntimeABIV4  string `json:"runtimeABIV4"`
		NativeABI     string `json:"nativeABI"`
		StdlibVersion string `json:"stdlibVersion"`
		StdlibModules int    `json:"stdlibModules"`
		StdlibDigest  string `json:"stdlibDigest"`
	}
	if err := json.Unmarshal(jsonOut, &ver); err != nil {
		t.Fatalf("解析 tynel version --json 失败：%v\n%s", err, string(jsonOut))
	}
	if ver.NIRSchema != nir.SchemaVersion || ver.NIRContract != nir.ContractVersion {
		t.Errorf("version --json NIR = (%d, %q), want (%d, %q)", ver.NIRSchema, ver.NIRContract, nir.SchemaVersion, nir.ContractVersion)
	}
	if ver.RuntimeABIV4 != abi.VersionV4String() {
		t.Errorf("version --json runtimeABIV4 = %q, want %q", ver.RuntimeABIV4, abi.VersionV4String())
	}
	if ver.StdlibVersion != stdlib.VersionString() || ver.StdlibModules != len(stdlib.Modules()) || ver.StdlibDigest != stdlib.Digest() {
		t.Errorf("version --json stdlib = (%q, %d, %s), want (%q, %d, %s)",
			ver.StdlibVersion, ver.StdlibModules, ver.StdlibDigest,
			stdlib.VersionString(), len(stdlib.Modules()), stdlib.Digest())
	}
}
