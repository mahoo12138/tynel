package build

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/backend/gofork"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// fakeRunner 记录调用并按设置产出文件，避免测试依赖真实的 Go 工具链。
type fakeRunner struct {
	exit        int
	stderr      string
	err         error
	writeOutput bool
	calls       int
	lastEnv     []string
	lastArgs    []string
}

func (f *fakeRunner) LookPath(name string) (string, error) { return name, nil }
func (f *fakeRunner) Run(name string, args ...string) (toolchain.Output, error) {
	return f.RunEnv(nil, name, args...)
}

func (f *fakeRunner) RunEnv(env []string, name string, args ...string) (toolchain.Output, error) {
	f.calls++
	f.lastEnv = env
	f.lastArgs = args
	if f.err != nil {
		return toolchain.Output{}, f.err
	}
	if f.writeOutput {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				if err := os.WriteFile(args[i+1], []byte("binary-content"), 0o755); err != nil {
					return toolchain.Output{}, err
				}
			}
		}
	}
	return toolchain.Output{ExitCode: f.exit, Stderr: f.stderr}, nil
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入 %s 失败：%v", path, err)
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	writeFile(t, path, string(data))
}

// newProject 造一个最小项目：准备报告、bridge 源码、编译器二进制和一致的戳记。
func newProject(t *testing.T) (string, *fakeRunner) {
	t.Helper()
	return newProjectAt(t, t.TempDir())
}

// newProjectAt 在调用方指定的根下造项目；空格路径测试需要根本身含空格。
func newProjectAt(t *testing.T, root string) (string, *fakeRunner) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("创建项目根失败：%v", err)
	}
	sdk := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	src := filepath.Join(root, ".work", "toolchain", "go1.27.3-src")
	writeFile(t, filepath.Join(sdk, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\n")
	writeFile(t, filepath.Join(src, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\n")
	writeFile(t, filepath.Join(sdk, "bin", toolchain.HostBinaryRelPath("go")), "#!/bin/sh\n")

	report := toolchain.Report{SchemaVersion: 1, LockedVersion: "go1.27.3", Target: "darwin/arm64"}
	report.Installs = []toolchain.Install{
		{Kind: "sdk", Name: "go1.27.3-sdk-darwin-arm64", Dir: sdk},
		{Kind: "src", Name: "go1.27.3-src", Dir: src},
	}
	writeJSON(t, filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)), report)

	bridgeSrc := filepath.Join(root, "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel", "inject.go")
	manifestSrc := filepath.Join(root, filepath.FromSlash(toolchain.ForkManifestPath))
	patchSrc := filepath.Join(root, "toolchain", "go", "patches", "0001-gc-tynel-inject.patch")
	writeFile(t, bridgeSrc, "package tynel\n")
	writeFile(t, manifestSrc, "{}\n")
	writeFile(t, patchSrc, "patch\n")
	// 构建身份会读取编译型工具包装、固定支持目录与分层运行时目录；单元测试也要准备这三项。
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(gofork.ToolexecPath))), "toolexec-binary")
	writeFile(t, filepath.Join(root, filepath.FromSlash(gofork.SupportDir), "support.go"), "package support\n")
	writeFile(t, filepath.Join(root, filepath.FromSlash(gofork.RuntimeDir), "tynelrt", "string.go"), "package tynelrt\n")

	compiler := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(gofork.CompilerPath)))
	writeFile(t, compiler, "compiler-binary")

	stamp := toolchain.ForkStamp{
		SchemaVersion:    toolchain.ForkStampSchemaVersion,
		BuildMode:        toolchain.ForkBuildModeOverlay,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamVersion:  "go1.27.3",
		UpstreamCommit:   "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		CompilerSHA256:   sha256Hex([]byte("compiler-binary")),
		ToolexecSHA256:   sha256Hex([]byte("toolexec-binary")),
		PatchSetSHA256:   strings.Repeat("a", 64),
		BuiltAt:          "2026-11-22T00:00:00+08:00",
		Sources: map[string]string{
			toolchain.ForkManifestPath:                                  sha256Hex([]byte("{}\n")),
			"toolchain/go/patches/0001-gc-tynel-inject.patch":           sha256Hex([]byte("patch\n")),
			"toolchain/go/overlay/cmd/compile/internal/tynel/inject.go": sha256Hex([]byte("package tynel\n")),
			"upstream/src/cmd/compile/internal/gc/main.go":              sha256Hex([]byte("package gc\n")),
		},
	}
	writeJSON(t, filepath.Join(root, filepath.FromSlash(gofork.StampPath)), stamp)

	return root, &fakeRunner{}
}

