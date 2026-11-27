package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/docgen"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestDocStdlibAndSingleModuleCLI(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "nested", "stdlib.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"doc", "--stdlib"}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("doc --stdlib Markdown 退出 %d：stderr=%s", code, stderr.String())
	}
	md1 := stdout.String()
	for _, want := range []string{"# Tynel 标准库 API 参考", "@tynel/collections", "@tynel/math", "@tynel/test", "tynel.test.assert"} {
		if !strings.Contains(md1, want) {
			t.Fatalf("标准库 Markdown 缺少 %q", want)
		}
	}
	if strings.Contains(md1, "_tynelListBrand") {
		t.Fatal("标准库 Markdown 不应泄漏内部 _tynelListBrand")
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"doc", "--stdlib", "--format=json"}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("doc --stdlib JSON 退出 %d：stderr=%s", code, stderr.String())
	}
	j1 := stdout.Bytes()
	var parsed docgen.Document
	if err := json.Unmarshal(j1, &parsed); err != nil {
		t.Fatalf("标准库 JSON 不可解析：%v\n%s", err, stdout.String())
	}
	if parsed.SchemaVersion != docgen.SchemaVersion || parsed.Kind != "stdlib" || len(parsed.Modules) != len(stdlib.Modules()) {
		t.Fatalf("标准库 JSON 顶层结构异常：%+v", parsed)
	}
	nativeHits := 0
	for _, m := range parsed.Modules {
		for _, s := range m.Symbols {
			if s.NativeID != "" {
				nativeHits++
			}
		}
	}
	if nativeHits != len(natives.All()) {
		t.Fatalf("标准库 JSON 覆盖的原生绑定数=%d，期望 %d", nativeHits, len(natives.All()))
	}

	// 二次生成到 -o 并验证逐字节可复现。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"doc", "--stdlib", "--format", "json", "-o", outFile}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("doc --stdlib -o 退出 %d：stderr=%s", code, stderr.String())
	}
	written, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("读取 -o 输出失败：%v", err)
	}
	if !bytes.Equal(j1, written) {
		t.Fatal("--stdlib --format=json 重复生成与 -o 写盘不一致")
	}

	// 单模块 @tynel/collections 与 @tynel/math。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"doc", "@tynel/collections"}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("doc @tynel/collections 失败：%s", stderr.String())
	}
	colMD := stdout.String()
	if !strings.Contains(colMD, "export interface List<T>") || strings.Contains(colMD, "_tynelListBrand") {
		t.Fatalf("@tynel/collections 输出异常：\n%s", colMD)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"doc", "@tynel/math"}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("doc @tynel/math 失败：%s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "export declare const PI: number") {
		t.Fatalf("@tynel/math 缺少常量 PI：\n%s", stdout.String())
	}
}

func TestDocMultiPackageRelocationDeterminismAndFiltering(t *testing.T) {
	_ = realRepoRoot(t)

	setupProject := func(parent string) string {
		libDir := filepath.Join(parent, "math-lib")
		appDir := filepath.Join(parent, "doc-app")

		writeSource(t, filepath.Join(libDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "@acme/math",
  "version": "1.2.0",
  "exports": {
    ".": "src/index.ts"
  }
}
`)
		writeSource(t, filepath.Join(libDir, "src", "index.ts"), `export interface Vec2 {
  readonly x: number;
  readonly y: number;
}

export function dot(a: Vec2, b: Vec2): number {
  return a.x * b.x + a.y * b.y;
}
`)

		writeSource(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "doc-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "@acme/math": {
      "version": "^1.2.0",
      "path": "../math-lib"
    }
  }
}
`)
		writeSource(t, filepath.Join(appDir, "src", "main.ts"), `/**
 * @module 应用公共接口
 *
 * 中文文档与多模块签名合成。
 */
import { dot } from "@acme/math";
import type { Vec2 } from "@acme/math";

/** 内部私有函数：绝不应出现在文档输出中 */
function hiddenInternal(n: number): number {
  return n * 2;
}

const hiddenConst = 999;

/** 默认倍率系数 */
export const FACTOR = 3;

export type ScaleKind = "linear" | "double";

export interface Report {
  /** 最终得分 */
  readonly score: number;
}

/**
 * 基于向量点积计算放大得分
 * @param a 输入向量 A
 * @param b 输入向量 B
 * @returns 放大后的数字结果
 * @example
 *   const s = computeScore({ x: 1, y: 2 }, { x: 3, y: 4 });
 * @deprecated 仅作示例保留，推荐使用 scaleBox
 */
export function computeScore(a: Vec2, b: Vec2) {
  return dot(a, b) * hiddenInternal(FACTOR);
}

/**
 * 泛型装箱辅助函数
 */
export function scaleBox<T>(value: T): { item: T; factor: number } {
  return { item: value, factor: FACTOR };
}
`)
		writeSource(t, filepath.Join(appDir, "tests", "api.test.ts"), `import { assertEqualNumber } from "@tynel/test";
import { FACTOR } from "../src/main.ts";

export function testFactor(): void {
  assertEqualNumber(FACTOR, 3);
}
`)
		var out, errBuf bytes.Buffer
		if code := run([]string{"pkg", "lock", "--root", appDir}, &out, &errBuf); code != diagnostic.ExitOK {
			t.Fatalf("pkg lock 失败：%s", errBuf.String())
		}
		return appDir
	}

	rootA := setupProject(filepath.Join(t.TempDir(), "loc-a"))
	rootB := setupProject(filepath.Join(t.TempDir(), "loc-b"))

	var outA, errA bytes.Buffer
	if code := run([]string{"doc", "--root", rootA}, &outA, &errA); code != diagnostic.ExitOK {
		t.Fatalf("doc 项目 A Markdown 失败（退出 %d）：stderr=%s", code, errA.String())
	}
	var outB, errB bytes.Buffer
	if code := run([]string{"doc", "--root", rootB}, &outB, &errB); code != diagnostic.ExitOK {
		t.Fatalf("doc 项目 B Markdown 失败（退出 %d）：stderr=%s", code, errB.String())
	}
	if !bytes.Equal(outA.Bytes(), outB.Bytes()) {
		t.Fatalf("项目目录搬移后 Markdown 文档未保持逐字节一致\n--- A ---\n%s\n--- B ---\n%s", outA.String(), outB.String())
	}

	md := outA.String()
	for _, hidden := range []string{"hiddenInternal", "hiddenConst", "testFactor", "tests/api.test.ts", "loc-a"} {
		if strings.Contains(md, hidden) {
			t.Fatalf("Markdown 不应泄漏私有/测试/绝对路径信息 %q：\n%s", hidden, md)
		}
	}
	for _, want := range []string{
		"# doc-app API 参考",
		"应用公共接口",
		"export const FACTOR: number",
		"默认倍率系数",
		"export function computeScore(a: Vec2, b: Vec2): number",
		"仅作示例保留，推荐使用 scaleBox",
		"export function scaleBox<T>(value: T): { item: T; factor: number }",
		"src/main.ts",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("Markdown 缺少预期条目 %q：\n%s", want, md)
		}
	}

	// 验证 JSON 在搬移下也逐字节一致。
	var jOutA, jErrA, jOutB, jErrB bytes.Buffer
	if code := run([]string{"doc", "--root", rootA, "--format=json"}, &jOutA, &jErrA); code != diagnostic.ExitOK {
		t.Fatalf("doc A JSON 失败：%s", jErrA.String())
	}
	if code := run([]string{"doc", "--root", rootB, "--format=json"}, &jOutB, &jErrB); code != diagnostic.ExitOK {
		t.Fatalf("doc B JSON 失败：%s", jErrB.String())
	}
	if !bytes.Equal(jOutA.Bytes(), jOutB.Bytes()) {
		t.Fatal("项目目录搬移后 JSON 文档未保持逐字节一致")
	}

	// 验证从项目子目录无参自动发现。
	t.Run("AutoDiscoverFromSubdir", func(t *testing.T) {
		repoRoot := realRepoRoot(t)
		subDir := filepath.Join(rootA, "src")
		t.Chdir(subDir)
		var subOut, subErr bytes.Buffer
		a := &app{stdout: &subOut, stderr: &subErr, diag: &subErr, runner: toolchain.Exec{}, root: repoRoot, hasRoot: true}
		if err := a.docCommand(nil); err != nil {
			t.Fatalf("子目录无参 tynel doc 失败：%v\nstderr=%s", err, subErr.String())
		}
		if !bytes.Equal(subOut.Bytes(), outA.Bytes()) {
			t.Fatal("子目录无参运行结果与 --root 显式运行不一致")
		}
	})
}

