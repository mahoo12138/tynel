package format

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/source"
)

type stubEngine struct {
	fn func(Input) Output
}

func (s stubEngine) FormatBatch(inputs []Input) ([]Output, error) {
	out := make([]Output, len(inputs))
	for i, in := range inputs {
		out[i] = s.fn(in)
	}
	return out, nil
}

func TestFormatFilesNormalizationDiagnosticsAndAtomicWrite(t *testing.T) {
	eng := stubEngine{
		fn: func(in Input) Output {
			if strings.Contains(string(in.Source), "SYNTAX_ERR") {
				return Output{
					Path: in.Path,
					Diagnostics: []source.FrontendDiagnostic{{
						File:     in.Path,
						Code:     1005,
						Category: "error",
						Message:  "';' expected.",
						Start:    0,
						Length:   10,
					}},
				}
			}
			return Output{
				Path:      in.Path,
				Formatted: bytes.ReplaceAll(in.Source, []byte("a+b"), []byte("a + b")),
			}
		},
	}

	// 1. BOM、CRLF 与尾随空行归一化，空文件归零。
	bomCRLF := append([]byte{0xEF, 0xBB, 0xBF}, []byte("const x = a+b;\r\n\r\n\r\n")...)
	res, hasErr, err := FormatFiles(eng, []FileInput{
		{Path: "a.ts", Bytes: bomCRLF},
		{Path: "empty.ts", Bytes: []byte("  \r\n\t ")},
	}, source.DefaultLimits())
	if err != nil || hasErr {
		t.Fatalf("FormatFiles 失败：err=%v hasErr=%v", err, hasErr)
	}
	if string(res[0].Formatted) != "const x = a + b;\n" || !res[0].Changed {
		t.Fatalf("a.ts 归一化结果不符：%q changed=%v", res[0].Formatted, res[0].Changed)
	}
	if len(res[1].Formatted) != 0 || !res[1].Changed {
		t.Fatalf("空白文件应归一化为空串：%q changed=%v", res[1].Formatted, res[1].Changed)
	}

	// 2. 语法错误映射行列且标记 hasSyntaxErrors。
	errRes, hasErr, err := FormatFiles(eng, []FileInput{{Path: "bad.ts", Bytes: []byte("SYNTAX_ERR\n")}}, source.DefaultLimits())
	if err != nil || !hasErr || len(errRes[0].Diagnostics) != 1 || errRes[0].Diagnostics[0].Line != 1 {
		t.Fatalf("语法错误诊断映射异常：err=%v hasErr=%v res=%+v", err, hasErr, errRes)
	}

	// 3. 非法 UTF-8 在进入引擎前被拒绝。
	if _, _, err := FormatFiles(eng, []FileInput{{Path: "bad_utf8.ts", Bytes: []byte{0xff, 0xfe}}}, source.DefaultLimits()); err == nil {
		t.Fatal("非法 UTF-8 应返回错误")
	}

	// 4. WriteAtomic 保留权限并原子替换。
	tmpFile := filepath.Join(t.TempDir(), "keep.ts")
	if err := os.WriteFile(tmpFile, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(tmpFile, []byte("new\n")); err != nil {
		t.Fatalf("WriteAtomic 失败：%v", err)
	}
	got, err := os.ReadFile(tmpFile)
	if err != nil || string(got) != "new\n" {
		t.Fatalf("WriteAtomic 内容异常：%q err=%v", got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(tmpFile)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("WriteAtomic 未保留权限位：%v", info.Mode().Perm())
		}
	}
}

func TestUnifiedDiffAndDiscoverTargets(t *testing.T) {
	before := []byte("function add(a:number,b:number):number{\n  return a+b;\n}\n")
	after := []byte("function add(a: number, b: number): number {\n  return a + b;\n}\n")
	diff := UnifiedDiff("src/add.ts", before, after)
	for _, want := range []string{
		"--- a/src/add.ts",
		"+++ b/src/add.ts",
		"-function add(a:number,b:number):number{",
		"+function add(a: number, b: number): number {",
	} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff 缺少 %q：\n%s", want, diff)
		}
	}
	if got := UnifiedDiff("src/add.ts", after, after); got != "" {
		t.Errorf("相同内容不应产生 diff：%q", got)
	}

	root := t.TempDir()
	for _, rel := range []string{
		"src/b.ts",
		"src/a.ts",
		"src/types.d.ts",
		".work/ignored.ts",
		"out/ignored.ts",
		"node_modules/pkg/ignored.ts",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("export const x = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, err := DiscoverTargets([]string{root})
	if err != nil {
		t.Fatalf("DiscoverTargets 失败：%v", err)
	}
	if len(found) != 2 || !strings.HasSuffix(found[0], "a.ts") || !strings.HasSuffix(found[1], "b.ts") {
		t.Fatalf("DiscoverTargets 过滤或排序结果不符：%v", found)
	}
	if _, err := DiscoverTargets([]string{filepath.Join(root, "src", "types.d.ts")}); err == nil {
		t.Fatal("显式传入 .d.ts 应被拒绝")
	}
}
