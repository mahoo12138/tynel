package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// stripNIRPositions 递归剥离 NIR JSON 结构中的 pos 与 debug 字段，用于严格比较格式化前后的程序语义等价性。
func stripNIRPositions(v any) any {
	switch node := v.(type) {
	case map[string]any:
		delete(node, "pos")
		delete(node, "debug")
		for k, child := range node {
			node[k] = stripNIRPositions(child)
		}
		return node
	case []any:
		for i, child := range node {
			node[i] = stripNIRPositions(child)
		}
		return node
	default:
		return v
	}
}

func dumpNormalizedNIR(t *testing.T, rootDir, relFile string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"dump", "nir", "--root", rootDir, relFile}, &stdout, &stderr); code != 0 {
		t.Fatalf("dump nir %s 失败（退出 %d）：%s", relFile, code, stderr.String())
	}
	var tree any
	if err := json.Unmarshal(stdout.Bytes(), &tree); err != nil {
		t.Fatalf("解码 NIR %s 失败：%v", relFile, err)
	}
	canonical, err := json.Marshal(stripNIRPositions(tree))
	if err != nil {
		t.Fatal(err)
	}
	return string(canonical)
}

func TestFmtCLIModesAutoDiscoverStdinAndTransactionalRollback(t *testing.T) {
	repoRoot := realRepoRoot(t)
	projectDir := filepath.Join(t.TempDir(), "fmt-demo")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", projectDir, "--name", "fmt-demo"}, &stdout, &stderr); code != 0 {
		t.Fatalf("init 失败：%s", stderr.String())
	}

	messy := "// 中文注释保持不变 😀\r\n" +
		"import {writeStdoutLine} from \"@tynel/io\";\r\n" +
		"function calc(a :number,b:number):number{\r\n" +
		"\tconst s:string=\"a+b   原样保留\";\r\n" +
		"  return a+b;\r\n" +
		"}\r\n" +
		"writeStdoutLine(\"result\");\r\n\r\n"
	mainPath := filepath.Join(projectDir, "src", "main.ts")
	writeSource(t, mainPath, messy)

	// 1. --check 发现未格式化文件，退出 1 且不改写磁盘。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", "--check", "--json", projectDir}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("未格式化文件 --check 应退出 1，实际 %d；stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "main.ts") {
		t.Errorf("--check --json 应报告 main.ts：%s", stdout.String())
	}
	if gotBytes, _ := os.ReadFile(mainPath); string(gotBytes) != messy {
		t.Fatal("--check 模式不应修改磁盘文件")
	}

	// 2. --check --diff 输出统一差异且退出 1，仍不改写磁盘。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", "--check", "--diff", projectDir}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("--check --diff 应退出 1，实际 %d", code)
	}
	for _, want := range []string{"--- a/", "+++ b/", "-function calc(a :number,b:number):number{", "+function calc(a: number, b: number): number {"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("--diff 缺少预期差异片段 %q：\n%s", want, stdout.String())
		}
	}

	// 3. 在项目子目录内省略路径参数，自动定位 tynel.json 并执行写回格式化。
	t.Run("AutoDiscoverProjectRoot", func(t *testing.T) {
		t.Chdir(filepath.Join(projectDir, "src"))
		var subOut, subErr bytes.Buffer
		a := &app{stdin: strings.NewReader(""), stdout: &subOut, stderr: &subErr, diag: &subErr, runner: toolchain.Exec{}, root: repoRoot, hasRoot: true}
		if err := a.fmtCommand(nil); err != nil {
			t.Fatalf("无参 fmt 自动发现项目失败：%v stderr=%s", err, subErr.String())
		}
		if !strings.Contains(subOut.String(), "src/main.ts") {
			t.Errorf("fmt 应输出已修改相对路径 src/main.ts，实际：%s", subOut.String())
		}
	})

	// 4. 写回后 --check 必须退出 0（严格幂等），且注释、UTF-8 和字符串内部空白完整保留。
	formattedBytes, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	formattedStr := string(formattedBytes)
	for _, want := range []string{
		"// 中文注释保持不变 😀\n",
		`import { writeStdoutLine } from "@tynel/io";`,
		`const s: string = "a+b   原样保留";`,
		"return a + b;",
	} {
		if !strings.Contains(formattedStr, want) {
			t.Errorf("写回内容缺少 %q：\n%s", want, formattedStr)
		}
	}
	if strings.Contains(formattedStr, "\r") {
		t.Error("写回内容不应残留 CR")
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", "--check", projectDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("已格式化项目 --check 应退出 0，实际 %d；stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	// 5. --stdin 模式：标准输入到标准输出，以及 --stdin --check。
	var stdinOut, stdinErr bytes.Buffer
	stdinApp := &app{
		stdin:   strings.NewReader("const x:number=1+2;\n"),
		stdout:  &stdinOut,
		stderr:  &stdinErr,
		diag:    &stdinErr,
		runner:  toolchain.Exec{},
		root:    repoRoot,
		hasRoot: true,
	}
	if err := stdinApp.fmtCommand([]string{"--stdin"}); err != nil {
		t.Fatalf("fmt --stdin 失败：%v stderr=%s", err, stdinErr.String())
	}
	if stdinOut.String() != "const x: number = 1 + 2;\n" {
		t.Fatalf("fmt --stdin 输出 %q，期望 %q", stdinOut.String(), "const x: number = 1 + 2;\n")
	}

	stdinCheckApp := &app{
		stdin:   strings.NewReader("const x:number=1+2;\n"),
		stdout:  &bytes.Buffer{},
		stderr:  &bytes.Buffer{},
		runner:  toolchain.Exec{},
		root:    repoRoot,
		hasRoot: true,
	}
	if err := stdinCheckApp.fmtCommand([]string{"--stdin", "--check"}); err == nil {
		t.Fatal("未规范源码在 --stdin --check 下应返回非零退出")
	}

	// 6. 事务性批量保护：同批包含 [valid.ts, broken.ts] 时，报错退出 1，且 valid.ts 也不被改写！
	batchDir := t.TempDir()
	validPath := filepath.Join(batchDir, "valid.ts")
	brokenPath := filepath.Join(batchDir, "broken.ts")
	unformattedValid := "const ok:number=10+20;\n"
	brokenSrc := "function broken(x: number {\n  return x;\n}\n"
	writeSource(t, validPath, unformattedValid)
	writeSource(t, brokenPath, brokenSrc)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", batchDir}, &stdout, &stderr); code != diagnostic.ExitSource {
		t.Fatalf("含语法错误的目录 fmt 应退出 1，实际 %d；stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "broken.ts") || !strings.Contains(stderr.String(), "TS") {
		t.Errorf("语法错误诊断应指出 broken.ts 与 TS 错误码：%s", stderr.String())
	}
	if gotValid, _ := os.ReadFile(validPath); string(gotValid) != unformattedValid {
		t.Errorf("批量存在语法错误时不应改写同批其他文件：got %q", gotValid)
	}
	if gotBroken, _ := os.ReadFile(brokenPath); string(gotBroken) != brokenSrc {
		t.Errorf("语法错误文件绝不应被破坏：got %q", gotBroken)
	}

	// 7. 参数与目标负向检查 + help fmt。
	for _, badArgs := range [][]string{
		{"fmt", "--stdin", validPath},
		{"fmt", "--stdin", "--json"},
		{"fmt", "--unknown"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run(badArgs, &stdout, &stderr); code != diagnostic.ExitUsage {
			t.Errorf("非法参数 %v 应退出 2，实际 %d", badArgs, code)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", filepath.Join(batchDir, "missing.ts")}, &stdout, &stderr); code != diagnostic.ExitEnvironment {
		t.Errorf("不存在文件应退出 4，实际 %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"help", "fmt"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--check") {
		t.Fatalf("help fmt 失败：code=%d stdout=%s", code, stdout.String())
	}
}

func TestFmtCorpusIdempotenceAndNIREquivalence(t *testing.T) {
	repoRoot := realRepoRoot(t)
	corpusFiles := []string{
		"examples/add.ts",
		"examples/choices.ts",
		"tests/source/testdata/string.ts",
		"tests/source/testdata/object.ts",
		"tests/source/testdata/array.ts",
		"tests/source/testdata/nullable.ts",
		"tests/source/testdata/nullish.ts",
		"tests/source/testdata/optional-chain.ts",
		"tests/source/testdata/function-block.ts",
		"tests/source/testdata/generic.ts",
		"tests/source/testdata/labeled-loop.ts",
		"tests/source/testdata/compound-assign.ts",
	}

	workDir := t.TempDir()
	beforeNIR := make(map[string]string, len(corpusFiles))

	for _, rel := range corpusFiles {
		baseName := filepath.Base(rel)
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读取语料 %s 失败：%v", rel, err)
		}
		target := filepath.Join(workDir, baseName)
		// 人为注入额外缩进、行尾空格与空行，验证格式化恢复及语义等价。
		perturbed := "// 语料头部注释：" + baseName + "\n\n" + strings.ReplaceAll(string(raw), "\n", "   \n") + "\n\n"
		writeSource(t, target, perturbed)
		beforeNIR[baseName] = dumpNormalizedNIR(t, workDir, baseName)
	}

	var stdout, stderr bytes.Buffer
	// 一次批量格式化全部 12 份代表性语料。
	if code := run([]string{"fmt", workDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("语料批量 fmt 失败（退出 %d）：stderr=%s", code, stderr.String())
	}

	// 二次 --check 必须全绿（幂等性 fmt(fmt(x)) == fmt(x)）。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"fmt", "--check", workDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("语料格式化后 --check 未通过（非幂等，退出 %d）：stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	// 逐份核对 check 通过且剥离位置后的 NIR 完全等价。
	for _, rel := range corpusFiles {
		baseName := filepath.Base(rel)
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"check", "--root", workDir, baseName}, &stdout, &stderr); code != 0 {
			t.Fatalf("格式化后 %s check 失败（退出 %d）：%s", baseName, code, stderr.String())
		}
		afterNIR := dumpNormalizedNIR(t, workDir, baseName)
		if afterNIR != beforeNIR[baseName] {
			t.Errorf("格式化改变了 %s 的 NIR 语义：\nbefore=%s\nafter =%s", baseName, beforeNIR[baseName], afterNIR)
		}
	}
}
