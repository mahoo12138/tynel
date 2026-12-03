package bootstraptest

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type dogfoodServiceStats struct {
	Count        int     `json:"count"`
	WarnCount    int     `json:"warnCount"`
	ErrorCount   int     `json:"errorCount"`
	MinLatencyMs float64 `json:"minLatencyMs"`
	MaxLatencyMs float64 `json:"maxLatencyMs"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
}

type dogfoodReport struct {
	TotalLines     int                            `json:"totalLines"`
	ParsedLines    int                            `json:"parsedLines"`
	MalformedLines int                            `json:"malformedLines"`
	WarnLines      int                            `json:"warnLines"`
	ErrorLines     int                            `json:"errorLines"`
	ReportSha256   string                         `json:"reportSha256"`
	Services       map[string]dogfoodServiceStats `json:"services"`
}

// TestDogfoodLogAnalyzerEndToEnd 验证真实多模块 Tynel Dogfooding 项目
// （examples/dogfood_log_analyzer）的 tynel test、原生构建与文件/stdin 双模式实机运行。
func TestDogfoodLogAnalyzerEndToEnd(t *testing.T) {
	root := repoRoot(t)
	bin := ensureTynelBin(t, root)

	// 1. 运行原生 tynel test 单元测试套件
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	testCmd := exec.CommandContext(ctx, bin, "test", "examples/dogfood_log_analyzer/tests/analyzer.test.ts")
	testCmd.Dir = root
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("tynel test dogfood 项目失败：%v\n%s", err, string(out))
	}

	// 2. 构建原生可执行文件
	appBin := buildNativeTouchstone(t, root, bin, "examples/dogfood_log_analyzer/src/main.ts", "dogfood-log-analyzer")

	// 3. 文件路径参数模式运行（GOGC=1）
	samplePath := filepath.Join(root, "examples", "dogfood_log_analyzer", "sample.log")
	runCmd := exec.CommandContext(ctx, appBin, samplePath)
	runCmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	fileOut, err := runCmd.Output()
	if err != nil {
		t.Fatalf("文件模式运行 dogfood-log-analyzer 失败：%v", err)
	}

	// 4. Stdin 模式运行并比对逐字节一致性
	sampleBytes, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	stdinOut, stdinErr, stdinCode := runBinary(t, appBin, string(sampleBytes), "GOGC=1", "GOMAXPROCS=1")
	if stdinCode != 0 || stdinErr != "" {
		t.Fatalf("stdin 模式运行异常：code=%d stderr=%q", stdinCode, stdinErr)
	}
	if string(fileOut) != stdinOut {
		t.Fatalf("文件模式与 stdin 模式输出不一致：\nfile:\n%s\nstdin:\n%s", string(fileOut), stdinOut)
	}

	var rep dogfoodReport
	if err := json.Unmarshal(fileOut, &rep); err != nil {
		t.Fatalf("解析 dogfood JSON 报告失败：%v\nraw=%s", err, string(fileOut))
	}
	if rep.TotalLines != 7 || rep.ParsedLines != 6 || rep.MalformedLines != 1 || rep.WarnLines != 1 || rep.ErrorLines != 1 {
		t.Fatalf("汇总计数不符预期：%+v", rep)
	}
	if len(rep.ReportSha256) != 64 {
		t.Fatalf("reportSha256 长度非法：%q", rep.ReportSha256)
	}
	auth := rep.Services["auth-api"]
	if auth.Count != 3 || auth.WarnCount != 1 || auth.AvgLatencyMs != 25 {
		t.Fatalf("auth-api 统计异常：%+v", auth)
	}
	billing := rep.Services["billing"]
	if billing.Count != 2 || billing.ErrorCount != 1 || billing.AvgLatencyMs != 117.5 {
		t.Fatalf("billing 统计异常：%+v", billing)
	}
}
