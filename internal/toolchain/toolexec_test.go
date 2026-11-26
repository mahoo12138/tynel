package toolchain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolveToolExecRoutesCompileLinkAsm(t *testing.T) {
	root := t.TempDir()
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	toolDir := filepath.Join(sdkDir, "pkg", "tool", "darwin_arm64")
	sdkCompile := filepath.Join(toolDir, "compile")
	sdkLink := filepath.Join(toolDir, "link")
	sdkAsm := filepath.Join(toolDir, "asm")
	forkCompile := filepath.Join(root, ".work", "bridge", "compile")
	for _, p := range []string{sdkCompile, sdkLink, sdkAsm, forkCompile} {
		writeExec(t, p)
	}

	env := ToolExecEnv{
		Compile:    forkCompile,
		ToolRoot:   root,
		ToolSDK:    sdkDir,
		ImportPath: "github.com/Mahoo12138/tynel/bridge/go/support",
	}

	// compile 路由到 TYNEL_COMPILE，并保留原始参数。
	got, err := ResolveToolExec([]string{sdkCompile, "-p", "main", "-o", "pkg.a"}, env)
	if err != nil {
		t.Fatalf("compile 路由失败：%v", err)
	}
	if got.Tool != "compile" || got.ExecPath != forkCompile || len(got.Args) != 4 {
		t.Fatalf("compile 路由结果不符：%+v", got)
	}

	// link 与 asm 路由到隔离 SDK 原工具。
	for _, tc := range []struct {
		name string
		path string
	}{
		{"link", sdkLink},
		{"asm", sdkAsm},
	} {
		route, err := ResolveToolExec([]string{tc.path, "-V=full"}, env)
		if err != nil {
			t.Fatalf("%s 路由失败：%v", tc.name, err)
		}
		if route.Tool != tc.name || route.ExecPath != tc.path || len(route.Args) != 1 || route.Args[0] != "-V=full" {
			t.Fatalf("%s 路由结果不符：%+v", tc.name, route)
		}
	}

	// 验证路由追踪写入 JSONL。
	traceFile := filepath.Join(t.TempDir(), "routes.jsonl")
	if err := RecordToolExecTrace(traceFile, got); err != nil {
		t.Fatalf("写入路由追踪失败：%v", err)
	}
	data, err := os.ReadFile(traceFile)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ToolExecRoute
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &decoded); err != nil {
		t.Fatalf("解析路由追踪 JSONL 失败：%v", err)
	}
	if decoded.Tool != "compile" || decoded.ExecPath != forkCompile || decoded.ImportPath != env.ImportPath {
		t.Fatalf("路由追踪内容不符：%+v", decoded)
	}
}

func TestResolveToolExecRejectsEscapeAndDisallowedTools(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	sdkDir := filepath.Join(root, ".work", "toolchain", "go1.27.3-sdk-darwin-arm64")
	toolDir := filepath.Join(sdkDir, "pkg", "tool", "darwin_arm64")
	sdkCompile := filepath.Join(toolDir, "compile")
	sdkLink := filepath.Join(toolDir, "link")
	forkCompile := filepath.Join(root, ".work", "bridge", "compile")
	outsideCompile := filepath.Join(outside, "compile")
	outsideLink := filepath.Join(outside, "link")
	for _, p := range []string{sdkCompile, sdkLink, forkCompile, outsideCompile, outsideLink} {
		writeExec(t, p)
	}

	// 1. 缺少参数 -> 用法错误（退出 2）
	_, err := ResolveToolExec(nil, ToolExecEnv{ToolRoot: root})
	wantDiagCode(t, err, "toolexec.missing-tool")
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitUsage {
		t.Fatalf("missing-tool 退出状态为 %d，期望 %d", got, diagnostic.ExitUsage)
	}

	// 2. 非白名单工具名 -> toolexec.disallowed-tool（退出 4）
	_, err = ResolveToolExec([]string{"/bin/sh", "-c", "true"}, ToolExecEnv{ToolRoot: root, Compile: forkCompile})
	wantDiagCode(t, err, "toolexec.disallowed-tool")
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitEnvironment {
		t.Fatalf("disallowed-tool 退出状态为 %d，期望 %d", got, diagnostic.ExitEnvironment)
	}

	// 3. 根外工具路径 -> toolchain.path-escape（退出 4）
	_, err = ResolveToolExec([]string{outsideLink, "-V=full"}, ToolExecEnv{ToolRoot: root, ToolSDK: sdkDir, Compile: forkCompile})
	wantDiagCode(t, err, "toolchain.path-escape")
	if got := diagnostic.ExitCode(err); got != diagnostic.ExitEnvironment {
		t.Fatalf("根外工具退出状态为 %d，期望 %d", got, diagnostic.ExitEnvironment)
	}

	// 4. 根外 TYNEL_COMPILE -> toolchain.path-escape（退出 4）
	_, err = ResolveToolExec([]string{sdkCompile, "-V=full"}, ToolExecEnv{ToolRoot: root, ToolSDK: sdkDir, Compile: outsideCompile})
	wantDiagCode(t, err, "toolchain.path-escape")

	// 5. 缺少 TYNEL_COMPILE -> toolexec.missing-compile（退出 4）
	_, err = ResolveToolExec([]string{sdkCompile, "-V=full"}, ToolExecEnv{ToolRoot: root, ToolSDK: sdkDir})
	wantDiagCode(t, err, "toolexec.missing-compile")

	// 6. 根内符号链接逃逸到根外 -> toolchain.path-escape（退出 4）
	symlinkLink := filepath.Join(toolDir, "asm")
	if err := os.Symlink(outsideLink, symlinkLink); err != nil {
		t.Fatal(err)
	}
	_, err = ResolveToolExec([]string{symlinkLink, "-V=full"}, ToolExecEnv{ToolRoot: root, ToolSDK: sdkDir, Compile: forkCompile})
	wantDiagCode(t, err, "toolchain.path-escape")

	// 7. 位于根内但不在 SDK pkg/tool 目录下的 link -> toolchain.path-escape（退出 4）
	rogueLink := filepath.Join(root, ".work", "rogue", "link")
	writeExec(t, rogueLink)
	_, err = ResolveToolExec([]string{rogueLink, "-V=full"}, ToolExecEnv{ToolRoot: root, ToolSDK: sdkDir, Compile: forkCompile})
	wantDiagCode(t, err, "toolchain.path-escape")
}