func TestDocNegativeCasesAndNoPartialOutput(t *testing.T) {
	_ = realRepoRoot(t)
	dir := t.TempDir()

	badSyntax := filepath.Join(dir, "syntax.ts")
	writeSource(t, badSyntax, "export function broken( {\n")

	badType := filepath.Join(dir, "type_err.ts")
	writeSource(t, badType, "export function bad(): number { return \"oops\"; }\n")

	emptyDir := filepath.Join(dir, "empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	outShouldNotExist := filepath.Join(dir, "should_not_exist.md")

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{
			name:     "语法错误不输出 -o",
			args:     []string{"doc", badSyntax, "-o", outShouldNotExist},
			wantCode: diagnostic.ExitSource,
		},
		{
			name:     "类型错误不输出 -o",
			args:     []string{"doc", badType, "-o", outShouldNotExist},
			wantCode: diagnostic.ExitSource,
		},
		{
			name:     "未知标准库模块",
			args:     []string{"doc", "@tynel/unknown", "-o", outShouldNotExist},
			wantCode: diagnostic.ExitSource,
		},
		{
			name:     "非法格式",
			args:     []string{"doc", "--stdlib", "--format=html"},
			wantCode: diagnostic.ExitUsage,
		},
		{
			name:     "--stdlib 混用文件参数",
			args:     []string{"doc", "--stdlib", badSyntax},
			wantCode: diagnostic.ExitUsage,
		},
		{
			name:     "--stdlib 混用 --root",
			args:     []string{"doc", "--stdlib", "--root", dir},
			wantCode: diagnostic.ExitUsage,
		},
		{
			name:     "空目录无 .ts 文件",
			args:     []string{"doc", emptyDir},
			wantCode: diagnostic.ExitUsage,
		},
		{
			name:     "同时指定标准库模块与源码文件",
			args:     []string{"doc", "@tynel/math", badType},
			wantCode: diagnostic.ExitUsage,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, &stdout, &stderr)
			if code != tc.wantCode {
				t.Fatalf("tynel %v 退出 %d，期望 %d；stdout=%s stderr=%s", tc.args, code, tc.wantCode, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(outShouldNotExist); !os.IsNotExist(err) {
				t.Fatalf("失败用例不应创建输出文件 %s", outShouldNotExist)
			}
		})
	}

	var hOut, hErr bytes.Buffer
	if code := run([]string{"help", "doc"}, &hOut, &hErr); code != diagnostic.ExitOK {
		t.Fatalf("help doc 退出 %d：stderr=%s", code, hErr.String())
	}
	if !strings.Contains(hOut.String(), "tynel doc") || !strings.Contains(hOut.String(), "--stdlib") {
		t.Fatalf("help doc 内容不完整：\n%s", hOut.String())
	}
}
