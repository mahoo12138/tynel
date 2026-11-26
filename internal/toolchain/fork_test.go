package toolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func sha256Text(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func wantDiagCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %q，但返回 nil", code)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("期望诊断错误 %q，实际：%v", code, err)
	}
	if d.Code != code {
		t.Fatalf("错误码为 %q，期望 %q（%v）", d.Code, code, err)
	}
}

func writeJSONTest(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("序列化 %s 失败：%v", path, err)
	}
	writeFile(t, path, string(append(data, '\n')))
}

const sampleUpstreamFile = "package gc\n\nfunc Main() {\n\tstep1()\n\tstep2()\n}\n"

const samplePatch1 = `--- a/cmd/compile/internal/gc/main.go
+++ b/cmd/compile/internal/gc/main.go
@@ -2,5 +2,6 @@
 
 func Main() {
 	step1()
+	tynelHook()
 	step2()
 }
`

const samplePatch2 = `--- a/cmd/compile/internal/gc/main.go
+++ b/cmd/compile/internal/gc/main.go
@@ -3,5 +3,6 @@
 func Main() {
 	step1()
 	tynelHook()
+	tynelPost()
 	step2()
 }
`

// newForkFixture 构建一套完整的临时仓库树（锁文件 v2、清单、补丁、overlay、src/sdk 与准备报告）。
func newForkFixture(t *testing.T) (string, *Lock, *ForkManifest) {
	t.Helper()
	root := t.TempDir()

	patchRel := "toolchain/go/patches/0001-gc-hook.patch"
	overlayRel := "toolchain/go/overlay/cmd/compile/internal/tynel/inject.go"
	writeFile(t, filepath.Join(root, filepath.FromSlash(patchRel)), samplePatch1)
	writeFile(t, filepath.Join(root, filepath.FromSlash(overlayRel)), "package tynel\n")

	m := &ForkManifest{
		SchemaVersion:    ForkManifestSchemaVersion,
		ToolchainVersion: ToolchainVersion,
		UpstreamGo: ForkUpstreamGo{
			Version:      "go1.27.3",
			SourceTag:    "go1.27.3",
			SourceCommit: "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		},
		BuildTags: []string{"tynelgc"},
		Patches: []ForkPatch{{
			ID:               "0001-gc-hook",
			File:             patchRel,
			Subsystem:        "compile",
			TargetFiles:      []string{"src/cmd/compile/internal/gc/main.go"},
			Strip:            1,
			BaseDir:          "src",
			Reason:           "注入 Tynel 钩子",
			Tests:            []string{"./bridge/go/check"},
			UpstreamStrategy: "carry",
			SHA256:           sha256Text(samplePatch1),
		}},
		Overlays: []ForkOverlay{{
			Source:    overlayRel,
			Target:    "src/cmd/compile/internal/tynel/inject.go",
			Subsystem: "compile",
			Reason:    "独立 Tynel 编译后端包",
		}},
	}
	writeJSONTest(t, filepath.Join(root, filepath.FromSlash(ForkManifestPath)), m)

	digest, err := m.PatchSetDigest()
	if err != nil {
		t.Fatalf("计算补丁集摘要失败：%v", err)
	}

	lock := &Lock{SchemaVersion: LockSchemaVersion}
	lock.Go.Version = "go1.27.3"
	lock.Go.SourceTag = "go1.27.3"
	lock.Go.SourceCommit = "2aae1000ea1d4b28923b96db28acf4e3b99d6aff"
	lock.Go.License = "BSD-3-Clause"
	lock.Targets.Host = "darwin/arm64"
	lock.Targets.Primary = "darwin/arm64"
	lock.Fork = LockFork{
		ToolchainVersion: ToolchainVersion,
		Manifest:         ForkManifestPath,
		PatchSetSHA256:   digest,
		Patches: []LockPatch{{
			ID:     "0001-gc-hook",
			Path:   patchRel,
			SHA256: sha256Text(samplePatch1),
		}},
	}
	writeJSONTest(t, filepath.Join(root, filepath.FromSlash(LockPath)), lock)

	srcDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-src")
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	writeFile(t, filepath.Join(srcDir, "VERSION"), "go1.27.3\n")
	writeFile(t, filepath.Join(sdkDir, "VERSION"), "go1.27.3\n")
	writeFile(t, filepath.Join(srcDir, "src", "cmd", "compile", "internal", "gc", "main.go"), sampleUpstreamFile)
	writeFile(t, filepath.Join(sdkDir, "src", "cmd", "compile", "internal", "gc", "main.go"), sampleUpstreamFile)
	writeFile(t, filepath.Join(sdkDir, "bin", "go"), "#!/bin/sh\n")

	report := Report{
		SchemaVersion: 1,
		LockedVersion: "go1.27.3",
		Target:        "darwin/arm64",
		Installs: []Install{
			{
				Kind:  "sdk",
				Name:  "go1.27.3-sdk-darwin-arm64",
				Dir:   sdkDir,
				Tools: map[string]string{"go": filepath.Join(sdkDir, "bin", "go")},
			},
			{
				Kind: "src",
				Name: "go1.27.3-src",
				Dir:  srcDir,
			},
		},
	}
	writeJSONTest(t, filepath.Join(root, filepath.FromSlash(ReportPath)), report)

	return root, lock, m
}

// TestRepoForkManifestMatchesLock 验证真实仓库中的锁文件 v2 与补丁清单保持一致。
func TestRepoForkManifestMatchesLock(t *testing.T) {
	root, ok := FindRoot(".")
	if !ok {
		t.Fatal("无法从测试目录定位仓库根")
	}
	lock, err := LoadLock(filepath.Join(root, filepath.FromSlash(LockPath)))
	if err != nil {
		t.Fatalf("加载仓库锁文件失败：%v", err)
	}
	manifest, err := LoadForkManifest(root)
	if err != nil {
		t.Fatalf("加载仓库补丁清单失败：%v", err)
	}
	if err := VerifyForkAgainstLock(lock, manifest); err != nil {
		t.Fatalf("仓库锁文件与补丁清单不一致：%v", err)
	}
}

func TestLoadLockRejectsLegacyV1AndIncompleteFork(t *testing.T) {
	root, lock, _ := newForkFixture(t)
	lockPath := filepath.Join(root, filepath.FromSlash(LockPath))

	lock.SchemaVersion = 1
	writeJSONTest(t, lockPath, lock)
	_, err := LoadLock(lockPath)
	wantDiagCode(t, err, "lock.invalid")

	lock.SchemaVersion = LockSchemaVersion
	lock.Fork.PatchSetSHA256 = "not-a-hash"
	writeJSONTest(t, lockPath, lock)
	_, err = LoadLock(lockPath)
	wantDiagCode(t, err, "lock.incomplete")
}

func TestLoadForkManifestRejectsTamperedAndUnregisteredPatch(t *testing.T) {
	root, _, _ := newForkFixture(t)

	// 篡改补丁内容
	patchPath := filepath.Join(root, "toolchain", "go", "patches", "0001-gc-hook.patch")
	writeFile(t, patchPath, samplePatch1+"\n# tampered\n")
	_, err := LoadForkManifest(root)
	wantDiagCode(t, err, "fork.patch-mismatch")

	// 恢复补丁并放入未登记的游离补丁
	writeFile(t, patchPath, samplePatch1)
	writeFile(t, filepath.Join(root, "toolchain", "go", "patches", "9999-stray.patch"), "--- a/x\n+++ b/x\n")
	_, err = LoadForkManifest(root)
	wantDiagCode(t, err, "fork.unregistered-patch")
}

func TestLoadForkManifestRejectsInvalidMetadata(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m *ForkManifest)
		code   string
	}{
		{
			name:   "bad schemaVersion",
			mutate: func(m *ForkManifest) { m.SchemaVersion = 99 },
			code:   "fork.manifest-invalid",
		},
		{
			name:   "invalid subsystem",
			mutate: func(m *ForkManifest) { m.Patches[0].Subsystem = "linker-x" },
			code:   "fork.manifest-invalid",
		},
		{
			name:   "invalid strategy",
			mutate: func(m *ForkManifest) { m.Patches[0].UpstreamStrategy = "maybe" },
			code:   "fork.manifest-invalid",
		},
		{
			name:   "path traversal target",
			mutate: func(m *ForkManifest) { m.Patches[0].TargetFiles = []string{"../escape.go"} },
			code:   "fork.manifest-invalid",
		},
		{
			name:   "overlay collides with patch target",
			mutate: func(m *ForkManifest) { m.Overlays[0].Target = "src/cmd/compile/internal/gc/main.go" },
			code:   "fork.manifest-invalid",
		},
		{
			name: "missing overlay source",
			mutate: func(m *ForkManifest) {
				m.Overlays[0].Source = "toolchain/go/overlay/cmd/compile/internal/tynel/missing.go"
			},
			code: "fork.overlay-missing",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, _, m := newForkFixture(t)
			tc.mutate(m)
			writeJSONTest(t, filepath.Join(root, filepath.FromSlash(ForkManifestPath)), m)
			_, err := LoadForkManifest(root)
			wantDiagCode(t, err, tc.code)
		})
	}
}

