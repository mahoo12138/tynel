package gofork

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type fakeRunner struct {
	calls    int
	lastEnv  []string
	lastName string
	lastArgs []string
	exitCode int
	stderr   string
	err      error
}

func (f *fakeRunner) LookPath(name string) (string, error) { return name, nil }
func (f *fakeRunner) Run(name string, args ...string) (toolchain.Output, error) {
	return f.RunEnv(nil, name, args...)
}
func (f *fakeRunner) RunEnv(env []string, name string, args ...string) (toolchain.Output, error) {
	f.calls++
	f.lastEnv = env
	f.lastName = name
	f.lastArgs = args
	if f.err != nil {
		return toolchain.Output{}, f.err
	}
	return toolchain.Output{ExitCode: f.exitCode, Stderr: f.stderr}, nil
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func newForkProject(t *testing.T, root string) string {
	t.Helper()
	sdk := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	src := filepath.Join(root, ".work", "toolchain", "go1.27.3-src")
	writeFile(t, filepath.Join(sdk, "bin", toolchain.HostBinaryRelPath("go")), "#!/bin/sh\n")
	writeFile(t, filepath.Join(sdk, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\n")
	writeFile(t, filepath.Join(src, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc\n")

	report := toolchain.Report{
		SchemaVersion: 1,
		LockedVersion: "go1.27.3",
		Target:        "darwin/arm64",
		Installs: []toolchain.Install{
			{
				Kind: "sdk",
				Name: "go1.27.3-sdk-darwin-arm64",
				Dir:  sdk,
				Tools: map[string]string{
					"go":      filepath.Join(sdk, "bin", toolchain.HostBinaryRelPath("go")),
					"compile": filepath.Join(sdk, "pkg", "tool", "darwin_arm64", "compile"),
					"link":    filepath.Join(sdk, "pkg", "tool", "darwin_arm64", "link"),
					"asm":     filepath.Join(sdk, "pkg", "tool", "darwin_arm64", "asm"),
				},
			},
			{Kind: "src", Name: "go1.27.3-src", Dir: src},
		},
	}
	repData, _ := json.MarshalIndent(report, "", "  ")
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)), string(repData))

	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.ForkManifestPath)), "{}\n")
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(CompilerPath))), "compile-bin")
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(ToolexecPath))), "toolexec-bin")
	writeFile(t, filepath.Join(root, filepath.FromSlash(SupportDir), "support.go"), "package main\n")
	writeFile(t, filepath.Join(root, filepath.FromSlash(RuntimeDir), "tynelrt", "string.go"), "package tynelrt\n")

	st := toolchain.ForkStamp{
		SchemaVersion:    toolchain.ForkStampSchemaVersion,
		BuildMode:        toolchain.ForkBuildModeOverlay,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamVersion:  "go1.27.3",
		UpstreamCommit:   "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		CompilerSHA256:   shaHex("compile-bin"),
		ToolexecSHA256:   shaHex("toolexec-bin"),
		PatchSetSHA256:   strings.Repeat("a", 64),
		BuiltAt:          "2026-11-26T00:00:00+08:00",
		Sources: map[string]string{
			toolchain.ForkManifestPath:                     shaHex("{}\n"),
			"upstream/src/cmd/compile/internal/gc/main.go": shaHex("package gc\n"),
		},
	}
	stData, _ := json.MarshalIndent(st, "", "  ")
	writeFile(t, filepath.Join(root, filepath.FromSlash(StampPath)), string(stData))
	return root
}

