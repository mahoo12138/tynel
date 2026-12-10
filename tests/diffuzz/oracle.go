package diffuzz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

const execTimeout = 20 * time.Second

// OracleResult 描述单次随机程序差分编译与执行的结果。
type OracleResult struct {
	OK           bool
	Stage        string
	Reason       string
	DefaultExit  int
	SemaExit     int
	GoForkExit   int
	GoForkStdout string
	C99Exit      int
	C99Stdout    string
}

// RunDifferential 执行完整的差分流水线：
//  1. 分别使用 default 与 sema 检查器对 src 执行类型检查与 NIR 生成；
//  2. 对产出的 NIR 执行 EncodeBytes -> DecodeBytes -> nir.Verify 序列化往返校验；
//  3. 分别通过 gofork 与 c99 后端构建并执行二进制；
//  4. 校验双检查器与双后端在退出码与标准输出上的逐字节等价性。
func RunDifferential(root string, h *host.Host, src string) OracleResult {
	workDir, err := os.MkdirTemp("", "tynel-diffuzz-*")
	if err != nil {
		return OracleResult{Stage: "setup", Reason: fmt.Sprintf("创建临时目录失败: %v", err)}
	}
	defer os.RemoveAll(workDir)

	entryPath := filepath.Join(workDir, "main.ts")
	if err := os.WriteFile(entryPath, []byte(src), 0o600); err != nil {
		return OracleResult{Stage: "setup", Reason: fmt.Sprintf("写入源码失败: %v", err)}
	}

	nirByMode := make(map[string][]byte, 2)
	var defaultExit, semaExit int

	for _, mode := range []string{"default", "sema"} {
		res, err := analyzeMode(h, entryPath, mode)
		if err != nil {
			return OracleResult{Stage: "frontend:" + mode, Reason: err.Error()}
		}
		code := res.ExitCode()
		if mode == "default" {
			defaultExit = code
		} else {
			semaExit = code
		}
		if code != 0 {
			return OracleResult{
				Stage:       "typecheck:" + mode,
				Reason:      fmt.Sprintf("模式 %s 编译退出码 %d: diag=%+v cap=%+v", mode, code, res.Diagnostics, res.Capability),
				DefaultExit: defaultExit,
				SemaExit:    semaExit,
			}
		}
		if res.NIR == nil {
			return OracleResult{Stage: "nir:" + mode, Reason: "前端未产出 NIR"}
		}
		if err := nir.Verify(res.NIR); err != nil {
			return OracleResult{Stage: "nir-verify:" + mode, Reason: err.Error()}
		}
		encoded, err := nir.EncodeBytes(res.NIR)
		if err != nil {
			return OracleResult{Stage: "nir-encode:" + mode, Reason: err.Error()}
		}
		decoded, err := nir.DecodeBytes(encoded, nir.DefaultLimits())
		if err != nil {
			return OracleResult{Stage: "nir-decode:" + mode, Reason: err.Error()}
		}
		if err := nir.Verify(decoded); err != nil {
			return OracleResult{Stage: "nir-roundtrip-verify:" + mode, Reason: err.Error()}
		}
		nirByMode[mode] = encoded
	}

	if defaultExit != semaExit {
		return OracleResult{
			Stage:       "checker-diff",
			Reason:      fmt.Sprintf("default 退出码 %d != sema 退出码 %d", defaultExit, semaExit),
			DefaultExit: defaultExit,
			SemaExit:    semaExit,
		}
	}

	// 双后端差分构建与执行（同时验证 default 与 sema 产出的 NIR 均能一致运行）
	type runOut struct {
		exit   int
		stdout string
	}
	results := make(map[string]runOut, 4)

	for _, mode := range []string{"default", "sema"} {
		for _, backendName := range []string{"gofork", "c99"} {
			key := mode + "/" + backendName
			binPath := toolchain.HostBinaryRelPath(filepath.Join(workDir, "bin_"+mode+"_"+backendName))
			rec, err := build.Run(build.Options{
				Root:        root,
				InputData:   nirByMode[mode],
				Output:      binPath,
				BackendName: backendName,
			}, toolchain.Exec{})
			if err != nil {
				return OracleResult{
					Stage:  "build:" + key,
					Reason: err.Error(),
				}
			}
			out, exitCode, err := execBinary(rec.Output.Path)
			if err != nil {
				return OracleResult{
					Stage:  "exec:" + key,
					Reason: err.Error(),
				}
			}
			results[key] = runOut{exit: exitCode, stdout: out}
		}
	}

	ref := results["default/gofork"]
	c99Ref := results["default/c99"]

	for _, key := range []string{"default/c99", "sema/gofork", "sema/c99"} {
		cur := results[key]
		if cur.exit != ref.exit || cur.stdout != ref.stdout {
			return OracleResult{
				OK:           false,
				Stage:        "oracle-mismatch:" + key,
				Reason:       fmt.Sprintf("default/gofork(exit=%d, out=%q) != %s(exit=%d, out=%q)", ref.exit, ref.stdout, key, cur.exit, cur.stdout),
				DefaultExit:  defaultExit,
				SemaExit:     semaExit,
				GoForkExit:   ref.exit,
				GoForkStdout: ref.stdout,
				C99Exit:      c99Ref.exit,
				C99Stdout:    c99Ref.stdout,
			}
		}
	}

	return OracleResult{
		OK:           true,
		Stage:        "ok",
		DefaultExit:  defaultExit,
		SemaExit:     semaExit,
		GoForkExit:   ref.exit,
		GoForkStdout: ref.stdout,
		C99Exit:      c99Ref.exit,
		C99Stdout:    c99Ref.stdout,
	}
}

func analyzeMode(h *host.Host, entryPath, mode string) (*pipeline.Result, error) {
	prev, hadPrev := os.LookupEnv("TYNEL_CHECKER")
	if mode == "sema" {
		_ = os.Setenv("TYNEL_CHECKER", "sema")
	} else {
		_ = os.Setenv("TYNEL_CHECKER", "")
	}
	defer func() {
		if hadPrev {
			_ = os.Setenv("TYNEL_CHECKER", prev)
		} else {
			_ = os.Unsetenv("TYNEL_CHECKER")
		}
	}()
	return h.Analyze(entryPath, "build", toolchain.Exec{})
}

func execBinary(binPath string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), -1, fmt.Errorf("运行 %s 超时（>%s）", binPath, execTimeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return stdout.String(), -1, err
		}
		return stdout.String(), exitErr.ExitCode(), nil
	}
	return stdout.String(), 0, nil
}
