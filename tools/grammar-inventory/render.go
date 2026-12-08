package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// FormatJSON 生成带缩进的确定性 JSON。
func FormatJSON(inv *Inventory) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(inv); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func shortHash(h string, n int) string {
	if len(h) <= n {
		return h
	}
	return h[:n]
}

// RenderMarkdown 由 Inventory 确定性生成完整 Markdown 审计报告。
func RenderMarkdown(inv *Inventory) []byte {
	var b strings.Builder
	b.WriteString("# TypeScript 7.0.2 Grammar Inventory（机器可审计六层覆盖矩阵）\n\n")
	b.WriteString("> 本文档由 `go run ./tools/grammar-inventory` 自动生成，严禁手工修改；机器可读真源为 [grammar-inventory-ts702.json](grammar-inventory-ts702.json)。\n")
	fmt.Fprintf(&b, "> 上游语法基线：`%s` 标签 `%s`（提交 `%s`，`kind_generated.go` SHA-256 `%s`）\n",
		inv.UpstreamRepo, inv.UpstreamTag, shortHash(inv.UpstreamCommit, 12), shortHash(inv.UpstreamKindSHA256, 16))
	fmt.Fprintf(&b, "> Schema 版本：`v%d`（含细粒度 `GrammarForm` 层、上游语法产生式映射与可执行测试证据）；编译器契约：NIR Schema %d（`tynel-nir/%d`），双后端覆盖由 `gofork.FeatureMatrix()` 与 `c99.FeatureMatrix()` 按 `requires` / `alternatives` 依赖关系实时交叉计算。\n",
		inv.SchemaVersion, inv.NIRSchema, inv.NIRSchema)
	b.WriteString("> **设计原则**：TypeScript 7.0.2 的 351 个 `ast.Kind` 只是上游节点清单，不应成为 Tynel 语法兼容性的最终度量单位；真正可审计的是具体 `GrammarForm`、上下文、语义约束、诊断码、上游语法产生式与双后端执行证据。\n\n")

	b.WriteString("## 1. 审计总览\n\n")
	b.WriteString("| 统计维度 | 数量 | 说明 |\n")
	b.WriteString("| --- | ---: | --- |\n")
	fmt.Fprintf(&b, "| 上游 `ast.Kind` 总数 | %d | `KindUnknown` (0) .. `KindNotEmittedTypeElement` (%d) 全量盘点，零遗漏（上游节点清单，非最终度量单位） |\n",
		inv.Summary.TotalUpstreamKinds, inv.Summary.TotalUpstreamKinds-1)
	fmt.Fprintf(&b, "| 语法树 AST 节点（`parse-tree`） | %d | `KindQualifiedName` .. `KindSourceFile`（15 个上游分组） |\n", inv.Summary.ByGroup["parse-tree"])
	fmt.Fprintf(&b, "| 词法 Token / 运算符 / 关键字（`token`） | %d | 含字面量、运算符、赋值、关键字与 Trivia |\n", inv.Summary.ByGroup["token"])
	fmt.Fprintf(&b, "| JSDoc 节点（`jsdoc`） | %d | 编译期擦除，供 `docgen` / `lsp` 消费 |\n", inv.Summary.ByGroup["jsdoc"])
	fmt.Fprintf(&b, "| 上游内部合成节点（`internal`） | %d | `SyntaxList`、错误恢复与转换器内部节点 |\n", inv.Summary.ByGroup["internal"])
	fmt.Fprintf(&b, "| 细粒度 Grammar Form 拆分数 | %d | 覆盖 %d 个多上下文 `ast.Kind`（`%d` 项 `supported`、`%d` 项受限/拒绝/延期） |\n",
		inv.Summary.Forms.TotalForms, inv.Summary.Forms.MultiFormKinds, inv.Summary.Forms.SupportedForms, inv.Summary.Forms.RestrictedForms)
	pr := inv.Summary.Forms.Productions
	fmt.Fprintf(&b, "| 上游语法产生式映射数 | %d | 覆盖 %d/%d 条 Form（`%d` 条规范产生式，AST 核验 `%d` 个 `typescript-go` 解析方法） |\n",
		pr.TotalMappings, pr.FormsWithProductions, inv.Summary.Forms.TotalForms, pr.UniqueProductions, pr.VerifiedParserFuncs)
	ev := inv.Summary.Forms.Evidence
	fmt.Fprintf(&b, "| 可执行测试证据绑定数 | %d | 覆盖 %d/%d 条 Form（`%d` 正向、`%d` 负向、`%d` C99 差分、`%d` 条用例级 subtest 绑定；AST 核验 %d 个测试文件 / %d 个测试函数） |\n\n",
		ev.TotalBindings, ev.FormsWithEvidence, inv.Summary.Forms.TotalForms, ev.PositiveBindings, ev.NegativeBindings, ev.DiffC99Bindings, ev.SubtestBindings, ev.VerifiedTestFiles, ev.VerifiedTestFuncs)

	b.WriteString("### 1.1 语法树 AST 节点状态分布（141 个 `parse-tree` 节点）\n\n")
	b.WriteString("| 状态 | 数量 | 含义 |\n")
	b.WriteString("| --- | ---: | --- |\n")
	for _, row := range []struct{ key, desc string }{
		{"supported", "Grammar、SEMA、Capability、Lowering、NIR 与 GoFork 完整打通，无未拆分上下文限制"},
		{"partial", "多上下文 AST Kind：已拆分为独立 `GrammarForm`，同时包含 `supported` 与显式 `rejected`/`deferred`/`not-targeted` 语法形式"},
		{"planned", "已识别的真实语法缺口，纳入当前路线图收敛候选"},
		{"deferred", "技术方向或运行时模型待独立 RFC 评估（如 JSX、Decorators、动态索引/构造器类型）"},
		{"rejected", "明确永久拒绝的安全/静态性红线（`as`、`<T>x`、`x!`）"},
		{"not-targeted", "永久不纳入目标的 JS/CJS 历史语法（`with`、`delete`、`import = require`、`export as namespace`）"},
		{"internal", "上游合成或错误恢复占位节点（`SyntheticExpression`、`MissingDeclaration`）"},
	} {
		fmt.Fprintf(&b, "| `%s` | %d | %s |\n", row.key, inv.Summary.ParseTreeByStatus[row.key], row.desc)
	}
	b.WriteString("\n")

	b.WriteString("## 2. 已审计的真实缺口台账（Planned & Deferred）\n\n")
	b.WriteString("### 2.1 Planned 缺口\n\n")
	if len(inv.Summary.PlannedGaps) == 0 {
		b.WriteString("当前 `planned` 缺口已清零（0 项）。\n")
	} else {
		b.WriteString("| AST Kind | 分组 | 当前阻塞层 | 诊断码 | 边界说明 |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, n := range inv.Nodes {
			if n.Status != "planned" {
				continue
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | Parser=`%s` / SEMA=`%s` / Cap=`%s` | `%s` | %s |\n",
				n.Name, n.Section, n.Layers.Parser, n.Layers.SEMA, n.Layers.Capability, dashIfEmpty(n.Layers.DiagCode), escapeMDCell(n.Notes))
		}
	}
	b.WriteString("\n### 2.2 Deferred 节点（待独立 RFC）\n\n")
	b.WriteString("| AST Kind | 分组 | 诊断码 | 说明 |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	for _, n := range inv.Nodes {
		if n.Status != "deferred" {
			continue
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s |\n", n.Name, n.Section, dashIfEmpty(n.Layers.DiagCode), escapeMDCell(n.Notes))
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "## 3. 多上下文 AST Kind 的 Grammar Form 细粒度矩阵（%d 个 Kind / %d 条 Form）\n\n",
		inv.Summary.Forms.MultiFormKinds, inv.Summary.Forms.TotalForms)
	b.WriteString("| AST Kind | Form ID | 上游语法产生式（Production / Parser） | 上下文 | 状态 | 阻塞层 / 诊断码 | GoFork | C99 | 可执行测试证据 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, n := range inv.Nodes {
		for _, f := range n.Forms {
			blockCell := "—"
			if f.BlockingLayer != "" || f.DiagCode != "" {
				blockCell = fmt.Sprintf("`%s` (%s)", dashIfEmpty(f.BlockingLayer), dashIfEmpty(f.DiagCode))
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | `%s` | %s | `%s` | `%s` | %s |\n",
				n.Name, f.ID, formatProductionsCell(f.Productions), escapeMDCell(f.Context), f.Status, blockCell, f.GoFork, f.C99, formatEvidenceCell(f.Evidence))
		}
	}
	b.WriteString("\n")

	b.WriteString("## 4. 完整语法树 AST 节点六层覆盖矩阵（141 项）\n\n")
	b.WriteString("| ID | AST Node | 分组 | 状态 | Parser | SEMA | Capability | Lowering | NIR | GoFork | C99 | 边界说明 |\n")
	b.WriteString("| ---: | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, n := range inv.Nodes {
		if n.Group != "parse-tree" {
			continue
		}
		fmt.Fprintf(&b, "| %d | `%s` | %s | `%s` | `%s` | `%s` | `%s` | `%s` | %s | `%s` | `%s` | %s |\n",
			n.ID, n.Name, n.Section, n.Status,
			n.Layers.Parser, n.Layers.SEMA, formatCapCell(n.Layers), n.Layers.Lowering,
			formatNIRCell(n.Layers), n.Layers.GoFork, n.Layers.C99, escapeMDCell(n.Notes))
	}
	b.WriteString("\n")

	b.WriteString("## 5. 具独立语义的 Token / 运算符 / 关键字覆盖矩阵\n\n")
	b.WriteString("| ID | Token Kind | 分组 | 状态 | Parser | SEMA | Capability | Lowering | NIR | GoFork | C99 | 边界说明 |\n")
	b.WriteString("| ---: | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, n := range inv.Nodes {
		if n.Group != "token" {
			continue
		}
		if _, ok := semanticTokenSpecs[n.Name]; !ok {
			continue
		}
		fmt.Fprintf(&b, "| %d | `%s` | %s | `%s` | `%s` | `%s` | `%s` | `%s` | %s | `%s` | `%s` | %s |\n",
			n.ID, n.Name, n.Section, n.Status,
			n.Layers.Parser, n.Layers.SEMA, formatCapCell(n.Layers), n.Layers.Lowering,
			formatNIRCell(n.Layers), n.Layers.GoFork, n.Layers.C99, escapeMDCell(n.Notes))
	}
	b.WriteString("\n")

	b.WriteString("## 6. 其余词法 Token、JSDoc 与内部节点统计\n\n")
	fmt.Fprintf(&b, "- **纯词法分隔符 / Trivia / 上下文关键字**：共 %d 项，统一标记为 `lexical`，由上游词法器与语法器消费，不构成独立语义节点；完整清单见 [grammar-inventory-ts702.json](grammar-inventory-ts702.json)。\n",
		inv.Summary.ByStatus["lexical"])
	fmt.Fprintf(&b, "- **JSDoc 节点**：共 %d 项（`KindJSDocTypeExpression` .. `KindJSDocImportTag`），统一标记为 `erased`，供 `tynel doc` 与 `tynel lsp` 消费。\n",
		inv.Summary.ByGroup["jsdoc"])
	fmt.Fprintf(&b, "- **上游内部合成 / 转换节点**：共 %d 项（`KindSyntaxList`、`KindJSTypeAliasDeclaration`、`KindJSImportDeclaration`、`KindNotEmittedStatement`、`KindPartiallyEmittedExpression`、`KindSyntheticReferenceExpression`、`KindNotEmittedTypeElement`），统一标记为 `internal`。\n",
		inv.Summary.ByGroup["internal"])

	return []byte(b.String())
}

func formatCapCell(l LayerCoverage) string {
	if l.DiagCode != "" {
		return l.Capability + " (" + l.DiagCode + ")"
	}
	return l.Capability
}

func formatNIRCell(l LayerCoverage) string {
	var parts []string
	parts = append(parts, l.NIRRequires...)
	parts = append(parts, l.NIRAlternatives...)
	parts = append(parts, l.NIRTypes...)
	if len(parts) == 0 {
		if l.Lowering == "erased" {
			return "`erased`"
		}
		return "—"
	}
	if len(parts) > 4 {
		return "`" + strings.Join(parts[:4], "`, `") + "` …"
	}
	return "`" + strings.Join(parts, "`, `") + "`"
}

func formatProductionsCell(prods []GrammarProductionRef) string {
	if len(prods) == 0 {
		return "—"
	}
	parts := make([]string, 0, len(prods))
	for _, p := range prods {
		prod := escapeMDCell(p.Production)
		if p.UpstreamParserFunc != "" {
			parts = append(parts, fmt.Sprintf("`%s` (`%s`)", prod, p.UpstreamParserFunc))
		} else {
			parts = append(parts, fmt.Sprintf("`%s`", prod))
		}
	}
	return strings.Join(parts, "; ")
}

func formatEvidenceCell(evs []TestEvidence) string {
	if len(evs) == 0 {
		return "—"
	}
	parts := make([]string, 0, len(evs))
	for _, e := range evs {
		ref := e.Test
		if e.Subtest != "" {
			ref = e.Test + "/" + e.Subtest
		}
		parts = append(parts, fmt.Sprintf("`%s` (%s)", ref, e.Kind))
	}
	return strings.Join(parts, ", ")
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func escapeMDCell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}
