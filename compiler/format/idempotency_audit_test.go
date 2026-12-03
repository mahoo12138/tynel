package format

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/source"
)

// TestS142FormatNormalizationIdempotency 验证对包含 BOM、CRLF、尾随空格、
// 多余空行与 Unicode/UTF-16 代理对注释的现代 TypeScript 源码执行两轮格式化时，
// 第二轮严格幂等（Changed=false 且 UnifiedDiff 为空）。
func TestS142FormatNormalizationIdempotency(t *testing.T) {
	eng := stubEngine{
		fn: func(in Input) Output {
			// 模拟规范化空格与分号的确定性格式化器
			s := strings.ReplaceAll(string(in.Source), "\r\n", "\n")
			lines := strings.Split(s, "\n")
			for i, line := range lines {
				lines[i] = strings.TrimRight(line, " \t")
			}
			return Output{
				Path:      in.Path,
				Formatted: []byte(strings.Join(lines, "\n")),
			}
		},
	}

	samples := []struct {
		name string
		raw  []byte
	}{
		{
			name: "class_async_try_catch_with_bom_and_crlf",
			raw: append([]byte{0xEF, 0xBB, 0xBF}, []byte(
				"// 日本語と😀コメント   \r\n"+
					"export class Service {\r\n"+
					"  async run(x: number): Promise<number> {  \r\n"+
					"    try {\r\n"+
					"      return x + 1;\r\n"+
					"    } catch (e) {\r\n"+
					"      throw e;\r\n"+
					"    }\r\n"+
					"  }\r\n"+
					"}\r\n\r\n\r\n",
			)...),
		},
		{
			name: "generics_enum_spread",
			raw: []byte("export enum Mode { Fast = 1, Safe = 2 }\n" +
				"export function merge<T>(a: T[], b: T[]): T[] {\n" +
				"  return [...a, ...b];   \n" +
				"}\n\n"),
		},
	}

	for _, tc := range samples {
		t.Run(tc.name, func(t *testing.T) {
			pass1, hasErr, err := FormatFiles(eng, []FileInput{{Path: tc.name + ".ts", Bytes: tc.raw}}, source.DefaultLimits())
			if err != nil || hasErr {
				t.Fatalf("第一轮格式化失败：err=%v hasErr=%v", err, hasErr)
			}
			if len(pass1) != 1 || !pass1[0].Changed {
				t.Fatalf("第一轮应发生归一化变更：%+v", pass1)
			}
			firstBytes := pass1[0].Formatted
			if bytes.HasPrefix(firstBytes, []byte{0xEF, 0xBB, 0xBF}) {
				t.Fatalf("第一轮后仍残留 UTF-8 BOM")
			}
			if bytes.Contains(firstBytes, []byte("\r")) {
				t.Fatalf("第一轮后仍残留 CR 换行符")
			}

			pass2, hasErr, err := FormatFiles(eng, []FileInput{{Path: tc.name + ".ts", Bytes: firstBytes}}, source.DefaultLimits())
			if err != nil || hasErr {
				t.Fatalf("第二轮格式化失败：err=%v hasErr=%v", err, hasErr)
			}
			if pass2[0].Changed {
				t.Fatalf("第二轮不幂等：Changed=true\npass1:\n%q\npass2:\n%q", firstBytes, pass2[0].Formatted)
			}
			if !bytes.Equal(firstBytes, pass2[0].Formatted) {
				t.Fatalf("两轮输出字节不一致")
			}
			if diff := UnifiedDiff(tc.name+".ts", firstBytes, pass2[0].Formatted); diff != "" {
				t.Fatalf("第二轮应产生空 diff，实际：\n%s", diff)
			}
		})
	}
}
