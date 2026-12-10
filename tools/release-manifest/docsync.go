package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type docTarget struct {
	relPath     string
	startMarker string
	endMarker   string
	inline      bool
	render      func(m *ReleaseManifest) string
}

var managedDocs = []docTarget{
	{
		relPath:     "README.md",
		startMarker: "<!-- release-manifest:readme-status:start -->",
		endMarker:   "<!-- release-manifest:readme-status:end -->",
		inline:      false,
		render:      renderReadmeStatusTable,
	},
	{
		relPath:     "LANGUAGE.md",
		startMarker: "<!-- release-manifest:language-header:start -->",
		endMarker:   "<!-- release-manifest:language-header:end -->",
		inline:      false,
		render:      renderLanguageHeader,
	},
	{
		relPath:     "LANGUAGE.md",
		startMarker: "<!-- release-manifest:language-baseline-table:start -->",
		endMarker:   "<!-- release-manifest:language-baseline-table:end -->",
		inline:      false,
		render:      renderBaselineTable,
	},
	{
		relPath:     "ROADMAP.md",
		startMarker: "<!-- release-manifest:roadmap-header:start -->",
		endMarker:   "<!-- release-manifest:roadmap-header:end -->",
		inline:      false,
		render:      renderRoadmapHeader,
	},
	{
		relPath:     "ROADMAP.md",
		startMarker: "<!-- release-manifest:roadmap-baseline-table:start -->",
		endMarker:   "<!-- release-manifest:roadmap-baseline-table:end -->",
		inline:      false,
		render:      renderRoadmapCoreBaseline,
	},
	{
		relPath:     "docs/language/compatibility.md",
		startMarker: "<!-- release-manifest:compatibility-header:start -->",
		endMarker:   "<!-- release-manifest:compatibility-header:end -->",
		inline:      false,
		render:      renderCompatibilityHeader,
	},
	{
		relPath:     "docs/language/compatibility.md",
		startMarker: "<!-- release-manifest:compatibility-baseline-table:start -->",
		endMarker:   "<!-- release-manifest:compatibility-baseline-table:end -->",
		inline:      false,
		render:      renderBaselineTable,
	},
	{
		relPath:     "docs/reference/release-v1-freeze.md",
		startMarker: "<!-- release-manifest:freeze-versions:start -->",
		endMarker:   "<!-- release-manifest:freeze-versions:end -->",
		inline:      false,
		render:      renderFreezeVersionsTable,
	},
}

func findBackend(m *ReleaseManifest, name string) *BackendEntry {
	for i := range m.Backends {
		if m.Backends[i].Name == name {
			return &m.Backends[i]
		}
	}
	return nil
}

func formatBackendSummaryLine(m *ReleaseManifest) string {
	var parts []string
	for _, b := range m.Backends {
		s := b.FeatureSummary
		typeDesc := fmt.Sprintf("Types %d/%d", s.TypeKinds.Supported+s.TypeKinds.Limited, s.TypeKinds.Total)
		if s.TypeKinds.Erased > 0 {
			runtimeTotal := s.TypeKinds.Total - s.TypeKinds.Erased
			typeDesc = fmt.Sprintf("Types %d/%d（+%d 编译期擦除）", s.TypeKinds.Supported+s.TypeKinds.Limited, runtimeTotal, s.TypeKinds.Erased)
		}
		parts = append(parts, fmt.Sprintf("`%s`（%s，`%s`，%s、Stmts %d/%d、Exprs %d/%d）",
			b.Name, b.Role, b.ABIVersion,
			typeDesc,
			s.StmtOps.Supported+s.StmtOps.Limited, s.StmtOps.Total,
			s.ExprOps.Supported+s.ExprOps.Limited, s.ExprOps.Total))
	}
	return strings.Join(parts, "；")
}

func formatCITargets(m *ReleaseManifest) string {
	if len(m.Validation.CIWorkflows) == 0 {
		return "无"
	}
	var wrapped []string
	for _, t := range m.Validation.CIWorkflows[0].Targets {
		wrapped = append(wrapped, "`"+t+"`")
	}
	return strings.Join(wrapped, "、")
}

