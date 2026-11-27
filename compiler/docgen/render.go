package docgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// Render 按指定格式将文档序列化为确定性 UTF-8 字节流。
func Render(doc Document, format Format) ([]byte, error) {
	switch format {
	case FormatJSON:
		return RenderJSON(doc)
	case FormatMarkdown, "":
		return RenderMarkdown(doc), nil
	default:
		return nil, diagnostic.New(diagnostic.Usage, "cli.bad-flag",
			"doc --format 只接受 markdown 或 json，收到 %q", format)
	}
}

// RenderJSON 输出稳定缩进且不转义 `<`、`>` 的 JSON 文档。
func RenderJSON(doc Document) ([]byte, error) {
	Finalize(&doc)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "doc.encode-failed", "无法序列化 JSON 文档").WithDetail(err.Error())
	}
	return buf.Bytes(), nil
}

// RenderMarkdown 将文档渲染为逐字节可复现的 GFM Markdown。
func RenderMarkdown(doc Document) []byte {
	Finalize(&doc)
	var sb strings.Builder

	title := doc.Title
	if title == "" {
		title = "Tynel API 参考"
	}
	sb.WriteString("# ")
	sb.WriteString(title)
	sb.WriteString("\n")

	if doc.StdlibVersion != "" || doc.NativeABI != "" || doc.Digest != "" {
		sb.WriteString("\n")
		if doc.StdlibVersion != "" {
			sb.WriteString(fmt.Sprintf("- 标准库契约：`%s`\n", doc.StdlibVersion))
		}
		if doc.NativeABI != "" {
			sb.WriteString(fmt.Sprintf("- Native ABI：`%s`\n", doc.NativeABI))
		}
		if doc.Digest != "" {
			sb.WriteString(fmt.Sprintf("- 契约摘要：`%s`\n", doc.Digest))
		}
	}

	if len(doc.Modules) > 1 {
		sb.WriteString("\n## 模块索引\n\n")
		sb.WriteString("| 模块 | 导出符号数 | 说明 |\n")
		sb.WriteString("| --- | --- | --- |\n")
		for _, m := range doc.Modules {
			sb.WriteString(fmt.Sprintf("| `%s` | %d | %s |\n", m.Name, len(m.Symbols), escapeTableCell(m.Summary)))
		}
	}

	for _, mod := range doc.Modules {
		sb.WriteString("\n## 模块 `")
		sb.WriteString(mod.Name)
		sb.WriteString("`\n")

		if mod.Summary != "" {
			sb.WriteString("\n")
			sb.WriteString(mod.Summary)
			sb.WriteString("\n")
		}
		if mod.Description != "" {
			sb.WriteString("\n")
			sb.WriteString(mod.Description)
			sb.WriteString("\n")
		}

		if len(mod.Symbols) == 0 {
			sb.WriteString("\n暂无公开导出符号。\n")
			continue
		}

		sb.WriteString("\n### 符号总览\n\n")
		sb.WriteString("| 符号 | 类别 | 说明 |\n")
		sb.WriteString("| --- | --- | --- |\n")
		for _, sym := range mod.Symbols {
			sb.WriteString(fmt.Sprintf("| `%s` | `%s` | %s |\n", sym.Name, sym.Kind, escapeTableCell(sym.Summary)))
		}

		for _, sym := range mod.Symbols {
			sb.WriteString("\n### `")
			sb.WriteString(sym.Name)
			sb.WriteString("`\n\n")

			var meta []string
			meta = append(meta, fmt.Sprintf("类别：`%s`", sym.Kind))
			if sym.TypeOnly {
				meta = append(meta, "仅类型空间")
			}
			if sym.NativeID != "" {
				meta = append(meta, fmt.Sprintf("Native ID：`%s`", sym.NativeID))
			}
			if sym.Effect != "" {
				meta = append(meta, fmt.Sprintf("副作用：`%s`", sym.Effect))
			}
			if len(sym.Targets) > 0 {
				meta = append(meta, fmt.Sprintf("目标平台：`%s`", strings.Join(sym.Targets, "`, `")))
			}
			if sym.Location != nil {
				meta = append(meta, fmt.Sprintf("位置：`%s:%d:%d`", sym.Location.File, sym.Location.Line, sym.Location.Column))
			}
			sb.WriteString("- ")
			sb.WriteString(strings.Join(meta, " · "))
			sb.WriteString("\n\n")

			if sym.Deprecated != "" {
				sb.WriteString("> 已废弃：")
				sb.WriteString(sym.Deprecated)
				sb.WriteString("\n\n")
			}

			sb.WriteString("```ts\n")
			sb.WriteString(sym.Signature)
			sb.WriteString("\n```\n")

			if sym.Summary != "" {
				sb.WriteString("\n")
				sb.WriteString(sym.Summary)
				sb.WriteString("\n")
			}
			if sym.Description != "" {
				sb.WriteString("\n")
				sb.WriteString(sym.Description)
				sb.WriteString("\n")
			}
			if sym.ConstValue != "" {
				sb.WriteString(fmt.Sprintf("\n常量值：`%s`\n", sym.ConstValue))
			}

			if len(sym.Params) > 0 {
				sb.WriteString("\n参数：\n\n")
				for _, p := range sym.Params {
					opt := ""
					if p.Optional {
						opt = "（可选）"
					}
					if p.Description != "" {
						sb.WriteString(fmt.Sprintf("- `%s: %s`%s：%s\n", p.Name, p.Type, opt, p.Description))
					} else {
						sb.WriteString(fmt.Sprintf("- `%s: %s`%s\n", p.Name, p.Type, opt))
					}
				}
			}

			if sym.Returns != "" || sym.ReturnDoc != "" {
				sb.WriteString("\n返回：")
				if sym.Returns != "" {
					sb.WriteString(fmt.Sprintf("`%s`", sym.Returns))
				}
				if sym.ReturnDoc != "" {
					if sym.Returns != "" {
						sb.WriteString(" — ")
					}
					sb.WriteString(sym.ReturnDoc)
				}
				sb.WriteString("\n")
			}

			if len(sym.Fields) > 0 {
				sb.WriteString("\n字段：\n\n")
				sb.WriteString("| 字段 | 类型 | 修饰 | 说明 |\n")
				sb.WriteString("| --- | --- | --- | --- |\n")
				for _, f := range sym.Fields {
					var mods []string
					if f.Readonly {
						mods = append(mods, "readonly")
					}
					if f.Optional {
						mods = append(mods, "optional")
					}
					modStr := "-"
					if len(mods) > 0 {
						modStr = "`" + strings.Join(mods, ", ") + "`"
					}
					sb.WriteString(fmt.Sprintf("| `%s` | `%s` | %s | %s |\n",
						f.Name, escapeTableCell(f.Type), modStr, escapeTableCell(f.Description)))
				}
			}

			for i, ex := range sym.Examples {
				if i == 0 {
					sb.WriteString("\n示例：\n")
				}
				sb.WriteString("\n```ts\n")
				sb.WriteString(ex)
				sb.WriteString("\n```\n")
			}
		}
	}

	out := strings.ReplaceAll(sb.String(), "\r\n", "\n")
	out = strings.TrimRight(out, "\n") + "\n"
	return []byte(out)
}

func escapeTableCell(s string) string {
	if s == "" {
		return "-"
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return s
}
