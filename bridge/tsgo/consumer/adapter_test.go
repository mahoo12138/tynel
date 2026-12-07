package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/microsoft/typescript-go/tyneladapter"
)

// open 是测试里的统一入口：把源码写进一个临时文件再读回来，模拟宿主
// 「读一次字节快照」的行为。
func open(t *testing.T, name, source string) (*tyneladapter.Session, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatalf("写入夹具失败：%v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取夹具失败：%v", err)
	}
	session, err := tyneladapter.Open(tyneladapter.Options{FileName: path, Source: data})
	if err != nil {
		t.Fatalf("建立会话失败：%v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, path
}

func TestCleanProgramHasNoDiagnostics(t *testing.T) {
	session, _ := open(t, "add.ts", `function add(a: number, b: number): number {
  return a + b;
}
const answer: number = add(40, 2);
`)

	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("干净的源文件不应有诊断，实际有 %d 条：%+v", len(diagnostics), diagnostics)
	}
}

func TestTypeErrorCarriesCodeAndPosition(t *testing.T) {
	session, path := open(t, "bad.ts", `const answer: number = "forty-two";
`)

	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if len(diagnostics) == 0 {
		t.Fatal("类型错误应产生诊断")
	}
	first := diagnostics[0]
	if first.Category != "error" {
		t.Errorf("类别应为 error，实际为 %q", first.Category)
	}
	if first.Code != 2322 {
		t.Errorf("错误码应为 2322（类型不可赋值），实际为 %d：%s", first.Code, first.Message)
	}
	if !strings.Contains(first.Message, "not assignable") {
		t.Errorf("消息应说明不可赋值：%q", first.Message)
	}
	if first.File != path {
		t.Errorf("诊断应指向 %s，实际为 %s", path, first.File)
	}
	if first.Start < 0 || first.Start > len(`const answer: number = "forty-two";`) {
		t.Errorf("起始偏移超出源码范围：%d", first.Start)
	}
	if first.Length <= 0 {
		t.Errorf("长度应为正数：%d", first.Length)
	}
}

// TestDependencyDiagnosticsAreReported 确认诊断覆盖显式传入的依赖文件，
// 而不只是入口。漏掉这条路径时，依赖里的类型错误会落到降低阶段。
func TestDependencyDiagnosticsAreReported(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.ts")
	mathPath := filepath.Join(dir, "math.ts")
	mainSource := `import { value } from "./math.ts";
console.log(value);
`
	mathSource := `export const value: number = "not a number";
`
	if err := os.WriteFile(mainPath, []byte(mainSource), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mathPath, []byte(mathSource), 0o644); err != nil {
		t.Fatal(err)
	}
	session, err := tyneladapter.Open(tyneladapter.Options{
		FileName: mainPath,
		Source:   []byte(mainSource),
		Files: []tyneladapter.Input{
			{FileName: mainPath, Source: []byte(mainSource)},
			{FileName: mathPath, Source: []byte(mathSource)},
		},
	})
	if err != nil {
		t.Fatalf("建立会话失败：%v", err)
	}
	defer session.Close()

	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	for _, d := range diagnostics {
		if d.File == mathPath && d.Code == 2322 {
			return
		}
	}
	t.Fatalf("依赖文件的 TS2322 没有出现在诊断里：%+v", diagnostics)
}

// TestMapDiagnosticsUsesDependencySnapshot 确认依赖诊断按依赖自己的快照
// 换算行列，而不是被当成外来文件丢掉位置。
func TestMapDiagnosticsUsesDependencySnapshot(t *testing.T) {
	depSource := `export const value: number = "x";` + "\n"
	entry, err := source.New("/tmp/entry.ts", []byte("import { value } from \"./dep.ts\";\n"), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	dep, err := source.New("/tmp/dep.ts", []byte(depSource), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(depSource, `"x"`)
	mapped, err := mapDiagnostics(entry, []*source.Snapshot{dep}, []source.FrontendDiagnostic{{
		File:     dep.Path(),
		Code:     2322,
		Category: "error",
		Message:  "Type 'string' is not assignable to type 'number'.",
		Start:    start,
		Length:   3,
	}})
	if err != nil {
		t.Fatalf("映射失败：%v", err)
	}
	if len(mapped) != 1 {
		t.Fatalf("应有一条诊断，实际 %d", len(mapped))
	}
	if got := mapped[0].Location.Path; got != dep.Path() {
		t.Errorf("路径应为 %s，实际 %s", dep.Path(), got)
	}
	if got := mapped[0].Location.Start; got.Line != 1 || got.Column != start+1 {
		t.Errorf("依赖位置应为 1:%d，实际 %d:%d", start+1, got.Line, got.Column)
	}
}

func TestPositionIsUTF8ByteOffset(t *testing.T) {
	// 上游按字节计位置。用一行中文注释把同一个字符位置推开 102 个字节，
	// 诊断偏移应当落在字节位置上，而不是字符位置或 UTF-16 位置上。
	const comment = "// 一个类型错误：数字变量被赋了字符串。用来确认诊断带着错误码和位置。\n"
	session, _ := open(t, "bad.ts", comment+`const answer: number = "forty-two";`+"\n")

	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if len(diagnostics) == 0 {
		t.Fatal("类型错误应产生诊断")
	}
	first := diagnostics[0]
	want := len([]byte(comment)) + len([]byte("const "))
	if first.Start != want {
		t.Fatalf("偏移应为 UTF-8 字节位置 %d，实际为 %d", want, first.Start)
	}
	if charPos := len([]rune(comment)) + len("const "); first.Start == charPos {
		t.Fatalf("偏移看起来是字符位置 %d，说明单位判断错了", charPos)
	}
}

func TestDiagnosticsArePlainData(t *testing.T) {
	// 诊断字段全是普通类型：会话关闭后仍然可以读取，说明没有夹带上游句柄。
	session, _ := open(t, "bad.ts", "const x: number = true;\n")
	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("关闭会话失败：%v", err)
	}
	for _, d := range diagnostics {
		if d.Message == "" || d.File == "" {
			t.Errorf("诊断内容不完整：%+v", d)
		}
	}
}

func TestCloseIsIdempotentAndQueriesFailAfterwards(t *testing.T) {
	session, _ := open(t, "add.ts", "const answer = 42;\n")

	if err := session.Close(); err != nil {
		t.Fatalf("第一次关闭应成功：%v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("重复关闭应返回 nil：%v", err)
	}
	if _, err := session.Diagnostics(); !errors.Is(err, tyneladapter.ErrSessionClosed) {
		t.Fatalf("关闭后查询应返回 ErrSessionClosed，实际为 %v", err)
	}
}

func TestRejectsInvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts tyneladapter.Options
	}{
		{"空文件名", tyneladapter.Options{Source: []byte("const x = 1;")}},
		{"空源码", tyneladapter.Options{FileName: "/tmp/x.ts"}},
		{"相对路径", tyneladapter.Options{FileName: "x.ts", Source: []byte("const x = 1;")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := tyneladapter.Open(c.opts); err == nil {
				t.Fatal("非法参数应返回错误")
			}
		})
	}
}

