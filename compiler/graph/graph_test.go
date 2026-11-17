package graph

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/project"
)

type fakeScanner map[string][]Import

func (f fakeScanner) Imports(file project.File) ([]Import, error) {
	return f[file.Path], nil
}

func setup(t *testing.T, files map[string]string) (*project.Root, project.File) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := project.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := root.ResolveEntry("main.ts")
	if err != nil {
		t.Fatal(err)
	}
	return root, entry
}

func codeOf(err error) string {
	var d *diagnostic.Diagnostic
	if errors.As(err, &d) {
		return d.Code
	}
	return ""
}

func TestLoadLinear(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import { a } from './a.ts';",
		"a.ts":    "import { b } from './b.ts';",
		"b.ts":    "export const b = 1;",
	})
	scan := fakeScanner{
		"main.ts": {{Specifier: "./a.ts"}},
		"a.ts":    {{Specifier: "./b.ts"}},
	}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("线性依赖载入失败：%v", err)
	}
	if len(g.Files) != 3 || len(g.Edges) != 2 {
		t.Fatalf("文件 %d 条、边 %d 条，期望 3 与 2", len(g.Files), len(g.Edges))
	}
	if g.Files[0].Path != "main.ts" || g.Files[2].Path != "b.ts" {
		t.Fatalf("发现顺序不对：%+v", g.Files)
	}
}

func TestLoadDiamond(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts":   "import { a } from './a.ts'; import { b } from './b.ts';",
		"a.ts":      "import { shared } from './shared.ts';",
		"b.ts":      "import { shared } from './shared.ts';",
		"shared.ts": "export const shared = 1;",
	})
	scan := fakeScanner{
		"main.ts":   {{Specifier: "./a.ts"}, {Specifier: "./b.ts"}},
		"a.ts":      {{Specifier: "./shared.ts"}},
		"b.ts":      {{Specifier: "./shared.ts"}},
		"shared.ts": nil,
	}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("菱形依赖载入失败：%v", err)
	}
	if len(g.Files) != 4 || len(g.Edges) != 4 {
		t.Fatalf("文件 %d 条、边 %d 条，期望 4 与 4", len(g.Files), len(g.Edges))
	}
	count := 0
	for _, file := range g.Files {
		if file.Path == "shared.ts" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("shared.ts 出现了 %d 次", count)
	}
	if g.Hash == "" {
		t.Fatal("图缺少哈希")
	}
}

func TestLoadTypeOnlyEdge(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts":  "import type { T } from './types.ts';",
		"types.ts": "export type T = number;",
	})
	scan := fakeScanner{"main.ts": {{Specifier: "./types.ts", TypeOnly: true}}}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Edges) != 1 || !g.Edges[0].TypeOnly {
		t.Fatalf("类型边没有保留：%+v", g.Edges)
	}
}

// 值依赖加反向类型依赖不是运行时环：入口值导入 b.ts，b.ts 只用 import type
// 指回入口。初始化顺序可以是 b.ts 在前、入口在后，图必须接受并保留全部边。
func TestLoadAcceptsReverseTypeEdge(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import { run } from './b.ts';\nimport type { B } from './b.ts';\nexport interface A { value: B }\nrun();",
		"b.ts":    "import type { A } from './main.ts';\nexport interface B { value: A }\nexport function run(): void {}",
	})
	scan := fakeScanner{
		"main.ts": {{Specifier: "./b.ts"}, {Specifier: "./b.ts", TypeOnly: true}},
		"b.ts":    {{Specifier: "./main.ts", TypeOnly: true}},
	}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("值依赖加反向类型边应能载入：%v", err)
	}
	if len(g.Files) != 2 || len(g.Edges) != 3 {
		t.Fatalf("文件 %d 条、边 %d 条，期望 2 与 3", len(g.Files), len(g.Edges))
	}
	back := g.Edges[1]
	if !back.TypeOnly || back.From != "b.ts" || back.To != "main.ts" {
		t.Fatalf("反向类型边没有保留：%+v", back)
	}
}

