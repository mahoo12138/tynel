package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/internal/build"
)

func TestBCK001OfficialCLIBackendRegistration(t *testing.T) {
	root, ok := findRepoRoot()
	if !ok {
		t.Skip("找不到项目根，跳过正式 CLI 构建测试")
	}

	tmpDir := t.TempDir()
	cliBin := filepath.Join(tmpDir, "tynel")

	// 1. 干净构建正式 CLI 二进制，确保不依赖测试包导入注册后端。
	buildCLI := exec.Command("go", "build", "-o", cliBin, "./cmd/tynel")
	buildCLI.Dir = root
	if out, err := buildCLI.CombinedOutput(); err != nil {
		t.Fatalf("构建正式 tynel CLI 失败：%v\n%s", err, out)
	}

	srcDir := filepath.Join(tmpDir, "proj")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("创建临时项目目录失败：%v", err)
	}
	srcFile := filepath.Join(srcDir, "hello.ts")
	src := "console.log(21 + 21);\n"
	if err := os.WriteFile(srcFile, []byte(src), 0o600); err != nil {
		t.Fatalf("写入测试源码失败：%v", err)
	}

	runCLI := func(extraEnv []string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(cliBin, args...)
		cmd.Dir = root
		if len(extraEnv) > 0 {
			cmd.Env = append(os.Environ(), extraEnv...)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else {
				t.Fatalf("执行 CLI 失败：%v", err)
			}
		}
		return stdout.String(), stderr.String(), code
	}

	// 2. 默认后端（gofork）构建与运行
	goOutBin := filepath.Join(tmpDir, "app_gofork")
	_, stderr, code := runCLI([]string{"TYNEL_BACKEND="}, "build", "--root", srcDir, "-o", goOutBin, srcFile)
	if code != 0 {
		t.Fatalf("默认后端构建失败（退出 %d）：%s", code, stderr)
	}
	outBytes, err := exec.Command(goOutBin).Output()
	if err != nil {
		t.Fatalf("运行默认后端产物失败：%v", err)
	}
	if string(outBytes) != "42\n" {
		t.Fatalf("默认后端输出 = %q, want %q", string(outBytes), "42\n")
	}

	// 3. 正式 CLI 通过 TYNEL_BACKEND=c99 构建与运行
	c99OutBin := filepath.Join(tmpDir, "app_c99")
	_, stderr, code = runCLI([]string{"TYNEL_BACKEND=c99"}, "build", "--root", srcDir, "-o", c99OutBin, srcFile)
	if code != 0 {
		t.Fatalf("正式 CLI 使用 TYNEL_BACKEND=c99 构建失败（退出 %d）：%s", code, stderr)
	}
	outBytes, err = exec.Command(c99OutBin).Output()
	if err != nil {
		t.Fatalf("运行 c99 后端产物失败：%v", err)
	}
	if string(outBytes) != "42\n" {
		t.Fatalf("c99 后端输出 = %q, want %q", string(outBytes), "42\n")
	}
	recBytes, err := os.ReadFile(build.RecordPath(c99OutBin))
	if err != nil {
		t.Fatalf("读取 c99 构建记录失败：%v", err)
	}
	var rec build.Record
	if err := json.Unmarshal(recBytes, &rec); err != nil {
		t.Fatalf("解析 c99 构建记录失败：%v", err)
	}
	if rec.RuntimeABI != abi.VersionV2String() {
		t.Fatalf("c99 构建记录 RuntimeABI = %q, want %q", rec.RuntimeABI, abi.VersionV2String())
	}

	// 4. 未知后端应返回可诊断的 build.unknown-backend 错误
	badOutBin := filepath.Join(tmpDir, "app_bad")
	_, stderr, code = runCLI([]string{"TYNEL_BACKEND=nonexistent"}, "build", "--root", srcDir, "-o", badOutBin, srcFile)
	if code == 0 {
		t.Fatal("未知后端应当构建失败")
	}
	if !strings.Contains(stderr, "build.unknown-backend") {
		t.Fatalf("未知后端错误信息应包含 build.unknown-backend，实际：%s", stderr)
	}
}
