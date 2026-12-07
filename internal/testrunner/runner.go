package testrunner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mahoo12138/tynel/internal/backend/gofork"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
	"github.com/Mahoo12138/tynel/runtime/testrt"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// CacheDir 是测试套件原生二进制的内容寻址缓存目录（相对编译器根）。
const CacheDir = ".work/test-cache"

// CaseStatus 表示单个原生测试用例的执行结果状态。
type CaseStatus string

const (
	StatusPassed    CaseStatus = "passed"
	StatusFailed    CaseStatus = "failed"
	StatusDataError CaseStatus = "data-error"
	StatusException CaseStatus = "exception"
	StatusCrashed   CaseStatus = "crashed"
	StatusTimeout   CaseStatus = "timeout"
)

// SuiteStatus 表示单个测试文件套件的状态。
type SuiteStatus string

const (
	SuitePassed       SuiteStatus = "passed"
	SuiteFailed       SuiteStatus = "failed"
	SuiteCompileError SuiteStatus = "compile-error"
)

// CaseResult 记录单个测试用例在隔离子进程中的完整结果。
type CaseResult struct {
	Name           string     `json:"name"`
	Status         CaseStatus `json:"status"`
	ExitCode       int        `json:"exitCode"`
	DurationMillis int64      `json:"durationMillis"`
	Message        string     `json:"message,omitempty"`
	Stdout         string     `json:"stdout,omitempty"`
	Stderr         string     `json:"stderr,omitempty"`
}

// SuiteResult 记录单个 *.test.ts 文件的编译与全部匹配用例执行结果。
type SuiteResult struct {
	File               string       `json:"file"`
	Status             SuiteStatus  `json:"status"`
	Cached             bool         `json:"cached"`
	CompileDiagnostics []string     `json:"compileDiagnostics,omitempty"`
	Cases              []CaseResult `json:"cases"`
	DurationMillis     int64        `json:"durationMillis"`
}

// Summary 汇总整次 tynel test 运行统计。
type Summary struct {
	Files          int   `json:"files"`
	TotalCases     int   `json:"totalCases"`
	Passed         int   `json:"passed"`
	Failed         int   `json:"failed"`
	CompileErrors  int   `json:"compileErrors"`
	CachedFiles    int   `json:"cachedFiles"`
	DurationMillis int64 `json:"durationMillis"`
}

// Report 是 tynel test --json 输出的结构化报告。
type Report struct {
	Summary Summary       `json:"summary"`
	Suites  []SuiteResult `json:"suites"`
}

// SuiteBuildInput 描述构建或复用一个测试文件套件二进制所需的全部身份输入。
type SuiteBuildInput struct {
	Root        string
	ProjectRoot string
	NIRBytes    []byte
	Source      *build.Source
	Entry       string
	LockSHA256  string
	GraphHash   string
	Files       []build.File
}

// EnsureSuiteBinary 计算内容缓存键并按需构建测试套件二进制；若缓存中已有匹配工具链和源码身份的产物则直接复用。
func EnsureSuiteBinary(ctx context.Context, in SuiteBuildInput, runner toolchain.Runner) (binaryPath string, cached bool, err error) {
	be := gofork.New(runner)
	prepared, err := be.Prepare(in.Root)
	if err != nil {
		return "", false, err
	}

	keyDoc := struct {
		NIRSHA      string `json:"nirSha"`
		GraphHash   string `json:"graphHash"`
		LockSHA256  string `json:"lockSha256"`
		Target      string `json:"target"`
		CompilerSHA string `json:"compilerSha"`
		ToolexecSHA string `json:"toolexecSha"`
		RuntimeSHA  string `json:"runtimeSha"`
		GoSHA       string `json:"goSha"`
	}{
		NIRSHA:      sha256Bytes(in.NIRBytes),
		GraphHash:   in.GraphHash,
		LockSHA256:  in.LockSHA256,
		Target:      prepared.Config.Target,
		CompilerSHA: prepared.Toolchain.CompilerSHA256,
		ToolexecSHA: prepared.Toolchain.ToolexecSHA256,
		RuntimeSHA:  prepared.Toolchain.RuntimeSHA256,
		GoSHA:       prepared.Toolchain.GoSHA256,
	}
	keyRaw, _ := json.Marshal(keyDoc)
	cacheKey := sha256Bytes(keyRaw)

	suiteBin := filepath.Join(in.Root, filepath.FromSlash(CacheDir), cacheKey, toolchain.HostBinaryRelPath("suite"))
	if isValidCachedSuite(suiteBin, prepared.Toolchain.CompilerSHA256, prepared.Toolchain.RuntimeSHA256) {
		return suiteBin, true, nil
	}

	rec, err := build.Run(build.Options{
		Root:        in.Root,
		ProjectRoot: in.ProjectRoot,
		InputData:   in.NIRBytes,
		Output:      suiteBin,
		Source:      in.Source,
		Entry:       in.Entry,
		LockSHA256:  in.LockSHA256,
		GraphHash:   in.GraphHash,
		Files:       in.Files,
		Context:     ctx,
		Backend:     be,
	}, runner)
	if err != nil {
		return "", false, err
	}
	return rec.Output.Path, false, nil
}

