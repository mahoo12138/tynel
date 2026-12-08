package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type docSyncTarget struct {
	relPath     string
	startMarker string
	endMarker   string
	inline      bool
	render      func(inv *Inventory) string
}

var syncedDocs = []docSyncTarget{
	{
		relPath:     "docs/language/compatibility.md",
		startMarker: "<!-- grammar-inventory:compatibility-summary:start -->",
		endMarker:   "<!-- grammar-inventory:compatibility-summary:end -->",
		inline:      false,
		render:      renderCompatibilitySummaryTable,
	},
	{
		relPath:     "ROADMAP.md",
		startMarker: "<!-- grammar-inventory:roadmap-stats:start -->",
		endMarker:   "<!-- grammar-inventory:roadmap-stats:end -->",
		inline:      true,
		render:      renderRoadmapBaselineStats,
	},
	{
		relPath:     "LANGUAGE.md",
		startMarker: "<!-- grammar-inventory:language-stats:start -->",
		endMarker:   "<!-- grammar-inventory:language-stats:end -->",
		inline:      true,
		render:      renderLanguageBaselineStats,
	},
}

func renderCompatibilitySummaryTable(inv *Inventory) string {
	pt := inv.Summary.ParseTreeByStatus
	st := inv.Summary.SemanticTokStatus
	semTotal := st["supported"] + st["partial"] + st["planned"] + st["deferred"] + st["rejected"] + st["not-targeted"]
	lexTotal := inv.Summary.ByStatus["lexical"]
	jsdocTotal := inv.Summary.ByGroup["jsdoc"]
	intTotal := inv.Summary.ByGroup["internal"]
	otherTotal := pt["internal"] + lexTotal + jsdocTotal + intTotal

	var b strings.Builder
	b.WriteString("| 分组 | 数量 | `supported` | `partial` | `planned` | `deferred` | `rejected` | `not-targeted` | `erased` / `lexical` / `internal` |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	fmt.Fprintf(&b, "| 语法树 AST 节点（`parse-tree`） | %d | %d | %d | %d | %d | %d | %d | %d（`internal`） |\n",
		inv.Summary.ByGroup["parse-tree"], pt["supported"], pt["partial"], pt["planned"], pt["deferred"], pt["rejected"], pt["not-targeted"], pt["internal"])
	fmt.Fprintf(&b, "| 具独立语义的 Token / 运算符 / 关键字 | %d | %d | %d | %d | %d | %d | %d | 0 |\n",
		semTotal, st["supported"], st["partial"], st["planned"], st["deferred"], st["rejected"], st["not-targeted"])
	fmt.Fprintf(&b, "| 纯词法分隔符 / Trivia / 上下文关键字 | %d | — | — | — | — | — | — | %d（`lexical`） |\n",
		lexTotal, lexTotal)
	fmt.Fprintf(&b, "| JSDoc 节点（`jsdoc`） | %d | — | — | — | — | — | — | %d（`erased`） |\n",
		jsdocTotal, jsdocTotal)
	fmt.Fprintf(&b, "| 上游内部合成节点（`internal`） | %d | — | — | — | — | — | — | %d（`internal`） |\n",
		intTotal, intTotal)
	fmt.Fprintf(&b, "| **合计** | **%d** | **%d** | **%d** | **%d** | **%d** | **%d** | **%d** | **%d** |\n\n",
		inv.Summary.TotalUpstreamKinds,
		inv.Summary.ByStatus["supported"],
		inv.Summary.ByStatus["partial"],
		inv.Summary.ByStatus["planned"],
		inv.Summary.ByStatus["deferred"],
		inv.Summary.ByStatus["rejected"],
		inv.Summary.ByStatus["not-targeted"],
		otherTotal)
	ev := inv.Summary.Forms.Evidence
	fmt.Fprintf(&b, "> 细粒度 Grammar Form（Schema v%d）：已为 **%d** 个多上下文 `ast.Kind` 拆出 **%d** 条独立 `GrammarForm`（`%d` 条 `supported`、`%d` 条显式受限/拒绝/延期），全部 **%d/%d** 条 Form 均已绑定并经 AST 核验可执行测试证据（共 **%d** 条绑定，覆盖 `%d` 个测试文件 / `%d` 个测试函数），详见 [grammar-inventory-ts702.md](grammar-inventory-ts702.md#3-多上下文-ast-kind-的-grammar-form-细粒度矩阵)。",
		inv.SchemaVersion, inv.Summary.Forms.MultiFormKinds, inv.Summary.Forms.TotalForms, inv.Summary.Forms.SupportedForms, inv.Summary.Forms.RestrictedForms,
		ev.FormsWithEvidence, inv.Summary.Forms.TotalForms, ev.TotalBindings, ev.VerifiedTestFiles, ev.VerifiedTestFuncs)
	return b.String()
}

