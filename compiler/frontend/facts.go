// Package frontend 定义编译器从 TypeScript 前端拿到的自有事实。
//
// 事实是一份纯数据：声明、引用、调用和表达式类型。它不含上游的 AST、Symbol
// 或 Type 指针，所以会话关闭之后仍然可读，也可以直接写进文件或跨进程传递。
//
// 事实由适配层产出、由本包解码并校验。校验只检查内部一致性——ID 是否重复、
// 引用是否指向存在的声明、调用实参是否与形参对得上、返回类型摘要是否与声明
// 一致。它不重新做类型检查，也不解析人类可读的类型字符串。
package frontend

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// DeclKind 是声明的种类。
type DeclKind string

const (
	DeclFunction  DeclKind = "function"
	DeclParameter DeclKind = "parameter"
	DeclConst     DeclKind = "const"
	DeclLocal     DeclKind = "local"
	DeclLet       DeclKind = "let"
	DeclModuleLet DeclKind = "module-let"
	DeclVar         DeclKind = "var"
	DeclStdlib      DeclKind = "stdlib"
	DeclClass       DeclKind = "class"
	DeclConstructor DeclKind = "constructor"
	DeclMethod      DeclKind = "method"
	DeclField       DeclKind = "field"
	DeclStaticField DeclKind = "static-field"
	DeclStaticBlock DeclKind = "static-block"
	DeclEnum        DeclKind = "enum"
)

func (k DeclKind) valid() bool {
	switch k {
	case DeclFunction, DeclParameter, DeclConst, DeclLocal, DeclLet, DeclModuleLet, DeclVar, DeclStdlib,
		DeclClass, DeclConstructor, DeclMethod, DeclField, DeclStaticField, DeclStaticBlock, DeclEnum:
		return true
	}
	return false
}

// Node 是函数体或初始化表达式的语法骨架。
//
// Kind 是上游的语法种类名（ReturnStatement、BinaryExpression…）。树里只有
// 语句、表达式和变量声明，类型节点与名字令牌不进树，所以不会出现类型名冒充
// 的引用。调用方按 Kind 判断是否支持，未知的 Kind 一律当作不支持。
type Node struct {
	Kind     string `json:"kind"`
	Start    int    `json:"start"`
	Length   int    `json:"length"`
	Op       string `json:"op,omitempty"`
	Name     string `json:"name,omitempty"`
	Target   int    `json:"target,omitempty"`
	Decl     int    `json:"decl,omitempty"`
	Bits     string `json:"bits,omitempty"`
	TypeOnly bool   `json:"typeOnly,omitempty"`
	// ImportKind 只出现在 ImportDeclaration 骨架节点上：named、default、
	// namespace 或 side-effect。能力检查据此拒绝不在子集内的导入形状。
	ImportKind string `json:"importKind,omitempty"`
	Type       *Type  `json:"type,omitempty"`
	TargetType *Type  `json:"targetType,omitempty"`
	TypeArgs   []Type `json:"typeArgs,omitempty"`
	Children   []Node `json:"children,omitempty"`
}

// Dependency 是一条模块依赖边：目标模块必须先于本模块执行。它只描述初始化
// 顺序，不携带本地绑定。副作用导入（import "./a.ts"）只有依赖边，没有
// Import 记录；具名导入既有绑定，也有依赖边。
type Dependency struct {
	Module   string `json:"module"`
	TypeOnly bool   `json:"typeOnly,omitempty"`
	Start    int    `json:"start"`
	Length   int    `json:"length"`
}