func TestSourceSnapshotIsNotRereadFromDisk(t *testing.T) {
	// 会话只使用调用方给的字节。检查期间改写磁盘上的文件，诊断不应变化。
	dir := t.TempDir()
	path := filepath.Join(dir, "snap.ts")
	if err := os.WriteFile(path, []byte("const x: number = 1;\n"), 0o644); err != nil {
		t.Fatalf("写入夹具失败：%v", err)
	}
	snapshot, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取夹具失败：%v", err)
	}
	if err := os.WriteFile(path, []byte("const x: number = \"改坏了\";\n"), 0o644); err != nil {
		t.Fatalf("改写夹具失败：%v", err)
	}

	session, err := tyneladapter.Open(tyneladapter.Options{FileName: path, Source: snapshot})
	if err != nil {
		t.Fatalf("建立会话失败：%v", err)
	}
	defer session.Close()
	diagnostics, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("快照内容合法，不应读到磁盘上的改动：%+v", diagnostics)
	}
}

func TestWindowsDrivePathWithPosixStdlib(t *testing.T) {
	// 在 Windows 上，真实文件使用盘符路径（如 D:\a\tynel\examples\add.ts），
	// 而内置 @tynel/* 标准库使用 POSIX 虚拟路径（/@tynel/math.d.ts）。
	// 适配层必须将其统一到同一盘符根下，避免 vfstest.FromMap 报 mixed posix and windows paths。
	src := `import { abs } from "@tynel/math";
const v: number = abs(-42);
`
	session, err := tyneladapter.Open(tyneladapter.Options{
		FileName: `D:\a\tynel\tynel\examples\add.ts`,
		Source:   []byte(src),
		Stdlib: []tyneladapter.StdlibModule{
			{
				Specifier: "@tynel/math",
				FileName:  "/@tynel/math.d.ts",
				Source:    []byte("export declare function abs(x: number): number;\n"),
			},
		},
	})
	if err != nil {
		t.Fatalf("Windows 盘符路径 + POSIX 标准库建立会话失败：%v", err)
	}
	defer session.Close()

	imports, err := session.Imports()
	if err != nil {
		t.Fatalf("读取导入失败：%v", err)
	}
	if len(imports) != 1 || imports[0].Specifier != "@tynel/math" || imports[0].Resolved != "@tynel/math" {
		t.Fatalf("标准库导入解析不符：%+v", imports)
	}

	diags, err := session.Diagnostics()
	if err != nil {
		t.Fatalf("读取诊断失败：%v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("合法程序不应有诊断：%+v", diags)
	}

	hover, err := session.Hover(`D:\a\tynel\tynel\examples\add.ts`, tyneladapter.LSPPosition{Line: 1, Character: 6})
	if err != nil || hover == nil || !strings.Contains(hover.Contents, "number") {
		t.Fatalf("Windows 盘符路径 Hover 失败：hover=%+v err=%v", hover, err)
	}

	rawFacts, err := session.Facts()
	if err != nil {
		t.Fatalf("Windows 盘符路径提取 Facts 失败：%v", err)
	}
	if !strings.Contains(string(rawFacts), `"@tynel/math"`) || strings.Contains(string(rawFacts), "math.d.ts") {
		t.Fatalf("Facts 未将 Windows 盘符下的标准库路径归一化为 @tynel/math：%s", string(rawFacts))
	}
}