func renderReadmeStatusTable(m *ReleaseManifest) string {
	g := m.LanguageSpec.GrammarSummary
	nirState := "演进中"
	if m.NIR.Frozen {
		nirState = "冻结"
	}
	var b strings.Builder
	b.WriteString("| 维度 | 当前实测基线（由 `docs/release-manifest.json` 自动生成） |\n")
	b.WriteString("| --- | --- |\n")
	fmt.Fprintf(&b, "| Compiler | `%s %s`（**%s**：%s，基线 SHA `%s`） |\n",
		m.Compiler.Name, m.Compiler.Version, m.Compiler.Stage, m.Compiler.StageSummary, m.Compiler.GitShortSHA)
	fmt.Fprintf(&b, "| Language Spec | `%s`（TS 7.0.2 全量 `%d` 个 `ast.Kind`：`parse-tree` `%d` supported / `%d` partial / `%d` planned，`%d` 条 `GrammarForm` 全部绑定 `%d` 条测试证据） |\n",
		m.LanguageSpec.Version, g.TotalUpstreamKinds, g.ParseTreeSupported, g.ParseTreePartial, g.ParseTreePlanned, g.GrammarFormsTotal, g.EvidenceBindings)
	fmt.Fprintf(&b, "| Frontend | `%s` `%s`（`%s`，`%s`） |\n",
		m.Frontend.Repository, m.Frontend.Version, shortHash(m.Frontend.Commit, 12), m.Frontend.License)
	fmt.Fprintf(&b, "| NIR | **Schema %d**（`%s`，%s；兼容读取 Schema `%d..%d`；Go + 自举 Tynel 双验证器） |\n",
		m.NIR.SchemaVersion, m.NIR.ContractVersion, nirState, m.NIR.MinReadableSchemaVersion, m.NIR.SchemaVersion)
	fmt.Fprintf(&b, "| Runtime ABI | 最新 `%s`（支持 `%s`）；Native ABI `%s`（`%d` 项绑定）；退出码 `%s` |\n",
		m.RuntimeABI.Latest, strings.Join(m.RuntimeABI.SupportedVersions, "` / `"),
		m.RuntimeABI.NativeABI, m.RuntimeABI.NativeBindings, m.RuntimeABI.ExitCodeRange)
	fmt.Fprintf(&b, "| Standard Library | `%s`（**%d** 个 `@tynel/*` 模块，摘要 `%s`） |\n",
		m.StandardLibrary.Version, m.StandardLibrary.ModuleCount, shortHash(m.StandardLibrary.Digest, 12))
	fmt.Fprintf(&b, "| Toolchain | `%s`（上游 `%s`，补丁集 `%s`，运行时 `%s`） |\n",
		m.Toolchain.Version, m.Toolchain.GoVersion, shortHash(m.Toolchain.PatchSetSHA256, 12), shortHash(m.Toolchain.RuntimeSHA256, 12))
	fmt.Fprintf(&b, "| Backend & FeatureMatrix | %s |\n", formatBackendSummaryLine(m))
	fmt.Fprintf(&b, "| Validation & CI | `%d` 份验收报告、最新决策 `%s`；CI 矩阵（%s）：[`tier1-matrix.yml`](%s) |\n",
		m.Validation.TotalValidationReports, m.Validation.LatestADR, formatCITargets(m), m.Validation.CIWorkflows[0].Path)
	return strings.TrimRight(b.String(), "\n")
}

func renderLanguageHeader(m *ReleaseManifest) string {
	return fmt.Sprintf(
		"> 文档版本：1.2（接入统一 Release Manifest 自动同步）  \n"+
			"> 状态：%s（%s），以 [Release Manifest](docs/release-manifest.json) 与 [Grammar Inventory](%s) 为机器可读唯一真源  \n"+
			"> 适用基线：`%s %s`（NIR Schema %d / `%s` / `%s` / `%s`，基线提交 `%s`）  \n"+
			"> 长期路线：[ROADMAP.md](ROADMAP.md)",
		m.Compiler.Stage, m.Compiler.StageSummary, m.LanguageSpec.GrammarInventoryPath,
		m.Compiler.Name, m.Compiler.Version, m.NIR.SchemaVersion, m.NIR.ContractVersion,
		m.RuntimeABI.Latest, m.LanguageSpec.Version, m.Compiler.GitShortSHA,
	)
}

