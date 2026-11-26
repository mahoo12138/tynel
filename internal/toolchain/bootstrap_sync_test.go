package toolchain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSyncCheckSuccessConflictAndMissingTarget(t *testing.T) {
	root, _, _ := newForkFixture(t)

	// 1. 默认锁定上游源码树干跑通过。
	rep, err := RunSyncCheck(ForkSyncOptions{Root: root})
	if err != nil {
		t.Fatalf("默认 sync-check 失败：%v", err)
	}
	if rep.Status != "ok" || rep.LockedVersion != "go1.27.3" || rep.CandidateVersion != "go1.27.3" || len(rep.Patches) != 1 || rep.Patches[0].Status != "ok" {
		t.Fatalf("sync-check 报告异常：%+v", rep)
	}

	// 2. 候选上游源码树出现漂移（不改动原锁定源码树）-> fork.sync-conflict 并输出冲突细节。
	drifted := t.TempDir()
	writeFile(t, filepath.Join(drifted, "VERSION"), "go1.28.0\n")
	writeFile(t, filepath.Join(drifted, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\n\nfunc Main() {\n\tcompletelyDifferent()\n}\n")
	repDrift, err := RunSyncCheck(ForkSyncOptions{Root: root, UpstreamSrc: drifted})
	wantDiagCode(t, err, "fork.sync-conflict")
	if repDrift == nil || repDrift.Status != "failed" || repDrift.CandidateVersion != "go1.28.0" {
		t.Fatalf("漂移报告异常：%+v", repDrift)
	}
	if len(repDrift.Patches) != 1 || repDrift.Patches[0].Status != "conflict" || repDrift.Patches[0].Conflict == "" {
		t.Fatalf("冲突补丁明细不完整：%+v", repDrift.Patches)
	}

	// 3. 候选上游源码树缺少补丁目标文件 -> fork.upstream-missing。
	missing := t.TempDir()
	writeFile(t, filepath.Join(missing, "VERSION"), "go1.28.0\n")
	repMiss, err := RunSyncCheck(ForkSyncOptions{Root: root, UpstreamSrc: missing})
	wantDiagCode(t, err, "fork.upstream-missing")
	if repMiss == nil || repMiss.Status != "failed" || len(repMiss.Patches) != 1 || repMiss.Patches[0].Status != "missing-target" {
		t.Fatalf("缺目标报告异常：%+v", repMiss)
	}
}

func TestValidateBootstrapGOROOTAndBuildTagActivation(t *testing.T) {
	// 1. 低于最低要求版本（go1.23 < go1.24）被拒绝。
	oldGo := t.TempDir()
	writeExec(t, filepath.Join(oldGo, "bin", "go"))
	writeFile(t, filepath.Join(oldGo, "VERSION"), "go1.23.9\n")
	_, err := validateBootstrapGOROOT(oldGo, "go1.24")
	wantDiagCode(t, err, "fork.bootstrap-invalid")

	// 2. 满足最低版本要求（go1.27.3 >= go1.24）通过。
	okGo := t.TempDir()
	writeExec(t, filepath.Join(okGo, "bin", "go"))
	writeFile(t, filepath.Join(okGo, "VERSION"), "go1.27.3\n")
	ver, err := validateBootstrapGOROOT(okGo, "go1.24")
	if err != nil || ver != "go1.27.3" {
		t.Fatalf("期望通过 go1.27.3，实际 ver=%q err=%v", ver, err)
	}

	// 3. enableBootstrapBuildTags 只解除 manifest.BuildTags 对应的守卫，保留其他标签。
	got := enableBootstrapBuildTags("//go:build tynelgc\n\npackage tynel\n", map[string]bool{"tynelgc": true})
	if strings.HasPrefix(got, "//go:build ") || !strings.Contains(got, "package tynel") {
		t.Fatalf("未正确激活 tynelgc 标签：%q", got)
	}
	kept := enableBootstrapBuildTags("//go:build unix\n\npackage main\n", map[string]bool{"tynelgc": true})
	if !strings.HasPrefix(kept, "//go:build unix") {
		t.Fatalf("不应改写无关 build tag：%q", kept)
	}
}

type fakeBootstrapRunner struct {
	calls []string
}

func (f *fakeBootstrapRunner) LookPath(name string) (string, error) { return name, nil }
func (f *fakeBootstrapRunner) Run(name string, args ...string) (Output, error) {
	return f.RunEnv(nil, name, args...)
}
func (f *fakeBootstrapRunner) RunEnv(env []string, name string, args ...string) (Output, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	// 1. 模拟 src/make.bash：在 stageDir 中产出 bin/go 与 pkg/tool/darwin_arm64/{compile,link,asm}。
	if name == "/bin/bash" && len(args) >= 4 {
		stageSrc := args[3]
		stageRoot := filepath.Dir(stageSrc)
		for _, rel := range []string{
			"bin/go",
			"pkg/tool/darwin_arm64/compile",
			"pkg/tool/darwin_arm64/link",
			"pkg/tool/darwin_arm64/asm",
		} {
			p := filepath.Join(stageRoot, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return Output{}, err
			}
			if err := os.WriteFile(p, []byte("boot-"+rel), 0o755); err != nil {
				return Output{}, err
			}
		}
		return Output{ExitCode: 0, Stdout: "Installed Go for darwin/arm64\n"}, nil
	}
	// 2. 模拟自举 go version
	if len(args) == 1 && args[0] == "version" {
		return Output{ExitCode: 0, Stdout: "go version go1.27.3 darwin/arm64\n"}, nil
	}
	// 3. 模拟构筑 toolexec 或 overlay compile
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			if err := os.WriteFile(args[i+1], []byte("built-bin-"+filepath.Base(args[len(args)-1])), 0o755); err != nil {
				return Output{}, err
			}
		}
	}
	return Output{ExitCode: 0}, nil
}

