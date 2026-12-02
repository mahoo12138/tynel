// Package docgen 为 Tynel 源码模块与内置标准库生成确定性 Markdown 与 JSON API 文档。
//
// 本包直接消费 frontend.Facts、源码 JSDoc 注释以及 compiler/stdlib / compiler/natives
// 契约，不导入任何上游 typescript-go 类型，也不依赖后端编译器。
package docgen

import (
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// SchemaVersion 是 tynel doc --format=json 输出结构的版本。
const SchemaVersion = 1

// Format 表示文档渲染格式。
type Format string

const (
	FormatMarkdown Format = "markdown"
	FormatJSON     Format = "json"
)

// ParseFormat 解析并校验 --format 参数，空值默认回落为 markdown。
func ParseFormat(raw string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(FormatMarkdown):
		return FormatMarkdown, nil
	case string(FormatJSON):
		return FormatJSON, nil
	default:
		return "", diagnostic.New(diagnostic.Usage, "cli.bad-flag",
			"doc --format 只接受 markdown 或 json，收到 %q", raw)
	}
}

// SymbolKind 表示一个导出 API 符号的类别。
type SymbolKind string

const (
	KindFunction  SymbolKind = "function"
	KindConstant  SymbolKind = "constant"
	KindVariable  SymbolKind = "variable"
	KindInterface SymbolKind = "interface"
	KindTypeAlias SymbolKind = "type"
	KindClass     SymbolKind = "class"
	KindEnum      SymbolKind = "enum"
)

// Document 是整次文档生成的顶层确定性表示。
type Document struct {
	SchemaVersion int      `json:"schemaVersion"`
	Kind          string   `json:"kind"` // "stdlib" 或 "project"
	Title         string   `json:"title"`
	StdlibVersion string   `json:"stdlibVersion,omitempty"`
	NativeABI     string   `json:"nativeAbi,omitempty"`
	Digest        string   `json:"digest,omitempty"`
	Modules       []Module `json:"modules"`
}

// Module 描述一个公开模块（标准库模块或用户源码文件）的导出文档。
type Module struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // "stdlib" 或 "source"
	Summary     string   `json:"summary,omitempty"`
	Description string   `json:"description,omitempty"`
	SHA256      string   `json:"sha256,omitempty"`
	Symbols     []Symbol `json:"symbols"`
}

// ParamDoc 描述函数的一个形式参数。
type ParamDoc struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Optional    bool   `json:"optional,omitempty"`
	Description string `json:"description,omitempty"`
}

// FieldDoc 描述接口或对象类型的一个字段。
type FieldDoc struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Readonly    bool   `json:"readonly,omitempty"`
	Optional    bool   `json:"optional,omitempty"`
	Description string `json:"description,omitempty"`
}

// SourceLocation 记录符号在展示相对路径下的源码位置。
type SourceLocation struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// Symbol 描述一个导出函数、常量、变量、接口或类型别名。
type Symbol struct {
	Name        string          `json:"name"`
	Kind        SymbolKind      `json:"kind"`
	Signature   string          `json:"signature"`
	Summary     string          `json:"summary,omitempty"`
	Description string          `json:"description,omitempty"`
	TypeParams  []string        `json:"typeParams,omitempty"`
	Params      []ParamDoc      `json:"params,omitempty"`
	Returns     string          `json:"returns,omitempty"`
	ReturnDoc   string          `json:"returnDoc,omitempty"`
	Fields      []FieldDoc      `json:"fields,omitempty"`
	ValueType   string          `json:"valueType,omitempty"`
	ConstValue  string          `json:"constValue,omitempty"`
	Examples    []string        `json:"examples,omitempty"`
	Deprecated  string          `json:"deprecated,omitempty"`
	NativeID    string          `json:"nativeId,omitempty"`
	Effect      string          `json:"effect,omitempty"`
	Targets     []string        `json:"targets,omitempty"`
	TypeOnly    bool            `json:"typeOnly,omitempty"`
	Location    *SourceLocation `json:"location,omitempty"`
}

// Finalize 对文档中的模块和导出符号进行确定性升序排列，并确保空切片不为 null。
func Finalize(doc *Document) {
	if doc == nil {
		return
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = SchemaVersion
	}
	if doc.Modules == nil {
		doc.Modules = []Module{}
	}
	sort.Slice(doc.Modules, func(i, j int) bool {
		return doc.Modules[i].Name < doc.Modules[j].Name
	})
	for i := range doc.Modules {
		mod := &doc.Modules[i]
		if mod.Symbols == nil {
			mod.Symbols = []Symbol{}
		}
		sort.Slice(mod.Symbols, func(a, b int) bool {
			if mod.Symbols[a].Name != mod.Symbols[b].Name {
				return mod.Symbols[a].Name < mod.Symbols[b].Name
			}
			return mod.Symbols[a].Kind < mod.Symbols[b].Kind
		})
	}
}