func exampleNIR(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", "ir", "add.nir.json"))
	if err != nil {
		t.Fatalf("读取示例 NIR 失败：%v", err)
	}
	return data
}

// currentNIR 返回示例迁移到当前协议后的规范字节；构建器会把旧版本 NIR
// 以当前版本落盘，记录里的输入哈希对应这份字节。
func currentNIR(t *testing.T, data []byte) []byte {
	t.Helper()
	module, err := nir.DecodeBytes(data, nir.DefaultLimits())
	if err != nil {
		t.Fatalf("解码示例 NIR 失败：%v", err)
	}
	encoded, err := nir.EncodeBytes(module)
	if err != nil {
		t.Fatalf("编码示例 NIR 失败：%v", err)
	}
	return encoded
}

func TestRunPublishesArtifactAndRecord(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))
	output := filepath.Join(root, "out", "app")

	record, err := Run(Options{Root: root, Input: input, Output: output}, runner)
	if err != nil {
		t.Fatalf("构建失败：%v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "binary-content" {
		t.Fatalf("产物内容不符：%q %v", data, err)
	}
	if record.Output.Bytes != int64(len("binary-content")) {
		t.Errorf("记录里的产物大小为 %d", record.Output.Bytes)
	}
	if record.Input.SHA256 != sha256Hex(currentNIR(t, exampleNIR(t))) {
		t.Errorf("记录里的输入哈希不符")
	}
	if record.RuntimeABI != abi.VersionString() {
		t.Errorf("记录里的 Runtime ABI 是 %q，期望 %q", record.RuntimeABI, abi.VersionString())
	}
	if _, err := os.Stat(SnapshotDirPath(root, record)); err != nil {
		t.Errorf("快照文件不存在：%v", err)
	}
	if _, err := os.Stat(RecordPath(output)); err != nil {
		t.Errorf("构建记录不存在：%v", err)
	}
}

// TestRunResolvesRelativeOutputFromWorkingDirectory 固定 -o 的基准：相对路径
// 按调用时的工作目录解析，不能因为 go build 使用 -C 就落到项目根下。
func TestRunResolvesRelativeOutputFromWorkingDirectory(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	work := t.TempDir()
	t.Chdir(work)
	record, err := Run(Options{Root: root, Input: input, Output: "out/app"}, runner)
	if err != nil {
		t.Fatalf("构建失败：%v", err)
	}
	if record.Output.Path != "out/app" {
		t.Errorf("记录应保留用户写的相对路径，实际 %q", record.Output.Path)
	}
	if _, err := os.Stat(filepath.Join(work, "out", "app")); err != nil {
		t.Fatalf("产物应按工作目录写到 %s：%v", filepath.Join(work, "out", "app"), err)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "app")); !os.IsNotExist(err) {
		t.Errorf("产物不应写到项目根：%v", err)
	}
	for _, arg := range runner.lastArgs {
		if filepath.IsAbs(arg) && strings.Contains(filepath.Base(arg), ".tynel-build-") {
			return
		}
	}
	t.Errorf("传给 go build 的临时输出应是绝对路径：%v", runner.lastArgs)
}

