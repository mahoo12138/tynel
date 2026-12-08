package main

const (
	jsonOutRelPath  = "docs/language/grammar-inventory-ts702.json"
	mdOutRelPath    = "docs/language/grammar-inventory-ts702.md"
	lockFileRelPath = "tools/toolchain/go.lock.json"
	inventorySchema = 2

	// expectedKindGeneratedSHA256 锁定上游 typescript/v7.0.2 (2bd066d87f5b)
	// internal/ast/kind_generated.go 的 SHA-256 基准，防止上游 AST 定义静默漂移。
	expectedKindGeneratedSHA256 = "71938899d16c732689ba3b650faefbee06615520f315a7aaa84cecfc44deee35"
)

// BuildOptions 控制 Grammar Inventory 的构建与审计模式。
type BuildOptions struct {
	// BaselineOnly 仅允许在显式传入 --baseline-only 时使用：离线复用已提交 JSON 中的
	// 上游 Kind 列表，不作为上游源码实时审计使用。
	BaselineOnly bool
}

// UpstreamProvenance 记录上游 TypeScript 语法基线的可追溯来源信息。
type UpstreamProvenance struct {
	Repo       string
	Tag        string
	Commit     string
	KindSHA256 string
	SourceMode string // "live-upstream" | "baseline-only"
}