func isValidCachedSuite(suiteBin, compilerSHA, runtimeSHA string) bool {
	recData, err := os.ReadFile(build.RecordPath(suiteBin))
	if err != nil {
		return false
	}
	var rec build.Record
	if err := json.Unmarshal(recData, &rec); err != nil {
		return false
	}
	if rec.Tools.CompilerSHA256 != compilerSHA || rec.Toolchain.RuntimeSHA256 != runtimeSHA {
		return false
	}
	binData, err := os.ReadFile(suiteBin)
	if err != nil {
		return false
	}
	return sha256Bytes(binData) == rec.Output.SHA256
}

// RunCase 在受控超时与独立子进程中执行单个测试用例并分类退出状态。
func RunCase(parentCtx context.Context, binary, caseName string, timeout time.Duration) CaseResult {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary, caseName)
	cmd.WaitDelay = 100 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	elapsed := time.Since(started).Milliseconds()
	outStr := stdout.String()
	errStr := stderr.String()

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return CaseResult{
			Name:           caseName,
			Status:         StatusTimeout,
			ExitCode:       -1,
			DurationMillis: elapsed,
			Message:        fmt.Sprintf("测试执行超时（上限 %s）", timeout),
			Stdout:         outStr,
			Stderr:         errStr,
		}
	}

	if err == nil {
		return CaseResult{
			Name:           caseName,
			Status:         StatusPassed,
			ExitCode:       0,
			DurationMillis: elapsed,
			Stdout:         outStr,
			Stderr:         errStr,
		}
	}

	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}

	switch exitCode {
	case testrt.ExitAssertionFailed:
		return CaseResult{
			Name:           caseName,
			Status:         StatusFailed,
			ExitCode:       exitCode,
			DurationMillis: elapsed,
			Message:        extractPrefixedLine(errStr, "tynel: 断言失败：", "断言失败"),
			Stdout:         outStr,
			Stderr:         errStr,
		}
	case tynelrt.ExitData:
		return CaseResult{
			Name:           caseName,
			Status:         StatusDataError,
			ExitCode:       exitCode,
			DurationMillis: elapsed,
			Message:        extractPrefixedLine(errStr, "tynel: 数据错误：", "运行时数据错误（退出 6）"),
			Stdout:         outStr,
			Stderr:         errStr,
		}
	case tynelrt.ExitUncaughtError:
		return CaseResult{
			Name:           caseName,
			Status:         StatusException,
			ExitCode:       exitCode,
			DurationMillis: elapsed,
			Message:        extractPrefixedLine(errStr, "Uncaught ", "未捕获异常（退出 8）"),
			Stdout:         outStr,
			Stderr:         errStr,
		}
	default:
		return CaseResult{
			Name:           caseName,
			Status:         StatusCrashed,
			ExitCode:       exitCode,
			DurationMillis: elapsed,
			Message:        fmt.Sprintf("测试子进程异常退出（状态码 %d）", exitCode),
			Stdout:         outStr,
			Stderr:         errStr,
		}
	}
}

func extractPrefixedLine(stderr, prefix, fallback string) string {
	for _, line := range strings.Split(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	if trimmed := strings.TrimSpace(stderr); trimmed != "" {
		return trimmed
	}
	return fallback
}

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