// TestRunClassifiesToolLaunchFailureAsEnvironment 把启动超时当成外部工具
// 不可用，而不是用户源码错误；原因必须保留原始错误。
func TestRunClassifiesToolLaunchFailureAsEnvironment(t *testing.T) {
	root, runner := newProject(t)
	runner.err = context.DeadlineExceeded
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if err == nil {
		t.Fatal("工具启动失败应返回错误")
	}
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitEnvironment {
		t.Fatalf("退出状态为 %d，期望 %d（%v）", got, diagnostic.ExitEnvironment, err)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "build.tool-missing" {
		t.Fatalf("错误码应为 build.tool-missing：%v", err)
	}
	if !strings.Contains(d.Detail, "deadline exceeded") {
		t.Errorf("原因应保留超时信息：%q", d.Detail)
	}
}

func SnapshotDirPath(root string, record *Record) string {
	if filepath.IsAbs(record.Tools.Snapshot) {
		return record.Tools.Snapshot
	}
	return filepath.Join(root, record.Tools.Snapshot)
}

func TestRunRejectsBadNIRBeforeBuild(t *testing.T) {
	root, runner := newProject(t)
	input := filepath.Join(root, "bad.nir.json")
	writeFile(t, input, `{"schemaVersion": 99}`)
	output := filepath.Join(root, "out", "app")
	writeFile(t, output, "old")

	_, err := Run(Options{Root: root, Input: input, Output: output}, runner)
	if err == nil {
		t.Fatal("坏 NIR 应被拒绝")
	}
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitSource {
		t.Errorf("退出状态为 %d，期望 %d", got, diagnostic.ExitSource)
	}
	if runner.calls != 0 {
		t.Errorf("坏输入不应启动构建，实际调用了 %d 次", runner.calls)
	}
	if data, _ := os.ReadFile(output); string(data) != "old" {
		t.Errorf("失败时改动了旧产物：%q", data)
	}
}

func TestRunRejectsMissingCompiler(t *testing.T) {
	root, runner := newProject(t)
	os.Remove(filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(gofork.CompilerPath))))
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitEnvironment {
		t.Fatalf("退出状态为 %d，期望 %d（%v）", got, diagnostic.ExitEnvironment, err)
	}
	if !strings.Contains(err.Error(), "bridge/go/build") {
		t.Errorf("错误应提示先构建编译器：%v", err)
	}
}

func TestRunRejectsStaleCompiler(t *testing.T) {
	root, runner := newProject(t)
	writeFile(t, filepath.Join(root, "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel", "inject.go"), "package tynel\n// changed\n")
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))
	output := filepath.Join(root, "out", "app")
	writeFile(t, output, "old")

	_, err := Run(Options{Root: root, Input: input, Output: output}, runner)
	if err == nil {
		t.Fatal("过期的编译器应被拒绝")
	}
	if !strings.Contains(err.Error(), "stale-compiler") {
		t.Errorf("错误码不是 build.stale-compiler：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("过期编译器不应启动构建")
	}
	if data, _ := os.ReadFile(output); string(data) != "old" {
		t.Errorf("失败时改动了旧产物：%q", data)
	}
}

func TestRunKeepsOldArtifactOnBuildFailure(t *testing.T) {
	root, runner := newProject(t)
	runner.exit = 1
	runner.stderr = "link: undefined: main.add\n"
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))
	output := filepath.Join(root, "out", "app")
	writeFile(t, output, "old")

	_, err := Run(Options{Root: root, Input: input, Output: output}, runner)
	if err == nil {
		t.Fatal("构建失败应返回错误")
	}
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitInternal {
		t.Errorf("退出状态为 %d，期望 %d（内部故障）", got, diagnostic.ExitInternal)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || !strings.Contains(d.Detail, "link: undefined") {
		t.Errorf("错误应保留工具输出：%v", err)
	}
	if data, _ := os.ReadFile(output); string(data) != "old" {
		t.Errorf("失败时覆盖了旧产物：%q", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(output))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tynel-build-") {
			t.Errorf("留下了临时文件 %s", e.Name())
		}
	}
}

func TestRunRejectsUnwritableOutput(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("Windows 或 root 运行时目录 POSIX 权限检查不生效")
	}
	root, runner := newProject(t)
	runner.writeOutput = true
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))
	dir := filepath.Join(root, "out")
	writeFile(t, filepath.Join(dir, "app"), "old")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(dir, "app")}, runner)
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitEnvironment {
		t.Fatalf("退出状态为 %d，期望 %d（%v）", got, diagnostic.ExitEnvironment, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "app")); string(data) != "old" {
		t.Errorf("失败时改动了旧产物：%q", data)
	}
}

