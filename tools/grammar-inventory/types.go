package main

const (
	jsonOutRelPath  = "docs/language/grammar-inventory-ts702.json"
	mdOutRelPath    = "docs/language/grammar-inventory-ts702.md"
	upstreamRepo    = "microsoft/typescript-go"
	upstreamTag     = "typescript/v7.0.2"
	upstreamCommit  = "2bd066d87f5b"
	inventorySchema = 1
)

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
	Parser     string   `json:"parser"`
	SEMA       string   `json:"sema"`
	Capability string   `json:"capability"`
	DiagCode   string   `json:"diagCode,omitempty"`
	Lowering   string   `json:"lowering"`
	NIROps     []string `json:"nirOps,omitempty"`
	NIRTypes   []string `json:"nirTypes,omitempty"`
	NIRFeature string   `json:"nirFeature,omitempty"`
	GoFork     string   `json:"gofork"`
	C99        string   `json:"c99"`
}

// CodeRefs 记录静态扫描到的各层源码文件引用证据。
type CodeRefs struct {
	Adapter    []string `json:"adapter,omitempty"`
	SEMA       []string `json:"sema,omitempty"`
	Capability []string `json:"capability,omitempty"`
	Lowering   []string `json:"lowering,omitempty"`
}

// NodeEntry 是覆盖矩阵中的单条记录。
type NodeEntry struct {
	ID      int           `json:"id"`
	Kind    string        `json:"kind"`
	Name    string        `json:"name"`
	Group   string        `json:"group"`
	Section string        `json:"section"`
	Status  string        `json:"status"`
	Layers  LayerCoverage `json:"layers"`
	Refs    CodeRefs      `json:"refs,omitempty"`
	Notes   string        `json:"notes,omitempty"`
}

// Summary 汇总覆盖率与缺口统计。
type Summary struct {
	TotalUpstreamKinds int            `json:"totalUpstreamKinds"`
	ByGroup            map[string]int `json:"byGroup"`
	ByStatus           map[string]int `json:"byStatus"`
	ParseTreeByStatus  map[string]int `json:"parseTreeByStatus"`
	SemanticTokStatus  map[string]int `json:"semanticTokenByStatus"`
	GapCount           int            `json:"gapCount"`
	PlannedGaps        []string       `json:"plannedGaps"`
	DeferredGaps       []string       `json:"deferredGaps"`
	RejectedNodes      []string       `json:"rejectedNodes"`
	NotTargetedNodes   []string       `json:"notTargetedNodes"`
}

// Inventory 是顶层机器可审计 JSON 文档结构。
type Inventory struct {
	SchemaVersion  int         `json:"schemaVersion"`
	UpstreamRepo   string      `json:"upstreamRepo"`
	UpstreamTag    string      `json:"upstreamTag"`
	UpstreamCommit string      `json:"upstreamCommit"`
	NIRSchema      int         `json:"nirSchema"`
	Summary        Summary     `json:"summary"`
	Nodes          []NodeEntry `json:"nodes"`
}