// UpstreamKind 表示上游 kind_generated.go 中的一个枚举项。
type UpstreamKind struct {
	ID      int    `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Group   string `json:"group"`
	Section string `json:"section"`
}

// LayerCoverage 记录单个 AST 节点在六层编译流水线中的状态与诊断信息。
type LayerCoverage struct {
	Parser          string   `json:"parser"`
	SEMA            string   `json:"sema"`
	Capability      string   `json:"capability"`
	DiagCode        string   `json:"diagCode,omitempty"`
	Lowering        string   `json:"lowering"`
	NIRRequires     []string `json:"nirRequires,omitempty"`
	NIRAlternatives []string `json:"nirAlternatives,omitempty"`
	NIRTypes        []string `json:"nirTypes,omitempty"`
	NIRFeature      string   `json:"nirFeature,omitempty"`
	GoFork          string   `json:"gofork"`
	C99             string   `json:"c99"`
}

// TestEvidence 将具体 GrammarForm 绑定到仓库中真实可执行的 Go 测试函数（或子测试用例）。
// 所有绑定在 --check 时均由 go/parser 解析 AST 校验文件与顶层测试函数真实存在，
// 并可通过 --test-report 消费 `go test -json` 执行结果逐条核验运行通过状态（支持 Subtest 级匹配）。
type TestEvidence struct {
	File     string `json:"file"`
	Test     string `json:"test"`
	Subtest  string `json:"subtest,omitempty"`
	Kind     string `json:"kind"` // positive | negative | boundary | diff-c99
	DiagCode string `json:"diagCode,omitempty"`
}

// GrammarProductionRef 将 Tynel 的 GrammarForm 映射到上游 ECMA-262 / TypeScript 语法产生式
// 以及 typescript-go internal/parser/parser.go 中的真实解析方法。
type GrammarProductionRef struct {
	Production         string `json:"production"`
	GrammarSpec        string `json:"grammarSpec"` // ECMA-262 | TypeScript
	UpstreamParserFunc string `json:"upstreamParserFunc,omitempty"`
}

// GrammarForm 描述单个 AST Kind 在特定语法上下文下的细粒度能力条目（Schema v2）。
// 同一 AST Kind（如 GetAccessor / MethodDeclaration / Parameter）在不同上下文下可能具有
// 不同的支持状态、阻塞层、诊断码、双后端能力、上游产生式映射与可执行测试证据。
type GrammarForm struct {
	ID              string                 `json:"id"`
	Form            string                 `json:"form"`
	Context         string                 `json:"context"`
	Status          string                 `json:"status"` // supported | planned | deferred | rejected | not-targeted
	BlockingLayer   string                 `json:"blockingLayer,omitempty"`
	DiagCode        string                 `json:"diagCode,omitempty"`
	NIRRequires     []string               `json:"nirRequires,omitempty"`
	NIRAlternatives []string               `json:"nirAlternatives,omitempty"`
	NIRTypes        []string               `json:"nirTypes,omitempty"`
	NIRFeature      string                 `json:"nirFeature,omitempty"`
	GoFork          string                 `json:"gofork"`
	C99             string                 `json:"c99"`
	Productions     []GrammarProductionRef `json:"productions,omitempty"`
	Evidence        []TestEvidence         `json:"evidence,omitempty"`
	Notes           string                 `json:"notes,omitempty"`
}

// SourceLocations 记录静态扫描到的各层源码文件定位引用。
// 明确降级为源码导航线索，不作为特性已打通或语义已验证的证明；
// 真正的可执行验证证据由 GrammarForm.Evidence 与 --test-report 提供。
type SourceLocations struct {
	Adapter    []string `json:"adapter,omitempty"`
	SEMA       []string `json:"sema,omitempty"`
	Capability []string `json:"capability,omitempty"`
	Lowering   []string `json:"lowering,omitempty"`
}

// NodeEntry 是覆盖矩阵中的单条记录。
type NodeEntry struct {
	ID              int             `json:"id"`
	Kind            string          `json:"kind"`
	Name            string          `json:"name"`
	Group           string          `json:"group"`
	Section         string          `json:"section"`
	Status          string          `json:"status"` // supported | partial | planned | deferred | rejected | not-targeted | erased | lexical | internal
	Layers          LayerCoverage   `json:"layers"`
	Forms           []GrammarForm   `json:"forms,omitempty"`
	SourceLocations SourceLocations `json:"sourceLocations,omitempty"`
	Notes           string          `json:"notes,omitempty"`
}

// EvidenceSummary 汇总可执行测试证据的绑定与静态 AST 核验统计。
type EvidenceSummary struct {
	TotalBindings     int `json:"totalBindings"`
	SubtestBindings   int `json:"subtestBindings"`
	FormsWithEvidence int `json:"formsWithEvidence"`
	PositiveBindings  int `json:"positiveBindings"`
	NegativeBindings  int `json:"negativeBindings"`
	DiffC99Bindings   int `json:"diffC99Bindings"`
	VerifiedTestFiles int `json:"verifiedTestFiles"`
	VerifiedTestFuncs int `json:"verifiedTestFuncs"`
}

// ProductionSummary 汇总上游 TypeScript / ECMA-262 语法产生式与 GrammarForm 的映射统计。
type ProductionSummary struct {
	TotalMappings        int `json:"totalMappings"`
	FormsWithProductions int `json:"formsWithProductions"`
	UniqueProductions    int `json:"uniqueProductions"`
	VerifiedParserFuncs  int `json:"verifiedParserFuncs"`
}

// FormSummary 汇总细粒度 Grammar Form 的覆盖与受限统计。
type FormSummary struct {
	TotalForms      int               `json:"totalForms"`
	MultiFormKinds  int               `json:"multiFormKinds"`
	ByStatus        map[string]int    `json:"byStatus"`
	SupportedForms  int               `json:"supportedForms"`
	RestrictedForms int               `json:"restrictedForms"`
	Productions     ProductionSummary `json:"productions"`
	Evidence        EvidenceSummary   `json:"evidence"`
}

// Summary 汇总覆盖率与缺口统计。
type Summary struct {
	TotalUpstreamKinds int            `json:"totalUpstreamKinds"`
	ByGroup            map[string]int `json:"byGroup"`
	ByStatus           map[string]int `json:"byStatus"`
	ParseTreeByStatus  map[string]int `json:"parseTreeByStatus"`
	SemanticTokStatus  map[string]int `json:"semanticTokenByStatus"`
	Forms              FormSummary    `json:"forms"`
	GapCount           int            `json:"gapCount"`
	PlannedGaps        []string       `json:"plannedGaps"`
	DeferredGaps       []string       `json:"deferredGaps"`
	RejectedNodes      []string       `json:"rejectedNodes"`
	NotTargetedNodes   []string       `json:"notTargetedNodes"`
}

// Inventory 是顶层机器可审计 JSON 文档结构。
type Inventory struct {
	SchemaVersion      int         `json:"schemaVersion"`
	UpstreamRepo       string      `json:"upstreamRepo"`
	UpstreamTag        string      `json:"upstreamTag"`
	UpstreamCommit     string      `json:"upstreamCommit"`
	UpstreamKindSHA256 string      `json:"upstreamKindSha256"`
	NIRSchema          int         `json:"nirSchema"`
	Summary            Summary     `json:"summary"`
	Nodes              []NodeEntry `json:"nodes"`
}
