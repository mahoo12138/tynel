package main

import (
	"github.com/Mahoo12138/tynel/compiler/backend"
)

const (
	manifestSchemaVersion = 1
	manifestOutRelPath    = "docs/release-manifest.json"
	lockFileRelPath       = "tools/toolchain/go.lock.json"
	grammarInvRelPath     = "docs/language/grammar-inventory-ts702.json"
	ciWorkflowRelPath     = ".github/workflows/tier1-matrix.yml"
)

// ReleaseManifest 是 Tynel 工程基线与多维版本契约的统一机器可读真源。
// 文档生成器直接从本结构渲染各受管文档的版本状态，避免人工维护造成漂移。
type ReleaseManifest struct {
	SchemaVersion   int                `json:"schemaVersion"`
	Compiler        CompilerInfo       `json:"compiler"`
	LanguageSpec    LanguageSpecInfo   `json:"languageSpec"`
	Frontend        FrontendInfo       `json:"frontend"`
	NIR             NIRInfo            `json:"nir"`
	RuntimeABI      RuntimeABIInfo     `json:"runtimeAbi"`
	StandardLibrary StdlibInfo         `json:"standardLibrary"`
	Toolchain       ToolchainInfo      `json:"toolchain"`
	Backends        []BackendEntry     `json:"backends"`
	Validation      ValidationInfo     `json:"validation"`
}

// CompilerInfo 描述编译器精确版本、阶段基线与 Git 提交身份。
type CompilerInfo struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Stage        string   `json:"stage"`
	StageSummary string   `json:"stageSummary"`
	GitSHA       string   `json:"gitSha"`
	GitShortSHA  string   `json:"gitShortSha"`
	CheckerModes []string `json:"checkerModes"`
	CLICommands  []string `json:"cliCommands"`
}

// LanguageSpecInfo 描述语言规范版本、核心规范入口与 Grammar Inventory 覆盖摘要。
type LanguageSpecInfo struct {
	Version                string         `json:"version"`
	CharterDoc             string         `json:"charterDoc"`
	CompatibilityDoc       string         `json:"compatibilityDoc"`
	SemanticsIndexDoc      string         `json:"semanticsIndexDoc"`
	GrammarInventoryPath   string         `json:"grammarInventoryPath"`
	GrammarInventorySchema int            `json:"grammarInventorySchema"`
	GrammarSummary         GrammarSummary `json:"grammarSummary"`
}

// GrammarSummary 汇总上游 TypeScript 语法盘点与可执行证据指标。
type GrammarSummary struct {
	TotalUpstreamKinds     int `json:"totalUpstreamKinds"`
	ParseTreeKinds         int `json:"parseTreeKinds"`
	ParseTreeSupported     int `json:"parseTreeSupported"`
	ParseTreePartial       int `json:"parseTreePartial"`
	ParseTreePlanned       int `json:"parseTreePlanned"`
	ParseTreeDeferred      int `json:"parseTreeDeferred"`
	ParseTreeRejected      int `json:"parseTreeRejected"`
	ParseTreeNotTargeted   int `json:"parseTreeNotTargeted"`
	SemanticTokenSupported int `json:"semanticTokenSupported"`
	SemanticTokenPartial   int `json:"semanticTokenPartial"`
	SemanticTokenPlanned   int `json:"semanticTokenPlanned"`
	GrammarFormsTotal      int `json:"grammarFormsTotal"`
	GrammarFormsSupported  int `json:"grammarFormsSupported"`
	GrammarFormsRestricted int `json:"grammarFormsRestricted"`
	EvidenceBindings       int `json:"evidenceBindings"`
	VerifiedTestFiles      int `json:"verifiedTestFiles"`
	VerifiedTestFuncs      int `json:"verifiedTestFuncs"`
}