// TestRunUsesRelativeSDKDirectory 覆盖发行报告：SDK 目录相对项目根，
// 移动目录后仍从新根解析，而不是依赖开发机的绝对路径。
func TestRunUsesRelativeSDKDirectory(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	report.Installs[0].Dir = ".work/toolchain/go1.27.3-sdk-darwin-arm64"
	writeJSON(t, filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)), report)
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	record, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if err != nil {
		t.Fatalf("相对 SDK 目录应可用：%v", err)
	}
	want := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64", "bin", toolchain.HostBinaryRelPath("go"))
	if record.Tools.Go != want {
		t.Errorf("记录里的 go 路径为 %q，期望 %q", record.Tools.Go, want)
	}
}

func TestRunRejectsSDKOutsideRoot(t *testing.T) {
	root, runner := newProject(t)
	report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	report.Installs[0].Dir = filepath.Join("..", "outside-sdk")
	writeJSON(t, filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)), report)
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	_, err = Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "toolchain.path-escape" {
		t.Fatalf("错误码应为 toolchain.path-escape：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("根外工具路径不应启动后端，实际调用 %d 次", runner.calls)
	}
}

func TestRunAcceptsPathsWithSpaces(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	dir := filepath.Join(root, "带 空格 的目录")
	input := filepath.Join(dir, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))
	output := filepath.Join(dir, "out dir", "app")

	record, err := Run(Options{Root: root, Input: input, Output: output}, runner)
	if err != nil {
		t.Fatalf("带空格的路径应可用：%v", err)
	}
	if record.Output.Path != output {
		t.Errorf("记录里的输出路径为 %q", record.Output.Path)
	}
	if _, err := os.Stat(output); err != nil {
		t.Errorf("产物不存在：%v", err)
	}
}

// TestRunQuotesToolexecPathWithSpaces 固定真正传给 go build 的参数。只让输出
// 路径含空格不够：工具包装路径也会进入 -toolexec，必须按 Go 的 quoted.Split
// 规则加引号，否则路径在第一个空格处就被截断。
func TestRunQuotesToolexecPathWithSpaces(t *testing.T) {
	root := filepath.Join(t.TempDir(), "带 空格 的目录")
	root, runner := newProjectAt(t, root)
	runner.writeOutput = true
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	if _, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner); err != nil {
		t.Fatalf("带空格的工具根应可用：%v", err)
	}
	want := "-toolexec='" + filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(gofork.ToolexecPath))) + "'"
	for _, arg := range runner.lastArgs {
		if strings.HasPrefix(arg, "-toolexec=") {
			if arg != want {
				t.Fatalf("工具包装参数为 %q，期望 %q", arg, want)
			}
			return
		}
	}
	t.Fatalf("没有找到 -toolexec 参数：%v", runner.lastArgs)
}

type stubBackend struct {
	prepareCalls int
	buildCalls   int
	verifyCalls  int
}

func (s *stubBackend) Name() string { return "stub" }

func (s *stubBackend) Prepare(root string) (*backend.Prepared, error) {
	s.prepareCalls++
	return &backend.Prepared{
		Backend: "stub",
		Config: backend.Config{
			Target:     "darwin/arm64",
			SupportDir: "stub/support",
			CGOEnabled: "0",
		},
		Toolchain: backend.ToolchainIdentity{
			ToolchainVersion: toolchain.ToolchainVersion,
			BuildMode:        "stub-mode",
			UpstreamGo:       "go1.27.3",
			PatchSetSHA256:   strings.Repeat("1", 64),
			RuntimeSHA256:    strings.Repeat("2", 64),
			GoSHA256:         strings.Repeat("3", 64),
			CompilerSHA256:   strings.Repeat("4", 64),
			ToolexecSHA256:   strings.Repeat("5", 64),
			SupportSHA256:    strings.Repeat("2", 64),
		},
		Routes: backend.ToolRoutes{
			Go:       filepath.Join(root, "stub/go"),
			Compile:  filepath.Join(root, "stub/compile"),
			Link:     filepath.Join(root, "stub/link"),
			Asm:      filepath.Join(root, "stub/asm"),
			Toolexec: filepath.Join(root, "stub/toolexec"),
		},
	}, nil
}

