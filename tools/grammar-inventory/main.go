package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	checkOnly := flag.Bool("check", false, "校验已提交的覆盖矩阵、可执行证据与受管文档统计是否与当前源码一致")
	baselineOnly := flag.Bool("baseline-only", false, "离线模式：仅使用已提交 JSON 基线中的上游 Kind 列表（不执行上游源码实时审计）")
	testReport := flag.String("test-report", "", "可选：`go test -json` 生成的 NDJSON 报告路径，用于核验绑定测试的真实运行结果")
	requireAllEvidence := flag.Bool("require-all-evidence", false, "与 --test-report 搭配使用：要求所有 GrammarForm 绑定的测试均在报告中执行并通过")
	rootFlag := flag.String("root", ".", "仓库根目录")
	flag.Parse()

	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}

	inv, prov, err := BuildInventory(root, BuildOptions{BaselineOnly: *baselineOnly})
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}

	if *testReport != "" {
		rep, rerr := verifyTestReport(root, *testReport, inv, *requireAllEvidence)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "grammar-inventory --test-report: %v\n", rerr)
			os.Exit(1)
		}
		fmt.Printf("OK [runtime-evidence]: %d/%d 条 GrammarForm、%d/%d 条证据绑定运行通过（唯一测试=%d, 跳过绑定=%d, 缺失绑定=%d）\n",
			rep.PassedForms, rep.TotalForms, rep.PassedBindings, rep.TotalBindings, rep.PassedTests, len(rep.SkippedBindings), len(rep.MissingBindings))
	}

	jsonBytes, err := FormatJSON(inv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	mdBytes := RenderMarkdown(inv)

	jsonPath := filepath.Join(root, filepath.FromSlash(jsonOutRelPath))
	mdPath := filepath.Join(root, filepath.FromSlash(mdOutRelPath))

	if *checkOnly {
		for _, pair := range []struct {
			path string
			want []byte
		}{{jsonPath, jsonBytes}, {mdPath, mdBytes}} {
			got, rerr := os.ReadFile(pair.path)
			if rerr != nil || !bytes.Equal(got, pair.want) {
				fmt.Fprintf(os.Stderr, "grammar-inventory --check: %s 存在漂移，请重新运行生成器\n", pair.path)
				os.Exit(1)
			}
		}
		if err := syncDocStats(root, inv, true); err != nil {
			fmt.Fprintf(os.Stderr, "grammar-inventory --check: %v\n", err)
			os.Exit(1)
		}
		ev := inv.Summary.Forms.Evidence
		fmt.Printf("OK [%s]: %d 个 TypeScript 7.0.2 ast.Kind（commit=%s, sha256=%s）、%d 条 GrammarForm、%d 条可执行测试证据（%d 文件/%d 测试函数）及受管文档统计全部通过审计\n",
			prov.SourceMode, inv.Summary.TotalUpstreamKinds, shortHash(prov.Commit, 12), shortHash(prov.KindSHA256, 16),
			inv.Summary.Forms.TotalForms, ev.TotalBindings, ev.VerifiedTestFiles, ev.VerifiedTestFuncs)
		return
	}

	if err := os.MkdirAll(filepath.Dir(jsonPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(jsonPath, jsonBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(mdPath, mdBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	if err := syncDocStats(root, inv, false); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	ev := inv.Summary.Forms.Evidence
	fmt.Printf("已生成 [%s] %s、%s 并同步 3 份受管文档统计（%d 个 ast.Kind / %d 条 Form / %d 条已核验可执行证据）\n",
		prov.SourceMode, jsonOutRelPath, mdOutRelPath, inv.Summary.TotalUpstreamKinds, inv.Summary.Forms.TotalForms, ev.TotalBindings)
}