func renderRoadmapHeader(m *ReleaseManifest) string {
	g := m.LanguageSpec.GrammarSummary
	return fmt.Sprintf(
		"> 文档版本：1.1（接入统一 Release Manifest 自动同步）  \n"+
			"> 当前基线：**%s**（%s，`%s %s`，基线提交 `%s`，NIR Schema %d / `%s` / `%s`）；已建立覆盖上游 TypeScript 7.0.2 全部 **%d** 个 `ast.Kind` 的机器可审计六层矩阵（[grammar-inventory-ts702.md](docs/language/grammar-inventory-ts702.md) / [JSON](docs/language/grammar-inventory-ts702.json)）与统一机器可读发布清单（[release-manifest.json](docs/release-manifest.json)）  \n"+
			"> 关联文档：[语言宪章](LANGUAGE.md) ｜ [兼容性与运行时能力矩阵](docs/language/compatibility.md) ｜ [最新 ADR](%s) ｜ [Stage 20 综合验收报告](docs/validation/stage-20-language-and-runtime-integration.md)  \n"+
			"> 文档性质：长期技术路线与阶段验收框架，不承诺具体发布日期",
		m.Compiler.Stage, m.Compiler.StageSummary, m.Compiler.Name, m.Compiler.Version,
		m.Compiler.GitShortSHA, m.NIR.SchemaVersion, m.NIR.ContractVersion, m.RuntimeABI.Latest,
		g.TotalUpstreamKinds, m.Validation.LatestADR,
	)
}

func renderCompatibilityHeader(m *ReleaseManifest) string {
	g := m.LanguageSpec.GrammarSummary
	return fmt.Sprintf(
		"> 文档版本：2.1（接入统一 Release Manifest 与 Grammar Inventory 双真源自动同步）  \n"+
			"> 当前基线：**%s**（%s，`%s %s`，基线提交 `%s`，NIR Schema %d / `%s` / `%s`）  \n"+
			"> 统一发布清单：[release-manifest.json](../release-manifest.json) ｜ 语法覆盖唯一真源：[grammar-inventory-ts702.json](grammar-inventory-ts702.json) ｜ [逐节点六层覆盖矩阵（Markdown）](grammar-inventory-ts702.md)  \n"+
			"> 上游语法基线：`%s` 标签 `%s`，提交 `%s`（共 **%d** 个 `ast.Kind`）  \n"+
			"> 关联文档：[语言宪章](../../LANGUAGE.md)、[长期路线图](../../ROADMAP.md)、[版本冻结与契约规范](../reference/release-v1-freeze.md)、[操作支持表](../reference/support.md)、[语义索引](semantics/README.md)",
		m.Compiler.Stage, m.Compiler.StageSummary, m.Compiler.Name, m.Compiler.Version,
		m.Compiler.GitShortSHA, m.NIR.SchemaVersion, m.NIR.ContractVersion, m.RuntimeABI.Latest,
		m.Frontend.Repository, m.Frontend.Version, shortHash(m.Frontend.Commit, 12), g.TotalUpstreamKinds,
	)
}

func renderBaselineTable(m *ReleaseManifest) string {
	nirState := "演进中"
	if m.NIR.Frozen {
		nirState = "冻结"
	}
	var b strings.Builder
	b.WriteString("| 项目 | 当前基线（由 `docs/release-manifest.json` 生成） |\n")
	b.WriteString("| --- | --- |\n")
	fmt.Fprintf(&b, "| 编译器版本 | `%s %s`（%s，基线提交 `%s`） |\n",
		m.Compiler.Name, m.Compiler.Version, m.Compiler.Stage, m.Compiler.GitShortSHA)
	fmt.Fprintf(&b, "| 语言规范版本 | `%s`（独立语义检查器 `compiler/sema`，支持 `%s`） |\n",
		m.LanguageSpec.Version, strings.Join(m.Compiler.CheckerModes, "` / `"))
	fmt.Fprintf(&b, "| TypeScript 语法前端 | `%s` `%s`（提交 `%s`，%s，%d 个 `ast.Kind`） |\n",
		m.Frontend.Repository, m.Frontend.Version, shortHash(m.Frontend.Commit, 12),
		m.Frontend.License, m.LanguageSpec.GrammarSummary.TotalUpstreamKinds)
	fmt.Fprintf(&b, "| 中间表示（NIR） | NIR Schema %d（`%s`，%s；无损迁移 Schema `%d..%d`；%s） |\n",
		m.NIR.SchemaVersion, m.NIR.ContractVersion, nirState,
		m.NIR.MinReadableSchemaVersion, m.NIR.SchemaVersion, strings.Join(m.NIR.Verifiers, " + "))
	fmt.Fprintf(&b, "| Runtime & Native ABI | Runtime ABI 最新 `%s`（支持 `%s`）；Native ABI `%s`（**%d 项**原生绑定，摘要 `%s`） |\n",
		m.RuntimeABI.Latest, strings.Join(m.RuntimeABI.SupportedVersions, "` / `"),
		m.RuntimeABI.NativeABI, m.RuntimeABI.NativeBindings, shortHash(m.RuntimeABI.NativeDigest, 12))
	fmt.Fprintf(&b, "| Go 工具链 | `%s`（上游 `%s`，提交 `%s`，补丁集 `%s`，运行时 `%s`） |\n",
		m.Toolchain.Version, m.Toolchain.GoVersion, shortHash(m.Toolchain.GoSourceCommit, 12),
		shortHash(m.Toolchain.PatchSetSHA256, 12), shortHash(m.Toolchain.RuntimeSHA256, 12))
	fmt.Fprintf(&b, "| 标准库 | `%s`（**%d 个 `@tynel/*` 模块**，摘要 `%s`） |\n",
		m.StandardLibrary.Version, m.StandardLibrary.ModuleCount, shortHash(m.StandardLibrary.Digest, 12))
	fmt.Fprintf(&b, "| 后端与 FeatureMatrix | %s |\n", formatBackendSummaryLine(m))
	fmt.Fprintf(&b, "| CI 验证目标矩阵 | %s（共 `%d` 份验收报告，最新 ADR `%s`） |\n",
		formatCITargets(m), m.Validation.TotalValidationReports, m.Validation.LatestADR)
	return strings.TrimRight(b.String(), "\n")
}