func TestPrepareBuildAndVerifyPostBuild(t *testing.T) {
	root := newForkProject(t, t.TempDir())
	runner := &fakeRunner{}
	var b backend.Backend = New(runner)

	prep, err := b.Prepare(root)
	if err != nil {
		t.Fatalf("Prepare 失败：%v", err)
	}
	if prep.Backend != Name || prep.Toolchain.ToolchainVersion != toolchain.ToolchainVersion || prep.Toolchain.BuildMode != toolchain.ForkBuildModeOverlay {
		t.Fatalf("Prepare 身份异常：%+v", prep.Toolchain)
	}
	if prep.Routes.Go == "" || prep.Routes.Compile == "" || prep.Routes.Link == "" || prep.Routes.Asm == "" || prep.Routes.Toolexec == "" {
		t.Fatalf("Prepare 路由不完整：%+v", prep.Routes)
	}
	if !strings.HasSuffix(filepath.ToSlash(prep.Routes.Link), "/link") || !strings.HasSuffix(filepath.ToSlash(prep.Routes.Asm), "/asm") {
		t.Fatalf("link/asm 路由异常：%+v", prep.Routes)
	}

	res, err := b.Build(context.Background(), prep, backend.Request{
		Root:           root,
		SnapshotPath:   filepath.Join(root, "snap.nir.json"),
		OutputPath:     filepath.Join(root, "out", "app"),
		ArtifactSHA256: strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatalf("Build 失败：%v", err)
	}
	if res.BuildTag != "tynel_"+strings.Repeat("b", 64) {
		t.Fatalf("BuildTag=%q 不符", res.BuildTag)
	}
	env := map[string]string{}
	for _, kv := range runner.lastEnv {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if env["TYNEL_TOOL_ROOT"] != root {
		t.Errorf("TYNEL_TOOL_ROOT=%q，期望 %q", env["TYNEL_TOOL_ROOT"], root)
	}
	if env["TYNEL_TOOL_SDK"] == "" || env["TYNEL_COMPILE"] != prep.Routes.Compile {
		t.Errorf("缺少受控工具环境变量：%+v", env)
	}
	if err := b.VerifyPostBuild(prep); err != nil {
		t.Fatalf("VerifyPostBuild 失败：%v", err)
	}

	// 构筑期间篡改 toolexec 必须在发布前被拦下。
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(ToolexecPath))), "tampered-toolexec")
	err = b.VerifyPostBuild(prep)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "build.input-changed" {
		t.Fatalf("期望 build.input-changed，实际：%v", err)
	}
}

