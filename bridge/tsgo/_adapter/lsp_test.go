package tyneladapter

import (
	"strings"
	"testing"
)

func TestLSPSemanticsEmojiUTF16CompletionAndProtectedRename(t *testing.T) {
	mainFile := "/work/main.ts"
	depFile := "/work/dep.ts"
	stdlibMath := "/__tynel__/stdlib/math.d.ts"

	depSrc := `export function helperVal(x: number): number {
  return x + 1;
}
`
	mainSrc := `// 中文注释 😀
import { helperVal } from "./dep.ts";
import { abs } from "@tynel/math";

/** 加法函数 */
export function addNums(a: number, b: number): number {
  return abs(a) + helperVal(b);
}
`
	stdlibSrc := `export declare const PI: number;
export declare function abs(x: number): number;
`

	sess, err := Open(Options{
		FileName: mainFile,
		Source:   []byte(mainSrc),
		Files: []Input{
			{FileName: mainFile, Source: []byte(mainSrc)},
			{FileName: depFile, Source: []byte(depSrc)},
		},
		Stdlib: []StdlibModule{
			{Specifier: "@tynel/math", FileName: stdlibMath, Source: []byte(stdlibSrc)},
		},
	})
	if err != nil {
		t.Fatalf("Open 失败：%v", err)
	}
	defer sess.Close()

	// 1. DiagnosticsForFile：合法文件诊断为空；FactsForFile 可产出包含 addNums 的事实 JSON。
	diags, err := sess.DiagnosticsForFile(mainFile)
	if err != nil || len(diags) != 0 {
		t.Fatalf("DiagnosticsForFile 异常：diags=%+v err=%v", diags, err)
	}
	factsBytes, err := sess.FactsForFile(mainFile)
	if err != nil || !strings.Contains(string(factsBytes), `"addNums"`) {
		t.Fatalf("FactsForFile 失败：err=%v len=%d", err, len(factsBytes))
	}

	// 2. Hover（Line 6 含 `return abs(a) + helperVal(b);`）。
	helperCol := strings.Index("  return abs(a) + helperVal(b);", "helperVal")
	hover, err := sess.Hover(mainFile, LSPPosition{Line: 6, Character: helperCol})
	if err != nil || hover == nil || !strings.Contains(hover.Contents, "helperVal") {
		t.Fatalf("Hover 失败：hover=%+v err=%v", hover, err)
	}

	// 3. 跨文件 Definition。
	defs, err := sess.Definition(mainFile, LSPPosition{Line: 6, Character: helperCol})
	if err != nil || len(defs) == 0 || defs[0].File != depFile {
		t.Fatalf("跨文件 Definition 失败：defs=%+v err=%v", defs, err)
	}

	// 4. 跨文件 References。
	refs, err := sess.References(depFile, LSPPosition{Line: 0, Character: len("export function ")}, true)
	if err != nil || len(refs) < 2 {
		t.Fatalf("跨文件 References 失败：refs=%+v err=%v", refs, err)
	}

	// 5. DocumentSymbols。
	syms, err := sess.DocumentSymbols(mainFile)
	if err != nil || len(syms) == 0 {
		t.Fatalf("DocumentSymbols 失败：syms=%+v err=%v", syms, err)
	}

	// 6. 标准库 abs 重命名必须被拒绝；保留字 const 必须被拒绝；用户符号 helperVal 可安全跨文件重命名。
	absCol := strings.Index("  return abs(a) + helperVal(b);", "abs")
	prepStdlib, err := sess.PrepareRename(mainFile, LSPPosition{Line: 6, Character: absCol})
	if err != nil {
		t.Fatal(err)
	}
	if prepStdlib.CanRename {
		t.Fatalf("标准库符号 abs 不应允许重命名：%+v", prepStdlib)
	}
	if _, reason, err := sess.Rename(mainFile, LSPPosition{Line: 6, Character: helperCol}, "const"); err != nil || reason == "" {
		t.Fatalf("重命名为保留字 const 应被拒绝：reason=%q err=%v", reason, err)
	}
	edit, reason, err := sess.Rename(mainFile, LSPPosition{Line: 6, Character: helperCol}, "helperPlus")
	if err != nil || reason != "" || edit == nil || len(edit.Changes[mainFile]) == 0 || len(edit.Changes[depFile]) == 0 {
		t.Fatalf("安全重命名 helperVal 失败：edit=%+v reason=%q err=%v", edit, reason, err)
	}

	// 7. import "@tynel/ 补全与 UTF-16 emoji 偏移验证。
	compSrc := "// 😀\nimport { } from \"@tynel/\n"
	sessComp, err := Open(Options{
		FileName:         mainFile,
		Source:           []byte(compSrc),
		AllowEmptySource: true,
		Stdlib: []StdlibModule{
			{Specifier: "@tynel/math", FileName: stdlibMath, Source: []byte(stdlibSrc)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sessComp.Close()
	items, err := sessComp.Completions(mainFile, LSPPosition{Line: 1, Character: len(`import { } from "@tynel/`)}, "")
	if err != nil || len(items) == 0 || items[0].Label != "@tynel/math" {
		t.Fatalf("@tynel/* 导入路径补全失败：items=%+v err=%v", items, err)
	}
}