// Import 是一条导入绑定。Module 是解析后的绝对文件名；Imported 是目标
// 模块里的导出名，Local 是本文件里的绑定名。
type Import struct {
	Local     string `json:"local"`
	Imported  string `json:"imported"`
	Module    string `json:"module"`
	TypeOnly  bool   `json:"typeOnly,omitempty"`
	Namespace bool   `json:"namespace,omitempty"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
}

// Export 是一条命名导出或再导出。ID 是模块内声明的 ID；再导出时 FromModule 与
// FromName 指向来源模块与原始导出名；TypeOnly 表示只导出类型。
type Export struct {
	Name       string `json:"name"`
	ID         int    `json:"id,omitempty"`
	FromModule string `json:"fromModule,omitempty"`
	FromName   string `json:"fromName,omitempty"`
	TypeOnly   bool   `json:"typeOnly,omitempty"`
	Namespace  bool   `json:"namespace,omitempty"`
	Start      int    `json:"start"`
	Length     int    `json:"length"`
}

// EnumMember 是确定性 enum 的一个常量或运行时计算成员。
type EnumMember struct {
	Name        string `json:"name"`
	Kind        Kind   `json:"kind"`
	Bits        string `json:"bits,omitempty"`
	StringValue string `json:"stringValue,omitempty"`
	Init        *Node  `json:"init,omitempty"`
	Start       int    `json:"start"`
	Length      int    `json:"length"`
}

// Declaration 是一个声明。ID 在模块内唯一；跨模块身份是 Module 加 ID。
//
// Optional、HasDefault、Rest 与 Pattern 只属于 DeclParameter：Optional 是 `?`，
// HasDefault 表示参数带默认值初始化表达式（挂在 Body 上），Rest 表示尾部
// 剩余参数（...args: T[]），Pattern 表示对象/元组参数解构模式。
// TypePredicate 描述用户类型守卫签名（如 `x is T`、`this is T` 或 `asserts x is T`）。
type TypePredicate struct {
	Kind           string `json:"kind"`
	ParameterName  string `json:"parameterName,omitempty"`
	ParameterIndex int    `json:"parameterIndex,omitempty"`
	Type           *Type  `json:"type,omitempty"`
}

type Declaration struct {
	ID            int            `json:"id"`
	Module        string         `json:"module,omitempty"`
	Exported      bool           `json:"exported,omitempty"`
	Owner         int            `json:"owner,omitempty"`
	Static        bool           `json:"static,omitempty"`
	Async         bool           `json:"async,omitempty"`
	Generator     bool           `json:"generator,omitempty"`
	Abstract      bool           `json:"abstract,omitempty"`
	Accessor      string         `json:"accessor,omitempty"`
	BaseClass     int            `json:"baseClass,omitempty"`
	BaseModule    string         `json:"baseModule,omitempty"`
	BaseName      string         `json:"baseName,omitempty"`
	BaseTypeArgs  []Type         `json:"baseTypeArgs,omitempty"`
	Kind          DeclKind       `json:"kind"`
	Name          string         `json:"name"`
	Start         int            `json:"start"`
	Length        int            `json:"length"`
	TypeParams         []string       `json:"typeParams,omitempty"`
	TypeParamVariances []string       `json:"typeParamVariances,omitempty"`
	Type               *Type          `json:"type,omitempty"`
	Result             *Type          `json:"result,omitempty"`
	TypePredicate      *TypePredicate `json:"typePredicate,omitempty"`
	Parameters         []int          `json:"parameters,omitempty"`
	EnumMembers   []EnumMember   `json:"enumMembers,omitempty"`
	Body          *Node          `json:"body,omitempty"`
	Pattern       *Node          `json:"pattern,omitempty"`
	Mutable       bool           `json:"mutable,omitempty"`
	Optional      bool           `json:"optional,omitempty"`
	HasDefault    bool           `json:"hasDefault,omitempty"`
	Rest          bool           `json:"rest,omitempty"`
	ParamProperty bool           `json:"paramProperty,omitempty"`
}

// Alias 是一个类型别名或接口声明。Kind 是类型空间的归类：number、boolean、
// interface、union、any 或 other。Type 在适配层能给出结构化描述时附带；
// 它只是类型空间的数据，不产生运行时值。
type Alias struct {
	Name               string   `json:"name"`
	Start              int      `json:"start"`
	Length             int      `json:"length"`
	Kind               Kind     `json:"kind"`
	TypeParams         []string `json:"typeParams,omitempty"`
	TypeParamVariances []string `json:"typeParamVariances,omitempty"`
	Type               *Type    `json:"type,omitempty"`
}

// TypeEntry 是类型表中的一条递归类型定义。ID 从 1 开始，由 KindRef 的 Type.Ref 指向。
type TypeEntry struct {
	ID   int  `json:"id"`
	Type Type `json:"type"`
}

// Reference 是一次名称引用。Target 为 0 表示没有解析到本文件内的声明。
type Reference struct {
	Name         string `json:"name"`
	Start        int    `json:"start"`
	Length       int    `json:"length"`
	Target       int    `json:"target"`
	TargetModule string `json:"targetModule,omitempty"`
	TargetName   string `json:"targetName,omitempty"`
}

// Call 是一次调用。Callee 为 0 表示被调用者不在本文件内。
type Call struct {
	Start        int    `json:"start"`
	Length       int    `json:"length"`
	Callee       int    `json:"callee"`
	CalleeModule string `json:"calleeModule,omitempty"`
	CalleeName   string `json:"calleeName,omitempty"`
	HasSpread    bool   `json:"hasSpread,omitempty"`
	Arguments    []Type `json:"arguments"`
	Result       Type   `json:"result"`
}

// Expression 是一个表达式及其类型。
type Expression struct {
	Start  int    `json:"start"`
	Length int    `json:"length"`
	Kind   string `json:"kind"`
	Type   Type   `json:"type"`
}

// Facts 是一次检查的全部事实。
type Facts struct {
	SchemaVersion int           `json:"schemaVersion"`
	Session       string        `json:"session"`
	File          string        `json:"file"`
	Module        *Node         `json:"module,omitempty"`
	ModulePath    string        `json:"modulePath,omitempty"`
	Dependencies  []Dependency  `json:"dependencies,omitempty"`
	Imports       []Import      `json:"imports,omitempty"`
	Exports       []Export      `json:"exports,omitempty"`
	Declarations  []Declaration `json:"declarations"`
	References    []Reference   `json:"references"`
	Calls         []Call        `json:"calls"`
	Expressions   []Expression  `json:"expressions"`
	Aliases       []Alias       `json:"aliases,omitempty"`
	TypeTable     []TypeEntry   `json:"typeTable,omitempty"`

	declIndex         map[int]int
	declIndexLen      int
	aliasIndex        map[string]int
	genericAliasIndex map[string]int
	aliasIndexLen     int
}

// DecodeUnvalidated 仅执行严格 JSON 解码（拒绝未知字段与尾随内容），不触发 Validate。
// 供独立语义层 compiler/sema 在跳过 tsgo 语义检查时优先报告源码级语义诊断。
func DecodeUnvalidated(data []byte) (*Facts, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f Facts
	if err := dec.Decode(&f); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "facts.decode", "事实不是预期的 JSON 结构").WithDetail(err.Error())
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, diagnostic.New(diagnostic.Internal, "facts.trailing", "事实 JSON 文档结束后还有多余内容")
	}
	return &f, nil
}

// Decode 解析适配层输出的事实。未知字段直接拒绝：字段名对不上说明适配层
// 与本包的约定已经漂移，静默忽略会让一半事实悄悄消失。第一份 JSON 之后再读
// 一次，只有 io.EOF 才算完整输入，尾随内容同样拒绝——与 pipeline.Decode 和
// nir.DecodeBytes 一致，协议层既然严格核对字段，就不该忽略文档之后的字节。
func Decode(data []byte) (*Facts, error) {
	f, err := DecodeUnvalidated(data)
	if err != nil {
		return nil, err
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Facts) ensureDeclIndex() {
	if f.declIndex != nil && f.declIndexLen == len(f.Declarations) {
		return
	}
	idx := make(map[int]int, len(f.Declarations))
	for i := range f.Declarations {
		if _, exists := idx[f.Declarations[i].ID]; !exists {
			idx[f.Declarations[i].ID] = i
		}
	}
	f.declIndex = idx
	f.declIndexLen = len(f.Declarations)
}

func (f *Facts) ensureAliasIndex() {
	if f.aliasIndex != nil && f.aliasIndexLen == len(f.Aliases) {
		return
	}
	idx := make(map[string]int, len(f.Aliases))
	genIdx := make(map[string]int)
	for i := range f.Aliases {
		a := &f.Aliases[i]
		if a.Type == nil {
			continue
		}
		if _, exists := idx[a.Name]; !exists {
			idx[a.Name] = i
		}
		if len(a.TypeParams) > 0 {
			if _, exists := genIdx[a.Name]; !exists {
				genIdx[a.Name] = i
			}
		}
	}
	f.aliasIndex = idx
	f.genericAliasIndex = genIdx
	f.aliasIndexLen = len(f.Aliases)
}

// Declaration 按 ID 取声明（懒加载 O(1) 哈希索引，切片变更时自动失效重建）。
func (f *Facts) Declaration(id int) (*Declaration, bool) {
	if f == nil || len(f.Declarations) == 0 {
		return nil, false
	}
	f.ensureDeclIndex()
	if i, ok := f.declIndex[id]; ok && i < len(f.Declarations) && f.Declarations[i].ID == id {
		return &f.Declarations[i], true
	}
	// 兜底：若调用方原地修改了已有声明 ID，刷新一次索引再查。
	f.declIndex = nil
	f.ensureDeclIndex()
	if i, ok := f.declIndex[id]; ok && i < len(f.Declarations) && f.Declarations[i].ID == id {
		return &f.Declarations[i], true
	}
	return nil, false
}

// AliasType 按名查带结构化定义的别名/接口类型（O(1) 懒加载索引）。
func (f *Facts) AliasType(name string) (*Type, bool) {
	if f == nil || name == "" || len(f.Aliases) == 0 {
		return nil, false
	}
	f.ensureAliasIndex()
	if i, ok := f.aliasIndex[name]; ok && i < len(f.Aliases) && f.Aliases[i].Name == name && f.Aliases[i].Type != nil {
		return f.Aliases[i].Type, true
	}
	return nil, false
}

// GenericAlias 按名查带类型参数和结构化定义的泛型别名（O(1) 懒加载索引）。
func (f *Facts) GenericAlias(name string) (*Alias, bool) {
	if f == nil || name == "" || len(f.Aliases) == 0 {
		return nil, false
	}
	f.ensureAliasIndex()
	if i, ok := f.genericAliasIndex[name]; ok && i < len(f.Aliases) && f.Aliases[i].Name == name && len(f.Aliases[i].TypeParams) > 0 && f.Aliases[i].Type != nil {
		return &f.Aliases[i], true
	}
	return nil, false
}

// TypeByRef 按 1-based Ref ID 从类型表中取出递归类型定义。
func (f *Facts) TypeByRef(ref int) (*Type, bool) {
	if f == nil || ref <= 0 {
		return nil, false
	}
	if ref <= len(f.TypeTable) && f.TypeTable[ref-1].ID == ref {
		return &f.TypeTable[ref-1].Type, true
	}
	for i := range f.TypeTable {
		if f.TypeTable[i].ID == ref {
			return &f.TypeTable[i].Type, true
		}
	}
	return nil, false
}

// Combine 把两份事实合并成一份。
//
// 只有来自同一个会话的事实才能合并。不同会话的声明 ID 各自从 1 开始，混在
// 一起会出现「两个 ID 3 指向不同声明」，而且没有任何办法事后分辨。
func Combine(a, b *Facts) (*Facts, error) {
	if a.Session != b.Session {
		return nil, diagnostic.New(diagnostic.Internal, "facts.session-mismatch", "两份事实来自不同会话（%s 与 %s），不能合并", a.Session, b.Session)
	}
	if a.File != b.File {
		return nil, diagnostic.New(diagnostic.Internal, "facts.file-mismatch", "两份事实来自不同文件（%s 与 %s）", a.File, b.File)
	}
	offset := 0
	for _, entry := range a.TypeTable {
		if entry.ID > offset {
			offset = entry.ID
		}
	}
	typeTable := append([]TypeEntry{}, a.TypeTable...)
	for _, entry := range b.TypeTable {
		typeTable = append(typeTable, TypeEntry{
			ID:   entry.ID + offset,
			Type: RemapTypeRefs(entry.Type, offset),
		})
	}
	decls := append([]Declaration{}, a.Declarations...)
	for _, d := range b.Declarations {
		cp := d
		if offset > 0 {
			cp.Type = RemapTypePtrRefs(d.Type, offset)
			cp.Result = RemapTypePtrRefs(d.Result, offset)
			if len(d.BaseTypeArgs) > 0 {
				cp.BaseTypeArgs = make([]Type, len(d.BaseTypeArgs))
				for i := range d.BaseTypeArgs {
					cp.BaseTypeArgs[i] = RemapTypeRefs(d.BaseTypeArgs[i], offset)
				}
			}
			if d.TypePredicate != nil {
				tp := *d.TypePredicate
				tp.Type = RemapTypePtrRefs(d.TypePredicate.Type, offset)
				cp.TypePredicate = &tp
			}
			cp.Body = remapNodeTypeRefs(d.Body, offset)
			cp.Pattern = remapNodeTypeRefs(d.Pattern, offset)
		}
		decls = append(decls, cp)
	}
	calls := append([]Call{}, a.Calls...)
	for _, c := range b.Calls {
		cp := c
		if offset > 0 {
			cp.Result = RemapTypeRefs(c.Result, offset)
			if len(c.Arguments) > 0 {
				cp.Arguments = make([]Type, len(c.Arguments))
				for i := range c.Arguments {
					cp.Arguments[i] = RemapTypeRefs(c.Arguments[i], offset)
				}
			}
		}
		calls = append(calls, cp)
	}
	exprs := append([]Expression{}, a.Expressions...)
	for _, e := range b.Expressions {
		cp := e
		if offset > 0 {
			cp.Type = RemapTypeRefs(e.Type, offset)
		}
		exprs = append(exprs, cp)
	}
	aliases := append([]Alias{}, a.Aliases...)
	for _, al := range b.Aliases {
		cp := al
		if offset > 0 {
			cp.Type = RemapTypePtrRefs(al.Type, offset)
		}
		aliases = append(aliases, cp)
	}
	merged := &Facts{
		SchemaVersion: a.SchemaVersion,
		Session:       a.Session,
		File:          a.File,
		ModulePath:    a.ModulePath,
		Dependencies:  append(append([]Dependency{}, a.Dependencies...), b.Dependencies...),
		Imports:       append(append([]Import{}, a.Imports...), b.Imports...),
		Exports:       append(append([]Export{}, a.Exports...), b.Exports...),
		Declarations:  decls,
		References:    append(append([]Reference{}, a.References...), b.References...),
		Calls:         calls,
		Expressions:   exprs,
		Aliases:       aliases,
		TypeTable:     typeTable,
	}
	if err := merged.Validate(); err != nil {
		return nil, err
	}
	return merged, nil
}

func remapNodeTypeRefs(n *Node, offset int) *Node {
	if n == nil || offset == 0 {
		return n
	}
	out := *n
	out.Type = RemapTypePtrRefs(n.Type, offset)
	out.TargetType = RemapTypePtrRefs(n.TargetType, offset)
	if len(n.TypeArgs) > 0 {
		out.TypeArgs = make([]Type, len(n.TypeArgs))
		for i := range n.TypeArgs {
			out.TypeArgs[i] = RemapTypeRefs(n.TypeArgs[i], offset)
		}
	}
	if len(n.Children) > 0 {
		out.Children = make([]Node, len(n.Children))
		for i := range n.Children {
			out.Children[i] = *remapNodeTypeRefs(&n.Children[i], offset)
		}
	}
	return &out
}

// ParseForParts 解析 ForStatement 的子节点为 (init, cond, update, body)。
// 当 n.Op 为 "for:icu"（i/c/u 为 '0' 或 '1'）时按位掩码精确解包；
// 兼容旧格式或手写单测中 Op == "" 的 1/3/4 子节点布局。
func ParseForParts(n *Node) (init, cond, update, body *Node, ok bool) {
	if n == nil || n.Kind != "ForStatement" || len(n.Children) == 0 {
		return nil, nil, nil, nil, false
	}
	if len(n.Op) == 7 && n.Op[:4] == "for:" {
		hasInit := n.Op[4] == '1'
		hasCond := n.Op[5] == '1'
		hasUpdate := n.Op[6] == '1'
		want := 1
		if hasInit {
			want++
		}
		if hasCond {
			want++
		}
		if hasUpdate {
			want++
		}
		if len(n.Children) != want {
			return nil, nil, nil, nil, false
		}
		idx := 0
		if hasInit {
			init = &n.Children[idx]
			idx++
		}
		if hasCond {
			cond = &n.Children[idx]
			idx++
		}
		if hasUpdate {
			update = &n.Children[idx]
			idx++
		}
		body = &n.Children[idx]
		return init, cond, update, body, true
	}
	switch len(n.Children) {
	case 1:
		return nil, nil, nil, &n.Children[0], true
	case 3:
		return &n.Children[0], &n.Children[1], nil, &n.Children[2], true
	case 4:
		return &n.Children[0], &n.Children[1], &n.Children[2], &n.Children[3], true
	default:
		return nil, nil, nil, nil, false
	}
}