func TestVerifyForkAgainstLockRejectsDrift(t *testing.T) {
	root, lock, m := newForkFixture(t)
	if err := VerifyForkAgainstLock(lock, m); err != nil {
		t.Fatalf("一致的夹具应通过校验：%v", err)
	}

	// 补丁集摘要不符
	badLock := *lock
	badLock.Fork.PatchSetSHA256 = strings.Repeat("0", 64)
	wantDiagCode(t, VerifyForkAgainstLock(&badLock, m), "fork.lock-mismatch")

	// 上游 Go 提交不符
	badCommit := *lock
	badCommit.Go.SourceCommit = strings.Repeat("f", 40)
	wantDiagCode(t, VerifyForkAgainstLock(&badCommit, m), "fork.lock-mismatch")

	// 锁文件补丁列表为空/不一致
	badPatches := *lock
	badPatches.Fork.Patches = []LockPatch{{
		ID:     "0001-gc-hook",
		Path:   "toolchain/go/patches/0001-gc-hook.patch",
		SHA256: strings.Repeat("1", 64),
	}}
	wantDiagCode(t, VerifyForkAgainstLock(&badPatches, m), "fork.lock-mismatch")
	_ = root
}

func TestVerifyForkPatchesSequentialAndDriftDetection(t *testing.T) {
	root, _, m := newForkFixture(t)
	srcDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-src")

	// 单补丁干跑通过，且不修改上游源文件。
	if err := VerifyForkPatches(root, srcDir, m); err != nil {
		t.Fatalf("单补丁干跑失败：%v", err)
	}
	got, err := os.ReadFile(filepath.Join(srcDir, "src", "cmd", "compile", "internal", "gc", "main.go"))
	if err != nil || string(got) != sampleUpstreamFile {
		t.Fatalf("补丁干跑不应修改上游源文件：%q %v", got, err)
	}

	// 串行应用第二条作用在同一文件的补丁。
	patch2Rel := "toolchain/go/patches/0002-gc-post.patch"
	writeFile(t, filepath.Join(root, filepath.FromSlash(patch2Rel)), samplePatch2)
	m.Patches = append(m.Patches, ForkPatch{
		ID:               "0002-gc-post",
		File:             patch2Rel,
		Subsystem:        "compile",
		TargetFiles:      []string{"src/cmd/compile/internal/gc/main.go"},
		Strip:            1,
		BaseDir:          "src",
		Reason:           "追加后置钩子",
		Tests:            []string{"./bridge/go/check"},
		UpstreamStrategy: "carry",
		SHA256:           sha256Text(samplePatch2),
	})
	if err := VerifyForkPatches(root, srcDir, m); err != nil {
		t.Fatalf("双补丁串行干跑失败：%v", err)
	}

	// 模拟上游文件漂移导致补丁失败（-F 0 严格上下文）。
	writeFile(t, filepath.Join(srcDir, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\nfunc Main() { changed() }\n")
	err = VerifyForkPatches(root, srcDir, m)
	wantDiagCode(t, err, "fork.patch-apply-failed")
}

type fakeForkRunner struct {
	calls    int
	lastEnv  []string
	lastArgs []string
	exitCode int
	stderr   string
}

func (f *fakeForkRunner) LookPath(name string) (string, error) { return name, nil }
func (f *fakeForkRunner) Run(name string, args ...string) (Output, error) {
	return f.RunEnv(nil, name, args...)
}
func (f *fakeForkRunner) RunEnv(env []string, name string, args ...string) (Output, error) {
	f.calls++
	f.lastEnv = env
	f.lastArgs = args
	if f.exitCode != 0 {
		return Output{ExitCode: f.exitCode, Stderr: f.stderr}, nil
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			if err := os.WriteFile(args[i+1], []byte("fake-fork-compile"), 0o755); err != nil {
				return Output{}, err
			}
		}
	}
	return Output{ExitCode: 0}, nil
}

func TestBuildForkOverlayWritesStampV2AndChecksSDKConsistency(t *testing.T) {
	root, lock, _ := newForkFixture(t)
	runner := &fakeForkRunner{}

	res, err := BuildForkOverlay(ForkBuildOptions{Root: root, Runner: runner})
	if err != nil {
		t.Fatalf("overlay 构筑失败：%v", err)
	}
	if runner.calls != 2 {
		t.Fatalf("应调用 2 次 go build（compile + toolexec），实际 %d 次", runner.calls)
	}
	if res.BuildMode != ForkBuildModeOverlay || res.ToolchainVersion != ToolchainVersion {
		t.Fatalf("构筑结果字段不对：%+v", res)
	}
	if res.ToolexecPath == "" || res.ToolexecSHA256 != sha256Text("fake-fork-compile") {
		t.Fatalf("工具包装构筑结果不对：%+v", res)
	}
	if res.PatchSetSHA256 != lock.Fork.PatchSetSHA256 {
		t.Errorf("补丁集摘要为 %s，期望 %s", res.PatchSetSHA256, lock.Fork.PatchSetSHA256)
	}

	st, err := LoadForkStamp(filepath.Join(root, filepath.FromSlash(ForkStampPath)))
	if err != nil {
		t.Fatalf("读取戳记失败：%v", err)
	}
	if st.SchemaVersion != ForkStampSchemaVersion || st.BuildMode != ForkBuildModeOverlay {
		t.Fatalf("戳记版本或模式不对：%+v", st)
	}
	if st.CompilerSHA256 != sha256Text("fake-fork-compile") || st.ToolexecSHA256 != sha256Text("fake-fork-compile") {
		t.Errorf("戳记编译器或工具包装哈希不符：compile=%s toolexec=%s", st.CompilerSHA256, st.ToolexecSHA256)
	}
	for _, key := range []string{
		ForkManifestPath,
		"toolchain/go/patches/0001-gc-hook.patch",
		"toolchain/go/overlay/cmd/compile/internal/tynel/inject.go",
		"upstream/src/cmd/compile/internal/gc/main.go",
	} {
		if _, ok := st.Sources[key]; !ok {
			t.Errorf("戳记 sources 缺少键 %q：%+v", key, st.Sources)
		}
	}

	// 验证 .work/bridge/gen/src/cmd/compile/internal/gc/main.go 确实打上了补丁。
	patchedBytes, err := os.ReadFile(filepath.Join(root, ".work", "bridge", "gen", "src", "cmd", "compile", "internal", "gc", "main.go"))
	if err != nil || !strings.Contains(string(patchedBytes), "tynelHook()") {
		t.Fatalf("生成的补丁文件不含预期钩子：%q %v", patchedBytes, err)
	}

	// 模拟 SDK 目标文件与锁定源码树不一致时拒绝构筑。
	writeFile(t, filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64", "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc // sdk drift\n")
	_, err = BuildForkOverlay(ForkBuildOptions{Root: root, Runner: runner})
	wantDiagCode(t, err, "fork.sdk-mismatch")
}

func TestResolveGoBin(t *testing.T) {
	root, _, _ := newForkFixture(t)
	got, err := ResolveGoBin(root)
	if err != nil {
		t.Fatalf("ResolveGoBin 失败：%v", err)
	}
	want := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64", "bin", "go")
	if got != want {
		t.Fatalf("ResolveGoBin=%q，期望 %q", got, want)
	}

	// 指向项目根外的 go 路径必须被拒绝。
	report, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	report.Installs[0].Tools["go"] = filepath.Join("..", "outside-go")
	writeJSONTest(t, filepath.Join(root, filepath.FromSlash(ReportPath)), report)
	_, err = ResolveGoBin(root)
	wantDiagCode(t, err, "toolchain.path-escape")
}

type recordedCall struct {
	name string
	args []string
}

type fakeForkTestRunner struct {
	calls          []recordedCall
	overlayReplace map[string]string
	buildExit      int
	runExit        int
	runStdout      string
	runStderr      string
}

func (f *fakeForkTestRunner) LookPath(name string) (string, error) { return name, nil }
func (f *fakeForkTestRunner) Run(name string, args ...string) (Output, error) {
	return f.RunEnv(nil, name, args...)
}
func (f *fakeForkTestRunner) RunEnv(_ []string, name string, args ...string) (Output, error) {
	copied := append([]string(nil), args...)
	f.calls = append(f.calls, recordedCall{name: name, args: copied})
	if len(f.calls) == 1 {
		for _, a := range args {
			if strings.HasPrefix(a, "-overlay=") {
				data, err := os.ReadFile(strings.TrimPrefix(a, "-overlay="))
				if err != nil {
					return Output{}, err
				}
				var doc struct {
					Replace map[string]string `json:"Replace"`
				}
				if err := json.Unmarshal(data, &doc); err != nil {
					return Output{}, err
				}
				f.overlayReplace = doc.Replace
			}
		}
		if f.buildExit != 0 {
			return Output{ExitCode: f.buildExit, Stderr: "compile failed"}, nil
		}
		return Output{ExitCode: 0}, nil
	}
	return Output{ExitCode: f.runExit, Stdout: f.runStdout, Stderr: f.runStderr}, nil
}

func TestTestForkPackages(t *testing.T) {
	root, _, _ := newForkFixture(t)

	// 无 *_test.go 文件时明确返回 fork.no-tests。
	_, err := TestForkPackages(ForkTestOptions{Root: root, Runner: &fakeForkTestRunner{}})
	wantDiagCode(t, err, "fork.no-tests")

	// 放置测试文件后，应通过 go test -c -vet=off -tags tynelgc -overlay=... 并执行测试二进制。
	testFile := filepath.Join(root, "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel", "tynel_test.go")
	writeFile(t, testFile, "package tynel\n")

	var stdout bytes.Buffer
	runner := &fakeForkTestRunner{runStdout: "PASS\n"}
	pkgs, err := TestForkPackages(ForkTestOptions{
		Root:    root,
		Verbose: true,
		Stdout:  &stdout,
		Runner:  runner,
	})
	if err != nil {
		t.Fatalf("TestForkPackages 失败：%v", err)
	}
	if len(pkgs) != 1 || pkgs[0] != "cmd/compile/internal/tynel" {
		t.Fatalf("返回包列表为 %v，期望 [cmd/compile/internal/tynel]", pkgs)
	}
	if stdout.String() != "PASS\n" {
		t.Fatalf("标准输出为 %q，期望 PASS\\n", stdout.String())
	}
	if len(runner.calls) != 2 {
		t.Fatalf("应调用 2 次命令（编译+执行），实际 %d 次", len(runner.calls))
	}
	buildArgs := strings.Join(runner.calls[0].args, " ")
	for _, want := range []string{"test -c -vet=off -tags tynelgc", "cmd/compile/internal/tynel"} {
		if !strings.Contains(buildArgs, want) {
			t.Errorf("go test -c 参数 %q 缺少 %q", buildArgs, want)
		}
	}
	if len(runner.calls[1].args) != 1 || runner.calls[1].args[0] != "-test.v" {
		t.Errorf("测试二进制参数为 %v，期望 [-test.v]", runner.calls[1].args)
	}
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	for _, wantTarget := range []string{
		filepath.Join(sdkDir, "src", "cmd", "compile", "internal", "tynel", "inject.go"),
		filepath.Join(sdkDir, "src", "cmd", "compile", "internal", "tynel", "tynel_test.go"),
	} {
		if _, ok := runner.overlayReplace[wantTarget]; !ok {
			t.Errorf("测试 overlay 缺少键 %q：%+v", wantTarget, runner.overlayReplace)
		}
	}

	// 编译失败与执行失败分别返回 fork.test-build-failed 与 fork.test-failed。
	_, err = TestForkPackages(ForkTestOptions{Root: root, Runner: &fakeForkTestRunner{buildExit: 2}})
	wantDiagCode(t, err, "fork.test-build-failed")

	_, err = TestForkPackages(ForkTestOptions{Root: root, Runner: &fakeForkTestRunner{runExit: 1, runStderr: "FAIL"}})
	wantDiagCode(t, err, "fork.test-failed")
}