func renderRoadmapCoreBaseline(m *ReleaseManifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "| 编译器与阶段 | `%s %s`（**%s**：%s，基线提交 `%s`） |\n",
		m.Compiler.Name, m.Compiler.Version, m.Compiler.Stage, m.Compiler.StageSummary, m.Compiler.GitShortSHA)
	fmt.Fprintf(&b, "| 语言规范与语义引擎 | `%s`；`compiler/sema` 支持 `%s`（结构子类型、递归/条件/映射/模板字面量类型、一等构造器类型与求值预算） |\n",
		m.LanguageSpec.Version, strings.Join(m.Compiler.CheckerModes, "` / `"))
	fmt.Fprintf(&b, "| 中间表示与 ABI | NIR Schema %d（`%s`，兼容迁移 Schema `%d..%d`，Go + 自举 Tynel 双验证器）；Runtime ABI 最新 `%s`（`gofork`=`%s` / `c99`=`%s`） |\n",
		m.NIR.SchemaVersion, m.NIR.ContractVersion, m.NIR.MinReadableSchemaVersion, m.NIR.SchemaVersion,
		m.RuntimeABI.Latest, m.RuntimeABI.ByBackend["gofork"], m.RuntimeABI.ByBackend["c99"])
	fmt.Fprintf(&b, "| 标准库与运行时 | `%s`（**%d 个 `@tynel/*` 模块**，摘要 `%s`；`%s` **%d 项**原生绑定），覆盖并发原语、网络/文件/正则/JSON/加密/测试 |\n",
		m.StandardLibrary.Version, m.StandardLibrary.ModuleCount, shortHash(m.StandardLibrary.Digest, 12),
		m.RuntimeABI.NativeABI, m.RuntimeABI.NativeBindings)
	fmt.Fprintf(&b, "| 工具链、双后端与平台 | `%s`（上游 `%s`，补丁集 `%s`，运行时 `%s`）；%s；CI 实机矩阵：%s |\n",
		m.Toolchain.Version, m.Toolchain.GoVersion, shortHash(m.Toolchain.PatchSetSHA256, 12), shortHash(m.Toolchain.RuntimeSHA256, 12),
		formatBackendSummaryLine(m), formatCITargets(m))
	fmt.Fprintf(&b, "| 开发者工具链与验证 | `%s` 全命令可用；`%d` 份验收报告、`%d` 份 ADR（最新 `%s`）与统一 Release Manifest 防漂移门禁 |",
		strings.Join(m.Compiler.CLICommands, "`/`"), m.Validation.TotalValidationReports, m.Validation.TotalADRs, m.Validation.LatestADR)
	return b.String()
}