func (s *stubBackend) Build(_ context.Context, prepared *backend.Prepared, req backend.Request) (*backend.Result, error) {
	s.buildCalls++
	if err := os.WriteFile(req.OutputPath, []byte("stub-native-binary"), 0o755); err != nil {
		return nil, err
	}
	return &backend.Result{
		BuildTag: "stub_" + req.ArtifactSHA256,
		Routes:   prepared.Routes,
	}, nil
}

func (s *stubBackend) VerifyPostBuild(*backend.Prepared) error {
	s.verifyCalls++
	return nil
}

// TestRunWithCustomBackendNeedsNoGoToolchain 证明 internal/build 通过 compiler/backend.Backend
// 即可完成快照、身份 v3、输出锁与原子发布，不需要磁盘上存在任何 Go SDK 或 -toolexec 文件。
func TestRunWithCustomBackendNeedsNoGoToolchain(t *testing.T) {
	root := t.TempDir()
	output := filepath.Join(root, "out", "app")
	stub := &stubBackend{}

	rec, err := Run(Options{
		Root:      root,
		InputData: exampleNIR(t),
		Output:    output,
		Backend:   stub,
	}, nil)
	if err != nil {
		t.Fatalf("使用自定义抽象后端构建失败：%v", err)
	}
	if stub.prepareCalls != 1 || stub.buildCalls != 1 || stub.verifyCalls != 1 {
		t.Fatalf("抽象后端调用次数不符：%+v", stub)
	}
	if rec.Identity.SchemaVersion != IdentitySchemaVersion {
		t.Errorf("Identity.SchemaVersion=%d，期望 %d", rec.Identity.SchemaVersion, IdentitySchemaVersion)
	}
	if rec.Toolchain.ToolchainVersion != toolchain.ToolchainVersion || rec.Toolchain.BuildMode != "stub-mode" ||
		rec.Toolchain.PatchSetSHA256 != strings.Repeat("1", 64) || rec.Toolchain.RuntimeSHA256 != strings.Repeat("2", 64) {
		t.Errorf("构建记录 toolchain 字段不符：%+v", rec.Toolchain)
	}
	if rec.Tools.Link != filepath.Join(root, "stub/link") || rec.Tools.Asm != filepath.Join(root, "stub/asm") {
		t.Errorf("构建记录缺少 link/asm 路由：%+v", rec.Tools)
	}
}

func TestRunRejectsCorruptSnapshot(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	data := exampleNIR(t)
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(data))
	snapshot := filepath.Join(root, filepath.FromSlash(SnapshotDir), sha256Hex(currentNIR(t, data))+".nir.json")
	writeFile(t, snapshot, "被改动过的内容")

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if err == nil {
		t.Fatal("被改动的快照应被拒绝")
	}
	if !strings.Contains(err.Error(), "snapshot-corrupt") {
		t.Fatalf("错误码不是 build.snapshot-corrupt：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("快照被污染时不应启动构建")
	}
}

// TestRunAcceptsInMemoryNIR 覆盖「NIR 在内存里」的构建：没有用户可见的输入
// 文件，记录里的 input 指向实际被编译的快照，source 单独记源码身份。
func TestRunAcceptsInMemoryNIR(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	output := filepath.Join(root, "out", "app")
	source := &Source{Path: "bridge/tsgo/testdata/add.ts", SHA256: sha256Hex([]byte("source")), Bytes: 6}

	record, err := Run(Options{Root: root, InputData: exampleNIR(t), Output: output, Source: source}, runner)
	if err != nil {
		t.Fatalf("内存 NIR 构建失败：%v", err)
	}
	if record.Source == nil || record.Source.Path != source.Path {
		t.Errorf("记录里的源码身份不对：%+v", record.Source)
	}
	if !strings.Contains(filepath.ToSlash(record.Input.Path), ".work/build/snapshots/") {
		t.Errorf("input 应指向快照：%q", record.Input.Path)
	}
	if record.Input.SHA256 != sha256Hex(currentNIR(t, exampleNIR(t))) {
		t.Errorf("input 哈希不符")
	}
	if _, err := os.Stat(record.Input.Path); err != nil {
		t.Errorf("记录指向的快照不存在：%v", err)
	}
}