// FrontendInfo 描述锁定的 TypeScript 前端身份与校验摘要。
type FrontendInfo struct {
	Name          string `json:"name"`
	Repository    string `json:"repository"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	License       string `json:"license"`
	ArchiveSHA256 string `json:"archiveSha256"`
}

// NIRInfo 描述 NIR 中间表示的 Schema 与契约状态。
type NIRInfo struct {
	SchemaVersion            int      `json:"schemaVersion"`
	ContractVersion          string   `json:"contractVersion"`
	Frozen                   bool     `json:"frozen"`
	FrozenSchemaVersion      int      `json:"frozenSchemaVersion"`
	MinReadableSchemaVersion int      `json:"minReadableSchemaVersion"`
	Verifiers                []string `json:"verifiers"`
}

// RuntimeABIInfo 描述 Runtime ABI 各版本、各后端声明版本与 Native ABI 契约。
type RuntimeABIInfo struct {
	Latest            string            `json:"latest"`
	SupportedVersions []string          `json:"supportedVersions"`
	NativeABI         string            `json:"nativeAbi"`
	NativeBindings    int               `json:"nativeBindings"`
	NativeDigest      string            `json:"nativeDigest"`
	ExitCodeRange     string            `json:"exitCodeRange"`
	ByBackend         map[string]string `json:"byBackend"`
}

// StdlibInfo 描述内置标准库版本、联合摘要及逐模块摘要。
type StdlibInfo struct {
	Version     string              `json:"version"`
	ModuleCount int                 `json:"moduleCount"`
	Digest      string              `json:"digest"`
	Modules     []StdlibModuleEntry `json:"modules"`
}

// StdlibModuleEntry 描述单个内置 @tynel/* 模块的摘要与导出规模。
type StdlibModuleEntry struct {
	Specifier   string `json:"specifier"`
	ExportCount int    `json:"exportCount"`
	SHA256      string `json:"sha256"`
}

// ToolchainInfo 描述 Go Fork 工具链版本、补丁集、运行时摘要与分层目标平台。
type ToolchainInfo struct {
	Version        string   `json:"version"`
	LockFile       string   `json:"lockFile"`
	GoVersion      string   `json:"goVersion"`
	GoSourceCommit string   `json:"goSourceCommit"`
	GoLicense      string   `json:"goLicense"`
	PatchSetSHA256 string   `json:"patchSetSha256"`
	RuntimeSHA256  string   `json:"runtimeSha256"`
	HostTarget     string   `json:"hostTarget"`
	Tier1Targets   []string `json:"tier1Targets"`
	Tier2Targets   []string `json:"tier2Targets"`
}

// BackendEntry 描述单个原生后端的契约、目标平台与完整 FeatureMatrix。
type BackendEntry struct {
	Name              string                 `json:"name"`
	Role              string                 `json:"role"`
	ABIVersion        string                 `json:"abiVersion"`
	NIRContract       string                 `json:"nirContract"`
	RequiresGoRuntime bool                   `json:"requiresGoRuntime"`
	Targets           []string               `json:"targets"`
	FeatureSummary    BackendFeatureSummary  `json:"featureSummary"`
	FeatureMatrix     *backend.FeatureMatrix `json:"featureMatrix"`
}

// BackendFeatureSummary 汇总后端 FeatureMatrix 四个分组的支持统计。
type BackendFeatureSummary struct {
	TypeKinds FeatureGroupCounts `json:"typeKinds"`
	StmtOps   FeatureGroupCounts `json:"stmtOps"`
	ExprOps   FeatureGroupCounts `json:"exprOps"`
	Features  FeatureGroupCounts `json:"features"`
}

// FeatureGroupCounts 统计某分组内各支持等级的数量。
type FeatureGroupCounts struct {
	Total       int `json:"total"`
	Supported   int `json:"supported"`
	Limited     int `json:"limited"`
	Erased      int `json:"erased,omitempty"`
	Unsupported int `json:"unsupported"`
}

// ValidationInfo 描述对应的验收报告、ADR 决策与 CI 门禁记录。
type ValidationInfo struct {
	CIWorkflows            []CIWorkflowEntry `json:"ciWorkflows"`
	AcceptanceReports      []string          `json:"acceptanceReports"`
	TotalValidationReports int               `json:"totalValidationReports"`
	LatestADR              string            `json:"latestAdr"`
	TotalADRs              int               `json:"totalAdrs"`
	Gates                  []string          `json:"gates"`
}

// CIWorkflowEntry 描述单个 CI 工作流文件及其验证目标矩阵。
type CIWorkflowEntry struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Targets []string `json:"targets"`
}
