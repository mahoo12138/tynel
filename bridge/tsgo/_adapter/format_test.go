package tyneladapter

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormatIdempotenceCommentsUTF8AndSyntaxRejection(t *testing.T) {
	messy := "// 顶部中文注释 😀\n" +
		"import {writeStdoutLine} from \"@tynel/io\";\n" +
		"/** 计算两数之和 */\n" +
		"function add(a :number,b:number):number{\n" +
		"\tconst msg:string=\"你好   世界\";\n" +
		"  /* 行内块注释 */ return a+b;\n" +
		"}\n" +
		"const inc=function(x:number):number{return x+1;};\n"

	out1, diags, err := Format("demo.ts", []byte(messy))
	if err != nil {
		t.Fatalf("Format 失败：%v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("合法源码不应有语法诊断：%+v", diags)
	}
	got := string(out1)
	for _, want := range []string{
		"// 顶部中文注释 😀",
		`import { writeStdoutLine } from "@tynel/io";`,
		"/** 计算两数之和 */",
		"function add(a: number, b: number): number {",
		`  const msg: string = "你好   世界";`,
		"/* 行内块注释 */",
		"return a + b;",
		"const inc = function (x: number): number {",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("格式化输出缺少 %q：\n%s", want, got)
		}
	}

	// 二次格式化必须逐字节幂等。
	out2, diags2, err := Format("demo.ts", out1)
	if err != nil || len(diags2) != 0 {
		t.Fatalf("二次 Format 失败：err=%v diags=%+v", err, diags2)
	}
	if !bytes.Equal(out1, out2) {
		t.Fatalf("Format 不幂等：\n--- out1 ---\n%s\n--- out2 ---\n%s", out1, out2)
	}

	// 语法错误必须返回非空诊断且不返回格式化文本。
	brokenOut, brokenDiags, err := Format("broken.ts", []byte("function bad(a: number {\n  return a;\n}\n"))
	if err != nil {
		t.Fatalf("语法错误不应报内部错误：%v", err)
	}
	if len(brokenDiags) == 0 || brokenOut != nil {
		t.Fatalf("语法错误应返回诊断且无输出：out=%q diags=%+v", brokenOut, brokenDiags)
	}
}