func renderRoadmapBaselineStats(inv *Inventory) string {
	pt := inv.Summary.ParseTreeByStatus
	st := inv.Summary.SemanticTokStatus
	return fmt.Sprintf(
		"`%s` `%s`（`%s`），全量 **%d** 个 `ast.Kind` 已按 Schema v%d 机器盘点：`parse-tree` %d 项中 **%d** 项 `supported`、**%d** 项 `partial`（已拆分为细粒度 `GrammarForm`）、**%d** 项 `planned`、**%d** 项 `deferred`、**%d** 项 `rejected`、**%d** 项 `not-targeted`、**%d** 项 `internal`；语义 Token 中 **%d** 项 `supported`、**%d** 项 `partial`、**%d** 项 `planned`、**%d** 项 `deferred`、**%d** 项 `rejected`；多上下文节点共拆出 **%d** 条 `GrammarForm`（%d `supported` / %d 受限）",
		inv.UpstreamRepo, inv.UpstreamTag, shortHash(inv.UpstreamCommit, 12),
		inv.Summary.TotalUpstreamKinds, inv.SchemaVersion, inv.Summary.ByGroup["parse-tree"],
		pt["supported"], pt["partial"], pt["planned"], pt["deferred"], pt["rejected"], pt["not-targeted"], pt["internal"],
		st["supported"], st["partial"], st["planned"], st["deferred"], st["rejected"],
		inv.Summary.Forms.TotalForms, inv.Summary.Forms.SupportedForms, inv.Summary.Forms.RestrictedForms,
	)
}

func renderLanguageBaselineStats(inv *Inventory) string {
	pt := inv.Summary.ParseTreeByStatus
	st := inv.Summary.SemanticTokStatus
	return fmt.Sprintf(
		"**语法树 AST 覆盖（%d 项 `parse-tree` 节点，Schema v%d）**：`%d` 项 `supported`、`%d` 项 `partial`（多上下文节点已拆分为独立 `GrammarForm`）、`%d` 项 `planned` 缺口、`%d` 项 `deferred`、`%d` 项永久 `rejected`（类型逃逸红线）、`%d` 项 `not-targeted`、`%d` 项上游内部占位；具独立语义 Token 中 `%d` 项 `supported`、`%d` 项 `partial`、`%d` 项 `planned`、`%d` 项 `deferred`、`%d` 项 `rejected`；共拆出 `%d` 条 `GrammarForm`（`%d` `supported` / `%d` 受限）",
		inv.Summary.ByGroup["parse-tree"], inv.SchemaVersion,
		pt["supported"], pt["partial"], pt["planned"], pt["deferred"], pt["rejected"], pt["not-targeted"], pt["internal"],
		st["supported"], st["partial"], st["planned"], st["deferred"], st["rejected"],
		inv.Summary.Forms.TotalForms, inv.Summary.Forms.SupportedForms, inv.Summary.Forms.RestrictedForms,
	)
}

func replaceMarkerBlock(content, startMarker, endMarker, replacement string, inline bool) (string, error) {
	startIdx := strings.Index(content, startMarker)
	if startIdx < 0 {
		return "", fmt.Errorf("缺少开始标记 %s", startMarker)
	}
	endIdx := strings.Index(content, endMarker)
	if endIdx < 0 || endIdx < startIdx {
		return "", fmt.Errorf("缺少或错位的结束标记 %s", endMarker)
	}
	prefix := content[:startIdx+len(startMarker)]
	suffix := content[endIdx:]
	if inline {
		return prefix + replacement + suffix, nil
	}
	return prefix + "\n" + replacement + "\n" + suffix, nil
}

// syncDocStats 将 Inventory 统计摘要回写到受管文档的标记区块中，或在 checkOnly 模式下校验零漂移。
func syncDocStats(root string, inv *Inventory, checkOnly bool) error {
	for _, target := range syncedDocs {
		fullPath := filepath.Join(root, filepath.FromSlash(target.relPath))
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("读取受管文档 %s 失败: %w", target.relPath, err)
		}
		orig := string(raw)
		want, err := replaceMarkerBlock(orig, target.startMarker, target.endMarker, target.render(inv), target.inline)
		if err != nil {
			return fmt.Errorf("受管文档 %s 标记区块异常: %w", target.relPath, err)
		}
		if checkOnly {
			if orig != want {
				return fmt.Errorf("%s 中的语法统计摘要与 Grammar Inventory 存在漂移，请运行 `go run ./tools/grammar-inventory` 同步", target.relPath)
			}
			continue
		}
		if orig != want {
			if err := os.WriteFile(fullPath, []byte(want), 0o644); err != nil {
				return fmt.Errorf("回写受管文档 %s 失败: %w", target.relPath, err)
			}
		}
	}
	return nil
}