func renderFreezeVersionsTable(m *ReleaseManifest) string {
	nirState := "演进中（Stage 24，ADR 0011）"
	if m.NIR.Frozen {
		nirState = "已冻结"
	}
	var b strings.Builder
	b.WriteString("| 契约维度 | 当前实测标识 / 版本（由 `docs/release-manifest.json` 同步） | 兼容性与治理说明 | 自动化守卫 |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| Compiler | `%s %s`（%s，SHA `%s`） | 精确版本与基线提交纳入统一 Release Manifest | `tools/release-manifest --check` |\n",
		m.Compiler.Name, m.Compiler.Version, m.Compiler.Stage, m.Compiler.GitShortSHA)
	fmt.Fprintf(&b, "| Language Spec | `%s`（`%s` `%s` 基线） | 语法与语义由 Grammar Inventory（`%d` `ast.Kind` / `%d` `GrammarForm`）与 `compiler/sema` 守护 | `tools/grammar-inventory --check`、`compiler/sema` |\n",
		m.LanguageSpec.Version, m.Frontend.Name, m.Frontend.Version,
		m.LanguageSpec.GrammarSummary.TotalUpstreamKinds, m.LanguageSpec.GrammarSummary.GrammarFormsTotal)
	fmt.Fprintf(&b, "| NIR Contract | `SchemaVersion = %d`（`%s`，%s） | 无损读取迁移 Schema `%d..%d`；严格拒绝未知字段与旧版静默降级 | `compiler/nir`、`internal/backend/nircheck` |\n",
		m.NIR.SchemaVersion, m.NIR.ContractVersion, nirState, m.NIR.MinReadableSchemaVersion, m.NIR.SchemaVersion)
	fmt.Fprintf(&b, "| Runtime ABI | 最新 `%s`（`gofork`: `%s`，`c99`: `%s`） | 退出码 `%s` 固定；v4 在 v3 基础上标准化可变容器句柄与 `TynelError.payload` 并于双后端统一冻结 | `compiler/abi`、`tests/native` |\n",
		m.RuntimeABI.Latest, m.RuntimeABI.ByBackend["gofork"], m.RuntimeABI.ByBackend["c99"], m.RuntimeABI.ExitCodeRange)
	fmt.Fprintf(&b, "| Native ABI | `%s`（`%d` 项绑定，摘要 `%s`） | 原生绑定以稳定 `NativeID` 与类型模式签名寻址，与宿主实现解耦 | `compiler/natives` |\n",
		m.RuntimeABI.NativeABI, m.RuntimeABI.NativeBindings, shortHash(m.RuntimeABI.NativeDigest, 12))
	fmt.Fprintf(&b, "| Standard Library | `%s`（`%d` 个 `@tynel/*` 模块，摘要 `%s`） | 仅允许向后兼容增补导出；公共 `.d.ts` 零 Go 内部类型泄漏 | `compiler/stdlib/governance_audit_test.go` |\n",
		m.StandardLibrary.Version, m.StandardLibrary.ModuleCount, shortHash(m.StandardLibrary.Digest, 12))
	fmt.Fprintf(&b, "| Toolchain | `%s`（`%s`，补丁集 `%s`，运行时 `%s`） | 零 `src/runtime` 补丁；补丁集与运行时摘要纳入构建身份与密封发行校验 | `internal/toolchain`、`internal/release` |\n",
		m.Toolchain.Version, m.Toolchain.GoVersion, shortHash(m.Toolchain.PatchSetSHA256, 12), shortHash(m.Toolchain.RuntimeSHA256, 12))
	fmt.Fprintf(&b, "| Release Manifest | `docs/release-manifest.json`（`schemaVersion = %d`）+ 发行包 `release.json`（`schemaVersion = 3`） | 统一仓库文档真源与密封发行包 SHA-256 供应链校验 | `tools/release-manifest`、`internal/release` |\n",
		m.SchemaVersion)
	return strings.TrimRight(b.String(), "\n")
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

// SyncDocs 将 ReleaseManifest 渲染结果同步到所有受管文档；checkOnly 为 true 时仅校验零漂移。
func SyncDocs(root string, m *ReleaseManifest, checkOnly bool) error {
	// 按文件聚合，避免同一文件被多次读写导致中间状态冲突。
	byFile := make(map[string][]docTarget)
	var fileOrder []string
	for _, t := range managedDocs {
		if _, ok := byFile[t.relPath]; !ok {
			fileOrder = append(fileOrder, t.relPath)
		}
		byFile[t.relPath] = append(byFile[t.relPath], t)
	}

	for _, rel := range fileOrder {
		fullPath := filepath.Join(root, filepath.FromSlash(rel))
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("读取受管文档 %s 失败: %w", rel, err)
		}
		orig := string(raw)
		cur := orig
		for _, target := range byFile[rel] {
			cur, err = replaceMarkerBlock(cur, target.startMarker, target.endMarker, target.render(m), target.inline)
			if err != nil {
				return fmt.Errorf("受管文档 %s 标记区块异常: %w", rel, err)
			}
		}
		if checkOnly {
			if orig != cur {
				return fmt.Errorf("%s 中的版本基线与 Release Manifest 存在漂移，请运行 `go run ./tools/release-manifest` 同步", rel)
			}
			continue
		}
		if orig != cur {
			if err := os.WriteFile(fullPath, []byte(cur), 0o644); err != nil {
				return fmt.Errorf("回写受管文档 %s 失败: %w", rel, err)
			}
		}
	}
	return nil
}
