package host

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/internal/release"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type fakeRunner struct {
	calls  int
	exit   int
	stdout string
	stderr string
}

func (f *fakeRunner) LookPath(name string) (string, error) { return name, nil }

func (f *fakeRunner) Run(name string, args ...string) (toolchain.Output, error) {
	return f.RunEnv(nil, name, args...)
}

func (f *fakeRunner) RunEnv(_ []string, _ string, _ ...string) (toolchain.Output, error) {
	f.calls++
	return toolchain.Output{ExitCode: f.exit, Stdout: f.stdout, Stderr: f.stderr}, nil
}

// newRoot 造一棵最小项目：消费者源码、适配包源码、已同步的源码树和工具链报告。
func newRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bridge/tsgo/consumer/main.go", "package main\n")
	write("bridge/tsgo/consumer/go.mod", "module example\n")
	write("bridge/tsgo/consumer/go.sum", "")
	write("bridge/tsgo/_adapter/adapter.go", "package tyneladapter\n")
	write("compiler/capability/capability.go", "package capability\n")
	write(".work/frontend/typescript-go/tyneladapter/adapter.go", "package tyneladapter\n")

	sdkDir := filepath.Join(root, ".work/toolchain/go1.27.3-sdk-darwin-arm64")
	report := toolchain.Report{SchemaVersion: 1, LockedVersion: "go1.27.3", Target: "darwin/arm64"}
	report.Installs = []toolchain.Install{{Kind: "sdk", Name: "go1.27.3-sdk-darwin-arm64", Dir: sdkDir}}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.FromSlash(toolchain.ReportPath), string(data))
	return root
}

// stampBinary 写一份与当前源码匹配的戳记，模拟「宿主已构建且不过期」。
func stampBinary(t *testing.T, root string) string {
	t.Helper()
	binary := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(BinaryPath)))
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("fake host"), 0o755); err != nil {
		t.Fatal(err)
	}
	sources, err := hashSources(root)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := hashFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeStamp(filepath.Join(root, filepath.FromSlash(StampPath)), &stamp{
		SchemaVersion: 1,
		BinarySHA256:  sum,
		BuiltAt:       time.Now().Format(time.RFC3339),
		Sources:       sources,
	}); err != nil {
		t.Fatal(err)
	}
	return binary
}

func exitOf(err error) int {
	if err == nil {
		return 0
	}
	return diagnostic.ExitCode(err)
}