func TestPrepareRejectsEscapingLinkRouteAndStaleToolexec(t *testing.T) {
	// 1. 篡改 toolexec 使其与 stamp 不符 -> build.stale-compiler
	root := newForkProject(t, t.TempDir())
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(ToolexecPath))), "changed")
	_, err := New(&fakeRunner{}).Prepare(root)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "build.stale-compiler" {
		t.Fatalf("toolexec 与戳记不符应报 build.stale-compiler，实际：%v", err)
	}

	// 2. link 路由越出项目根 -> toolchain.path-escape
	root2 := newForkProject(t, t.TempDir())
	rep, err := toolchain.LoadReport(filepath.Join(root2, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	rep.Installs[0].Tools["link"] = "../outside/link"
	raw, _ := json.MarshalIndent(rep, "", "  ")
	writeFile(t, filepath.Join(root2, filepath.FromSlash(toolchain.ReportPath)), string(raw))
	_, err = New(&fakeRunner{}).Prepare(root2)
	if !errors.As(err, &d) || d.Code != "toolchain.path-escape" {
		t.Fatalf("越界 link 路由应报 toolchain.path-escape，实际：%v", err)
	}
}

func TestToolexecArgument(t *testing.T) {
	plain := filepath.Join("a", "b")
	if got, err := toolexecArgument(plain); err != nil || got != plain {
		t.Fatalf("普通路径：%q %v", got, err)
	}
	spaced := filepath.Join("a b", "toolexec")
	if got, err := toolexecArgument(spaced); err != nil || got != "'"+spaced+"'" {
		t.Fatalf("空格路径：%q %v", got, err)
	}
	quoted := "a'b c"
	if got, err := toolexecArgument(quoted); err != nil || got != `"`+quoted+`"` {
		t.Fatalf("单引号路径：%q %v", got, err)
	}
	if _, err := toolexecArgument(`a'b"c d`); err == nil {
		t.Fatal("同时含两种引号的路径应被拒绝")
	}
}

func TestPrepareChecksPatchedSourceInSourceBootstrapSealedRelease(t *testing.T) {
	root := newForkProject(t, t.TempDir())
	sdk := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	patchedContent := "package gc // patched-by-bootstrap\n"
	writeFile(t, filepath.Join(sdk, "src", "cmd", "compile", "internal", "gc", "main.go"), patchedContent)

	// 模拟密封 source-bootstrap 发行包：toolchain.json 仅保留 sdk（无 src）。
	rep, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		t.Fatal(err)
	}
	rep.Installs = rep.Installs[:1]
	rawRep, _ := json.MarshalIndent(rep, "", "  ")
	writeFile(t, filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)), string(rawRep))

	st := toolchain.ForkStamp{
		SchemaVersion:    toolchain.ForkStampSchemaVersion,
		BuildMode:        toolchain.ForkBuildModeBootstrap,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamVersion:  "go1.27.3",
		UpstreamCommit:   "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		CompilerSHA256:   shaHex("compile-bin"),
		ToolexecSHA256:   shaHex("toolexec-bin"),
		PatchSetSHA256:   strings.Repeat("a", 64),
		BuiltAt:          "2026-11-26T00:00:00+08:00",
		Sources: map[string]string{
			toolchain.ForkManifestPath:                     shaHex("{}\n"),
			"upstream/src/cmd/compile/internal/gc/main.go": shaHex("package gc\n"),
			"patched/src/cmd/compile/internal/gc/main.go":  shaHex(patchedContent),
		},
	}
	rawSt, _ := json.MarshalIndent(st, "", "  ")
	writeFile(t, filepath.Join(root, filepath.FromSlash(StampPath)), string(rawSt))

	prep, err := New(&fakeRunner{}).Prepare(root)
	if err != nil {
		t.Fatalf("密封 source-bootstrap 包 Prepare 应通过：%v", err)
	}
	if prep.Toolchain.BuildMode != toolchain.ForkBuildModeBootstrap {
		t.Fatalf("BuildMode=%q，期望 source-bootstrap", prep.Toolchain.BuildMode)
	}

	// 篡改自举树内补丁后源码必须报 build.stale-compiler。
	writeFile(t, filepath.Join(sdk, "src", "cmd", "compile", "internal", "gc", "main.go"), "package gc // tampered\n")
	_, err = New(&fakeRunner{}).Prepare(root)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "build.stale-compiler" {
		t.Fatalf("篡改 patched/ 源码应报 build.stale-compiler，实际：%v", err)
	}
}