// 纯类型循环合法：类型边只负责让检查器看到声明，不产生运行时依赖。
func TestLoadAcceptsTypeOnlyCycle(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import type { A } from './a.ts';\nexport type Main = A;",
		"a.ts":    "import type { B } from './b.ts';\nexport interface A { value: B }",
		"b.ts":    "import type { A } from './a.ts';\nexport interface B { value: A }",
	})
	scan := fakeScanner{
		"main.ts": {{Specifier: "./a.ts", TypeOnly: true}},
		"a.ts":    {{Specifier: "./b.ts", TypeOnly: true}},
		"b.ts":    {{Specifier: "./a.ts", TypeOnly: true}},
	}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("纯类型循环应能载入：%v", err)
	}
	if len(g.Files) != 3 || len(g.Edges) != 3 {
		t.Fatalf("文件 %d 条、边 %d 条，期望 3 与 3", len(g.Files), len(g.Edges))
	}
	for _, edge := range g.Edges {
		if !edge.TypeOnly {
			t.Fatalf("类型循环里混入了值边：%+v", edge)
		}
	}
}

// 只经类型边才能到达的值环也不拒绝：这些模块不会进入初始化顺序，与
// modules.Plan 从入口只走值边的规则一致。
func TestLoadAcceptsValueCycleBehindTypeEdge(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import type { T } from './a.ts';\nexport type Main = T;",
		"a.ts":    "import { b } from './b.ts';\nexport const a = b + 1;\nexport interface T { value: number }",
		"b.ts":    "import { a } from './a.ts';\nexport const b = a + 1;",
	})
	scan := fakeScanner{
		"main.ts": {{Specifier: "./a.ts", TypeOnly: true}},
		"a.ts":    {{Specifier: "./b.ts"}},
		"b.ts":    {{Specifier: "./a.ts"}},
	}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("类型边背后的值环不影响入口初始化，应能载入：%v", err)
	}
	if len(g.Files) != 3 || len(g.Edges) != 3 {
		t.Fatalf("文件 %d 条、边 %d 条，期望 3 与 3", len(g.Files), len(g.Edges))
	}
}

func TestLoadRejectsCycle(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import { a } from './a.ts';",
		"a.ts":    "import { b } from './b.ts';",
		"b.ts":    "import { a } from './a.ts';",
	})
	scan := fakeScanner{
		"main.ts": {{Specifier: "./a.ts"}},
		"a.ts":    {{Specifier: "./b.ts"}},
		"b.ts":    {{Specifier: "./a.ts"}},
	}
	_, err := Load(root, entry, scan)
	if codeOf(err) != "graph.cycle" {
		t.Fatalf("应拒绝依赖环，实际 %v", err)
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("依赖环错误缺少诊断结构：%v", err)
	}
	for _, name := range []string{"a.ts", "b.ts"} {
		path := filepath.Join(root.Path(), name)
		if !strings.Contains(d.Message, path) {
			t.Errorf("依赖环应给出完整路径 %s，实际 %q", path, d.Message)
		}
	}
}

func TestLoadRejectsMissing(t *testing.T) {
	root, entry := setup(t, map[string]string{"main.ts": "import './missing.ts';"})
	scan := fakeScanner{"main.ts": {{Specifier: "./missing.ts"}}}
	if _, err := Load(root, entry, scan); codeOf(err) != "project.missing" {
		t.Fatalf("应拒绝缺失目标，实际 %v", err)
	}
}

func TestLoadRejectsResolutionMismatch(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import './a.ts';",
		"a.ts":    "export const a = 1;",
	})
	scan := fakeScanner{"main.ts": {{Specifier: "./a.ts", Resolved: "/tmp/elsewhere.ts"}}}
	if _, err := Load(root, entry, scan); codeOf(err) != "graph.resolution-mismatch" {
		t.Fatalf("应拒绝解析不一致，实际 %v", err)
	}
}

// 经过根内目录符号链接时，tsgo 仍按逻辑绝对路径解析导入。项目解析出的 Abs
// 必须保持同一条逻辑路径，否则依赖图会把正常导入误判成解析不一致。
func TestLoadKeepsLogicalPathAcrossDirectorySymlink(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"src", "shared"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.ts"), []byte("import { a } from './src/link/a.ts';"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shared", "a.ts"), []byte("export const a = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../shared", filepath.Join(dir, "src", "link")); err != nil {
		t.Fatal(err)
	}
	root, err := project.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := root.ResolveEntry("main.ts")
	if err != nil {
		t.Fatal(err)
	}
	lexical := filepath.Join(root.Path(), "src", "link", "a.ts")
	scan := fakeScanner{"main.ts": {{Specifier: "./src/link/a.ts", Resolved: lexical}}}
	g, err := Load(root, entry, scan)
	if err != nil {
		t.Fatalf("根内目录链接应能载入：%v", err)
	}
	if len(g.Files) != 2 || g.Files[1].Abs != lexical {
		t.Fatalf("依赖身份应为逻辑路径 %s，实际 %+v", lexical, g.Files)
	}
}