func TestRunRejectsMissingArguments(t *testing.T) {
	_, runner := newProject(t)
	for _, opts := range []Options{{}, {Root: "x"}, {Root: "x", Input: "y"}, {Root: "x", Output: "y"}} {
		if err := func() error { _, err := Run(opts, runner); return err }(); diagnostic.ExitCode(err) != diagnostic.ExitUsage {
			t.Errorf("%+v：应返回用法错误", opts)
		}
	}
}

// TestBuildEnvIsControlled 确认传给后端的环境由锁定输入决定，宿主里会改变
// Go 构建的变量（GOROOT、GOOS/GOARCH、GOFLAGS、GOEXPERIMENT、CGO_ENABLED、
// GOTOOLCHAIN、GCFLAGS）都被移除或强制为受控值。旧实现原样继承 os.Environ()，
// 这些变量能交叉编译或注入参数，却不进入构建身份。
func TestBuildEnvIsControlled(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	t.Setenv("GOROOT", "/nonexistent-goroot")
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("GOFLAGS", "-ldflags=-s")
	t.Setenv("GOEXPERIMENT", "rangefunc")
	t.Setenv("CGO_ENABLED", "1")
	t.Setenv("GOTOOLCHAIN", "go1.99.0")
	t.Setenv("GCFLAGS", "-N")

	output := filepath.Join(root, "out", "app")
	record, err := Run(Options{Root: root, InputData: exampleNIR(t), Output: output}, runner)
	if err != nil {
		t.Fatalf("构建失败：%v", err)
	}
	env := map[string]string{}
	for _, kv := range runner.lastEnv {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	if env["GOROOT"] != sdkDir {
		t.Errorf("GOROOT 应为隔离 SDK %s，实际 %q", sdkDir, env["GOROOT"])
	}
	if env["GOOS"] != "darwin" || env["GOARCH"] != "arm64" {
		t.Errorf("GOOS/GOARCH 应为锁定目标 darwin/arm64，实际 %s/%s", env["GOOS"], env["GOARCH"])
	}
	if env["CGO_ENABLED"] != "0" {
		t.Errorf("CGO_ENABLED 应强制为 0，实际 %q", env["CGO_ENABLED"])
	}
	if env["GOFLAGS"] != "" {
		t.Errorf("GOFLAGS 应清空，实际 %q", env["GOFLAGS"])
	}
	if env["GOTOOLCHAIN"] != "local" {
		t.Errorf("GOTOOLCHAIN 应固定 local，实际 %q", env["GOTOOLCHAIN"])
	}
	if _, ok := env["GOEXPERIMENT"]; ok {
		t.Error("GOEXPERIMENT 不应进入构建环境")
	}
	if _, ok := env["GCFLAGS"]; ok {
		t.Error("GCFLAGS 不应进入构建环境")
	}
	if env["TYNEL_NIR"] == "" || env["TYNEL_COMPILE"] == "" {
		t.Errorf("缺少 NIR/编译器环境变量：%+v", env)
	}
	if record.Identity.Config.CGOEnabled != "0" || record.Identity.Config.Target != "darwin/arm64" {
		t.Errorf("构建配置应记录受控值：%+v", record.Identity.Config)
	}
}

func TestRunRejectsLegacyStampV1(t *testing.T) {
	root, runner := newProject(t)
	writeJSON(t, filepath.Join(root, filepath.FromSlash(gofork.StampPath)), map[string]any{
		"schemaVersion":  1,
		"compilerSHA256": sha256Hex([]byte("compiler-binary")),
		"sdkVersion":     "go1.27.3",
		"sources":        map[string]string{},
	})
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if err == nil || !strings.Contains(err.Error(), "stale-compiler") {
		t.Fatalf("旧版 schema v1 戳记应报 build.stale-compiler，实际：%v", err)
	}
	if runner.calls != 0 {
		t.Errorf("旧版戳记不应启动后端")
	}
}

func TestRunRejectsUpstreamSourceDriftAndChecksSealedSDKFallback(t *testing.T) {
	// 1. 开发树存在 src 安装记录时，upstream/ 路径核对 src 目录。
	root, runner := newProject(t)
	writeFile(t, filepath.Join(root, ".work", "toolchain", "go1.27.3-src", "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc // drifted\n")
	input := filepath.Join(root, "add.nir.json")
	writeFile(t, input, string(exampleNIR(t)))

	_, err := Run(Options{Root: root, Input: input, Output: filepath.Join(root, "out", "app")}, runner)
	if err == nil || !strings.Contains(err.Error(), "stale-compiler") {
		t.Fatalf("上游源码树漂移应报 build.stale-compiler，实际：%v", err)
	}

	// 2. 密封发行报告仅有 sdk 记录时，upstream/ 路径回退核对 sdk 目录。
	sealedRoot, sealedRunner := newProject(t)
	sealedRunner.writeOutput = true
	report, err := toolchain.LoadReport(filepath.Join(sealedRoot, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	report.Installs = report.Installs[:1] // 只留 sdk，模拟密封发行包
	report.Installs[0].Dir = ".work/toolchain/go1.27.3-sdk-darwin-arm64"
	writeJSON(t, filepath.Join(sealedRoot, filepath.FromSlash(toolchain.ReportPath)), report)
	sealedInput := filepath.Join(sealedRoot, "add.nir.json")
	writeFile(t, sealedInput, string(exampleNIR(t)))
	if _, err := Run(Options{Root: sealedRoot, Input: sealedInput, Output: filepath.Join(sealedRoot, "out", "app")}, sealedRunner); err != nil {
		t.Fatalf("密封发行报告无 src 时应回退核对 sdk 并通过：%v", err)
	}
	// 改动密封 sdk 目标文件后应拒绝。
	writeFile(t, filepath.Join(sealedRoot, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64", "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc // tampered\n")
	if _, err := Run(Options{Root: sealedRoot, Input: sealedInput, Output: filepath.Join(sealedRoot, "out", "app2")}, sealedRunner); err == nil || !strings.Contains(err.Error(), "stale-compiler") {
		t.Fatalf("密封 sdk 目标文件变化应报 build.stale-compiler，实际：%v", err)
	}
}

func TestBuildTargetEntersIdentityAndRecord(t *testing.T) {
	root, runner := newProject(t)
	runner.writeOutput = true
	nirBytes := exampleNIR(t)

	recHost, err := Run(Options{
		Root:      root,
		InputData: nirBytes,
		Output:    filepath.Join(root, "out", "host"),
	}, runner)
	if err != nil {
		t.Fatalf("默认构建失败：%v", err)
	}
	recLinux, err := Run(Options{
		Root:      root,
		Target:    "linux/amd64",
		InputData: nirBytes,
		Output:    filepath.Join(root, "out", "linux"),
	}, runner)
	if err != nil {
		t.Fatalf("linux/amd64 构建失败：%v", err)
	}
	if recLinux.Toolchain.Target != "linux/amd64" || recLinux.Identity.Config.Target != "linux/amd64" {
		t.Fatalf("构建记录目标未更新：toolchain=%q config=%q", recLinux.Toolchain.Target, recLinux.Identity.Config.Target)
	}
	if recHost.Identity.Hash == recLinux.Identity.Hash ||
		recHost.Identity.ArtifactSHA256 == recLinux.Identity.ArtifactSHA256 ||
		recHost.Tools.BuildTag == recLinux.Tools.BuildTag {
		t.Fatal("不同目标平台的 Identity.Hash、ArtifactSHA256 与 BuildTag 必须互不相同")
	}
}