func TestEnsureReusesFreshBinary(t *testing.T) {
	root := newRoot(t)
	stampBinary(t, root)
	runner := &fakeRunner{}
	h, err := Ensure(root, runner, nil)
	if err != nil {
		t.Fatalf("Ensure 失败：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("戳记匹配时不应重建，实际调用 %d 次", runner.calls)
	}
	if !strings.HasSuffix(h.Path, toolchain.HostBinaryRelPath("consumer")) {
		t.Errorf("宿主路径不对：%q", h.Path)
	}
}

func TestEnsureRebuildsWhenSourceChanges(t *testing.T) {
	root := newRoot(t)
	stampBinary(t, root)
	path := filepath.Join(root, filepath.FromSlash(ConsumerDir), "main.go")
	if err := os.WriteFile(path, []byte("package main\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{exit: 1, stderr: "cannot find module"}
	_, err := Ensure(root, runner, nil)
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("重建失败应为环境缺失，实际 %d（%v）", exitOf(err), err)
	}
	if runner.calls != 1 {
		t.Errorf("源码变化后应重建一次，实际 %d 次", runner.calls)
	}
	if !strings.Contains(err.Error(), "前端宿主构建失败") {
		t.Errorf("错误应说明是宿主构建失败：%v", err)
	}
}

func TestEnsureRebuildsWhenCompilerChanges(t *testing.T) {
	root := newRoot(t)
	stampBinary(t, root)
	path := filepath.Join(root, "compiler", "capability", "capability.go")
	if err := os.WriteFile(path, []byte("package capability\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{exit: 1, stderr: "cannot find module"}
	_, err := Ensure(root, runner, nil)
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("重建失败应为环境缺失，实际 %d（%v）", exitOf(err), err)
	}
	if runner.calls != 1 {
		t.Errorf("compiler 源码变化后应重建一次，实际 %d 次", runner.calls)
	}
}

func TestEnsureRejectsStaleAdapterCopy(t *testing.T) {
	root := newRoot(t)
	stampBinary(t, root)
	path := filepath.Join(root, filepath.FromSlash(TreeDir), "tyneladapter", "adapter.go")
	if err := os.WriteFile(path, []byte("package tyneladapter\n// edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	_, err := Ensure(root, runner, nil)
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("适配包不一致应为环境缺失，实际 %d（%v）", exitOf(err), err)
	}
	if !strings.Contains(err.Error(), "prep --frontend-only") {
		t.Errorf("错误应给出修复命令：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("适配包不一致时不应尝试构建，实际调用 %d 次", runner.calls)
	}
}

// sealedRoot 造一个最小发行目录：只需要清单列出的文件，不放前端源码树。
func sealedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range release.RequiredFiles {
		mode := os.FileMode(0o644)
		if strings.HasPrefix(rel, "bin/") || strings.HasSuffix(rel, "compile") || strings.HasSuffix(rel, "consumer") || strings.HasSuffix(rel, "toolexec") {
			mode = 0o755
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("content of "+rel+"\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	binary := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(BinaryPath)))
	if err := os.WriteFile(binary, []byte("fake host"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := hashFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeStamp(filepath.Join(root, filepath.FromSlash(StampPath)), &stamp{
		SchemaVersion: 1,
		BinarySHA256:  sum,
		BuiltAt:       time.Now().Format(time.RFC3339),
		Sources:       map[string]string{"bridge/tsgo/consumer/main.go": sum},
	}); err != nil {
		t.Fatal(err)
	}

	// 补齐 release.json v3 校验所需的锁文件、补丁清单、补丁文件与 Fork 戳记。
	patchRel := "toolchain/go/patches/0001-gc-tynel-inject.patch"
	patchPath := filepath.Join(root, filepath.FromSlash(patchRel))
	if err := os.MkdirAll(filepath.Dir(patchPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patchPath, []byte("--- a/x\n+++ b/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patchSHA, err := hashFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	fm := &toolchain.ForkManifest{
		SchemaVersion:    toolchain.ForkManifestSchemaVersion,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamGo: toolchain.ForkUpstreamGo{
			Version:      "go1.27.3",
			SourceTag:    "go1.27.3",
			SourceCommit: "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		},
		BuildTags: []string{"tynelgc"},
		Patches: []toolchain.ForkPatch{{
			ID:               "0001-gc-tynel-inject",
			File:             patchRel,
			Subsystem:        "compile",
			TargetFiles:      []string{"src/cmd/compile/internal/gc/main.go"},
			Strip:            1,
			BaseDir:          "src",
			Reason:           "hook",
			Tests:            []string{"./bridge/go/check"},
			UpstreamStrategy: "carry",
			SHA256:           patchSHA,
		}},
		Overlays: []toolchain.ForkOverlay{
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go", Target: "src/cmd/compile/internal/tynel/goir_adapter.go", Subsystem: "compile", Reason: "adapter"},
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/inject.go", Target: "src/cmd/compile/internal/tynel/inject.go", Subsystem: "compile", Reason: "inject"},
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/pos.go", Target: "src/cmd/compile/internal/tynel/pos.go", Subsystem: "compile", Reason: "pos"},
		},
	}
	fmRaw, err := json.MarshalIndent(fm, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkManifestPath)), fmRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	patchSetSHA, err := fm.PatchSetDigest()
	if err != nil {
		t.Fatal(err)
	}
	lock := toolchain.Lock{SchemaVersion: toolchain.LockSchemaVersion}
	lock.Go.Version = "go1.27.3"
	lock.Go.SourceTag = "go1.27.3"
	lock.Go.SourceCommit = "2aae1000ea1d4b28923b96db28acf4e3b99d6aff"
	lock.Go.License = "BSD-3-Clause"
	lock.Targets.Host = "darwin/arm64"
	lock.Targets.Primary = "darwin/arm64"
	lock.Fork = toolchain.LockFork{
		ToolchainVersion: toolchain.ToolchainVersion,
		Manifest:         toolchain.ForkManifestPath,
		PatchSetSHA256:   patchSetSHA,
		Patches:          []toolchain.LockPatch{{ID: "0001-gc-tynel-inject", Path: patchRel, SHA256: patchSHA}},
	}
	lockRaw, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(toolchain.LockPath)), lockRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	compileSHA, err := hashFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkCompilerPath)))
	if err != nil {
		t.Fatal(err)
	}
	toolexecSHA, err := hashFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkToolexecPath)))
	if err != nil {
		t.Fatal(err)
	}
	manifestSHA, err := hashFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkManifestPath)))
	if err != nil {
		t.Fatal(err)
	}
	forkStamp := toolchain.ForkStamp{
		SchemaVersion:    toolchain.ForkStampSchemaVersion,
		BuildMode:        toolchain.ForkBuildModeOverlay,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamVersion:  "go1.27.3",
		UpstreamCommit:   "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		CompilerSHA256:   compileSHA,
		ToolexecSHA256:   toolexecSHA,
		PatchSetSHA256:   patchSetSHA,
		BuiltAt:          time.Now().Format(time.RFC3339),
		Sources:          map[string]string{toolchain.ForkManifestPath: manifestSHA},
	}
	forkStampRaw, err := json.MarshalIndent(forkStamp, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkStampPath)), forkStampRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := release.Collect(root, release.Manifest{
		Name: "tynel-test-darwin-arm64", Version: "dev", Commit: "abcdef0",
		Target: "darwin/arm64", GeneratedAt: time.Now().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := release.Write(root, m); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestEnsureSealedUsesPrebuiltHostWithoutSources(t *testing.T) {
	root := sealedRoot(t)
	runner := &fakeRunner{}
	h, err := Ensure(root, runner, nil)
	if err != nil {
		t.Fatalf("密封发行目录应直接复用宿主：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("密封目录不应重建宿主，实际调用 %d 次", runner.calls)
	}
	if !strings.HasSuffix(h.Path, toolchain.HostBinaryRelPath("consumer")) {
		t.Errorf("宿主路径不对：%q", h.Path)
	}
}

func TestEnsureSealedRejectsMissingHost(t *testing.T) {
	root := sealedRoot(t)
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(BinaryPath))); err != nil {
		t.Fatal(err)
	}
	_, err := Ensure(root, &fakeRunner{}, nil)
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("发行包缺宿主应为环境缺失，实际 %d（%v）", exitOf(err), err)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "release.missing" {
		t.Errorf("错误码应为 release.missing：%v", err)
	}
}

func TestEnsureWithoutTree(t *testing.T) {
	root := t.TempDir()
	_, err := Ensure(root, &fakeRunner{}, nil)
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺少源码树应为环境缺失，实际 %d", exitOf(err))
	}
}

func TestAnalyzeDecodesResult(t *testing.T) {
	result := &pipeline.Result{SchemaVersion: pipeline.SchemaVersion, File: "/tmp/a.ts", Summary: pipeline.Summary{Functions: 2, Verified: true}}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	h := &Host{Path: "/tmp/consumer"}
	got, err := h.Analyze("a.ts", "check", &fakeRunner{stdout: string(data)})
	if err != nil {
		t.Fatalf("Analyze 失败：%v", err)
	}
	if got.Summary.Functions != 2 || !got.Summary.Verified {
		t.Errorf("结果不对：%+v", got.Summary)
	}
}

func TestAnalyzeMapsHostExit(t *testing.T) {
	h := &Host{Path: "/tmp/consumer"}
	_, err := h.Analyze("a.ts", "check", &fakeRunner{exit: diagnostic.ExitInternal, stderr: "boom"})
	if exitOf(err) != diagnostic.ExitInternal {
		t.Fatalf("宿主内部故障应映射为 5，实际 %d", exitOf(err))
	}
	_, err = h.Analyze("a.ts", "check", &fakeRunner{exit: diagnostic.ExitEnvironment, stderr: "missing"})
	if exitOf(err) != diagnostic.ExitEnvironment {
		t.Fatalf("宿主环境失败应映射为 4，实际 %d", exitOf(err))
	}
}

// TestAnalyzePreservesChildCategoryAndStderr 确认父进程按子进程的真实类别
// 映射，而不是把所有非零退出都改写成环境缺失；原始 stderr 必须留在原因里。
func TestAnalyzePreservesChildCategoryAndStderr(t *testing.T) {
	cases := []struct {
		exit int
		want diagnostic.Category
	}{
		{diagnostic.ExitSource, diagnostic.Source},
		{diagnostic.ExitUsage, diagnostic.Usage},
		{diagnostic.ExitCapability, diagnostic.Capability},
		{diagnostic.ExitEnvironment, diagnostic.Environment},
		{diagnostic.ExitInternal, diagnostic.Internal},
		{6, diagnostic.Internal},
	}
	for _, c := range cases {
		h := &Host{Path: "/tmp/consumer"}
		_, err := h.Analyze("a.ts", "check", &fakeRunner{exit: c.exit, stderr: "child stderr"})
		if err == nil {
			t.Fatalf("退出 %d 时应有错误", c.exit)
		}
		var d *diagnostic.Diagnostic
		if !errors.As(err, &d) {
			t.Fatalf("退出 %d 时错误不是诊断：%v", c.exit, err)
		}
		if d.Category != c.want {
			t.Errorf("退出 %d 映射为 %v，期望 %v", c.exit, d.Category, c.want)
		}
		if d.Stage != diagnostic.StageFrontend {
			t.Errorf("退出 %d 的阶段为 %q，期望 frontend", c.exit, d.Stage)
		}
		if !strings.Contains(d.Detail, "child stderr") {
			t.Errorf("退出 %d 时没有保留子进程 stderr：%q", c.exit, d.Detail)
		}
	}
}

func TestAnalyzeRejectsUnknownFields(t *testing.T) {
	h := &Host{Path: "/tmp/consumer"}
	_, err := h.Analyze("a.ts", "check", &fakeRunner{stdout: `{"schemaVersion":1,"surprise":true}`})
	if exitOf(err) != diagnostic.ExitInternal {
		t.Fatalf("协议不匹配应为内部故障，实际 %d（%v）", exitOf(err), err)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "host.bad-result" {
		t.Errorf("错误码应为 host.bad-result：%v", err)
	}
}

func writeTreeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEnsureRebuildsWhenFrontendSourceChanges 确认 replace 指向的前端源码树
// 参与宿主身份：改上游 Go 实现或内嵌声明库都要触发重建。旧实现只哈希仓库内
// 三个目录，改了这棵树仍会复用旧宿主。
func TestEnsureRebuildsWhenFrontendSourceChanges(t *testing.T) {
	cases := []struct {
		name string
		rel  string
	}{
		{"上游 Go 源码", ".work/frontend/typescript-go/internal/compiler/program.go"},
		{"内嵌声明库", ".work/frontend/typescript-go/internal/bundled/libs/lib.es5.d.ts"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := newRoot(t)
			stampBinary(t, root)
			writeTreeFile(t, root, c.rel, "package compiler\n// changed\n")
			runner := &fakeRunner{exit: 1, stderr: "compile failed"}
			_, err := Ensure(root, runner, nil)
			if exitOf(err) != diagnostic.ExitEnvironment {
				t.Fatalf("前端源码变化后应尝试重建，实际 %d（%v）", exitOf(err), err)
			}
			if runner.calls != 1 {
				t.Errorf("前端源码变化后应重建一次，实际 %d 次", runner.calls)
			}
		})
	}
}

// TestEnsureIgnoresFrontendNonBuildFiles 确认身份只覆盖编译输入：testdata 与
// 测试文件不参与 go build，改它们不触发重建。
func TestEnsureIgnoresFrontendNonBuildFiles(t *testing.T) {
	root := newRoot(t)
	stampBinary(t, root)
	writeTreeFile(t, root, ".work/frontend/typescript-go/testdata/fixtures/lib.d.ts", "interface X {}\n")
	writeTreeFile(t, root, ".work/frontend/typescript-go/_extension/src/proposed.d.ts", "interface Y {}\n")
	writeTreeFile(t, root, ".work/frontend/typescript-go/internal/compiler/program_test.go", "package compiler\n")
	runner := &fakeRunner{}
	if _, err := Ensure(root, runner, nil); err != nil {
		t.Fatalf("非编译文件变化不应触发重建：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("非编译文件变化不应重建，实际 %d 次", runner.calls)
	}
}

// TestStampCoversFrontendSourceTree 确认戳记实际记录前端源码树的编译输入，
// 而不只是几个 marker 文件。
func TestStampCoversFrontendSourceTree(t *testing.T) {
	root := newRoot(t)
	writeTreeFile(t, root, ".work/frontend/typescript-go/internal/compiler/program.go", "package compiler\n")
	writeTreeFile(t, root, ".work/frontend/typescript-go/internal/bundled/libs/lib.es5.d.ts", "interface X {}\n")
	stampBinary(t, root)

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(StampPath)))
	if err != nil {
		t.Fatal(err)
	}
	var st stamp
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		".work/frontend/typescript-go/tyneladapter/adapter.go",
		".work/frontend/typescript-go/internal/compiler/program.go",
		".work/frontend/typescript-go/internal/bundled/libs/lib.es5.d.ts",
	} {
		if _, ok := st.Sources[want]; !ok {
			t.Errorf("戳记缺少前端源码 %s（共 %d 项）", want, len(st.Sources))
		}
	}
	for key := range st.Sources {
		if strings.HasPrefix(key, ".work/frontend/typescript-go/testdata/") {
			t.Errorf("戳记不应包含不参与构建的 testdata：%s", key)
		}
	}
}