func TestReportHasNoBytes(t *testing.T) {
	root, entry := setup(t, map[string]string{"main.ts": "console.log(1);"})
	g, err := Load(root, entry, fakeScanner{})
	if err != nil {
		t.Fatal(err)
	}
	report := g.Report()
	if report.Entry != "main.ts" || len(report.Files) != 1 || report.Hash == "" {
		t.Fatalf("报告不对：%+v", report)
	}
}

// fakeResolver 不读磁盘，只按预先登记的目标回答。它证明 graph.Load 只依赖
// project.Resolver 接口，而不是具体的 *project.Root。
type fakeResolver struct {
	entry   project.File
	targets map[string]project.File
}

func (f fakeResolver) ResolveEntry(name string) (project.File, error) {
	return f.entry, nil
}

func (f fakeResolver) ResolveImport(from project.File, request string) (project.File, error) {
	target, ok := f.targets[from.Path+"->"+request]
	if !ok {
		return project.File{}, errors.New("fake resolver 没有登记目标")
	}
	return target, nil
}

func TestLoadAcceptsReplaceableResolver(t *testing.T) {
	main := project.File{Path: "main.ts", Abs: "/virtual/main.ts", SHA256: "aaa"}
	lib := project.File{Path: "lib.ts", Abs: "/virtual/lib.ts", SHA256: "bbb"}
	resolver := fakeResolver{
		entry:   main,
		targets: map[string]project.File{"main.ts->./lib.ts": lib},
	}
	g, err := Load(resolver, main, fakeScanner{
		"main.ts": {{Specifier: "./lib.ts"}},
	})
	if err != nil {
		t.Fatalf("可替换解析器应能载入依赖：%v", err)
	}
	if len(g.Files) != 2 || g.Files[1].Path != "lib.ts" {
		t.Fatalf("解析结果不对：%+v", g.Files)
	}
	if len(g.Edges) != 1 || g.Edges[0].To != "lib.ts" {
		t.Fatalf("依赖边不对：%+v", g.Edges)
	}
}

func TestLoadStdlibModuleAndTypeEdge(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import { PI, abs } from '@tynel/math'; import type { PI as P } from '@tynel/math';\n",
	})
	g, err := Load(root, entry, fakeScanner{
		"main.ts": {
			{Specifier: "@tynel/math", Start: 0, Length: 38, Resolved: "@tynel/math"},
			{Specifier: "@tynel/math", Start: 39, Length: 40, TypeOnly: true, Resolved: "@tynel/math"},
		},
	})
	if err != nil {
		t.Fatalf("@tynel/math 依赖载入失败：%v", err)
	}
	if len(g.Files) != 1 {
		t.Fatalf("标准库不应计入项目文件列表：%+v", g.Files)
	}
	if len(g.Stdlib) != 1 || g.Stdlib[0].Specifier != "@tynel/math" || len(g.Stdlib[0].SHA256) != 64 {
		t.Fatalf("标准库身份不对：%+v", g.Stdlib)
	}
	if len(g.Edges) != 2 || g.Edges[0].To != "@tynel/math" || !g.Edges[1].TypeOnly {
		t.Fatalf("标准库依赖边不对：%+v", g.Edges)
	}
	report := g.Report()
	if len(report.Stdlib) != 1 || report.Stdlib[0].Specifier != "@tynel/math" {
		t.Fatalf("报告缺少标准库身份：%+v", report)
	}
}

func TestLoadUnknownStdlibRejected(t *testing.T) {
	root, entry := setup(t, map[string]string{
		"main.ts": "import { abs } from '@tynel/nope';\n",
	})
	_, err := Load(root, entry, fakeScanner{
		"main.ts": {{Specifier: "@tynel/nope", Start: 0, Length: 34}},
	})
	if code := codeOf(err); code != "stdlib.unknown-module" {
		t.Fatalf("错误码为 %q（%v），期望 stdlib.unknown-module", code, err)
	}
}