func TestBuildForkBootstrapAndRollbackToOverlay(t *testing.T) {
	root, lock, _ := newForkFixture(t)
	// 让测试 fixture 的 seed SDK bin/go 具备可执行权限，并补充带 //go:build tynelgc 的 overlay 源码与测试。
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	writeExec(t, filepath.Join(sdkDir, "bin", "go"))
	writeFile(t, filepath.Join(root, "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel", "inject.go"), "//go:build tynelgc\n\npackage tynel\n")
	writeFile(t, filepath.Join(root, "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel", "tynel_test.go"), "//go:build tynelgc\n\npackage tynel\n")

	runner := &fakeBootstrapRunner{}
	res, err := BuildForkBootstrap(ForkBootstrapOptions{Root: root, Runner: runner})
	if err != nil {
		t.Fatalf("BuildForkBootstrap 失败：%v", err)
	}
	if res.BuildMode != ForkBuildModeBootstrap || res.ToolchainVersion != ToolchainVersion || res.PatchSetSHA256 != lock.Fork.PatchSetSHA256 {
		t.Fatalf("自举结果不符：%+v", res)
	}

	// 验证自举树中补丁已应用且 overlay 已激活标签。
	patchedMain, err := os.ReadFile(filepath.Join(res.BootstrapDir, "src", "cmd", "compile", "internal", "gc", "main.go"))
	if err != nil || !strings.Contains(string(patchedMain), "tynelHook()") {
		t.Fatalf("自举树 gc/main.go 缺少补丁内容：%q %v", patchedMain, err)
	}
	bootInject, err := os.ReadFile(filepath.Join(res.BootstrapDir, "src", "cmd", "compile", "internal", "tynel", "inject.go"))
	if err != nil || strings.HasPrefix(string(bootInject), "//go:build ") {
		t.Fatalf("自举树 overlay 未激活标签：%q %v", bootInject, err)
	}

	// 验证戳记写入 source-bootstrap 且包含 upstream/ 与 patched/ 双源哈希。
	st, err := LoadForkStamp(filepath.Join(root, filepath.FromSlash(ForkStampPath)))
	if err != nil {
		t.Fatal(err)
	}
	if st.BuildMode != ForkBuildModeBootstrap {
		t.Fatalf("戳记 buildMode=%q，期望 %q", st.BuildMode, ForkBuildModeBootstrap)
	}
	if st.Sources["upstream/src/cmd/compile/internal/gc/main.go"] == "" ||
		st.Sources["patched/src/cmd/compile/internal/gc/main.go"] == "" ||
		st.Sources["upstream/src/cmd/compile/internal/gc/main.go"] == st.Sources["patched/src/cmd/compile/internal/gc/main.go"] {
		t.Fatalf("source-bootstrap 戳记双源哈希异常：%+v", st.Sources)
	}

	// 验证 toolchain.json 已切换 sdk 至自举树并保留 seed-sdk。
	rep, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	activeSDK, ok := rep.SDK()
	if !ok || activeSDK.Dir != res.BootstrapDir {
		t.Fatalf("激活 sdk 应指向自举树 %s，实际 %+v", res.BootstrapDir, activeSDK)
	}
	seedSDK, ok := rep.SeedSDK()
	if !ok || seedSDK.Dir != sdkDir {
		t.Fatalf("seed-sdk 应保留原锁定 SDK %s，实际 %+v", sdkDir, seedSDK)
	}

	// 执行 BuildForkOverlay 回滚至 overlay 模式，验证 toolchain.json 自动恢复原 SDK 且移除 seed-sdk。
	ovRes, err := BuildForkOverlay(ForkBuildOptions{Root: root, Runner: runner})
	if err != nil {
		t.Fatalf("从 source-bootstrap 回滚至 overlay 失败：%v", err)
	}
	if ovRes.BuildMode != ForkBuildModeOverlay {
		t.Fatalf("回滚后 buildMode=%q，期望 overlay", ovRes.BuildMode)
	}
	repAfter, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	restoredSDK, ok := repAfter.SDK()
	if !ok || restoredSDK.Dir != sdkDir {
		t.Fatalf("回滚后 sdk 应恢复为 %s，实际 %+v", sdkDir, restoredSDK)
	}
	if _, stillSeed := repAfter.SeedSDK(); stillSeed {
		t.Errorf("回滚后不应残留 seed-sdk 记录")
	}
}
