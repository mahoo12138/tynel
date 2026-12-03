package native

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS134DeterministicBuildIdentityAndDebugInfo 验证：
// 1. 相同 NIR 与目标配置多次构建产出完全一致的构建身份哈希与 ArtifactSHA256；
// 2. 切换目标平台或 Debug 开关必然改变构建身份；
// 3. Debug 构建产出的原生二进制可被 internal/debuginfo.OpenBinary 完整解析（含 DWARF、Tynel 标记与构建记录）；
// 4. Runtime ABI v1 与 v2 向后兼容，且 C99 ABI 头文件生成严格确定、零 Go 内部类型泄漏。
func TestS134DeterministicBuildIdentityAndDebugInfo(t *testing.T) {
	root := repoRoot(t)
	input := filepath.Join(root, "examples", "ir", "add.nir.json")
	outDir := t.TempDir()
	hostTarget := runtime.GOOS + "/" + runtime.GOARCH

	rec1, err := build.Run(build.Options{
		Root:   root,
		Target: hostTarget,
		Input:  input,
		Output: filepath.Join(outDir, "add_run1"),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("首次构建失败：%v", err)
	}

	rec2, err := build.Run(build.Options{
		Root:   root,
		Target: hostTarget,
		Input:  input,
		Output: filepath.Join(outDir, "add_run2"),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("二次构建失败：%v", err)
	}

	if rec1.Identity.Hash == "" || rec1.Identity.Hash != rec2.Identity.Hash {
		t.Fatalf("构建身份不确定：run1=%q run2=%q", rec1.Identity.Hash, rec2.Identity.Hash)
	}
	if rec1.Identity.ArtifactSHA256 != rec2.Identity.ArtifactSHA256 {
		t.Fatalf("ArtifactSHA256 不确定：run1=%q run2=%q", rec1.Identity.ArtifactSHA256, rec2.Identity.ArtifactSHA256)
	}

	// 切换目标应改变构建身份
	crossTarget := "linux/amd64"
	if hostTarget == crossTarget {
		crossTarget = "darwin/arm64"
	}
	recCross, err := build.Run(build.Options{
		Root:   root,
		Target: crossTarget,
		Input:  input,
		Output: filepath.Join(outDir, "add_cross"),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("跨目标构建失败：%v", err)
	}
	if recCross.Identity.Hash == rec1.Identity.Hash {
		t.Fatalf("不同目标不应共享相同构建身份：%q", recCross.Identity.Hash)
	}

	// Debug 构建应改变构建身份并产出可解析的 DWARF 与符号表
	debugOut := filepath.Join(outDir, "add_debug")
	recDebug, err := build.Run(build.Options{
		Root:   root,
		Target: hostTarget,
		Input:  input,
		Output: debugOut,
		Debug:  true,
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("Debug 构建失败：%v", err)
	}
	if recDebug.Identity.Hash == rec1.Identity.Hash {
		t.Fatalf("Debug 与非 Debug 构建不应共享相同构建身份：%q", recDebug.Identity.Hash)
	}

	opened, err := debuginfo.OpenBinary(debugOut)
	if err != nil {
		t.Fatalf("debuginfo.OpenBinary 失败：%v", err)
	}
	if !opened.IsTynel {
		t.Errorf("Debug 二进制未被识别为 Tynel 产物")
	}
	if !opened.DebugBuild {
		t.Errorf("Debug 二进制未被标记为 DebugBuild")
	}
	if !opened.HasDWARF {
		t.Errorf("Debug 二进制缺少 DWARF 调试段")
	}
	if opened.BuildRecord == nil || opened.BuildRecord.IdentityHash != recDebug.Identity.Hash {
		t.Errorf("Debug 二进制伴随构建记录不匹配：%+v", opened.BuildRecord)
	}
	if len(opened.Symbols) == 0 {
		t.Errorf("Debug 二进制符号表为空")
	}

	// Runtime ABI v1/v2 向后兼容与确定性 C99 头文件导出校验
	v1 := abi.Current()
	v2 := abi.CurrentV2()
	if len(v2.Exits) < len(v1.Exits) {
		t.Fatalf("ABI v2 退出码数量 (%d) 小于 v1 (%d)", len(v2.Exits), len(v1.Exits))
	}
	for i := range v1.Exits {
		if v2.Exits[i].Code != v1.Exits[i].Code {
			t.Errorf("ABI v2 退出码[%d]=%d 与 v1=%d 不兼容", i, v2.Exits[i].Code, v1.Exits[i].Code)
		}
	}
	h1 := abi.EmitCHeader()
	h2 := abi.EmitCHeader()
	if h1 != h2 {
		t.Fatalf("abi.EmitCHeader() 非确定性输出")
	}
	for _, forbidden := range []string{"go.runtime", "runtime.g", "ir.Node", "interface{}"} {
		if strings.Contains(h1, forbidden) {
			t.Errorf("ABI v2 C 头文件泄漏了 Go 内部符号 %q", forbidden)
		}
	}
}