func TestBuildArgsForDebugAndProfileModes(t *testing.T) {
	root := newForkProject(t, t.TempDir())
	runner := &fakeRunner{}
	b := New(runner)
	prep, err := b.Prepare(root)
	if err != nil {
		t.Fatalf("Prepare 失败：%v", err)
	}

	hasArg := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	tagsValue := func(args []string) string {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-tags" {
				return args[i+1]
			}
		}
		return ""
	}

	// 默认构建：无 -gcflags，无 tyneldebug / tynelprof。
	if _, err := b.Build(context.Background(), prep, backend.Request{
		Root: root, SnapshotPath: filepath.Join(root, "snap.nir.json"),
		OutputPath: filepath.Join(root, "out", "def"), ArtifactSHA256: strings.Repeat("1", 64),
	}); err != nil {
		t.Fatalf("默认构建失败：%v", err)
	}
	if hasArg(runner.lastArgs, "-gcflags=all=-N -l") {
		t.Errorf("默认构建不应传递 -gcflags=all=-N -l：%v", runner.lastArgs)
	}
	if tv := tagsValue(runner.lastArgs); strings.Contains(tv, "tyneldebug") || strings.Contains(tv, "tynelprof") {
		t.Errorf("默认构建不应包含 tyneldebug/tynelprof tag：%q", tv)
	}

	// Debug 构建：包含 -gcflags=all=-N -l 与 tyneldebug。
	if _, err := b.Build(context.Background(), prep, backend.Request{
		Root: root, SnapshotPath: filepath.Join(root, "snap.nir.json"),
		OutputPath: filepath.Join(root, "out", "dbg"), ArtifactSHA256: strings.Repeat("2", 64), Debug: true,
	}); err != nil {
		t.Fatalf("Debug 构建失败：%v", err)
	}
	if !hasArg(runner.lastArgs, "-gcflags=all=-N -l") {
		t.Errorf("Debug 构建缺少 -gcflags=all=-N -l：%v", runner.lastArgs)
	}
	if tv := tagsValue(runner.lastArgs); !strings.Contains(tv, "tyneldebug") || strings.Contains(tv, "tynelprof") {
		t.Errorf("Debug 构建 tag 异常：%q", tv)
	}

	// Profile CPU / Mem 构建：包含 tynelprof 与对应模式 tag。
	for _, mode := range []string{"cpu", "mem"} {
		if _, err := b.Build(context.Background(), prep, backend.Request{
			Root: root, SnapshotPath: filepath.Join(root, "snap.nir.json"),
			OutputPath: filepath.Join(root, "out", mode), ArtifactSHA256: strings.Repeat("3", 64), Profile: mode,
		}); err != nil {
			t.Fatalf("Profile(%s) 构建失败：%v", mode, err)
		}
		tv := tagsValue(runner.lastArgs)
		if !strings.Contains(tv, "tynelprof") || !strings.Contains(tv, "tynelprof_"+mode) {
			t.Errorf("Profile(%s) 构建缺少预期 tag：%q", mode, tv)
		}
	}

	// 非法 Profile 模式应报 build.bad-profile。
	_, err = b.Build(context.Background(), prep, backend.Request{
		Root: root, SnapshotPath: filepath.Join(root, "snap.nir.json"),
		OutputPath: filepath.Join(root, "out", "bad"), ArtifactSHA256: strings.Repeat("4", 64), Profile: "gpu",
	})
	var bad *diagnostic.Diagnostic
	if !errors.As(err, &bad) || bad.Code != "build.bad-profile" {
		t.Fatalf("非法 profile 应报 build.bad-profile，实际：%v", err)
	}
}

func TestBuildCrossTargetOverridesGOOSGOARCH(t *testing.T) {
	root := newForkProject(t, t.TempDir())
	runner := &fakeRunner{}
	b := New(runner)
	prep, err := b.Prepare(root)
	if err != nil {
		t.Fatalf("Prepare 失败：%v", err)
	}

	for _, tc := range []struct {
		target string
		goos   string
		goarch string
	}{
		{"linux/arm64", "linux", "arm64"},
		{"linux/amd64", "linux", "amd64"},
		{"windows/amd64", "windows", "amd64"},
	} {
		_, err := b.Build(context.Background(), prep, backend.Request{
			Root:           root,
			Target:         tc.target,
			SnapshotPath:   filepath.Join(root, "snap.nir.json"),
			OutputPath:     filepath.Join(root, "out", tc.goos+"-"+tc.goarch),
			ArtifactSHA256: strings.Repeat("5", 64),
		})
		if err != nil {
			t.Fatalf("交叉构建 %s 失败：%v", tc.target, err)
		}
		env := map[string]string{}
		for _, kv := range runner.lastEnv {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = v
		}
		if env["GOOS"] != tc.goos || env["GOARCH"] != tc.goarch || env["CGO_ENABLED"] != "0" {
			t.Errorf("目标 %s 环境不符：GOOS=%q GOARCH=%q CGO_ENABLED=%q", tc.target, env["GOOS"], env["GOARCH"], env["CGO_ENABLED"])
		}
		if env["TYNEL_COMPILE"] != prep.Routes.Compile {
			t.Errorf("交叉构建应继续使用宿主编译器路由 %q，实际 %q", prep.Routes.Compile, env["TYNEL_COMPILE"])
		}
	}
}
