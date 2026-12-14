// 本文件属于 tyneladapter 包，和 adapter.go 一起被复制进上游源码树。
//
// 它把检查器里的信息摊平成普通数据：声明、引用、调用和表达式类型。上游的
// AST、Symbol、Type 指针一个都不出去——调用方拿到的只有 ID、名字、位置和
// 类型摘要，所以会话关掉之后这些数据仍然可读。
package tyneladapter

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/microsoft/typescript-go/internal/ast"
	"github.com/microsoft/typescript-go/internal/checker"
	"github.com/microsoft/typescript-go/internal/compiler"
	"github.com/microsoft/typescript-go/internal/jsnum"
	"github.com/microsoft/typescript-go/internal/scanner"
)

// factType 是类型摘要。只记结构和类别，不记人类可读的类型字符串：调用方需要
// 判断「是不是 number」，或者读取对象属性、数组元素和函数签名，而不是把
// "number | undefined" 拿去解析。
type factType struct {
	Kind          string         `json:"kind"`
	Name          string         `json:"name,omitempty"`
	Literal       string         `json:"literal,omitempty"`
	HasLiteral    bool           `json:"hasLiteral,omitempty"`
	LiteralValues []string       `json:"literalValues,omitempty"`
	Ref           int            `json:"ref,omitempty"`
	Constraint    *factType      `json:"constraint,omitempty"`
	TypeArgs      []factType     `json:"typeArgs,omitempty"`
	Members       []factType     `json:"members,omitempty"`
	Key           *factType      `json:"key,omitempty"`
	Element       *factType      `json:"element,omitempty"`
	Elements      []factType     `json:"elements,omitempty"`
	Properties    []factProperty `json:"properties,omitempty"`
	Methods       []factProperty `json:"methods,omitempty"`
	Params        []factField    `json:"params,omitempty"`
	Result        *factType      `json:"result,omitempty"`
	CheckType     *factType      `json:"checkType,omitempty"`
	ExtendsType   *factType      `json:"extendsType,omitempty"`
	TrueType      *factType      `json:"trueType,omitempty"`
	FalseType     *factType      `json:"falseType,omitempty"`
	TypeParam     string         `json:"typeParam,omitempty"`
	NameType      *factType      `json:"nameType,omitempty"`
	ReadonlyMod   string         `json:"readonlyMod,omitempty"`
	OptionalMod   string         `json:"optionalMod,omitempty"`
	TemplateTexts       []string        `json:"templateTexts,omitempty"`
	TemplateTypes       []factType      `json:"templateTypes,omitempty"`
	ConstructSignatures []factSignature `json:"constructSignatures,omitempty"`
	CallSignatures      []factSignature `json:"callSignatures,omitempty"`
}

// factSignature 描述构造签名（new (...) => T / abstract new）或调用签名。
type factSignature struct {
	Abstract   bool        `json:"abstract,omitempty"`
	TypeParams []string    `json:"typeParams,omitempty"`
	Params     []factField `json:"params,omitempty"`
	Result     *factType   `json:"result,omitempty"`
}

type factTypeEntry struct {
	ID   int      `json:"id"`
	Type factType `json:"type"`
}

// factProperty 是对象类型的一个属性。
type factProperty struct {
	Name     string   `json:"name"`
	Optional bool     `json:"optional,omitempty"`
	Readonly bool     `json:"readonly,omitempty"`
	Type     factType `json:"type"`
}

// factField 是函数类型的一个参数。
type factField struct {
	Name       string   `json:"name,omitempty"`
	Optional   bool     `json:"optional,omitempty"`
	HasDefault bool     `json:"hasDefault,omitempty"`
	Rest       bool     `json:"rest,omitempty"`
	Type       factType `json:"type"`
}

type factDependency struct {
	Module   string `json:"module"`
	TypeOnly bool   `json:"typeOnly,omitempty"`
	Start    int    `json:"start"`
	Length   int    `json:"length"`
}

type factImport struct {
	Local     string `json:"local"`
	Imported  string `json:"imported"`
	Module    string `json:"module"`
	TypeOnly  bool   `json:"typeOnly,omitempty"`
	Namespace bool   `json:"namespace,omitempty"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
}

type factExport struct {
	Name       string `json:"name"`
	ID         int    `json:"id,omitempty"`
	FromModule string `json:"fromModule,omitempty"`
	FromName   string `json:"fromName,omitempty"`
	TypeOnly   bool   `json:"typeOnly,omitempty"`
	Namespace  bool   `json:"namespace,omitempty"`
	Start      int    `json:"start"`
	Length     int    `json:"length"`
}

type factEnumMember struct {
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Bits        string    `json:"bits,omitempty"`
	StringValue string    `json:"stringValue,omitempty"`
	Init        *factNode `json:"init,omitempty"`
	Start       int       `json:"start"`
	Length      int       `json:"length"`
}

type factTypePredicate struct {
	Kind           string    `json:"kind"`
	ParameterName  string    `json:"parameterName,omitempty"`
	ParameterIndex int       `json:"parameterIndex,omitempty"`
	Type           *factType `json:"type,omitempty"`
}

type factDeclaration struct {
	ID            int                `json:"id"`
	Module        string             `json:"module,omitempty"`
	Exported      bool               `json:"exported,omitempty"`
	Owner         int                `json:"owner,omitempty"`
	Static        bool               `json:"static,omitempty"`
	Async         bool               `json:"async,omitempty"`
	Generator     bool               `json:"generator,omitempty"`
	Abstract      bool               `json:"abstract,omitempty"`
	Accessor      string             `json:"accessor,omitempty"`
	BaseClass     int                `json:"baseClass,omitempty"`
	BaseModule    string             `json:"baseModule,omitempty"`
	BaseName      string             `json:"baseName,omitempty"`
	BaseTypeArgs  []factType         `json:"baseTypeArgs,omitempty"`
	Kind          string             `json:"kind"`
	Name          string             `json:"name"`
	Start         int                `json:"start"`
	Length        int                `json:"length"`
	TypeParams         []string           `json:"typeParams,omitempty"`
	TypeParamVariances []string           `json:"typeParamVariances,omitempty"`
	Type               *factType          `json:"type,omitempty"`
	Result             *factType          `json:"result,omitempty"`
	TypePredicate      *factTypePredicate `json:"typePredicate,omitempty"`
	Parameters         []int              `json:"parameters,omitempty"`
	EnumMembers   []factEnumMember   `json:"enumMembers,omitempty"`
	Body          *factNode          `json:"body,omitempty"`
	Pattern       *factNode          `json:"pattern,omitempty"`
	Mutable       bool               `json:"mutable,omitempty"`
	Optional      bool               `json:"optional,omitempty"`
	HasDefault    bool               `json:"hasDefault,omitempty"`
	Rest          bool               `json:"rest,omitempty"`
	ParamProperty bool               `json:"paramProperty,omitempty"`
}

// factNode 是函数体或初始化表达式的语法骨架。
//
// Kind 用上游的语法种类名（ReturnStatement、BinaryExpression…），调用方按
// 名字判断支持与否。只保留语句、表达式和变量声明这三类结构，类型节点、
// 修饰符、名字令牌都不进树——它们不参与能力判断。
type factNode struct {
	Kind       string     `json:"kind"`
	Start      int        `json:"start"`
	Length     int        `json:"length"`
	Op         string     `json:"op,omitempty"`
	Name       string     `json:"name,omitempty"`
	Target     int        `json:"target,omitempty"`
	Decl       int        `json:"decl,omitempty"`
	Bits       string     `json:"bits,omitempty"`
	TypeOnly   bool       `json:"typeOnly,omitempty"`
	ImportKind string     `json:"importKind,omitempty"`
	Type       *factType  `json:"type,omitempty"`
	TargetType *factType  `json:"targetType,omitempty"`
	TypeArgs   []factType `json:"typeArgs,omitempty"`
	Children   []factNode `json:"children,omitempty"`
}

type factReference struct {
	Name         string `json:"name"`
	Start        int    `json:"start"`
	Length       int    `json:"length"`
	Target       int    `json:"target"`
	TargetModule string `json:"targetModule,omitempty"`
	TargetName   string `json:"targetName,omitempty"`
}

type factCall struct {
	Start        int        `json:"start"`
	Length       int        `json:"length"`
	Callee       int        `json:"callee"`
	CalleeModule string     `json:"calleeModule,omitempty"`
	CalleeName   string     `json:"calleeName,omitempty"`
	HasSpread    bool       `json:"hasSpread,omitempty"`
	Arguments    []factType `json:"arguments"`
	Result       factType   `json:"result"`
}

type factAlias struct {
	Name               string    `json:"name"`
	Start              int       `json:"start"`
	Length             int       `json:"length"`
	Kind               string    `json:"kind"`
	TypeParams         []string  `json:"typeParams,omitempty"`
	TypeParamVariances []string  `json:"typeParamVariances,omitempty"`
	Type               *factType `json:"type,omitempty"`
}

type factExpression struct {
	Start  int      `json:"start"`
	Length int      `json:"length"`
	Kind   string   `json:"kind"`
	Type   factType `json:"type"`
}

type factsPayload struct {
	SchemaVersion int               `json:"schemaVersion"`
	Session       string            `json:"session"`
	File          string            `json:"file"`
	ModulePath    string            `json:"modulePath,omitempty"`
	Module        *factNode         `json:"module,omitempty"`
	Dependencies  []factDependency  `json:"dependencies,omitempty"`
	Imports       []factImport      `json:"imports,omitempty"`
	Exports       []factExport      `json:"exports,omitempty"`
	Declarations  []factDeclaration `json:"declarations"`
	References    []factReference   `json:"references"`
	Calls         []factCall        `json:"calls"`
	Expressions   []factExpression  `json:"expressions"`
	Aliases       []factAlias       `json:"aliases,omitempty"`
	TypeTable     []factTypeEntry   `json:"typeTable,omitempty"`
}

// Facts 把这次检查的事实导出为 JSON。
//
// 事实覆盖顶层函数与 const，以及函数体内的局部 const：函数签名、参数、
// 每个声明的身份与类型，函数体与初始化表达式里的名称引用、调用目标和表达式
// 类型。局部 const 用 kind=local 记录，作用域由降低阶段按语句块重建。
func (s *Session) Facts() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	ctx := context.Background()
	chk, release := s.program.GetTypeCheckerForFile(ctx, s.file)
	defer release()

	b := &factBuilder{
		file:               s.file,
		program:            s.program,
		checker:            chk,
		stdlibByFile:       s.stdlibByFile,
		ids:                make(map[*ast.Symbol]int),
		declByNode:         make(map[*ast.Node]int),
		classIDByNode:      make(map[*ast.Node]int),
		classExprDeclared:  make(map[*ast.Node]bool),
		declNameNodes:      make(map[*ast.Node]bool),
		namespaceDecls:     make(map[int]bool),
		exportedNamespaces: make(map[string]int),
		typeTableByPtr:     make(map[*checker.Type]int),
		payload: factsPayload{
			SchemaVersion: 1,
			Session:       s.id,
			File:          s.file.FileName(),
			ModulePath:    s.file.FileName(),
		},
	}
	b.collect(s.file)
	if b.err != nil {
		return nil, b.err
	}
	return json.MarshalIndent(b.payload, "", "  ")
}

type factBuilder struct {
	err                error
	file               *ast.SourceFile
	program            *compiler.Program
	checker            *checker.Checker
	stdlibByFile       map[string]string
	ids                map[*ast.Symbol]int
	declByNode         map[*ast.Node]int
	classIDByNode      map[*ast.Node]int
	classExprDeclared  map[*ast.Node]bool
	declNameNodes      map[*ast.Node]bool
	namespaceDecls     map[int]bool
	exportedNamespaces map[string]int
	nextID             int
	typeTableByPtr     map[*checker.Type]int
	payload            factsPayload
}

// privateMemberName 将类内 ES 私有成员 #name 编码为按声明类 ID 词法隔离的规范名。
func privateMemberName(ownerClassID int, raw string) string {
	if idx := strings.LastIndexByte(raw, '#'); idx >= 0 {
		raw = raw[idx+1:]
	}
	return fmt.Sprintf("$priv$%d$%s", ownerClassID, raw)
}

func (b *factBuilder) classIDOfNode(clsNode *ast.Node) int {
	if clsNode == nil {
		return 0
	}
	if id := b.classIDByNode[clsNode]; id != 0 {
		return id
	}
	if name := clsNode.Name(); name != nil {
		if sym := b.checker.GetSymbolAtLocation(name); sym != nil {
			id := b.declare(sym)
			b.classIDByNode[clsNode] = id
			return id
		}
	}
	if sym := b.checker.GetSymbolAtLocation(clsNode); sym != nil {
		id := b.declare(sym)
		b.classIDByNode[clsNode] = id
		return id
	}
	if ast.IsClassExpression(clsNode) {
		b.nextID++
		id := b.nextID
		b.classIDByNode[clsNode] = id
		return id
	}
	return 0
}

// privateOwnerClassID 若符号对应 ES 类私有成员（#field/#method/get #x/set #x），
// 返回其声明类 ID 与原始私有标识符文本。
func (b *factBuilder) privateOwnerClassID(sym *ast.Symbol) (int, string, bool) {
	if sym == nil {
		return 0, "", false
	}
	checkDecl := func(d *ast.Node) (int, string, bool) {
		if d == nil {
			return 0, "", false
		}
		name := d.Name()
		if name == nil || name.Kind != ast.KindPrivateIdentifier {
			return 0, "", false
		}
		for p := d.Parent; p != nil; p = p.Parent {
			if ast.IsClassLike(p) {
				return b.classIDOfNode(p), name.Text(), true
			}
		}
		return 0, name.Text(), true
	}
	if id, raw, ok := checkDecl(sym.ValueDeclaration); ok {
		return id, raw, true
	}
	for _, d := range sym.Declarations {
		if id, raw, ok := checkDecl(d); ok {
			return id, raw, true
		}
	}
	return 0, "", false
}

func (b *factBuilder) allocTypeID() int {
	id := len(b.payload.TypeTable) + 1
	b.payload.TypeTable = append(b.payload.TypeTable, factTypeEntry{ID: id})
	return id
}

func (b *factBuilder) setTypeEntry(id int, typ factType) {
	if id >= 1 && id <= len(b.payload.TypeTable) {
		b.payload.TypeTable[id-1] = factTypeEntry{ID: id, Type: typ}
	}
}

func (b *factBuilder) underlyingKind(typ factType) string {
	if typ.Kind == "ref" && typ.Ref >= 1 && typ.Ref <= len(b.payload.TypeTable) {
		return b.payload.TypeTable[typ.Ref-1].Type.Kind
	}
	return typ.Kind
}

func (b *factBuilder) normalizeModule(fileName string) string {
	if spec, ok := b.stdlibByFile[fileName]; ok {
		return spec
	}
	return fileName
}

// startOf 返回节点第一个有效记号的位置，跳过前导空白与注释。
//
// 上游的 Node.Pos() 是「完整起点」，包含节点之前的空白和注释。把它直接当成
// 源码位置，报错会指到上一行末尾的换行符，函数声明也会把头顶的注释算进自己
// 的范围。位置要回答「哪个字符」，所以用记号的起点。
func (b *factBuilder) startOf(node *ast.Node) int {
	return scanner.GetTokenPosOfNode(node, b.file, false)
}

// declare 给本文件里的声明分配 ID。同一个符号在多次引用中拿到同一个 ID，
// 不同声明拿到不同 ID——两个函数里各有一个 a，它们是两个符号，也就是两个 ID。
func (b *factBuilder) declare(sym *ast.Symbol) int {
	if sym == nil {
		return 0
	}
	if id, ok := b.ids[sym]; ok {
		return id
	}
	b.nextID++
	b.ids[sym] = b.nextID
	return b.nextID
}

// lookup 只查已经声明过的符号。库里的 Math、console 也能解析到符号，但它们
// 不是本文件里的声明，不能因此拿到一个没有对应声明的 ID——那会让事实校验
// 报「引用指向不存在的声明」。
func (b *factBuilder) lookup(sym *ast.Symbol) int {
	if sym == nil {
		return 0
	}
	if id := b.ids[sym]; id != 0 {
		return id
	}
	if sym.ValueDeclaration != nil {
		if id := b.declByNode[sym.ValueDeclaration]; id != 0 {
			return id
		}
	}
	for _, d := range sym.Declarations {
		if id := b.declByNode[d]; id != 0 {
			return id
		}
	}
	return 0
}

// deferredNode 是模块级语句在 Children 里的占位。
type deferredNode struct {
	index       int
	node        *ast.Node
	wrapVarStmt bool
}

// pending 记录一个已经登记、但函数体还没处理的声明。
type pending struct {
	index   int
	node    *ast.Node
	isFunc  bool
	isProp  bool
	isClass bool
	isExpr  bool
}

// hasFunctionImplementation 报告同名函数符号是否在同一文件内具有实现体。
func (b *factBuilder) hasFunctionImplementation(node *ast.Node) bool {
	if node == nil || node.Name() == nil {
		return false
	}
	sym := b.checker.GetSymbolAtLocation(node.Name())
	if sym == nil {
		return false
	}
	for _, d := range sym.Declarations {
		if ast.IsFunctionDeclaration(d) && d.Body() != nil {
			return true
		}
	}
	return false
}

// hasMethodImplementation 报告同名类方法符号是否具有实现体。
func (b *factBuilder) hasMethodImplementation(nameNode *ast.Node) bool {
	if nameNode == nil {
		return false
	}
	sym := b.checker.GetSymbolAtLocation(nameNode)
	if sym == nil {
		return false
	}
	for _, d := range sym.Declarations {
		if ast.IsMethodDeclaration(d) && d.Body() != nil {
			return true
		}
	}
	return false
}

// collect 分两趟：先登记所有顶层声明，再遍历函数体与初始化表达式。
//
// 顺序不能反过来。函数声明会提升，调用可以出现在声明之前；如果边登记边遍历，
// 前面那次调用查不到后面的函数，callee 就成了 0。
func markDeepReadonly(t *factType) {
	if t == nil {
		return
	}
	if t.Kind == "array" || t.Kind == "tuple" {
		t.ReadonlyMod = "readonly"
	}
	for i := range t.Properties {
		t.Properties[i].Readonly = true
		markDeepReadonly(&t.Properties[i].Type)
	}
	if t.Element != nil {
		markDeepReadonly(t.Element)
	}
	for i := range t.Elements {
		markDeepReadonly(&t.Elements[i])
	}
	for i := range t.Members {
		markDeepReadonly(&t.Members[i])
	}
}

func factTypeContainsAny(t *factType) bool {
	if t == nil {
		return false
	}
	if t.Kind == "any" {
		return true
	}
	if t.Element != nil && factTypeContainsAny(t.Element) {
		return true
	}
	for i := range t.Elements {
		if factTypeContainsAny(&t.Elements[i]) {
			return true
		}
	}
	for i := range t.Members {
		if factTypeContainsAny(&t.Members[i]) {
			return true
		}
	}
	for i := range t.Properties {
		if factTypeContainsAny(&t.Properties[i].Type) {
			return true
		}
	}
	return false
}

func (b *factBuilder) collect(file *ast.SourceFile) {
	var queue []pending
	var deferred []deferredNode
	module := &factNode{Kind: "Block", Start: 0, Length: len(file.Text())}
	if strings.HasSuffix(strings.ToLower(file.FileName()), ".json") {
		if file.Statements != nil && len(file.Statements.Nodes) == 1 && ast.IsExpressionStatement(file.Statements.Nodes[0]) {
			rootExpr := file.Statements.Nodes[0].AsExpressionStatement().Expression
			rootType := b.typeOf(b.checker.GetTypeAtLocation(rootExpr))
			markDeepReadonly(&rootType)
			b.nextID++
			defaultID := b.nextID
			bodyExpr := b.bodyNode(rootExpr)
			start := b.startOf(rootExpr)
			length := rootExpr.End() - start
			b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
				ID:       defaultID,
				Module:   file.FileName(),
				Exported: true,
				Kind:     "const",
				Name:     "default",
				Type:     &rootType,
				Body:     bodyExpr,
				Start:    start,
				Length:   length,
			})
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:   "default",
				ID:     defaultID,
				Start:  start,
				Length: length,
			})
			module.Children = append(module.Children, factNode{
				Kind:   "Const",
				Start:  start,
				Length: length,
				Decl:   defaultID,
			})
		}
		b.payload.Module = module
		return
	}
	for _, stmt := range file.Statements.Nodes {
		switch {
		case ast.IsFunctionDeclaration(stmt):
			// 同文件内的非 ambient 函数重载签名不单独生成 DeclFunction，由实现体承载唯一 NIR 函数。
			if stmt.Body() == nil && !ast.HasSyntacticModifier(stmt, ast.ModifierFlagsAmbient) && b.hasFunctionImplementation(stmt) {
				continue
			}
			isDefault := ast.HasSyntacticModifier(stmt, ast.ModifierFlagsDefault)
			exported := ast.HasSyntacticModifier(stmt, ast.ModifierFlagsExport)
			if stmt.Name() == nil && !isDefault {
				index := len(module.Children)
				module.Children = append(module.Children, factNode{})
				deferred = append(deferred, deferredNode{index: index, node: stmt})
				continue
			}
			queue = append(queue, b.declareFunction(stmt, exported, isDefault))
		case ast.IsClassDeclaration(stmt):
			isDefault := ast.HasSyntacticModifier(stmt, ast.ModifierFlagsDefault)
			exported := ast.HasSyntacticModifier(stmt, ast.ModifierFlagsExport)
			if stmt.Name() == nil && !isDefault {
				index := len(module.Children)
				module.Children = append(module.Children, factNode{})
				deferred = append(deferred, deferredNode{index: index, node: stmt})
				continue
			}
			clsIdx, items := b.declareClass(stmt, exported, isDefault)
			queue = append(queue, items...)
			module.Children = append(module.Children, factNode{
				Kind:   "ClassDeclaration",
				Start:  b.startOf(stmt),
				Length: stmt.End() - b.startOf(stmt),
				Decl:   b.payload.Declarations[clsIdx].ID,
			})
		case ast.IsEnumDeclaration(stmt):
			enumID := b.declareEnum(stmt, ast.HasSyntacticModifier(stmt, ast.ModifierFlagsExport))
			module.Children = append(module.Children, factNode{
				Kind:   "EnumDeclaration",
				Start:  b.startOf(stmt),
				Length: stmt.End() - b.startOf(stmt),
				Decl:   enumID,
			})
		case ast.IsVariableStatement(stmt):
			list := stmt.AsVariableStatement().DeclarationList.AsVariableDeclarationList()
			vk := varListKind(list.Flags)
			if vk == "using" || vk == "await-using" {
				module.Children = append(module.Children, factNode{
					Kind:   "VariableStatement",
					Op:     vk,
					Start:  b.startOf(stmt),
					Length: stmt.End() - b.startOf(stmt),
				})
				continue
			}
			constDecl := vk == "const"
			exported := ast.HasSyntacticModifier(stmt, ast.ModifierFlagsExport)
			for _, decl := range list.Declarations.Nodes {
				if name := decl.AsVariableDeclaration().Name(); name != nil && ast.IsBindingPattern(name) {
					kind := "const"
					mutable := false
					switch {
					case ast.IsVarLet(decl):
						kind = "module-let"
						mutable = true
					case !ast.IsVarConst(decl):
						kind = "var"
						mutable = true
					}
					declIDs, _ := b.declareTopLevelPatternBindings(name, kind, mutable, exported, "")
					if constDecl {
						index := len(module.Children)
						module.Children = append(module.Children, factNode{})
						deferred = append(deferred, deferredNode{index: index, node: decl, wrapVarStmt: true})
					} else {
						firstID := 0
						if len(declIDs) > 0 {
							firstID = declIDs[0]
						}
						module.Children = append(module.Children, factNode{
							Kind:   "VariableStatement",
							Start:  b.startOf(stmt),
							Length: stmt.End() - b.startOf(stmt),
							Decl:   firstID,
						})
					}
					continue
				}
				item := b.declareVariable(decl, exported)
				queue = append(queue, item)
				if constDecl {
					// 顶层 const 在模块体里占一个位置，降低阶段按顺序求值。
					module.Children = append(module.Children, factNode{
						Kind:   "Const",
						Start:  b.startOf(decl),
						Length: decl.End() - b.startOf(decl),
						Decl:   b.payload.Declarations[item.index].ID,
					})
				} else {
					// let/var 不在子集内，保留原种类让能力检查拒绝。
					module.Children = append(module.Children, factNode{
						Kind:   "VariableStatement",
						Start:  b.startOf(stmt),
						Length: stmt.End() - b.startOf(stmt),
						Decl:   b.payload.Declarations[item.index].ID,
					})
				}
			}
		case ast.IsImportDeclaration(stmt):
			b.declareImport(stmt)
			if node := b.bodyNode(stmt); node != nil {
				module.Children = append(module.Children, *node)
			}
		case ast.IsExportDeclaration(stmt):
			index := len(module.Children)
			ed := stmt.AsExportDeclaration()
			op := "named"
			if ed.ExportClause == nil {
				op = "star"
			} else if ed.ExportClause.Kind == ast.KindNamespaceExport {
				op = "namespace"
			}
			expSpec := ""
			if ed.ModuleSpecifier != nil && ast.IsStringLiteralLike(ed.ModuleSpecifier) {
				expSpec = ed.ModuleSpecifier.Text()
			}
			expNode := factNode{
				Kind:     "ExportDeclaration",
				Name:     expSpec,
				Start:    b.startOf(stmt),
				Length:   stmt.End() - b.startOf(stmt),
				Op:       op,
				TypeOnly: exportIsTypeOnly(ed),
			}
			if ed.Attributes != nil {
				expNode.Children = append(expNode.Children, b.buildImportAttributesNode(ed.Attributes))
			}
			module.Children = append(module.Children, expNode)
			deferred = append(deferred, deferredNode{index: index, node: stmt})
		case ast.IsExportAssignment(stmt):
			index := len(module.Children)
			module.Children = append(module.Children, factNode{})
			deferred = append(deferred, deferredNode{index: index, node: stmt})
		case ast.IsTypeAliasDeclaration(stmt), ast.IsInterfaceDeclaration(stmt):
			b.declareAlias(stmt)
			module.Children = append(module.Children, factNode{
				Kind:   kindName(stmt.Kind),
				Start:  b.startOf(stmt),
				Length: stmt.End() - b.startOf(stmt),
			})
		case ast.IsModuleDeclaration(stmt):
			b.collectModuleDeclaration(stmt, nil, ast.HasSyntacticModifier(stmt, ast.ModifierFlagsExport), module, &queue, &deferred)
		default:
			// 模块级表达式要等所有声明登记完再转：它可能调用后面才声明的函数。
			// 先占位，保持源码顺序。
			index := len(module.Children)
			module.Children = append(module.Children, factNode{})
			deferred = append(deferred, deferredNode{index: index, node: stmt})
		}
	}
	for _, item := range deferred {
		if item.wrapVarStmt {
			decl := item.node.AsVariableDeclaration()
			if decl.Initializer != nil {
				b.declareLocals(decl.Initializer)
			}
			b.declarePatternDefaultLocals(decl.Name())
			if vdNode := b.bodyNode(item.node); vdNode != nil {
				start := b.startOf(item.node)
				length := item.node.End() - start
				module.Children[item.index] = factNode{
					Kind:   "VariableStatement",
					Start:  start,
					Length: length,
					Children: []factNode{{
						Kind:     "VariableDeclarationList",
						Start:    start,
						Length:   length,
						Children: []factNode{*vdNode},
					}},
				}
			}
			b.walk(item.node)
			continue
		}
		if ast.IsExportDeclaration(item.node) {
			b.declareExport(item.node)
			continue
		}
		if ast.IsExportAssignment(item.node) {
			b.declareExportAssignment(item.node, module, item.index, &queue)
			continue
		}
		b.declareLocals(item.node)
		if node := b.bodyNode(item.node); node != nil {
			module.Children[item.index] = *node
		}
		b.walk(item.node)
	}
	b.payload.Module = module
	for _, item := range queue {
		switch {
		case item.isClass:
			b.fillClass(item)
		case item.isFunc:
			b.fillFunction(item)
		case item.isProp:
			b.fillProperty(item)
		case item.isExpr:
			b.fillExprConst(item)
		default:
			b.fillVariable(item)
		}
	}
}

// isTypeOnlyModuleBody 报告 namespace / declare module 体是否仅包含类型声明（interface/type/空块/纯类型子命名空间）。
func isTypeOnlyModuleBody(body *ast.Node) bool {
	if body == nil {
		return true
	}
	if ast.IsModuleDeclaration(body) {
		return isTypeOnlyModuleBody(body.AsModuleDeclaration().Body)
	}
	if body.Kind != ast.KindModuleBlock {
		return false
	}
	block := body.AsModuleBlock()
	if block.Statements == nil {
		return true
	}
	for _, s := range block.Statements.Nodes {
		switch {
		case ast.IsTypeAliasDeclaration(s), ast.IsInterfaceDeclaration(s):
			continue
		case ast.IsModuleDeclaration(s):
			if !isTypeOnlyModuleBody(s.AsModuleDeclaration().Body) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// namespacePrefixForNode 若声明节点位于 TypeScript namespace 块内，返回其合成前缀 "$ns$A$B$"。
func namespacePrefixForNode(decl *ast.Node) string {
	if decl == nil {
		return ""
	}
	var parts []string
	for p := decl.Parent; p != nil; p = p.Parent {
		if ast.IsModuleDeclaration(p) {
			md := p.AsModuleDeclaration()
			name := md.Name()
			if name == nil || name.Kind != ast.KindIdentifier || md.Keyword == ast.KindGlobalKeyword {
				return ""
			}
			parts = append(parts, name.Text())
		}
	}
	if len(parts) == 0 {
		return ""
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return "$ns$" + strings.Join(parts, "$") + "$"
}

// collectModuleDeclaration 收集 TypeScript namespace、嵌套 namespace A.B 与 declare module 类型增强。
// 返回该命名空间子树内是否包含至少一个可导出运行时值成员。
func (b *factBuilder) collectModuleDeclaration(stmt *ast.Node, prefix []string, exported bool, module *factNode, queue *[]pending, deferred *[]deferredNode) bool {
	md := stmt.AsModuleDeclaration()
	start := b.startOf(stmt)
	length := stmt.End() - start
	isDTS := strings.HasSuffix(b.file.FileName(), ".d.ts")
	nameNode := md.Name()

	// 1. 模块增强 declare module "./mod.ts" { ... } / declare global { ... }
	if nameNode == nil || nameNode.Kind == ast.KindStringLiteral || md.Keyword == ast.KindGlobalKeyword {
		if isDTS || isTypeOnlyModuleBody(md.Body) {
			module.Children = append(module.Children, factNode{
				Kind:   "ModuleDeclaration",
				Op:     "type-only",
				Start:  start,
				Length: length,
			})
			return false
		}
		module.Children = append(module.Children, factNode{
			Kind:   "ModuleDeclaration",
			Op:     "augmentation-value",
			Start:  start,
			Length: length,
		})
		return false
	}

	// 2. ambient declare namespace Foo { ... }
	if ast.HasSyntacticModifier(stmt, ast.ModifierFlagsAmbient) {
		if isDTS || isTypeOnlyModuleBody(md.Body) {
			module.Children = append(module.Children, factNode{
				Kind:   "ModuleDeclaration",
				Op:     "type-only",
				Start:  start,
				Length: length,
			})
			return false
		}
		module.Children = append(module.Children, factNode{
			Kind:   "ModuleDeclaration",
			Op:     "ambient-value",
			Start:  start,
			Length: length,
		})
		return false
	}

	nsName := nameNode.Text()
	path := append(append([]string(nil), prefix...), nsName)
	nsPrefix := "$ns$" + strings.Join(path, "$") + "$"
	hasValue := false

	if md.Body != nil && ast.IsModuleDeclaration(md.Body) {
		// 点号嵌套写法：namespace A.B { ... }
		if b.collectModuleDeclaration(md.Body, path, exported, module, queue, deferred) {
			hasValue = true
		}
	} else if md.Body != nil && md.Body.Kind == ast.KindModuleBlock {
		block := md.Body.AsModuleBlock()
		if block.Statements != nil {
			for _, s := range block.Statements.Nodes {
				memberExported := exported && ast.HasSyntacticModifier(s, ast.ModifierFlagsExport)
				switch {
				case ast.IsFunctionDeclaration(s):
					if s.Body() == nil && !ast.HasSyntacticModifier(s, ast.ModifierFlagsAmbient) && b.hasFunctionImplementation(s) {
						continue
					}
					if s.Name() == nil {
						index := len(module.Children)
						module.Children = append(module.Children, factNode{})
						*deferred = append(*deferred, deferredNode{index: index, node: s})
						continue
					}
					prevExpLen := len(b.payload.Exports)
					item := b.declareFunction(s, memberExported, false)
					d := &b.payload.Declarations[item.index]
					d.Name = nsPrefix + d.Name
					b.namespaceDecls[d.ID] = true
					if memberExported && len(b.payload.Exports) > prevExpLen {
						b.payload.Exports[len(b.payload.Exports)-1].Name = d.Name
						hasValue = true
					}
					*queue = append(*queue, item)
				case ast.IsClassDeclaration(s):
					if s.Name() == nil {
						index := len(module.Children)
						module.Children = append(module.Children, factNode{})
						*deferred = append(*deferred, deferredNode{index: index, node: s})
						continue
					}
					prevExpLen := len(b.payload.Exports)
					clsIdx, items := b.declareClass(s, memberExported, false)
					d := &b.payload.Declarations[clsIdx]
					d.Name = nsPrefix + d.Name
					b.namespaceDecls[d.ID] = true
					if memberExported && len(b.payload.Exports) > prevExpLen {
						b.payload.Exports[len(b.payload.Exports)-1].Name = d.Name
						hasValue = true
					}
					*queue = append(*queue, items...)
					module.Children = append(module.Children, factNode{
						Kind:   "ClassDeclaration",
						Start:  b.startOf(s),
						Length: s.End() - b.startOf(s),
						Decl:   d.ID,
					})
				case ast.IsEnumDeclaration(s):
					prevExpLen := len(b.payload.Exports)
					enumID := b.declareEnum(s, memberExported)
					for i := len(b.payload.Declarations) - 1; i >= 0; i-- {
						if b.payload.Declarations[i].ID == enumID {
							b.payload.Declarations[i].Name = nsPrefix + b.payload.Declarations[i].Name
							b.namespaceDecls[enumID] = true
							if memberExported && len(b.payload.Exports) > prevExpLen {
								b.payload.Exports[len(b.payload.Exports)-1].Name = b.payload.Declarations[i].Name
								hasValue = true
							}
							break
						}
					}
					module.Children = append(module.Children, factNode{
						Kind:   "EnumDeclaration",
						Start:  b.startOf(s),
						Length: s.End() - b.startOf(s),
						Decl:   enumID,
					})
				case ast.IsVariableStatement(s):
					list := s.AsVariableStatement().DeclarationList.AsVariableDeclarationList()
					vk := varListKind(list.Flags)
					if vk == "using" || vk == "await-using" {
						module.Children = append(module.Children, factNode{
							Kind:   "VariableStatement",
							Op:     vk,
							Start:  b.startOf(s),
							Length: s.End() - b.startOf(s),
						})
						continue
					}
					constDecl := vk == "const"
					for _, decl := range list.Declarations.Nodes {
						if name := decl.AsVariableDeclaration().Name(); name != nil && ast.IsBindingPattern(name) {
							kind := "const"
							mutable := false
							switch {
							case ast.IsVarLet(decl):
								kind = "module-let"
								mutable = true
							case !ast.IsVarConst(decl):
								kind = "var"
								mutable = true
							}
							declIDs, exportedAny := b.declareTopLevelPatternBindings(name, kind, mutable, memberExported, nsPrefix)
							if exportedAny {
								hasValue = true
							}
							if constDecl {
								index := len(module.Children)
								module.Children = append(module.Children, factNode{})
								*deferred = append(*deferred, deferredNode{index: index, node: decl, wrapVarStmt: true})
							} else {
								firstID := 0
								if len(declIDs) > 0 {
									firstID = declIDs[0]
								}
								module.Children = append(module.Children, factNode{
									Kind:   "VariableStatement",
									Start:  b.startOf(s),
									Length: s.End() - b.startOf(s),
									Decl:   firstID,
								})
							}
							continue
						}
						prevExpLen := len(b.payload.Exports)
						item := b.declareVariable(decl, memberExported)
						d := &b.payload.Declarations[item.index]
						d.Name = nsPrefix + d.Name
						b.namespaceDecls[d.ID] = true
						if memberExported && len(b.payload.Exports) > prevExpLen {
							b.payload.Exports[len(b.payload.Exports)-1].Name = d.Name
							hasValue = true
						}
						*queue = append(*queue, item)
						if constDecl {
							module.Children = append(module.Children, factNode{
								Kind:   "Const",
								Start:  b.startOf(decl),
								Length: decl.End() - b.startOf(decl),
								Decl:   d.ID,
							})
						} else {
							module.Children = append(module.Children, factNode{
								Kind:   "VariableStatement",
								Start:  b.startOf(s),
								Length: s.End() - b.startOf(s),
								Decl:   d.ID,
							})
						}
					}
				case ast.IsTypeAliasDeclaration(s), ast.IsInterfaceDeclaration(s):
					prevExpLen := len(b.payload.Exports)
					b.declareAlias(s)
					// 命名空间内导出的类型不污染模块顶层导出表。
					if len(b.payload.Exports) > prevExpLen {
						b.payload.Exports = b.payload.Exports[:prevExpLen]
					}
				case ast.IsModuleDeclaration(s):
					if b.collectModuleDeclaration(s, path, memberExported, module, queue, deferred) {
						hasValue = true
					}
				default:
					index := len(module.Children)
					module.Children = append(module.Children, factNode{})
					*deferred = append(*deferred, deferredNode{index: index, node: s})
				}
			}
		}
	}

	// 顶层 export namespace Foo：登记模块导出表项（合并声明去重并在出现值成员时升级为 Namespace 导出）。
	if len(prefix) == 0 && exported {
		if idx, exists := b.exportedNamespaces[nsName]; exists {
			if hasValue {
				b.payload.Exports[idx].Namespace = true
				b.payload.Exports[idx].TypeOnly = false
			}
		} else {
			b.exportedNamespaces[nsName] = len(b.payload.Exports)
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:      nsName,
				TypeOnly:  !hasValue,
				Namespace: hasValue,
				Start:     start,
				Length:    length,
			})
		}
	}
	return hasValue
}

// declareEnum 登记 enum / const enum 及其编译期常量与运行时计算成员。
func (b *factBuilder) declareEnum(node *ast.Node, exported bool) int {
	ed := node.AsEnumDeclaration()
	name := ed.Name()
	sym := b.checker.GetSymbolAtLocation(name)
	enumID := b.declare(sym)
	b.declNameNodes[name] = true

	enumBody := &factNode{
		Kind:   "EnumBody",
		Start:  b.startOf(node),
		Length: node.End() - b.startOf(node),
	}
	var members []factEnumMember
	if ed.Members != nil {
		for _, mNode := range ed.Members.Nodes {
			m := mNode.AsEnumMember()
			mName := propertyName(m.Name())
			if mName == "" {
				enumBody.Children = append(enumBody.Children, factNode{
					Kind:   "ComputedEnumMember",
					Start:  b.startOf(mNode),
					Length: mNode.End() - b.startOf(mNode),
				})
				continue
			}
			if m.Name() != nil {
				b.declNameNodes[m.Name()] = true
			}
			start := b.startOf(mNode)
			length := mNode.End() - start
			constVal := b.checker.GetConstantValue(mNode)
			switch v := constVal.(type) {
			case jsnum.Number:
				members = append(members, factEnumMember{
					Name:   mName,
					Kind:   "number",
					Bits:   fmt.Sprintf("0x%016x", math.Float64bits(float64(v))),
					Start:  start,
					Length: length,
				})
			case string:
				members = append(members, factEnumMember{
					Name:        mName,
					Kind:        "string",
					StringValue: v,
					Start:       start,
					Length:      length,
				})
			default:
				if m.Initializer != nil {
					mType := b.typeOf(b.checker.GetTypeAtLocation(mNode))
					b.declareLocals(m.Initializer)
					initNode := b.bodyNode(m.Initializer)
					b.walk(m.Initializer)
					members = append(members, factEnumMember{
						Name:   mName,
						Kind:   mType.Kind,
						Init:   initNode,
						Start:  start,
						Length: length,
					})
				} else {
					enumBody.Children = append(enumBody.Children, factNode{
						Kind:   "ComputedEnumMember",
						Name:   mName,
						Start:  start,
						Length: length,
					})
				}
			}
		}
	}
	decl := factDeclaration{
		ID:          enumID,
		Module:      b.file.FileName(),
		Exported:    exported,
		Kind:        "enum",
		Name:        name.Text(),
		Start:       b.startOf(node),
		Length:      node.End() - b.startOf(node),
		EnumMembers: members,
	}
	if len(enumBody.Children) > 0 {
		decl.Body = enumBody
	}
	b.payload.Declarations = append(b.payload.Declarations, decl)
	if exported {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   name.Text(),
			ID:     enumID,
			Start:  decl.Start,
			Length: decl.Length,
		})
	}
	return enumID
}

// declareExportAssignment 处理 export default expr（以及拒绝 export = expr）。
func (b *factBuilder) declareExportAssignment(node *ast.Node, module *factNode, index int, queue *[]pending) {
	ea := node.AsExportAssignment()
	start := b.startOf(node)
	length := node.End() - start
	if ea.IsExportEquals || ea.Expression == nil {
		module.Children[index] = factNode{
			Kind:   "ExportAssignment",
			Op:     "=",
			Start:  start,
			Length: length,
		}
		return
	}
	if ast.IsIdentifier(ea.Expression) {
		sym := b.checker.GetSymbolAtLocation(ea.Expression)
		if id := b.lookup(sym); id != 0 {
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:   "default",
				ID:     id,
				Start:  start,
				Length: length,
			})
			module.Children[index] = factNode{
				Kind:   "ExportAssignment",
				Op:     "default",
				Start:  start,
				Length: length,
			}
			return
		}
	}
	// 任意表达式默认导出：合成为只读模块常量 $default 并按源码位置初始化。
	b.nextID++
	id := b.nextID
	typ := b.typeOf(b.checker.GetTypeAtLocation(ea.Expression))
	declIdx := len(b.payload.Declarations)
	b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
		ID:       id,
		Module:   b.file.FileName(),
		Exported: true,
		Kind:     "const",
		Name:     "$default",
		Start:    start,
		Length:   length,
		Type:     &typ,
	})
	b.payload.Exports = append(b.payload.Exports, factExport{
		Name:   "default",
		ID:     id,
		Start:  start,
		Length: length,
	})
	module.Children[index] = factNode{
		Kind:   "Const",
		Start:  start,
		Length: length,
		Decl:   id,
	}
	*queue = append(*queue, pending{index: declIdx, node: ea.Expression, isExpr: true})
}

func (b *factBuilder) fillExprConst(item pending) {
	if item.node == nil {
		return
	}
	b.declareLocals(item.node)
	b.payload.Declarations[item.index].Body = b.bodyNode(item.node)
	b.walk(item.node)
}

func (b *factBuilder) appendDecorators(dst *factNode, node *ast.Node) {
	if dst == nil || node == nil || node.Modifiers() == nil {
		return
	}
	for _, mod := range node.Modifiers().Nodes {
		if ast.IsDecorator(mod) {
			start := b.startOf(mod)
			dst.Children = append(dst.Children, factNode{
				Kind:   "Decorator",
				Start:  start,
				Length: mod.End() - start,
			})
		}
	}
}

// declareClass 登记顶层类及其字段、构造器与方法声明；不受支持的类特性记入
// DeclClass.Body 骨架节点，交由能力检查按源码位置拒绝。
func (b *factBuilder) declareClass(node *ast.Node, exported, isDefault bool) (int, []pending) {
	cls := node.AsClassDeclaration()
	name := cls.Name()
	var sym *ast.Symbol
	var classID int
	className := "$default"
	if name != nil {
		sym = b.checker.GetSymbolAtLocation(name)
		classID = b.declare(sym)
		className = name.Text()
		b.declNameNodes[name] = true
	} else {
		sym = b.checker.GetSymbolAtLocation(node)
		if sym != nil {
			classID = b.declare(sym)
		} else {
			b.nextID++
			classID = b.nextID
		}
	}
	b.classIDByNode[node] = classID

	var instType factType
	if sym != nil {
		instType = b.typeOf(b.checker.GetDeclaredTypeOfSymbol(sym))
	} else {
		instType = factType{Kind: "other"}
	}

	classBody := &factNode{
		Kind:   "ClassBody",
		Start:  b.startOf(node),
		Length: node.End() - b.startOf(node),
	}
	b.appendDecorators(classBody, node)
	isAbstractClass := ast.HasSyntacticModifier(node, ast.ModifierFlagsAbstract)
	clsTypeParams, clsVariances := extractTypeParams(node)

	clsIdx := len(b.payload.Declarations)
	b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
		ID:                 classID,
		Module:             b.file.FileName(),
		Exported:           exported || isDefault,
		Abstract:           isAbstractClass,
		Kind:               "class",
		Name:               className,
		Start:              b.startOf(node),
		Length:             node.End() - b.startOf(node),
		TypeParams:         clsTypeParams,
		TypeParamVariances: clsVariances,
		Type:               &instType,
	})
	if isDefault {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   "default",
			ID:     classID,
			Start:  b.startOf(node),
			Length: node.End() - b.startOf(node),
		})
	} else if exported {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   className,
			ID:     classID,
			Start:  b.startOf(node),
			Length: node.End() - b.startOf(node),
		})
	}

	var items []pending
	if cls.Members != nil {
		for _, m := range cls.Members.Nodes {
			b.appendDecorators(classBody, m)
			if ast.IsConstructorDeclaration(m) || ast.IsMethodDeclaration(m) || ast.IsGetAccessorDeclaration(m) || ast.IsSetAccessorDeclaration(m) {
				for _, p := range m.Parameters() {
					b.appendDecorators(classBody, p)
				}
			}
			switch {
			case ast.IsPropertyDeclaration(m):
				prop := m.AsPropertyDeclaration()
				pNameNode := prop.Name()
				if pNameNode == nil || pNameNode.Kind == ast.KindComputedPropertyName {
					kind := "ComputedPropertyName"
					if pNameNode != nil {
						kind = kindName(pNameNode.Kind)
					}
					classBody.Children = append(classBody.Children, factNode{
						Kind:   kind,
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				pName := ""
				if pNameNode.Kind == ast.KindPrivateIdentifier {
					pName = privateMemberName(classID, pNameNode.Text())
				} else {
					pName = propertyName(pNameNode)
				}
				if pName == "" {
					classBody.Children = append(classBody.Children, factNode{
						Kind:   "ComputedPropertyName",
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				isStatic := ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic)
				isReadonly := ast.HasSyntacticModifier(m, ast.ModifierFlagsReadonly)
				isAccessor := ast.HasSyntacticModifier(m, ast.ModifierFlagsAccessor)
				isAbstractProp := ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract)
				b.declNameNodes[pNameNode] = true
				pType := b.typeOf(b.checker.GetTypeAtLocation(m))
				if isAccessor {
					backingIdx := b.emitAutoAccessor(node, classID, className, instType, m, pName, pType, isStatic, isAbstractProp)
					if backingIdx >= 0 && prop.Initializer != nil {
						items = append(items, pending{index: backingIdx, node: m, isProp: true})
					}
					continue
				}
				pID := b.declare(b.checker.GetSymbolAtLocation(pNameNode))
				dKind := "field"
				if isStatic {
					dKind = "static-field"
				}
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:      pID,
					Module:  b.file.FileName(),
					Owner:   classID,
					Static:  isStatic,
					Kind:    dKind,
					Name:    pName,
					Start:   b.startOf(m),
					Length:  m.End() - b.startOf(m),
					Type:    &pType,
					Mutable: !isReadonly,
				})
				if prop.Initializer != nil {
					items = append(items, pending{index: len(b.payload.Declarations) - 1, node: m, isProp: true})
				}
			case ast.IsConstructorDeclaration(m):
				b.nextID++
				ctorID := b.nextID
				retCopy := instType
				ctorDecl := factDeclaration{
					ID:     ctorID,
					Module: b.file.FileName(),
					Owner:  classID,
					Kind:   "constructor",
					Name:   "constructor",
					Start:  b.startOf(m),
					Length: m.End() - b.startOf(m),
					Result: &retCopy,
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						b.declByNode[param] = id
						b.declByNode[paramName] = id
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					ctorDecl.Parameters = append(ctorDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:            id,
						Module:        b.file.FileName(),
						Kind:          "parameter",
						Name:          pName,
						Start:         b.startOf(param),
						Length:        param.End() - b.startOf(param),
						Type:          &typ,
						Optional:      sig.QuestionToken != nil,
						HasDefault:    sig.Initializer != nil,
						Rest:          sig.DotDotDotToken != nil,
						ParamProperty: ast.HasSyntacticModifier(param, ast.ModifierFlagsParameterPropertyModifier),
					})
				}
				ctorIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, ctorDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				items = append(items, pending{index: ctorIdx, node: m, isFunc: true})
			case ast.IsMethodDeclaration(m):
				meth := m.AsMethodDeclaration()
				mNameNode := meth.Name()
				isSyncSymIter := isSymbolIteratorName(mNameNode)
				isAsyncSymIter := isSymbolAsyncIteratorName(mNameNode)
				isSyncDispose := isSymbolDisposeName(mNameNode)
				isAsyncDispose := isSymbolAsyncDisposeName(mNameNode)
				isSymIter := isSyncSymIter || isAsyncSymIter || isSyncDispose || isAsyncDispose
				if mNameNode == nil || (mNameNode.Kind == ast.KindComputedPropertyName && !isSymIter) {
					kind := "ComputedPropertyName"
					if mNameNode != nil {
						kind = kindName(mNameNode.Kind)
					}
					classBody.Children = append(classBody.Children, factNode{
						Kind:   kind,
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				mTypeParams, mVariances := extractTypeParams(m)
				mName := ""
				if isSyncSymIter {
					mName = "[Symbol.iterator]"
				} else if isAsyncSymIter {
					mName = "[Symbol.asyncIterator]"
				} else if isSyncDispose {
					mName = "[Symbol.dispose]"
				} else if isAsyncDispose {
					mName = "[Symbol.asyncDispose]"
				} else if mNameNode.Kind == ast.KindPrivateIdentifier {
					mName = privateMemberName(classID, mNameNode.Text())
				} else {
					mName = propertyName(mNameNode)
				}
				if mName == "" {
					classBody.Children = append(classBody.Children, factNode{
						Kind:   "ComputedPropertyName",
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				isStatic := ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic)
				isAsyncMeth := ast.HasSyntacticModifier(m, ast.ModifierFlagsAsync)
				isGenMeth := meth.AsteriskToken != nil
				isAbstractMeth := ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract)
				// 类方法重载签名跳过，仅由实现体承载唯一 NIR 方法。
				if !isAbstractMeth && !isSymIter && m.Body() == nil && b.hasMethodImplementation(mNameNode) {
					continue
				}
				var mID int
				if isSymIter {
					b.nextID++
					mID = b.nextID
				} else {
					mID = b.declare(b.checker.GetSymbolAtLocation(mNameNode))
					b.declNameNodes[mNameNode] = true
				}
				mDecl := factDeclaration{
					ID:                 mID,
					Module:             b.file.FileName(),
					Owner:              classID,
					Static:             isStatic,
					Async:              isAsyncMeth,
					Generator:          isGenMeth,
					Abstract:           isAbstractMeth,
					Kind:               "method",
					Name:               mName,
					Start:              b.startOf(m),
					Length:             m.End() - b.startOf(m),
					TypeParams:         mTypeParams,
					TypeParamVariances: mVariances,
				}
				if sig := b.checker.GetSignatureFromDeclaration(m); sig != nil {
					result := b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
					mDecl.Result = &result
					mDecl.TypePredicate = b.typePredicateOf(sig)
				} else if sigs := b.checker.GetSignaturesOfType(b.checker.GetTypeAtLocation(m), checker.SignatureKindCall); len(sigs) > 0 {
					result := b.typeOf(b.checker.GetReturnTypeOfSignature(sigs[0]))
					mDecl.Result = &result
					mDecl.TypePredicate = b.typePredicateOf(sigs[0])
				} else {
					other := factType{Kind: "other"}
					mDecl.Result = &other
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					mDecl.Parameters = append(mDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:         id,
						Module:     b.file.FileName(),
						Kind:       "parameter",
						Name:       pName,
						Start:      b.startOf(param),
						Length:     param.End() - b.startOf(param),
						Type:       &typ,
						Optional:   sig.QuestionToken != nil,
						HasDefault: sig.Initializer != nil,
						Rest:       sig.DotDotDotToken != nil,
					})
				}
				methIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, mDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				items = append(items, pending{index: methIdx, node: m, isFunc: true})
			case ast.IsGetAccessorDeclaration(m), ast.IsSetAccessorDeclaration(m):
				mNameNode := m.Name()
				if mNameNode == nil || mNameNode.Kind == ast.KindComputedPropertyName {
					kind := "ComputedPropertyName"
					if mNameNode != nil {
						kind = kindName(mNameNode.Kind)
					}
					classBody.Children = append(classBody.Children, factNode{
						Kind:   kind,
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				aName := ""
				if mNameNode.Kind == ast.KindPrivateIdentifier {
					aName = privateMemberName(classID, mNameNode.Text())
				} else {
					aName = propertyName(mNameNode)
				}
				if aName == "" {
					classBody.Children = append(classBody.Children, factNode{
						Kind:   "ComputedPropertyName",
						Start:  b.startOf(m),
						Length: m.End() - b.startOf(m),
					})
					continue
				}
				isGet := ast.IsGetAccessorDeclaration(m)
				accKind := "set"
				if isGet {
					accKind = "get"
				}
				isStatic := ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic)
				isAbstractAcc := ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract)
				// get/set 共享同一属性符号，因此各自使用独立声明 ID 避免冲突。
				b.nextID++
				aID := b.nextID
				b.declNameNodes[mNameNode] = true
				aDecl := factDeclaration{
					ID:       aID,
					Module:   b.file.FileName(),
					Owner:    classID,
					Static:   isStatic,
					Abstract: isAbstractAcc,
					Accessor: accKind,
					Kind:     "method",
					Name:     aName,
					Start:    b.startOf(m),
					Length:   m.End() - b.startOf(m),
				}
				if isGet {
					if sig := b.checker.GetSignatureFromDeclaration(m); sig != nil {
						result := b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
						aDecl.Result = &result
					} else {
						result := b.typeOf(b.checker.GetTypeAtLocation(m))
						aDecl.Result = &result
					}
				} else {
					voidT := factType{Kind: "void"}
					aDecl.Result = &voidT
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					aDecl.Parameters = append(aDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:         id,
						Module:     b.file.FileName(),
						Kind:       "parameter",
						Name:       pName,
						Start:      b.startOf(param),
						Length:     param.End() - b.startOf(param),
						Type:       &typ,
						Optional:   sig.QuestionToken != nil,
						HasDefault: sig.Initializer != nil,
						Rest:       sig.DotDotDotToken != nil,
					})
				}
				accIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, aDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				items = append(items, pending{index: accIdx, node: m, isFunc: true})
			case m.Kind == ast.KindClassStaticBlockDeclaration:
				b.nextID++
				sbID := b.nextID
				sbStart := b.startOf(m)
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:     sbID,
					Module: b.file.FileName(),
					Owner:  classID,
					Static: true,
					Kind:   "static-block",
					Name:   fmt.Sprintf("$static_block_%d", sbID),
					Start:  sbStart,
					Length: m.End() - sbStart,
				})
				items = append(items, pending{index: len(b.payload.Declarations) - 1, node: m, isFunc: true})
			case ast.IsSemicolonClassElement(m):
				// 忽略空分号类成员
			default:
				classBody.Children = append(classBody.Children, factNode{
					Kind:   kindName(m.Kind),
					Start:  b.startOf(m),
					Length: m.End() - b.startOf(m),
				})
			}
		}
	}
	if len(classBody.Children) > 0 {
		b.payload.Declarations[clsIdx].Body = classBody
	}
	items = append([]pending{{index: clsIdx, node: node, isClass: true}}, items...)
	return clsIdx, items
}

// declareClassExpression 登记表达式位置出现的类表达式（ClassExpression），将其声明、成员与
// 继承关系直接物化到 Declarations 表并返回唯一类 ID，供能力检查、SEMA 与 Lowering 统一处理。
func (b *factBuilder) declareClassExpression(node *ast.Node) int {
	if b.classExprDeclared[node] {
		return b.classIDByNode[node]
	}
	b.classExprDeclared[node] = true
	var name *ast.Node
	var heritageClauses *ast.NodeList
	var members *ast.NodeList
	if ast.IsClassDeclaration(node) {
		cd := node.AsClassDeclaration()
		name = cd.Name()
		heritageClauses = cd.HeritageClauses
		members = cd.Members
	} else {
		ce := node.AsClassExpression()
		name = ce.Name()
		heritageClauses = ce.HeritageClauses
		members = ce.Members
	}
	var sym *ast.Symbol
	var classID int
	className := ""
	if name != nil {
		sym = b.checker.GetSymbolAtLocation(name)
		classID = b.declare(sym)
		className = name.Text()
		b.declNameNodes[name] = true
	} else {
		sym = b.checker.GetSymbolAtLocation(node)
		if existing := b.classIDByNode[node]; existing != 0 {
			classID = existing
		} else if sym != nil {
			classID = b.declare(sym)
		} else {
			b.nextID++
			classID = b.nextID
		}
		className = fmt.Sprintf("$cls_expr_%d", classID)
	}
	b.classIDByNode[node] = classID

	var instType factType
	if sym != nil {
		instType = b.typeOf(b.checker.GetDeclaredTypeOfSymbol(sym))
	} else {
		ctorType := b.checker.GetTypeAtLocation(node)
		if sigs := b.checker.GetSignaturesOfType(ctorType, checker.SignatureKindConstruct); len(sigs) > 0 {
			instType = b.typeOf(b.checker.GetReturnTypeOfSignature(sigs[0]))
		} else {
			instType = factType{Kind: "other"}
		}
	}

	clsTypeParams, clsVariances := extractTypeParams(node)
	clsIdx := len(b.payload.Declarations)
	b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
		ID:                 classID,
		Module:             b.file.FileName(),
		Kind:               "class",
		Name:               className,
		Start:              b.startOf(node),
		Length:             node.End() - b.startOf(node),
		TypeParams:         clsTypeParams,
		TypeParamVariances: clsVariances,
		Type:               &instType,
	})

	if heritageClauses != nil {
		for _, hcNode := range heritageClauses.Nodes {
			hc := hcNode.AsHeritageClause()
			if hc.Token != ast.KindExtendsKeyword || hc.Types == nil || len(hc.Types.Nodes) != 1 {
				continue
			}
			ext := hc.Types.Nodes[0].AsExpressionWithTypeArguments()
			if ext.Expression != nil && ast.IsIdentifier(ext.Expression) {
				bsym := b.checker.GetSymbolAtLocation(ext.Expression)
				b.payload.Declarations[clsIdx].BaseClass = b.lookup(bsym)
				b.payload.Declarations[clsIdx].BaseModule, b.payload.Declarations[clsIdx].BaseName = b.target(bsym)
				if b.payload.Declarations[clsIdx].BaseName == "" {
					b.payload.Declarations[clsIdx].BaseName = ext.Expression.Text()
				}
			}
		}
	}

	if members != nil {
		for _, m := range members.Nodes {
			switch {
			case ast.IsPropertyDeclaration(m):
				prop := m.AsPropertyDeclaration()
				pNameNode := prop.Name()
				if pNameNode == nil || pNameNode.Kind == ast.KindComputedPropertyName {
					continue
				}
				pName := propertyName(pNameNode)
				if pNameNode.Kind == ast.KindPrivateIdentifier {
					pName = privateMemberName(classID, pNameNode.Text())
				}
				if pName == "" {
					continue
				}
				isStatic := ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic)
				isReadonly := ast.HasSyntacticModifier(m, ast.ModifierFlagsReadonly)
				isAccessor := ast.HasSyntacticModifier(m, ast.ModifierFlagsAccessor)
				isAbstractProp := ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract)
				b.declNameNodes[pNameNode] = true
				pType := b.typeOf(b.checker.GetTypeAtLocation(m))
				if isAccessor {
					backingIdx := b.emitAutoAccessor(node, classID, className, instType, m, pName, pType, isStatic, isAbstractProp)
					if backingIdx >= 0 && prop.Initializer != nil {
						b.declareLocals(prop.Initializer)
						b.payload.Declarations[backingIdx].Body = b.bodyNode(prop.Initializer)
						b.walk(prop.Initializer)
					}
					continue
				}
				pID := b.declare(b.checker.GetSymbolAtLocation(pNameNode))
				dKind := "field"
				if isStatic {
					dKind = "static-field"
				}
				idx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:      pID,
					Module:  b.file.FileName(),
					Owner:   classID,
					Static:  isStatic,
					Kind:    dKind,
					Name:    pName,
					Start:   b.startOf(m),
					Length:  m.End() - b.startOf(m),
					Type:    &pType,
					Mutable: !isReadonly,
				})
				if prop.Initializer != nil {
					b.declareLocals(prop.Initializer)
					b.payload.Declarations[idx].Body = b.bodyNode(prop.Initializer)
					b.walk(prop.Initializer)
				}
			case ast.IsConstructorDeclaration(m):
				b.nextID++
				ctorID := b.nextID
				retCopy := instType
				ctorDecl := factDeclaration{
					ID:     ctorID,
					Module: b.file.FileName(),
					Owner:  classID,
					Kind:   "constructor",
					Name:   "constructor",
					Start:  b.startOf(m),
					Length: m.End() - b.startOf(m),
					Result: &retCopy,
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						b.declByNode[param] = id
						b.declByNode[paramName] = id
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					ctorDecl.Parameters = append(ctorDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:            id,
						Module:        b.file.FileName(),
						Kind:          "parameter",
						Name:          pName,
						Start:         b.startOf(param),
						Length:        param.End() - b.startOf(param),
						Type:          &typ,
						Optional:      sig.QuestionToken != nil,
						HasDefault:    sig.Initializer != nil,
						Rest:          sig.DotDotDotToken != nil,
						ParamProperty: ast.HasSyntacticModifier(param, ast.ModifierFlagsParameterPropertyModifier),
					})
				}
				ctorIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, ctorDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				b.fillFunction(pending{index: ctorIdx, node: m, isFunc: true})
			case ast.IsMethodDeclaration(m):
				meth := m.AsMethodDeclaration()
				mNameNode := meth.Name()
				if mNameNode == nil || mNameNode.Kind == ast.KindComputedPropertyName {
					continue
				}
				mName := propertyName(mNameNode)
				if mNameNode.Kind == ast.KindPrivateIdentifier {
					mName = privateMemberName(classID, mNameNode.Text())
				}
				if mName == "" {
					continue
				}
				mID := b.declare(b.checker.GetSymbolAtLocation(mNameNode))
				b.declNameNodes[mNameNode] = true
				mDecl := factDeclaration{
					ID:        mID,
					Module:    b.file.FileName(),
					Owner:     classID,
					Static:    ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic),
					Async:     ast.HasSyntacticModifier(m, ast.ModifierFlagsAsync),
					Generator: meth.AsteriskToken != nil,
					Kind:      "method",
					Name:      mName,
					Start:     b.startOf(m),
					Length:    m.End() - b.startOf(m),
				}
				if sig := b.checker.GetSignatureFromDeclaration(m); sig != nil {
					result := b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
					mDecl.Result = &result
				} else {
					other := factType{Kind: "other"}
					mDecl.Result = &other
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					mDecl.Parameters = append(mDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:         id,
						Module:     b.file.FileName(),
						Kind:       "parameter",
						Name:       pName,
						Start:      b.startOf(param),
						Length:     param.End() - b.startOf(param),
						Type:       &typ,
						Optional:   sig.QuestionToken != nil,
						HasDefault: sig.Initializer != nil,
						Rest:       sig.DotDotDotToken != nil,
					})
				}
				methIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, mDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				b.fillFunction(pending{index: methIdx, node: m, isFunc: true})
			case ast.IsGetAccessorDeclaration(m), ast.IsSetAccessorDeclaration(m):
				mNameNode := m.Name()
				if mNameNode == nil || mNameNode.Kind == ast.KindComputedPropertyName {
					continue
				}
				aName := ""
				if mNameNode.Kind == ast.KindPrivateIdentifier {
					aName = privateMemberName(classID, mNameNode.Text())
				} else {
					aName = propertyName(mNameNode)
				}
				if aName == "" {
					continue
				}
				isGet := ast.IsGetAccessorDeclaration(m)
				accKind := "set"
				if isGet {
					accKind = "get"
				}
				isStatic := ast.HasSyntacticModifier(m, ast.ModifierFlagsStatic)
				isAbstractAcc := ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract)
				b.nextID++
				aID := b.nextID
				b.declNameNodes[mNameNode] = true
				aDecl := factDeclaration{
					ID:       aID,
					Module:   b.file.FileName(),
					Owner:    classID,
					Static:   isStatic,
					Abstract: isAbstractAcc,
					Accessor: accKind,
					Kind:     "method",
					Name:     aName,
					Start:    b.startOf(m),
					Length:   m.End() - b.startOf(m),
				}
				if isGet {
					if sig := b.checker.GetSignatureFromDeclaration(m); sig != nil {
						result := b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
						aDecl.Result = &result
					} else {
						result := b.typeOf(b.checker.GetTypeAtLocation(m))
						aDecl.Result = &result
					}
				} else {
					voidT := factType{Kind: "void"}
					aDecl.Result = &voidT
				}
				var params []factDeclaration
				for idx, param := range m.Parameters() {
					paramName := param.Name()
					sig := param.AsParameterDeclaration()
					var id int
					var pName string
					if ast.IsBindingPattern(paramName) {
						b.nextID++
						id = b.nextID
						pName = fmt.Sprintf("$p%d", idx)
					} else {
						id = b.declare(b.checker.GetSymbolAtLocation(paramName))
						pName = paramName.Text()
						b.declNameNodes[paramName] = true
					}
					aDecl.Parameters = append(aDecl.Parameters, id)
					typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
					params = append(params, factDeclaration{
						ID:         id,
						Module:     b.file.FileName(),
						Kind:       "parameter",
						Name:       pName,
						Start:      b.startOf(param),
						Length:     param.End() - b.startOf(param),
						Type:       &typ,
						Optional:   sig.QuestionToken != nil,
						HasDefault: sig.Initializer != nil,
						Rest:       sig.DotDotDotToken != nil,
					})
				}
				accIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, aDecl)
				b.payload.Declarations = append(b.payload.Declarations, params...)
				b.fillFunction(pending{index: accIdx, node: m, isFunc: true})
			case m.Kind == ast.KindClassStaticBlockDeclaration:
				b.nextID++
				sbID := b.nextID
				sbStart := b.startOf(m)
				sbIdx := len(b.payload.Declarations)
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:     sbID,
					Module: b.file.FileName(),
					Owner:  classID,
					Static: true,
					Kind:   "static-block",
					Name:   fmt.Sprintf("$static_block_%d", sbID),
					Start:  sbStart,
					Length: m.End() - sbStart,
				})
				b.fillFunction(pending{index: sbIdx, node: m, isFunc: true})
			}
		}
	}
	return classID
}

func (b *factBuilder) fillClass(item pending) {
	cls := item.node.AsClassDeclaration()
	if cls.HeritageClauses == nil {
		return
	}
	addMarker := func(marker factNode) {
		if b.payload.Declarations[item.index].Body == nil {
			b.payload.Declarations[item.index].Body = &factNode{
				Kind:   "ClassBody",
				Start:  b.startOf(item.node),
				Length: item.node.End() - b.startOf(item.node),
			}
		}
		b.payload.Declarations[item.index].Body.Children = append(b.payload.Declarations[item.index].Body.Children, marker)
	}
	for _, hcNode := range cls.HeritageClauses.Nodes {
		hc := hcNode.AsHeritageClause()
		if hc.Token != ast.KindExtendsKeyword {
			continue
		}
		if hc.Types == nil || len(hc.Types.Nodes) != 1 {
			addMarker(factNode{
				Kind:   "HeritageClause",
				Op:     "extends-multi",
				Start:  b.startOf(hcNode),
				Length: hcNode.End() - b.startOf(hcNode),
			})
			continue
		}
		extNode := hc.Types.Nodes[0]
		ext := extNode.AsExpressionWithTypeArguments()
		if ext.TypeArguments != nil && len(ext.TypeArguments.Nodes) > 0 {
			baseArgs := make([]factType, 0, len(ext.TypeArguments.Nodes))
			for _, ta := range ext.TypeArguments.Nodes {
				baseArgs = append(baseArgs, b.typeOf(b.checker.GetTypeAtLocation(ta)))
			}
			b.payload.Declarations[item.index].BaseTypeArgs = baseArgs
		}
		var sym *ast.Symbol
		fallbackName := ""
		if ext.Expression != nil && ast.IsIdentifier(ext.Expression) {
			sym = b.checker.GetSymbolAtLocation(ext.Expression)
			fallbackName = ext.Expression.Text()
		} else if ext.Expression != nil && ast.IsPropertyAccessExpression(ext.Expression) {
			access := ext.Expression.AsPropertyAccessExpression()
			if access.Name() != nil {
				sym = b.checker.GetSymbolAtLocation(access.Name())
				fallbackName = access.Name().Text()
			}
		} else {
			addMarker(factNode{
				Kind:   "HeritageClause",
				Op:     "extends-expr",
				Start:  b.startOf(extNode),
				Length: extNode.End() - b.startOf(extNode),
			})
			continue
		}
		baseID := b.lookup(sym)
		baseMod, baseName := b.target(sym)
		if baseName == "" {
			baseName = fallbackName
		}
		b.payload.Declarations[item.index].BaseClass = baseID
		b.payload.Declarations[item.index].BaseModule = baseMod
		b.payload.Declarations[item.index].BaseName = baseName
	}
}

func (b *factBuilder) fillProperty(item pending) {
	prop := item.node.AsPropertyDeclaration()
	if prop.Initializer == nil {
		return
	}
	b.declareLocals(prop.Initializer)
	b.payload.Declarations[item.index].Body = b.bodyNode(prop.Initializer)
	b.walk(prop.Initializer)
}

// declareExport 记录 export { a, b as c } from "./sub.ts"、export type { T } from ...
// 以及本文件 export { a, b as c }。export * from 在骨架节点标记 op="star"，由能力检查拒绝。
func (b *factBuilder) declareExport(node *ast.Node) {
	decl := node.AsExportDeclaration()
	module := ""
	if decl.ModuleSpecifier != nil {
		if resolved := b.program.GetResolvedModuleFromModuleSpecifier(b.file, decl.ModuleSpecifier); resolved != nil {
			module = b.normalizeModule(resolved.ResolvedFileName)
		}
		if module == "" && ast.IsStringLiteralLike(decl.ModuleSpecifier) {
			module = decl.ModuleSpecifier.AsStringLiteral().Text
		}
		if module != "" {
			b.payload.Dependencies = append(b.payload.Dependencies, factDependency{
				Module:   module,
				TypeOnly: exportIsTypeOnly(decl),
				Start:    b.startOf(node),
				Length:   node.End() - b.startOf(node),
			})
		}
	}
	clause := decl.ExportClause
	if clause == nil {
		if module != "" {
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:       "*",
				FromModule: module,
				FromName:   "*",
				TypeOnly:   exportIsTypeOnly(decl),
				Start:      b.startOf(node),
				Length:     node.End() - b.startOf(node),
			})
		}
		return
	}
	if clause.Kind == ast.KindNamespaceExport {
		nsName := ""
		if name := clause.Name(); name != nil {
			nsName = name.Text()
		}
		if module != "" && nsName != "" {
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:       nsName,
				FromModule: module,
				FromName:   "*",
				TypeOnly:   exportIsTypeOnly(decl),
				Namespace:  true,
				Start:      b.startOf(clause),
				Length:     clause.End() - b.startOf(clause),
			})
		}
		return
	}
	if clause.Kind != ast.KindNamedExports {
		return
	}
	for _, element := range clause.AsNamedExports().Elements.Nodes {
		if !ast.IsExportSpecifier(element) {
			continue
		}
		exportedName := element.Name().Text()
		origName := exportedName
		if prop := element.PropertyName(); prop != nil {
			origName = prop.Text()
		}
		typeOnly := decl.IsTypeOnly || element.IsTypeOnly()
		if module != "" {
			b.payload.Exports = append(b.payload.Exports, factExport{
				Name:       exportedName,
				FromModule: module,
				FromName:   origName,
				TypeOnly:   typeOnly,
				Start:      b.startOf(element),
				Length:     element.End() - b.startOf(element),
			})
			continue
		}
		// 本文件命名导出：export { a, b as c }
		var sym *ast.Symbol
		if prop := element.PropertyName(); prop != nil {
			sym = b.checker.GetSymbolAtLocation(prop)
		} else {
			sym = b.checker.GetSymbolAtLocation(element.Name())
		}
		id := b.lookup(sym)
		if id == 0 && sym != nil && sym.Flags&ast.SymbolFlagsType != 0 && sym.Flags&ast.SymbolFlagsValue == 0 {
			typeOnly = true
		}
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:     exportedName,
			ID:       id,
			TypeOnly: typeOnly,
			Start:    b.startOf(element),
			Length:   element.End() - b.startOf(element),
		})
	}
}

// declareImport 记录一条模块依赖边，以及命名导入与命名空间导入产生的本地绑定。
func (b *factBuilder) declareImport(node *ast.Node) {
	decl := node.AsImportDeclaration()
	clause := decl.ImportClause
	module := ""
	if decl.ModuleSpecifier != nil {
		if resolved := b.program.GetResolvedModuleFromModuleSpecifier(b.file, decl.ModuleSpecifier); resolved != nil {
			module = b.normalizeModule(resolved.ResolvedFileName)
		}
		if module == "" && ast.IsStringLiteralLike(decl.ModuleSpecifier) {
			module = decl.ModuleSpecifier.AsStringLiteral().Text
		}
	}
	// 解析不到模块说明源码本身有错，交给诊断报告；依赖边不能带着空模块
	// 进入事实校验，否则源码错误会被内部故障顶替。
	if module == "" {
		return
	}
	b.payload.Dependencies = append(b.payload.Dependencies, factDependency{
		Module:   module,
		TypeOnly: importIsTypeOnly(clause),
		Start:    b.startOf(node),
		Length:   node.End() - b.startOf(node),
	})
	if clause == nil {
		return
	}
	if defName := clause.Name(); defName != nil && defName.Text() != "" {
		b.payload.Imports = append(b.payload.Imports, factImport{
			Local:    defName.Text(),
			Imported: "default",
			Module:   module,
			TypeOnly: clause.IsTypeOnly(),
			Start:    b.startOf(defName),
			Length:   defName.End() - b.startOf(defName),
		})
	}
	if clause.AsImportClause().NamedBindings == nil {
		return
	}
	named := clause.AsImportClause().NamedBindings
	if named.Kind == ast.KindNamespaceImport {
		if nsName := named.Name(); nsName != nil && nsName.Text() != "" {
			b.payload.Imports = append(b.payload.Imports, factImport{
				Local:     nsName.Text(),
				Imported:  "*",
				Module:    module,
				TypeOnly:  clause.IsTypeOnly(),
				Namespace: true,
				Start:     b.startOf(named),
				Length:    named.End() - b.startOf(named),
			})
		}
		return
	}
	if named.Kind != ast.KindNamedImports {
		return
	}
	for _, element := range named.AsNamedImports().Elements.Nodes {
		if !ast.IsImportSpecifier(element) {
			continue
		}
		local := element.Name().Text()
		imported := local
		if property := element.PropertyName(); property != nil {
			imported = property.Text()
		}
		b.payload.Imports = append(b.payload.Imports, factImport{
			Local:    local,
			Imported: imported,
			Module:   module,
			TypeOnly: clause.IsTypeOnly() || element.IsTypeOnly(),
			Start:    b.startOf(element),
			Length:   element.End() - b.startOf(element),
		})
	}
}

func (b *factBuilder) buildImportAttributesNode(attrsNode *ast.Node) factNode {
	attrs := attrsNode.AsImportAttributes()
	tok := "assert"
	if attrs.Token == ast.KindWithKeyword {
		tok = "with"
	}
	out := factNode{
		Kind:   "ImportAttributes",
		Op:     tok,
		Start:  b.startOf(attrsNode),
		Length: attrsNode.End() - b.startOf(attrsNode),
	}
	if attrs.Attributes != nil {
		for _, elemNode := range attrs.Attributes.Nodes {
			elem := elemNode.AsImportAttribute()
			key := ""
			if elem.Name() != nil {
				key = elem.Name().Text()
			}
			val := ""
			if elem.Value != nil && ast.IsStringLiteralLike(elem.Value) {
				val = elem.Value.Text()
			}
			out.Children = append(out.Children, factNode{
				Kind:   "ImportAttribute",
				Name:   key,
				Op:     val,
				Start:  b.startOf(elemNode),
				Length: elemNode.End() - b.startOf(elemNode),
			})
		}
	}
	return out
}

// declareAlias 记录类型别名或接口。别名只活在类型空间，不分配运行时值。
// Type 附带结构化摘要：对象属性、数组元素、联合成员和函数签名都能被后续阶段
// 读取，而不是统一压成 other。
func (b *factBuilder) declareAlias(node *ast.Node) {
	alias := factAlias{
		Name:   node.Name().Text(),
		Start:  b.startOf(node),
		Length: node.End() - b.startOf(node),
	}
	alias.TypeParams, alias.TypeParamVariances = extractTypeParams(node)
	paramSet := make(map[string]bool, len(alias.TypeParams))
	for _, name := range alias.TypeParams {
		paramSet[name] = true
	}
	if ast.IsInterfaceDeclaration(node) {
		alias.Kind = "interface"
		if sym := b.checker.GetSymbolAtLocation(node.Name()); sym != nil {
			typ := b.typeOf(b.checker.GetDeclaredTypeOfSymbol(sym))
			alias.Type = &typ
		}
	} else {
		typeNode := node.AsTypeAliasDeclaration().Type
		switch {
		case typeNode == nil:
			alias.Kind = "other"
		case len(alias.TypeParams) > 0 && isTypeLevelTypeNode(typeNode):
			typ := b.typeFromNode(typeNode, paramSet, 0)
			alias.Kind = b.underlyingKind(typ)
			alias.Type = &typ
		case typeNode.Kind == ast.KindUnionType:
			alias.Kind = "union"
		case typeNode.Kind == ast.KindAnyKeyword:
			alias.Kind = "any"
		case typeNode.Kind == ast.KindUnknownKeyword:
			alias.Kind = "unknown"
		default:
			typ := b.typeOf(b.checker.GetTypeAtLocation(typeNode))
			alias.Kind = b.underlyingKind(typ)
			alias.Type = &typ
			if alias.Kind == "other" && isTypeLevelTypeNode(typeNode) {
				typ = b.typeFromNode(typeNode, paramSet, 0)
				alias.Kind = b.underlyingKind(typ)
				alias.Type = &typ
			}
		}
		if typeNode != nil && alias.Type == nil {
			typ := b.typeOf(b.checker.GetTypeAtLocation(typeNode))
			alias.Type = &typ
		}
	}
	b.payload.Aliases = append(b.payload.Aliases, alias)
	if ast.HasSyntacticModifier(node, ast.ModifierFlagsExport) {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:     alias.Name,
			TypeOnly: true,
			Start:    alias.Start,
			Length:   alias.Length,
		})
	}
}

// declareFunction 只登记签名与参数，不碰函数体。
func (b *factBuilder) declareFunction(node *ast.Node, exported, isDefault bool) pending {
	fn := node.AsFunctionDeclaration()
	name := fn.Name()
	var fnID int
	fnName := "$default"
	if name != nil {
		fnID = b.declare(b.checker.GetSymbolAtLocation(name))
		fnName = name.Text()
		b.declNameNodes[name] = true
	} else {
		if sym := b.checker.GetSymbolAtLocation(node); sym != nil {
			fnID = b.declare(sym)
		} else {
			b.nextID++
			fnID = b.nextID
		}
	}
	fnTypeParams, fnVariances := extractTypeParams(node)
	decl := factDeclaration{
		ID:                 fnID,
		Module:             b.file.FileName(),
		Exported:           exported || isDefault,
		Async:              ast.HasSyntacticModifier(node, ast.ModifierFlagsAsync),
		Generator:          fn.AsteriskToken != nil,
		Kind:               "function",
		Name:               fnName,
		Start:              b.startOf(node),
		Length:             node.End() - b.startOf(node),
		TypeParams:         fnTypeParams,
		TypeParamVariances: fnVariances,
	}

	// 优先从当前声明本身取实现签名（含函数重载实现体的完整联合返回类型），
	// 缺失时再回退到调用类型签名。
	if sig := b.checker.GetSignatureFromDeclaration(node); sig != nil {
		result := b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
		decl.Result = &result
		decl.TypePredicate = b.typePredicateOf(sig)
	} else if sigs := b.checker.GetSignaturesOfType(b.checker.GetTypeAtLocation(node), checker.SignatureKindCall); len(sigs) > 0 {
		result := b.typeOf(b.checker.GetReturnTypeOfSignature(sigs[0]))
		decl.Result = &result
		decl.TypePredicate = b.typePredicateOf(sigs[0])
	}

	// 先把参数的 ID 算出来，再按「函数在前、参数在后」的顺序写入，读起来的
	// 顺序与源码一致。解构参数使用合成名 $pN 并在 fillFunction 里登记叶绑定。
	var params []factDeclaration
	for idx, param := range node.Parameters() {
		paramName := param.Name()
		signature := param.AsParameterDeclaration()
		var id int
		var pName string
		if ast.IsBindingPattern(paramName) {
			b.nextID++
			id = b.nextID
			pName = fmt.Sprintf("$p%d", idx)
		} else {
			id = b.declare(b.checker.GetSymbolAtLocation(paramName))
			pName = paramName.Text()
			b.declNameNodes[paramName] = true
		}
		decl.Parameters = append(decl.Parameters, id)
		typ := b.typeOf(b.checker.GetTypeAtLocation(paramName))
		params = append(params, factDeclaration{
			ID:         id,
			Module:     b.file.FileName(),
			Kind:       "parameter",
			Name:       pName,
			Start:      b.startOf(param),
			Length:     param.End() - b.startOf(param),
			Type:       &typ,
			Optional:   signature.QuestionToken != nil,
			HasDefault: signature.Initializer != nil,
			Rest:       signature.DotDotDotToken != nil,
		})
	}

	b.payload.Declarations = append(b.payload.Declarations, decl)
	b.payload.Declarations = append(b.payload.Declarations, params...)
	if isDefault {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   "default",
			ID:     decl.ID,
			Start:  decl.Start,
			Length: decl.Length,
		})
	} else if exported {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   decl.Name,
			ID:     decl.ID,
			Start:  decl.Start,
			Length: decl.Length,
		})
	}
	return pending{index: len(b.payload.Declarations) - len(params) - 1, node: node, isFunc: true}
}

// fillFunction 在全部声明登记完之后再处理参数默认值、参数解构与函数体。
func (b *factBuilder) fillFunction(item pending) {
	if item.node.Kind == ast.KindClassStaticBlockDeclaration {
		body := item.node.AsClassStaticBlockDeclaration().Body
		if body != nil {
			b.declareLocals(body)
		}
		b.payload.Declarations[item.index].Body = b.bodyNode(body)
		if body != nil {
			b.walk(body)
		}
		return
	}
	// 先登记参数解构里的叶绑定，使函数体能按 ID 解析这些局部值。
	for i, param := range item.node.Parameters() {
		pIdx := item.index + 1 + i
		paramName := param.Name()
		if ast.IsBindingPattern(paramName) {
			b.declarePatternBindings(paramName, false)
			b.payload.Declarations[pIdx].Pattern = b.bodyNode(paramName)
			b.walk(paramName)
		}
		if init := param.AsParameterDeclaration().Initializer; init != nil {
			b.declareLocals(init)
			b.payload.Declarations[pIdx].Body = b.bodyNode(init)
			b.walk(init)
		}
	}
	body := item.node.Body()
	if body != nil {
		// 先登记局部 const/let 及解构叶绑定，再转骨架：VariableDeclaration 与
		// BindingElement 节点要靠这些 ID 指回声明，引用也要能查到同一个 ID。
		b.declareLocals(body)
	}
	b.payload.Declarations[item.index].Body = b.bodyNode(body)
	if body != nil {
		b.walk(body)
	}
}

// declarePatternBindings 递归登记对象/元组解构模式中的所有叶标识符声明。
func (b *factBuilder) declarePatternBindings(pattern *ast.Node, mutable bool) {
	if pattern == nil {
		return
	}
	var elements []*ast.Node
	switch pattern.Kind {
	case ast.KindObjectBindingPattern:
		if list := pattern.AsBindingPattern().Elements; list != nil {
			elements = list.Nodes
		}
	case ast.KindArrayBindingPattern:
		if list := pattern.AsBindingPattern().Elements; list != nil {
			elements = list.Nodes
		}
	default:
		return
	}
	kind := "local"
	if mutable {
		kind = "let"
	}
	for _, elem := range elements {
		if elem.Kind != ast.KindBindingElement {
			continue
		}
		name := elem.Name()
		if name == nil {
			continue
		}
		if ast.IsBindingPattern(name) {
			b.declarePatternBindings(name, mutable)
			continue
		}
		if ast.IsIdentifier(name) {
			typ := b.typeOf(b.checker.GetTypeAtLocation(name))
			id := b.declare(b.checker.GetSymbolAtLocation(name))
			b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
				ID:      id,
				Module:  b.file.FileName(),
				Kind:    kind,
				Name:    name.Text(),
				Start:   b.startOf(elem),
				Length:  elem.End() - b.startOf(elem),
				Type:    &typ,
				Mutable: mutable,
			})
			b.declNameNodes[name] = true
		}
	}
}

// declareLocals 登记函数体里的局部 const/let、catch 绑定（含解构叶绑定与匿名函数参数解构）。
// var 不登记，骨架里它的 Decl 保持 0，能力检查据此拒绝。
func (b *factBuilder) declareLocals(node *ast.Node) {
	if node == nil || ast.IsClassExpression(node) || ast.IsClassDeclaration(node) {
		return
	}
	if ast.IsFunctionDeclaration(node) && node.Body() != nil {
		if name := node.Name(); name != nil && ast.IsIdentifier(name) {
			typ := b.typeOf(b.checker.GetTypeAtLocation(name))
			id := b.declare(b.checker.GetSymbolAtLocation(name))
			b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
				ID:      id,
				Module:  b.file.FileName(),
				Kind:    "local",
				Name:    name.Text(),
				Start:   b.startOf(node),
				Length:  node.End() - b.startOf(node),
				Type:    &typ,
				Mutable: false,
			})
			b.declNameNodes[name] = true
		}
	}
	if node.Kind == ast.KindCatchClause {
		if vd := node.AsCatchClause().VariableDeclaration; vd != nil {
			if name := vd.Name(); name != nil && ast.IsIdentifier(name) {
				typ := factType{Kind: "error"}
				id := b.declare(b.checker.GetSymbolAtLocation(name))
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:      id,
					Module:  b.file.FileName(),
					Kind:    "local",
					Name:    name.Text(),
					Start:   b.startOf(vd),
					Length:  vd.End() - b.startOf(vd),
					Type:    &typ,
					Mutable: false,
				})
				b.declNameNodes[name] = true
			}
		}
	}
	if ast.IsArrowFunction(node) || ast.IsFunctionExpression(node) || ast.IsFunctionDeclaration(node) || ast.IsMethodDeclaration(node) || ast.IsSetAccessorDeclaration(node) {
		for _, p := range node.Parameters() {
			if ast.IsBindingPattern(p.Name()) {
				b.declarePatternBindings(p.Name(), false)
			}
		}
	}
	isUsingVar := false
	if ast.IsVariableDeclaration(node) && node.Parent != nil && node.Parent.Kind == ast.KindVariableDeclarationList {
		vk := varListKind(node.Parent.Flags)
		isUsingVar = vk == "using" || vk == "await-using"
	}
	if ast.IsVariableDeclaration(node) && (ast.IsVarConst(node) || ast.IsVarLet(node) || isUsingVar) {
		if name := node.Name(); name != nil {
			if ast.IsBindingPattern(name) {
				b.declarePatternBindings(name, ast.IsVarLet(node))
			} else if ast.IsIdentifier(name) {
				typ := b.typeOf(b.checker.GetTypeAtLocation(name))
				id := b.declare(b.checker.GetSymbolAtLocation(name))
				kind := "local"
				mutable := false
				if !isUsingVar && ast.IsVarLet(node) {
					kind = "let"
					mutable = true
				}
				b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
					ID:      id,
					Module:  b.file.FileName(),
					Kind:    kind,
					Name:    name.Text(),
					Start:   b.startOf(node),
					Length:  node.End() - b.startOf(node),
					Type:    &typ,
					Mutable: mutable,
				})
				b.declNameNodes[name] = true
			}
		}
	}
	node.ForEachChild(func(child *ast.Node) bool {
		b.declareLocals(child)
		return false
	})
}

func (b *factBuilder) declareTopLevelPatternBindings(pattern *ast.Node, kind string, mutable, exported bool, nsPrefix string) ([]int, bool) {
	if pattern == nil {
		return nil, false
	}
	var elements []*ast.Node
	switch pattern.Kind {
	case ast.KindObjectBindingPattern, ast.KindArrayBindingPattern:
		if list := pattern.AsBindingPattern().Elements; list != nil {
			elements = list.Nodes
		}
	default:
		return nil, false
	}
	var ids []int
	exportedAny := false
	for _, elem := range elements {
		if elem.Kind != ast.KindBindingElement {
			continue
		}
		name := elem.Name()
		if name == nil {
			continue
		}
		if ast.IsBindingPattern(name) {
			subIDs, subExp := b.declareTopLevelPatternBindings(name, kind, mutable, exported, nsPrefix)
			ids = append(ids, subIDs...)
			if subExp {
				exportedAny = true
			}
			continue
		}
		if ast.IsIdentifier(name) {
			typ := b.typeOf(b.checker.GetTypeAtLocation(name))
			id := b.declare(b.checker.GetSymbolAtLocation(name))
			declName := nsPrefix + name.Text()
			b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
				ID:       id,
				Module:   b.file.FileName(),
				Exported: exported,
				Kind:     kind,
				Name:     declName,
				Start:    b.startOf(elem),
				Length:   elem.End() - b.startOf(elem),
				Type:     &typ,
				Mutable:  mutable,
			})
			if nsPrefix != "" {
				b.namespaceDecls[id] = true
			}
			b.declNameNodes[name] = true
			if exported {
				b.payload.Exports = append(b.payload.Exports, factExport{
					Name:   declName,
					ID:     id,
					Start:  b.startOf(elem),
					Length: elem.End() - b.startOf(elem),
				})
				exportedAny = true
			}
			ids = append(ids, id)
		}
	}
	return ids, exportedAny
}

func (b *factBuilder) declarePatternDefaultLocals(pattern *ast.Node) {
	if pattern == nil {
		return
	}
	var elements []*ast.Node
	switch pattern.Kind {
	case ast.KindObjectBindingPattern, ast.KindArrayBindingPattern:
		if list := pattern.AsBindingPattern().Elements; list != nil {
			elements = list.Nodes
		}
	default:
		return
	}
	for _, elem := range elements {
		if elem.Kind != ast.KindBindingElement {
			continue
		}
		be := elem.AsBindingElement()
		if be.Initializer != nil {
			b.declareLocals(be.Initializer)
		}
		if name := elem.Name(); name != nil && ast.IsBindingPattern(name) {
			b.declarePatternDefaultLocals(name)
		}
	}
}

func (b *factBuilder) declareVariable(node *ast.Node, exported bool) pending {
	decl := node.AsVariableDeclaration()
	name := decl.Name()
	typ := b.typeOf(b.checker.GetTypeAtLocation(name))
	kind := "const"
	mutable := false
	switch {
	case ast.IsVarLet(node):
		kind = "module-let"
		mutable = true
	case !ast.IsVarConst(node):
		kind = "var"
		mutable = true
	}
	b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
		ID:       b.declare(b.checker.GetSymbolAtLocation(name)),
		Module:   b.file.FileName(),
		Exported: exported,
		Kind:     kind,
		Name:     name.Text(),
		Start:    b.startOf(node),
		Length:   node.End() - b.startOf(node),
		Type:     &typ,
		Mutable:  mutable,
	})
	b.declNameNodes[name] = true
	if exported {
		b.payload.Exports = append(b.payload.Exports, factExport{
			Name:   name.Text(),
			ID:     b.payload.Declarations[len(b.payload.Declarations)-1].ID,
			Start:  b.startOf(node),
			Length: node.End() - b.startOf(node),
		})
	}
	return pending{index: len(b.payload.Declarations) - 1, node: node, isFunc: false}
}

func (b *factBuilder) fillVariable(item pending) {
	decl := item.node.AsVariableDeclaration()
	if decl.Initializer == nil {
		return
	}
	// 模块级 const 的初始化表达式可能是块体箭头或函数表达式；它们的函数体
	// 里也有 const / let，必须在转骨架之前登记，否则局部值的 Decl 会是 0。
	b.declareLocals(decl.Initializer)
	b.payload.Declarations[item.index].Body = b.bodyNode(decl.Initializer)
	b.walk(decl.Initializer)
}

// walk 只收集运行时名称，不进入类型空间：类型注解里的 Quantity、number
// 是类型名，不是对值的引用。References 因此是纯运行时引用；把类型名混进来
// 会让 import type 被后续阶段误判成「当值使用」。
func (b *factBuilder) walk(node *ast.Node) {
	if node == nil {
		return
	}
	switch {
	case ast.IsIdentifier(node):
		if !b.declNameNodes[node] {
			b.reference(node)
		}
		return
	case ast.IsShorthandPropertyAssignment(node):
		if name := node.Name(); name != nil && !b.declNameNodes[name] {
			sym := b.checker.GetShorthandAssignmentValueSymbol(node)
			if sym == nil {
				sym = b.checker.GetSymbolAtLocation(name)
			}
			module, targetName := b.target(sym)
			b.payload.References = append(b.payload.References, factReference{
				Name:         name.Text(),
				Start:        b.startOf(name),
				Length:       name.End() - b.startOf(name),
				Target:       b.lookup(sym),
				TargetModule: module,
				TargetName:   targetName,
			})
		}
		return
	case ast.IsCallExpression(node):
		b.call(node)
	case node.Kind == ast.KindTaggedTemplateExpression:
		b.taggedCall(node)
	case ast.IsNumericLiteral(node):
		b.expression(node, "number")
	case ast.IsBooleanLiteral(node):
		b.expression(node, "boolean")
	case ast.IsBinaryExpression(node):
		b.expression(node, "binary")
	}
	node.ForEachChild(func(child *ast.Node) bool {
		// 类型节点是整棵类型子树（TypeReference、KeywordTypeNode 等），
		// 直接跳过，不把里面的限定名或类型参数当成运行时引用。
		if ast.IsTypeNode(child) {
			return false
		}
		b.walk(child)
		return false
	})
}

func (b *factBuilder) reference(node *ast.Node) {
	sym := b.checker.GetSymbolAtLocation(node)
	module, name := b.target(sym)
	b.payload.References = append(b.payload.References, factReference{
		Name:         node.Text(),
		Start:        b.startOf(node),
		Length:       node.End() - b.startOf(node),
		Target:       b.lookup(sym),
		TargetModule: module,
		TargetName:   name,
	})
}

// target 返回符号最终声明的模块和名字。导入别名先解开，才能把 h 指到
// a.ts 里的 helper，而不是导入说明符本身。
func (b *factBuilder) target(sym *ast.Symbol) (module, name string) {
	if sym == nil {
		return "", ""
	}
	if sym.Flags&ast.SymbolFlagsAlias != 0 {
		sym = b.checker.GetAliasedSymbol(sym)
	}
	for _, decl := range sym.Declarations {
		file := ast.GetSourceFileOfNode(decl)
		if file == nil {
			continue
		}
		if strings.HasSuffix(strings.ToLower(file.FileName()), ".json") {
			return b.normalizeModule(file.FileName()), "default"
		}
		if ast.IsExportAssignment(decl) || ast.HasSyntacticModifier(decl, ast.ModifierFlagsDefault) {
			return b.normalizeModule(file.FileName()), "default"
		}
		if declName := decl.Name(); declName != nil {
			if declName.Kind == ast.KindPrivateIdentifier {
				if ownerID, raw, ok := b.privateOwnerClassID(sym); ok && ownerID > 0 {
					return b.normalizeModule(file.FileName()), privateMemberName(ownerID, raw)
				}
			}
			if prefix := namespacePrefixForNode(decl); prefix != "" && !ast.IsModuleDeclaration(decl) {
				return b.normalizeModule(file.FileName()), prefix + declName.Text()
			}
			return b.normalizeModule(file.FileName()), declName.Text()
		}
	}
	return "", ""
}

func (b *factBuilder) call(node *ast.Node) {
	call := node.AsCallExpression()
	if call.QuestionDotToken != nil {
		// 可选调用不登记成普通直接调用：被调用者是联合类型，能力检查与降低按
		// 语法结点和存储类型处理。登记成普通调用会让事实校验把联合被调用者
		// 当成内部故障。
		return
	}
	callee := 0
	module, name := "", ""
	if ast.IsIdentifier(call.Expression) {
		sym := b.checker.GetSymbolAtLocation(call.Expression)
		callee = b.lookup(sym)
		module, name = b.target(sym)
	} else if ast.IsPropertyAccessExpression(call.Expression) {
		access := call.Expression.AsPropertyAccessExpression()
		if access.Name() != nil {
			sym := b.checker.GetSymbolAtLocation(access.Name())
			callee = b.lookup(sym)
			module, name = b.target(sym)
		}
	}
	item := factCall{
		Start:        b.startOf(node),
		Length:       node.End() - b.startOf(node),
		Callee:       callee,
		CalleeModule: module,
		CalleeName:   name,
		Result:       b.typeOf(b.checker.GetTypeAtLocation(node)),
	}
	if call.Arguments != nil {
		for _, arg := range call.Arguments.Nodes {
			if arg.Kind == ast.KindSpreadElement {
				item.HasSpread = true
			}
			item.Arguments = append(item.Arguments, b.typeOf(b.checker.GetTypeAtLocation(arg)))
		}
	}
	b.payload.Calls = append(b.payload.Calls, item)
	b.expression(node, "call")
}

func (b *factBuilder) taggedCall(node *ast.Node) {
	te := node.AsTaggedTemplateExpression()
	callee := 0
	module, name := "", ""
	if ast.IsIdentifier(te.Tag) {
		sym := b.checker.GetSymbolAtLocation(te.Tag)
		callee = b.lookup(sym)
		module, name = b.target(sym)
	} else if ast.IsPropertyAccessExpression(te.Tag) {
		access := te.Tag.AsPropertyAccessExpression()
		if access.Name() != nil {
			sym := b.checker.GetSymbolAtLocation(access.Name())
			callee = b.lookup(sym)
			module, name = b.target(sym)
		}
	}
	args := []factType{{Kind: "array", Element: &factType{Kind: "string"}}}
	if te.Template != nil && te.Template.Kind == ast.KindTemplateExpression {
		tpl := te.Template.AsTemplateExpression()
		if tpl.TemplateSpans != nil {
			for _, spanNode := range tpl.TemplateSpans.Nodes {
				span := spanNode.AsTemplateSpan()
				if span.Expression != nil {
					args = append(args, b.typeOf(b.checker.GetTypeAtLocation(span.Expression)))
				}
			}
		}
	}
	b.payload.Calls = append(b.payload.Calls, factCall{
		Start:        b.startOf(node),
		Length:       node.End() - b.startOf(node),
		Callee:       callee,
		CalleeModule: module,
		CalleeName:   name,
		Arguments:    args,
		Result:       b.typeOf(b.checker.GetTypeAtLocation(node)),
	})
	b.expression(node, "call")
}

func (b *factBuilder) expression(node *ast.Node, kind string) {
	b.payload.Expressions = append(b.payload.Expressions, factExpression{
		Start:  b.startOf(node),
		Length: node.End() - b.startOf(node),
		Kind:   kind,
		Type:   b.typeOf(b.checker.GetTypeAtLocation(node)),
	})
}

// typePredicateOf 提取函数或方法签名的用户类型守卫谓词（如 x is T、this is T、asserts x is T）。
func (b *factBuilder) typePredicateOf(sig *checker.Signature) *factTypePredicate {
	if sig == nil {
		return nil
	}
	tp := b.checker.GetTypePredicateOfSignature(sig)
	if tp == nil {
		return nil
	}
	var kind string
	switch tp.Kind() {
	case checker.TypePredicateKindIdentifier:
		kind = "identifier"
	case checker.TypePredicateKindThis:
		kind = "this"
	case checker.TypePredicateKindAssertsIdentifier:
		kind = "asserts-identifier"
	case checker.TypePredicateKindAssertsThis:
		kind = "asserts-this"
	default:
		return nil
	}
	out := &factTypePredicate{
		Kind:           kind,
		ParameterName:  tp.ParameterName(),
		ParameterIndex: int(tp.ParameterIndex()),
	}
	if tp.Type() != nil {
		t := b.typeOf(tp.Type())
		out.Type = &t
	}
	return out
}

// typeOf 把上游类型压成结构化摘要。用标志位判断标量，用属性和签名展开对象、
// 数组、元组与函数；遇到递归类型或超出预算时退回名字或 other，避免事实无限
// 增长。上游 *checker.Type 只在本次调用内使用，不会进入返回的 JSON。
func (b *factBuilder) typeOf(t *checker.Type) factType {
	tb := &factTypeBuilder{
		parent:       b,
		checker:      b.checker,
		stdlibByFile: b.stdlibByFile,
		active:       make(map[*checker.Type]bool),
	}
	return tb.build(t, 0)
}

type factTypeBuilder struct {
	parent       *factBuilder
	checker      *checker.Checker
	stdlibByFile map[string]string
	active       map[*checker.Type]bool
	nodes        int
}

const (
	maxFactTypeDepth      = 128
	maxFactTypeNodes      = 8192
	maxFactTypeProperties = 32
)

func (b *factTypeBuilder) build(t *checker.Type, depth int) factType {
	if t == nil {
		return factType{Kind: "other"}
	}
	isObj := t.Flags()&checker.TypeFlagsObject != 0
	if isObj {
		if id, ok := b.parent.typeTableByPtr[t]; ok {
			return factType{Kind: "ref", Ref: id, Name: b.symbolName(t)}
		}
		if b.active[t] {
			id := b.parent.allocTypeID()
			b.parent.typeTableByPtr[t] = id
			return factType{Kind: "ref", Ref: id, Name: b.symbolName(t)}
		}
	}
	if depth > maxFactTypeDepth || b.nodes >= maxFactTypeNodes {
		return b.fallback(t)
	}
	if isObj {
		b.active[t] = true
	}
	b.nodes++
	out := b.buildInner(t, depth)
	if isObj {
		delete(b.active, t)
		if id, cyclic := b.parent.typeTableByPtr[t]; cyclic {
			b.parent.setTypeEntry(id, out)
			return factType{Kind: "ref", Ref: id, Name: b.symbolName(t)}
		}
	}
	return out
}

func (b *factTypeBuilder) buildInner(t *checker.Type, depth int) factType {

	flags := t.Flags()
	if flags&checker.TypeFlagsUnion != 0 {
		members := t.AsUnionOrIntersectionType().Types()
		if iterRes, ok := b.builtinIteratorResultUnion(members, depth); ok {
			return iterRes
		}
		// 联合里同种标量（包括 string/number/boolean 字面量联合，以及上游把
		// boolean 拆成的 false | true）在运行时共享同一底层标量类型，按种类去重。
		// 若全部成员去重后仅余一个标量，则直接坍缩为该标量类型。
		var dedup []factType
		scalarIdx := make(map[string]int, 5)
		scalarWidened := make(map[string]bool, 5)
		scalarLits := make(map[string][]string, 3)
		for _, member := range members {
			built := b.build(member, depth+1)
			switch built.Kind {
			case "number", "boolean", "string", "null", "undefined":
				if built.Kind == "number" || built.Kind == "string" {
					if built.HasLiteral {
						if !scalarWidened[built.Kind] {
							scalarLits[built.Kind] = append(scalarLits[built.Kind], built.Literal)
						}
					} else {
						scalarWidened[built.Kind] = true
						delete(scalarLits, built.Kind)
					}
				}
				if idx, exists := scalarIdx[built.Kind]; exists {
					// 多个同种标量字面量合并后不再是单一字面量。
					dedup[idx].Literal = ""
					dedup[idx].HasLiteral = false
					continue
				}
				scalarIdx[built.Kind] = len(dedup)
			}
			dedup = append(dedup, built)
		}
		for kind, lits := range scalarLits {
			if scalarWidened[kind] || len(lits) < 2 {
				continue
			}
			if idx, ok := scalarIdx[kind]; ok && !dedup[idx].HasLiteral {
				seenLit := make(map[string]bool, len(lits))
				uniq := make([]string, 0, len(lits))
				for _, v := range lits {
					if !seenLit[v] {
						seenLit[v] = true
						uniq = append(uniq, v)
					}
				}
				if len(uniq) >= 2 {
					dedup[idx].LiteralValues = uniq
				}
			}
		}
		if len(dedup) == 1 {
			return dedup[0]
		}
		return factType{Kind: "union", Members: dedup}
	}
	if flags&checker.TypeFlagsIntersection != 0 {
		members := t.AsUnionOrIntersectionType().Types()
		if len(members) < 2 {
			return b.fallback(t)
		}
		out := factType{Kind: "intersection"}
		for _, member := range members {
			out.Members = append(out.Members, b.build(member, depth+1))
		}
		return out
	}

	switch {
	case flags&checker.TypeFlagsNumberLiteral != 0:
		lit := ""
		if v, ok := t.AsLiteralType().Value().(jsnum.Number); ok {
			lit = v.String()
		}
		return factType{Kind: "number", Literal: lit, HasLiteral: true}
	case flags&checker.TypeFlagsNumberLike != 0:
		return factType{Kind: "number"}
	case flags&checker.TypeFlagsBooleanLiteral != 0:
		lit := "false"
		if v, ok := t.AsLiteralType().Value().(bool); ok && v {
			lit = "true"
		}
		return factType{Kind: "boolean", Literal: lit, HasLiteral: true}
	case flags&checker.TypeFlagsBooleanLike != 0:
		return factType{Kind: "boolean"}
	case flags&checker.TypeFlagsStringLiteral != 0:
		lit, _ := t.AsLiteralType().Value().(string)
		return factType{Kind: "string", Literal: lit, HasLiteral: true}
	case flags&checker.TypeFlagsStringLike != 0:
		return factType{Kind: "string"}
	case flags&checker.TypeFlagsVoid != 0:
		return factType{Kind: "void"}
	case flags&checker.TypeFlagsAny != 0:
		return factType{Kind: "any"}
	case flags&checker.TypeFlagsUnknown != 0:
		return factType{Kind: "unknown"}
	case flags&checker.TypeFlagsNull != 0:
		return factType{Kind: "null"}
	case flags&checker.TypeFlagsUndefined != 0:
		return factType{Kind: "undefined"}
	case flags&checker.TypeFlagsNever != 0:
		return factType{Kind: "never"}
	case flags&checker.TypeFlagsBigIntLike != 0:
		return factType{Kind: "bigint"}
	case flags&checker.TypeFlagsESSymbolLike != 0:
		return factType{Kind: "symbol"}
	case flags&checker.TypeFlagsTypeParameter != 0:
		if t.AsTypeParameter().IsThisType() {
			if base := b.checker.GetBaseConstraintOfType(t); base != nil {
				return b.build(base, depth+1)
			}
		}
		if name := b.symbolName(t); name != "" {
			out := factType{Kind: "type-parameter", Name: name}
			if !b.active[t] {
				if base := b.checker.GetBaseConstraintOfType(t); base != nil {
					b.active[t] = true
					c := b.build(base, depth+1)
					delete(b.active, t)
					if c.Kind != "other" && c.Kind != "any" {
						out.Constraint = &c
					}
				}
			}
			return out
		}
		return b.fallback(t)
	case flags&checker.TypeFlagsNonPrimitive != 0:
		return factType{Kind: "non-primitive"}
	case flags&checker.TypeFlagsObject != 0:
		return b.object(t, depth+1)
	}
	return b.fallback(t)
}

func isTypeLevelTypeNode(node *ast.Node) bool {
	for node != nil && node.Kind == ast.KindParenthesizedType {
		node = node.AsParenthesizedTypeNode().Type
	}
	if node == nil {
		return false
	}
	switch node.Kind {
	case ast.KindConditionalType, ast.KindInferType, ast.KindMappedType,
		ast.KindTypeOperator, ast.KindIndexedAccessType, ast.KindTemplateLiteralType,
		ast.KindTypeQuery:
		return true
	case ast.KindTypeReference:
		ref := node.AsTypeReferenceNode()
		return ref.TypeArguments != nil && len(ref.TypeArguments.Nodes) > 0
	case ast.KindTupleType:
		tn := node.AsTupleTypeNode()
		if tn.Elements != nil {
			for _, el := range tn.Elements.Nodes {
				switch el.Kind {
				case ast.KindRestType, ast.KindOptionalType, ast.KindNamedTupleMember:
					return true
				}
			}
		}
	}
	return false
}

func makeOptionalFactType(t factType) factType {
	if t.Kind == "undefined" {
		return t
	}
	if t.Kind == "union" {
		for i := range t.Members {
			if t.Members[i].Kind == "undefined" {
				return t
			}
		}
		out := t
		out.Members = append(append([]factType(nil), t.Members...), factType{Kind: "undefined"})
		return out
	}
	return factType{Kind: "union", Members: []factType{t, {Kind: "undefined"}}}
}

func (b *factBuilder) typeFromNode(node *ast.Node, typeParams map[string]bool, depth int) factType {
	if node == nil || depth > 32 {
		return factType{Kind: "other"}
	}
	switch node.Kind {
	case ast.KindParenthesizedType:
		return b.typeFromNode(node.AsParenthesizedTypeNode().Type, typeParams, depth+1)
	case ast.KindNumberKeyword:
		return factType{Kind: "number"}
	case ast.KindStringKeyword:
		return factType{Kind: "string"}
	case ast.KindBooleanKeyword:
		return factType{Kind: "boolean"}
	case ast.KindVoidKeyword:
		return factType{Kind: "void"}
	case ast.KindAnyKeyword:
		return factType{Kind: "any"}
	case ast.KindUnknownKeyword:
		return factType{Kind: "unknown"}
	case ast.KindNullKeyword:
		return factType{Kind: "null"}
	case ast.KindUndefinedKeyword:
		return factType{Kind: "undefined"}
	case ast.KindNeverKeyword:
		return factType{Kind: "never"}
	case ast.KindBigIntKeyword:
		return factType{Kind: "bigint"}
	case ast.KindSymbolKeyword:
		return factType{Kind: "symbol"}
	case ast.KindObjectKeyword:
		return factType{Kind: "non-primitive"}
	case ast.KindLiteralType:
		lit := node.AsLiteralTypeNode().Literal
		if lit == nil {
			return factType{Kind: "other"}
		}
		switch lit.Kind {
		case ast.KindStringLiteral, ast.KindNoSubstitutionTemplateLiteral:
			return factType{Kind: "string", Literal: lit.Text(), HasLiteral: true}
		case ast.KindNumericLiteral:
			return factType{Kind: "number", Literal: lit.Text(), HasLiteral: true}
		case ast.KindTrueKeyword:
			return factType{Kind: "boolean", Literal: "true", HasLiteral: true}
		case ast.KindFalseKeyword:
			return factType{Kind: "boolean", Literal: "false", HasLiteral: true}
		case ast.KindNullKeyword:
			return factType{Kind: "null"}
		}
		return b.typeOf(b.checker.GetTypeAtLocation(node))
	case ast.KindConditionalType:
		cn := node.AsConditionalTypeNode()
		check := b.typeFromNode(cn.CheckType, typeParams, depth+1)
		extends := b.typeFromNode(cn.ExtendsType, typeParams, depth+1)
		trueParams := typeParams
		inferNames := collectASTInferNames(cn.ExtendsType)
		if len(inferNames) > 0 {
			trueParams = make(map[string]bool, len(typeParams)+len(inferNames))
			for k, v := range typeParams {
				trueParams[k] = v
			}
			for _, name := range inferNames {
				trueParams[name] = true
			}
		}
		trueT := b.typeFromNode(cn.TrueType, trueParams, depth+1)
		falseT := b.typeFromNode(cn.FalseType, typeParams, depth+1)
		return factType{
			Kind:        "conditional",
			CheckType:   &check,
			ExtendsType: &extends,
			TrueType:    &trueT,
			FalseType:   &falseT,
		}
	case ast.KindInferType:
		in := node.AsInferTypeNode()
		name := ""
		var constraint *factType
		if in.TypeParameter != nil {
			tp := in.TypeParameter.AsTypeParameterDeclaration()
			if in.TypeParameter.Name() != nil {
				name = in.TypeParameter.Name().Text()
			}
			if tp.Constraint != nil {
				c := b.typeFromNode(tp.Constraint, typeParams, depth+1)
				constraint = &c
			}
		}
		return factType{Kind: "infer", Name: name, Constraint: constraint}
	case ast.KindMappedType:
		mn := node.AsMappedTypeNode()
		paramName := ""
		var constraint factType
		if mn.TypeParameter != nil {
			tp := mn.TypeParameter.AsTypeParameterDeclaration()
			if mn.TypeParameter.Name() != nil {
				paramName = mn.TypeParameter.Name().Text()
			}
			if tp.Constraint != nil {
				constraint = b.typeFromNode(tp.Constraint, typeParams, depth+1)
			}
		}
		innerParams := make(map[string]bool, len(typeParams)+1)
		for k, v := range typeParams {
			innerParams[k] = v
		}
		if paramName != "" {
			innerParams[paramName] = true
		}
		var nameType *factType
		if mn.NameType != nil {
			nt := b.typeFromNode(mn.NameType, innerParams, depth+1)
			nameType = &nt
		}
		var elem factType
		if mn.Type != nil {
			elem = b.typeFromNode(mn.Type, innerParams, depth+1)
		} else {
			elem = factType{Kind: "any"}
		}
		roMod := ""
		if mn.ReadonlyToken != nil {
			if mn.ReadonlyToken.Kind == ast.KindMinusToken {
				roMod = "-"
			} else {
				roMod = "+"
			}
		}
		optMod := ""
		if mn.QuestionToken != nil {
			if mn.QuestionToken.Kind == ast.KindMinusToken {
				optMod = "-"
			} else {
				optMod = "+"
			}
		}
		return factType{
			Kind:        "mapped",
			TypeParam:   paramName,
			Constraint:  &constraint,
			NameType:    nameType,
			Element:     &elem,
			ReadonlyMod: roMod,
			OptionalMod: optMod,
		}
	case ast.KindTypeOperator:
		op := node.AsTypeOperatorNode()
		switch op.Operator {
		case ast.KindKeyOfKeyword:
			el := b.typeFromNode(op.Type, typeParams, depth+1)
			return factType{Kind: "keyof", Element: &el}
		case ast.KindReadonlyKeyword:
			return b.typeFromNode(op.Type, typeParams, depth+1)
		}
		return b.typeOf(b.checker.GetTypeAtLocation(node))
	case ast.KindIndexedAccessType:
		ia := node.AsIndexedAccessTypeNode()
		obj := b.typeFromNode(ia.ObjectType, typeParams, depth+1)
		key := b.typeFromNode(ia.IndexType, typeParams, depth+1)
		return factType{Kind: "indexed-access", Element: &obj, Key: &key}
	case ast.KindTemplateLiteralType:
		tl := node.AsTemplateLiteralTypeNode()
		texts := []string{""}
		if tl.Head != nil {
			texts[0] = tl.Head.Text()
		}
		var types []factType
		if tl.TemplateSpans != nil {
			for _, spanNode := range tl.TemplateSpans.Nodes {
				span := spanNode.AsTemplateLiteralTypeSpan()
				types = append(types, b.typeFromNode(span.Type, typeParams, depth+1))
				if span.Literal != nil {
					texts = append(texts, span.Literal.Text())
				} else {
					texts = append(texts, "")
				}
			}
		}
		return factType{Kind: "template-literal", TemplateTexts: texts, TemplateTypes: types}
	case ast.KindTypeReference:
		ref := node.AsTypeReferenceNode()
		name := ""
		if ref.TypeName != nil && ast.IsIdentifier(ref.TypeName) {
			name = ref.TypeName.Text()
		}
		if name != "" && (ref.TypeArguments == nil || len(ref.TypeArguments.Nodes) == 0) && typeParams[name] {
			return factType{Kind: "type-parameter", Name: name}
		}
		var args []factType
		if ref.TypeArguments != nil {
			for _, arg := range ref.TypeArguments.Nodes {
				args = append(args, b.typeFromNode(arg, typeParams, depth+1))
			}
		}
		if name == "Promise" && len(args) == 1 {
			el := args[0]
			return factType{Kind: "promise", Element: &el}
		}
		if (name == "Generator" || name == "IterableIterator") && len(args) >= 1 {
			el := args[0]
			return factType{Kind: "generator", Element: &el}
		}
		if (name == "AsyncGenerator" || name == "AsyncIterableIterator") && len(args) >= 1 {
			el := args[0]
			return factType{Kind: "async-generator", Element: &el}
		}
		if name == "Array" && len(args) == 1 {
			el := args[0]
			return factType{Kind: "array", Element: &el}
		}
		if name == "TemplateStringsArray" && len(args) == 0 {
			el := factType{Kind: "string"}
			return factType{Kind: "array", Element: &el}
		}
		if name != "" {
			return factType{Kind: "named", Name: name, TypeArgs: args}
		}
		return b.typeOf(b.checker.GetTypeAtLocation(node))
	case ast.KindArrayType:
		el := b.typeFromNode(node.AsArrayTypeNode().ElementType, typeParams, depth+1)
		return factType{Kind: "array", Element: &el}
	case ast.KindRestType:
		el := b.typeFromNode(node.AsRestTypeNode().Type, typeParams, depth+1)
		return factType{Kind: "rest", Element: &el}
	case ast.KindOptionalType:
		el := b.typeFromNode(node.AsOptionalTypeNode().Type, typeParams, depth+1)
		return makeOptionalFactType(el)
	case ast.KindNamedTupleMember:
		ntm := node.AsNamedTupleMember()
		el := b.typeFromNode(ntm.Type, typeParams, depth+1)
		if ntm.DotDotDotToken != nil {
			return factType{Kind: "rest", Element: &el}
		}
		if ntm.QuestionToken != nil {
			return makeOptionalFactType(el)
		}
		return el
	case ast.KindTypeQuery:
		tq := node.AsTypeQueryNode()
		res := b.typeOf(b.checker.GetTypeAtLocation(node))
		if res.Kind == "other" && tq.ExprName != nil {
			if sym := b.checker.GetSymbolAtLocation(tq.ExprName); sym != nil {
				res = b.typeOf(b.checker.GetTypeOfSymbolAtLocation(sym, tq.ExprName))
			}
		}
		if res.Kind == "other" && tq.ExprName != nil {
			if id := b.lookup(b.checker.GetSymbolAtLocation(tq.ExprName)); id != 0 {
				for i := range b.payload.Declarations {
					if b.payload.Declarations[i].ID == id && b.payload.Declarations[i].Type != nil {
						return *b.payload.Declarations[i].Type
					}
				}
			}
		}
		return res
	case ast.KindThisType:
		res := b.typeOf(b.checker.GetTypeAtLocation(node))
		if res.Kind != "other" {
			return res
		}
		for p := node.Parent; p != nil; p = p.Parent {
			if ast.IsClassLike(p) || ast.IsInterfaceDeclaration(p) {
				if name := p.Name(); name != nil {
					if sym := b.checker.GetSymbolAtLocation(name); sym != nil {
						return b.typeOf(b.checker.GetDeclaredTypeOfSymbol(sym))
					}
				}
				break
			}
		}
		return res
	case ast.KindTupleType:
		tn := node.AsTupleTypeNode()
		var elems []factType
		if tn.Elements != nil {
			for _, el := range tn.Elements.Nodes {
				elems = append(elems, b.typeFromNode(el, typeParams, depth+1))
			}
		}
		return factType{Kind: "tuple", Elements: elems}
	case ast.KindUnionType:
		un := node.AsUnionTypeNode()
		var members []factType
		if un.Types != nil {
			for _, m := range un.Types.Nodes {
				members = append(members, b.typeFromNode(m, typeParams, depth+1))
			}
		}
		return factType{Kind: "union", Members: members}
	case ast.KindIntersectionType:
		in := node.AsIntersectionTypeNode()
		var members []factType
		if in.Types != nil {
			for _, m := range in.Types.Nodes {
				members = append(members, b.typeFromNode(m, typeParams, depth+1))
			}
		}
		return factType{Kind: "intersection", Members: members}
	case ast.KindFunctionType:
		fn := node.AsFunctionTypeNode()
		var params []factField
		if fn.Parameters != nil {
			for _, p := range fn.Parameters.Nodes {
				pd := p.AsParameterDeclaration()
				pName := ""
				if p.Name() != nil {
					pName = p.Name().Text()
				}
				var pType factType
				if pd.Type != nil {
					pType = b.typeFromNode(pd.Type, typeParams, depth+1)
				} else {
					pType = factType{Kind: "any"}
				}
				params = append(params, factField{
					Name:     pName,
					Optional: pd.QuestionToken != nil,
					Rest:     pd.DotDotDotToken != nil,
					Type:     pType,
				})
			}
		}
		var res factType
		if fn.Type != nil {
			res = b.typeFromNode(fn.Type, typeParams, depth+1)
		} else {
			res = factType{Kind: "void"}
		}
		return factType{Kind: "function", Params: params, Result: &res}
	case ast.KindConstructorType:
		ct := node.AsConstructorTypeNode()
		sigTPs, _ := extractTypeParams(node)
		innerTPs := typeParams
		if len(sigTPs) > 0 {
			innerTPs = make(map[string]bool, len(typeParams)+len(sigTPs))
			for k, v := range typeParams {
				innerTPs[k] = v
			}
			for _, tp := range sigTPs {
				innerTPs[tp] = true
			}
		}
		var params []factField
		if ct.Parameters != nil {
			for _, p := range ct.Parameters.Nodes {
				pd := p.AsParameterDeclaration()
				pName := ""
				if p.Name() != nil {
					pName = p.Name().Text()
				}
				var pType factType
				if pd.Type != nil {
					pType = b.typeFromNode(pd.Type, innerTPs, depth+1)
				} else {
					pType = factType{Kind: "any"}
				}
				params = append(params, factField{
					Name:       pName,
					Optional:   pd.QuestionToken != nil,
					HasDefault: pd.Initializer != nil,
					Rest:       pd.DotDotDotToken != nil,
					Type:       pType,
				})
			}
		}
		var res factType
		if ct.Type != nil {
			res = b.typeFromNode(ct.Type, innerTPs, depth+1)
		} else {
			res = factType{Kind: "any"}
		}
		return factType{
			Kind: "constructor",
			ConstructSignatures: []factSignature{{
				Abstract:   ast.HasSyntacticModifier(node, ast.ModifierFlagsAbstract),
				TypeParams: sigTPs,
				Params:     params,
				Result:     &res,
			}},
		}
	case ast.KindTypeLiteral:
		tl := node.AsTypeLiteralNode()
		var props []factProperty
		var constructSigs []factSignature
		var callSigs []factSignature
		if tl.Members != nil {
			for _, m := range tl.Members.Nodes {
				switch m.Kind {
				case ast.KindPropertySignature:
					ps := m.AsPropertySignatureDeclaration()
					pName := propertyName(ps.Name())
					if pName == "" {
						continue
					}
					var pType factType
					if ps.Type != nil {
						pType = b.typeFromNode(ps.Type, typeParams, depth+1)
					} else {
						pType = factType{Kind: "any"}
					}
					props = append(props, factProperty{
						Name:     pName,
						Optional: ps.QuestionToken != nil,
						Readonly: ast.HasSyntacticModifier(m, ast.ModifierFlagsReadonly),
						Type:     pType,
					})
				case ast.KindConstructSignature, ast.KindCallSignature:
					sigTPs, _ := extractTypeParams(m)
					innerTPs := typeParams
					if len(sigTPs) > 0 {
						innerTPs = make(map[string]bool, len(typeParams)+len(sigTPs))
						for k, v := range typeParams {
							innerTPs[k] = v
						}
						for _, tp := range sigTPs {
							innerTPs[tp] = true
						}
					}
					var params []factField
					for _, p := range m.Parameters() {
						pd := p.AsParameterDeclaration()
						pName := ""
						if p.Name() != nil {
							pName = p.Name().Text()
						}
						var pType factType
						if pd.Type != nil {
							pType = b.typeFromNode(pd.Type, innerTPs, depth+1)
						} else {
							pType = factType{Kind: "any"}
						}
						params = append(params, factField{
							Name:       pName,
							Optional:   pd.QuestionToken != nil,
							HasDefault: pd.Initializer != nil,
							Rest:       pd.DotDotDotToken != nil,
							Type:       pType,
						})
					}
					var res factType
					if retNode := m.Type(); retNode != nil {
						res = b.typeFromNode(retNode, innerTPs, depth+1)
					} else {
						res = factType{Kind: "any"}
					}
					sig := factSignature{
						Abstract:   ast.HasSyntacticModifier(m, ast.ModifierFlagsAbstract),
						TypeParams: sigTPs,
						Params:     params,
						Result:     &res,
					}
					if m.Kind == ast.KindConstructSignature {
						constructSigs = append(constructSigs, sig)
					} else {
						callSigs = append(callSigs, sig)
					}
				}
			}
		}
		if len(callSigs) == 1 && len(constructSigs) == 0 && len(props) == 0 {
			return factType{
				Kind:   "function",
				Params: callSigs[0].Params,
				Result: callSigs[0].Result,
			}
		}
		return factType{Kind: "object", Properties: props, ConstructSignatures: constructSigs, CallSignatures: callSigs}
	case ast.KindImportType:
		return b.typeOf(b.checker.GetTypeAtLocation(node))
	default:
		return b.typeOf(b.checker.GetTypeAtLocation(node))
	}
}

func collectASTInferNames(node *ast.Node) []string {
	if node == nil {
		return nil
	}
	var names []string
	var walk func(*ast.Node)
	walk = func(n *ast.Node) {
		if n == nil {
			return
		}
		if n.Kind == ast.KindInferType {
			if tp := n.AsInferTypeNode().TypeParameter; tp != nil && tp.Name() != nil {
				names = append(names, tp.Name().Text())
			}
		}
		n.ForEachChild(func(child *ast.Node) bool {
			walk(child)
			return false
		})
	}
	walk(node)
	return names
}

// object 展开数组、元组、函数和普通对象。顺序有意义：元组和数组也是对象，
// 必须在普通属性展开之前识别；带调用签名的对象优先当作函数。
func (b *factTypeBuilder) object(t *checker.Type, depth int) factType {
	if checker.IsTupleType(t) {
		elements := b.checker.GetTypeArguments(t)
		if len(elements) == 0 {
			return b.fallback(t)
		}
		out := factType{Kind: "tuple"}
		for _, element := range elements {
			out.Elements = append(out.Elements, b.build(element, depth+1))
		}
		return out
	}
	if isBundledTypeName(t, "TemplateStringsArray") {
		element := factType{Kind: "string"}
		return factType{Kind: "array", Element: &element}
	}
	if b.checker.IsArrayType(t) {
		args := b.checker.GetTypeArguments(t)
		if len(args) == 0 {
			return b.fallback(t)
		}
		element := b.build(args[0], depth+1)
		return factType{Kind: "array", Element: &element}
	}
	callSigs := b.checker.GetSignaturesOfType(t, checker.SignatureKindCall)
	constructSigs := b.checker.GetSignaturesOfType(t, checker.SignatureKindConstruct)
	if len(callSigs) > 0 && len(constructSigs) == 0 {
		out := factType{Kind: "function"}
		out.Params, out.Result = b.signature(callSigs[0], depth+1)
		return out
	}
	if len(constructSigs) > 0 && !isBuiltinErrorType(t) && !isBundledTypeName(t, "ErrorConstructor", "TypeErrorConstructor", "RangeErrorConstructor", "SyntaxErrorConstructor", "ReferenceErrorConstructor", "PromiseConstructor", "ArrayConstructor", "MapConstructor", "SetConstructor", "ObjectConstructor", "FunctionConstructor") {
		out := factType{Kind: "constructor", Name: b.symbolName(t)}
		for _, cs := range constructSigs {
			params, res := b.signature(cs, depth+1)
			isAbs := false
			if cs.Declaration() != nil {
				isAbs = ast.HasSyntacticModifier(cs.Declaration(), ast.ModifierFlagsAbstract)
			}
			out.ConstructSignatures = append(out.ConstructSignatures, factSignature{
				Abstract: isAbs,
				Params:   params,
				Result:   res,
			})
		}
		for _, cs := range callSigs {
			params, res := b.signature(cs, depth+1)
			out.CallSignatures = append(out.CallSignatures, factSignature{
				Params: params,
				Result: res,
			})
		}
		for _, prop := range b.checker.GetPropertiesOfType(t) {
			if prop.Name == "prototype" || isBundledSymbol(prop) {
				continue
			}
			propName := prop.Name
			if ownerID, raw, isPriv := b.parent.privateOwnerClassID(prop); isPriv && ownerID > 0 {
				propName = privateMemberName(ownerID, raw)
			}
			if prop.Flags&ast.SymbolFlagsMethod != 0 {
				if depth <= 2 && len(out.Methods) < maxFactTypeProperties {
					mType := b.build(b.checker.GetTypeOfSymbol(prop), depth+1)
					if mType.Kind == "function" {
						out.Methods = append(out.Methods, factProperty{
							Name:     propName,
							Optional: prop.Flags&ast.SymbolFlagsOptional != 0,
							Type:     mType,
						})
					}
				}
				continue
			}
			if len(out.Properties) >= maxFactTypeProperties {
				break
			}
			propType := b.build(b.checker.GetTypeOfSymbol(prop), depth+1)
			out.Properties = append(out.Properties, factProperty{
				Name:     propName,
				Optional: prop.Flags&ast.SymbolFlagsOptional != 0,
				Readonly: prop.CheckFlags&ast.CheckFlagsReadonly != 0,
				Type:     propType,
			})
			for _, decl := range prop.Declarations {
				if ast.IsPropertyDeclaration(decl) && ast.HasSyntacticModifier(decl, ast.ModifierFlagsAccessor) && ast.HasSyntacticModifier(decl, ast.ModifierFlagsStatic) && !ast.HasSyntacticModifier(decl, ast.ModifierFlagsAbstract) {
					for p := decl.Parent; p != nil; p = p.Parent {
						if ast.IsClassLike(p) {
							if ownerID := b.parent.classIDOfNode(p); ownerID > 0 && len(out.Properties) < maxFactTypeProperties {
								out.Properties = append(out.Properties, factProperty{
									Name: fmt.Sprintf("$priv$%d$__acc_%s", ownerID, propName),
									Type: propType,
								})
							}
							break
						}
					}
					break
				}
			}
		}
		return out
	}
	if isBuiltinErrorType(t) {
		return factType{Kind: "error"}
	}
	if isBuiltinRegExpType(t) {
		return factType{
			Kind: "object",
			Name: "RegExp",
			Properties: []factProperty{
				{Name: "_pattern", Readonly: true, Type: factType{Kind: "string"}},
				{Name: "_regexBrand", Readonly: true, Type: factType{Kind: "string"}},
			},
		}
	}
	if elem, ok := b.builtinPromiseType(t, depth); ok {
		return factType{Kind: "promise", Element: &elem}
	}
	if elem, ok := b.builtinGeneratorType(t, depth); ok {
		return factType{Kind: "generator", Element: &elem}
	}
	if elem, ok := b.builtinAsyncGeneratorType(t, depth); ok {
		return factType{Kind: "async-generator", Element: &elem}
	}
	if iterRes, ok := b.builtinIteratorYieldResultType(t, depth); ok {
		return iterRes
	}
	if coll, ok := b.stdlibCollectionType(t, depth); ok {
		return coll
	}
	if handle, ok := b.stdlibOpaqueHandleType(t, depth); ok {
		return handle
	}

	out := factType{Kind: "object"}
	if name := b.symbolName(t); name != "" {
		out.Name = name
		if t.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			for _, arg := range b.checker.GetTypeArguments(t) {
				out.TypeArgs = append(out.TypeArgs, b.build(arg, depth+1))
			}
		}
	}
	for _, prop := range b.checker.GetPropertiesOfType(t) {
		propName := prop.Name
		if ownerID, raw, isPriv := b.parent.privateOwnerClassID(prop); isPriv && ownerID > 0 {
			propName = privateMemberName(ownerID, raw)
		}
		isClassOrMod := t.Symbol() != nil && (t.Symbol().Flags&ast.SymbolFlagsClass != 0 || t.Symbol().Flags&ast.SymbolFlagsValueModule != 0)
		if prop.Flags&ast.SymbolFlagsMethod != 0 {
			if depth <= 2 && !isBundledSymbol(prop) && len(out.Methods) < maxFactTypeProperties {
				mType := b.build(b.checker.GetTypeOfSymbol(prop), depth+1)
				if mType.Kind == "function" {
					out.Methods = append(out.Methods, factProperty{
						Name:     propName,
						Optional: prop.Flags&ast.SymbolFlagsOptional != 0,
						Type:     mType,
					})
				}
			}
			if isClassOrMod || t.ObjectFlags()&checker.ObjectFlagsAnonymous == 0 {
				continue
			}
		}
		if isBundledErrorCause(prop) {
			continue
		}
		if len(out.Properties) >= maxFactTypeProperties {
			break
		}
		propType := b.build(b.checker.GetTypeOfSymbol(prop), depth+1)
		if isBundledPromiseRejectedReason(t, prop) {
			propType = factType{Kind: "error"}
		}
		readonlyProp := prop.CheckFlags&ast.CheckFlagsReadonly != 0
		if !readonlyProp {
			for _, decl := range prop.Declarations {
				if ast.HasSyntacticModifier(decl, ast.ModifierFlagsReadonly) {
					readonlyProp = true
					break
				}
			}
		}
		out.Properties = append(out.Properties, factProperty{
			Name:     propName,
			Optional: prop.Flags&ast.SymbolFlagsOptional != 0,
			Readonly: readonlyProp,
			Type:     propType,
		})
		for _, decl := range prop.Declarations {
			if ast.IsPropertyDeclaration(decl) && ast.HasSyntacticModifier(decl, ast.ModifierFlagsAccessor) && !ast.HasSyntacticModifier(decl, ast.ModifierFlagsStatic) && !ast.HasSyntacticModifier(decl, ast.ModifierFlagsAbstract) {
				for p := decl.Parent; p != nil; p = p.Parent {
					if ast.IsClassLike(p) {
						if ownerID := b.parent.classIDOfNode(p); ownerID > 0 && len(out.Properties) < maxFactTypeProperties {
							out.Properties = append(out.Properties, factProperty{
								Name: fmt.Sprintf("$priv$%d$__acc_%s", ownerID, propName),
								Type: propType,
							})
						}
						break
					}
				}
				break
			}
		}
	}
	return out
}

func (b *factBuilder) emitAutoAccessor(classNode *ast.Node, classID int, className string, instType factType, m *ast.Node, pName string, pType factType, isStatic, isAbstractProp bool) int {
	start := b.startOf(m)
	length := m.End() - start
	backingName := fmt.Sprintf("$priv$%d$__acc_%s", classID, pName)
	backingIdx := -1
	if !isAbstractProp {
		b.nextID++
		backingID := b.nextID
		dKind := "field"
		if isStatic {
			dKind = "static-field"
		}
		pTypeCopy := pType
		backingIdx = len(b.payload.Declarations)
		b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
			ID:      backingID,
			Module:  b.file.FileName(),
			Owner:   classID,
			Static:  isStatic,
			Kind:    dKind,
			Name:    backingName,
			Start:   start,
			Length:  length,
			Type:    &pTypeCopy,
			Mutable: true,
		})
	}
	var recvNode factNode
	if isStatic {
		ctorType := b.typeOf(b.checker.GetTypeAtLocation(classNode))
		recvNode = factNode{
			Kind:   "Identifier",
			Name:   className,
			Target: classID,
			Type:   &ctorType,
			Start:  start,
			Length: length,
		}
	} else {
		instCopy := instType
		recvNode = factNode{
			Kind:   "ThisKeyword",
			Type:   &instCopy,
			Start:  start,
			Length: length,
		}
	}
	b.nextID++
	getID := b.nextID
	getRes := pType
	getDecl := factDeclaration{
		ID:       getID,
		Module:   b.file.FileName(),
		Owner:    classID,
		Static:   isStatic,
		Abstract: isAbstractProp,
		Accessor: "get",
		Kind:     "method",
		Name:     pName,
		Start:    start,
		Length:   length,
		Result:   &getRes,
	}
	if !isAbstractProp {
		propTypeCopy := pType
		getDecl.Body = &factNode{
			Kind:   "Block",
			Start:  start,
			Length: length,
			Children: []factNode{{
				Kind:   "ReturnStatement",
				Start:  start,
				Length: length,
				Children: []factNode{{
					Kind:     "PropertyAccessExpression",
					Name:     backingName,
					Type:     &propTypeCopy,
					Start:    start,
					Length:   length,
					Children: []factNode{recvNode},
				}},
			}},
		}
	}
	b.payload.Declarations = append(b.payload.Declarations, getDecl)

	b.nextID++
	paramID := b.nextID
	paramTypeCopy := pType
	b.payload.Declarations = append(b.payload.Declarations, factDeclaration{
		ID:     paramID,
		Module: b.file.FileName(),
		Kind:   "parameter",
		Name:   "$v",
		Start:  start,
		Length: length,
		Type:   &paramTypeCopy,
	})
	b.nextID++
	setID := b.nextID
	voidT := factType{Kind: "void"}
	setDecl := factDeclaration{
		ID:         setID,
		Module:     b.file.FileName(),
		Owner:      classID,
		Static:     isStatic,
		Abstract:   isAbstractProp,
		Accessor:   "set",
		Kind:       "method",
		Name:       pName,
		Start:      start,
		Length:     length,
		Result:     &voidT,
		Parameters: []int{paramID},
	}
	if !isAbstractProp {
		lhsTypeCopy := pType
		rhsTypeCopy := pType
		assignTypeCopy := pType
		setDecl.Body = &factNode{
			Kind:   "Block",
			Start:  start,
			Length: length,
			Children: []factNode{{
				Kind:   "ExpressionStatement",
				Start:  start,
				Length: length,
				Children: []factNode{{
					Kind:   "BinaryExpression",
					Op:     "=",
					Type:   &assignTypeCopy,
					Start:  start,
					Length: length,
					Children: []factNode{
						{
							Kind:     "PropertyAccessExpression",
							Name:     backingName,
							Type:     &lhsTypeCopy,
							Start:    start,
							Length:   length,
							Children: []factNode{recvNode},
						},
						{
							Kind:   "Identifier",
							Name:   "$v",
							Target: paramID,
							Type:   &rhsTypeCopy,
							Start:  start,
							Length: length,
						},
					},
				}},
			}},
		}
	}
	b.payload.Declarations = append(b.payload.Declarations, setDecl)
	return backingIdx
}

func isSymbolIteratorName(nameNode *ast.Node) bool {
	if nameNode == nil || nameNode.Kind != ast.KindComputedPropertyName {
		return false
	}
	expr := nameNode.AsComputedPropertyName().Expression
	if expr == nil || !ast.IsPropertyAccessExpression(expr) {
		return false
	}
	pa := expr.AsPropertyAccessExpression()
	if pa.Expression == nil || pa.Expression.Kind != ast.KindIdentifier || pa.Expression.Text() != "Symbol" {
		return false
	}
	return pa.Name() != nil && pa.Name().Text() == "iterator"
}

func isSymbolAsyncIteratorName(nameNode *ast.Node) bool {
	return isSymbolPropertyName(nameNode, "asyncIterator")
}

func isSymbolDisposeName(nameNode *ast.Node) bool {
	return isSymbolPropertyName(nameNode, "dispose")
}

func isSymbolAsyncDisposeName(nameNode *ast.Node) bool {
	return isSymbolPropertyName(nameNode, "asyncDispose")
}

func isSymbolPropertyName(nameNode *ast.Node, prop string) bool {
	if nameNode == nil || nameNode.Kind != ast.KindComputedPropertyName {
		return false
	}
	expr := nameNode.AsComputedPropertyName().Expression
	if expr == nil || !ast.IsPropertyAccessExpression(expr) {
		return false
	}
	pa := expr.AsPropertyAccessExpression()
	if pa.Expression == nil || pa.Expression.Kind != ast.KindIdentifier || pa.Expression.Text() != "Symbol" {
		return false
	}
	return pa.Name() != nil && pa.Name().Text() == prop
}

func varListKind(flags ast.NodeFlags) string {
	switch flags & ast.NodeFlagsBlockScoped {
	case ast.NodeFlagsAwaitUsing:
		return "await-using"
	case ast.NodeFlagsUsing:
		return "using"
	case ast.NodeFlagsConst:
		return "const"
	case ast.NodeFlagsLet:
		return "let"
	default:
		return "var"
	}
}

func isBundledTypeName(t *checker.Type, names ...string) bool {
	sym := t.Symbol()
	if sym == nil {
		return false
	}
	matched := false
	for _, n := range names {
		if sym.Name == n {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}

func makeIteratorResultFactType(valType factType) factType {
	optVal := valType
	if valType.Kind != "undefined" {
		hasUndef := false
		if valType.Kind == "union" {
			for _, m := range valType.Members {
				if m.Kind == "undefined" {
					hasUndef = true
					break
				}
			}
		}
		if !hasUndef {
			optVal = factType{Kind: "union", Members: []factType{valType, {Kind: "undefined"}}}
		}
	}
	return factType{
		Kind: "object",
		Name: "IteratorResult",
		Properties: []factProperty{
			{Name: "done", Type: factType{Kind: "boolean"}},
			{Name: "value", Type: optVal},
		},
	}
}

func (b *factTypeBuilder) builtinGeneratorType(t *checker.Type, depth int) (factType, bool) {
	if !isBundledTypeName(t, "Generator", "IterableIterator") {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(t)
	if len(args) < 1 {
		return factType{}, false
	}
	return b.build(args[0], depth+1), true
}

func (b *factTypeBuilder) builtinAsyncGeneratorType(t *checker.Type, depth int) (factType, bool) {
	if !isBundledTypeName(t, "AsyncGenerator", "AsyncIterableIterator") {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(t)
	if len(args) < 1 {
		return factType{}, false
	}
	return b.build(args[0], depth+1), true
}

func (b *factTypeBuilder) builtinIteratorYieldResultType(t *checker.Type, depth int) (factType, bool) {
	if !isBundledTypeName(t, "IteratorYieldResult") {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(t)
	if len(args) < 1 {
		return factType{}, false
	}
	return makeIteratorResultFactType(b.build(args[0], depth+1)), true
}

func (b *factTypeBuilder) builtinIteratorResultUnion(members []*checker.Type, depth int) (factType, bool) {
	if len(members) != 2 {
		return factType{}, false
	}
	var yieldMember *checker.Type
	var hasReturn bool
	for _, m := range members {
		if isBundledTypeName(m, "IteratorYieldResult") {
			yieldMember = m
		} else if isBundledTypeName(m, "IteratorReturnResult") {
			hasReturn = true
		}
	}
	if yieldMember == nil || !hasReturn {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(yieldMember)
	if len(args) < 1 {
		return factType{}, false
	}
	return makeIteratorResultFactType(b.build(args[0], depth+1)), true
}

func (b *factTypeBuilder) builtinPromiseType(t *checker.Type, depth int) (factType, bool) {
	if !isBundledTypeName(t, "Promise") {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(t)
	if len(args) != 1 {
		return factType{}, false
	}
	return b.build(args[0], depth+1), true
}

func isBundledPromiseRejectedReason(t *checker.Type, prop *ast.Symbol) bool {
	if prop == nil || prop.Name != "reason" {
		return false
	}
	sym := t.Symbol()
	if sym == nil || sym.Name != "PromiseRejectedResult" {
		return false
	}
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}

func isBundledErrorCause(prop *ast.Symbol) bool {
	if prop == nil || prop.Name != "cause" {
		return false
	}
	for _, decl := range prop.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}

func isBuiltinErrorType(t *checker.Type) bool {
	sym := t.Symbol()
	if sym == nil {
		return false
	}
	switch sym.Name {
	case "Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError":
	default:
		return false
	}
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}

func isBuiltinRegExpType(t *checker.Type) bool {
	sym := t.Symbol()
	if sym == nil || sym.Name != "RegExp" {
		return false
	}
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}

func (b *factTypeBuilder) stdlibCollectionType(t *checker.Type, depth int) (factType, bool) {
	if len(b.stdlibByFile) == 0 {
		return factType{}, false
	}
	sym := t.Symbol()
	if sym == nil {
		return factType{}, false
	}
	if sym.Name == "StringBuilder" {
		for _, decl := range sym.Declarations {
			if file := ast.GetSourceFileOfNode(decl); file != nil {
				if b.stdlibByFile[file.FileName()] == "@tynel/text" {
					return factType{Kind: "stringBuilder"}, true
				}
			}
		}
		return factType{}, false
	}
	if sym.Name == "Bytes" {
		for _, decl := range sym.Declarations {
			if file := ast.GetSourceFileOfNode(decl); file != nil {
				if b.stdlibByFile[file.FileName()] == "@tynel/bytes" {
					return factType{Kind: "bytes"}, true
				}
			}
		}
		return factType{}, false
	}
	if t.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return factType{}, false
	}
	if sym.Name != "List" && sym.Name != "Map" && sym.Name != "Set" {
		return factType{}, false
	}
	fromCollections := false
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil {
			if b.stdlibByFile[file.FileName()] == "@tynel/collections" {
				fromCollections = true
				break
			}
		}
	}
	if !fromCollections {
		return factType{}, false
	}
	args := b.checker.GetTypeArguments(t)
	switch sym.Name {
	case "List":
		if len(args) != 1 {
			return factType{}, false
		}
		elem := b.build(args[0], depth+1)
		return factType{Kind: "list", Element: &elem}, true
	case "Set":
		if len(args) != 1 {
			return factType{}, false
		}
		elem := b.build(args[0], depth+1)
		return factType{Kind: "set", Element: &elem}, true
	case "Map":
		if len(args) != 2 {
			return factType{}, false
		}
		key := b.build(args[0], depth+1)
		val := b.build(args[1], depth+1)
		return factType{Kind: "map", Key: &key, Element: &val}, true
	}
	return factType{}, false
}

// stdlibOpaqueHandleType 将 @tynel/sync 与 @tynel/async 中使用 unexported unique symbol
// 品牌的不透明句柄接口映射为规范内部 NIR 对象布局，从而在保持 NIR Schema 6 冻结的前提下：
// 1. 公共 .d.ts 不暴露 _id 与普通字符串品牌，彻底阻止用户态结构伪造；
// 2. Channel<T> 通过 _phantom: (value: T) => T 在 tsgo 与 compiler/sema 中均保持泛型不变性。
func (b *factTypeBuilder) stdlibOpaqueHandleType(t *checker.Type, depth int) (factType, bool) {
	if len(b.stdlibByFile) == 0 {
		return factType{}, false
	}
	sym := t.Symbol()
	if sym == nil {
		return factType{}, false
	}
	modSpec := ""
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil {
			if spec := b.stdlibByFile[file.FileName()]; spec == "@tynel/sync" || spec == "@tynel/async" {
				modSpec = spec
				break
			}
		}
	}
	if modSpec == "" {
		return factType{}, false
	}
	makeIDHandle := func(name, brandField string) factType {
		return factType{
			Kind: "object",
			Name: name,
			Properties: []factProperty{
				{Name: brandField, Readonly: true, Type: factType{Kind: "string"}},
				{Name: "_id", Readonly: true, Type: factType{Kind: "number"}},
			},
		}
	}
	switch modSpec {
	case "@tynel/sync":
		switch sym.Name {
		case "Channel":
			if t.ObjectFlags()&checker.ObjectFlagsReference == 0 {
				return factType{}, false
			}
			args := b.checker.GetTypeArguments(t)
			if len(args) != 1 {
				return factType{}, false
			}
			elem := b.build(args[0], depth+1)
			elemCopy := elem
			return factType{
				Kind:     "object",
				Name:     "Channel",
				TypeArgs: []factType{elem},
				Properties: []factProperty{
					{Name: "_channelBrand", Readonly: true, Type: factType{Kind: "string"}},
					{Name: "_id", Readonly: true, Type: factType{Kind: "number"}},
					{Name: "_phantom", Readonly: true, Type: factType{
						Kind:   "function",
						Params: []factField{{Name: "value", Type: elem}},
						Result: &elemCopy,
					}},
				},
			}, true
		case "SelectCase":
			return makeIDHandle("SelectCase", "_caseBrand"), true
		case "Mutex":
			return makeIDHandle("Mutex", "_mutexBrand"), true
		case "RWMutex":
			return makeIDHandle("RWMutex", "_rwMutexBrand"), true
		case "WaitGroup":
			return makeIDHandle("WaitGroup", "_waitGroupBrand"), true
		case "Once":
			return makeIDHandle("Once", "_onceBrand"), true
		case "Semaphore":
			return makeIDHandle("Semaphore", "_semaphoreBrand"), true
		case "Cond":
			return makeIDHandle("Cond", "_condBrand"), true
		case "AtomicInt":
			return makeIDHandle("AtomicInt", "_atomicIntBrand"), true
		case "AtomicBool":
			return makeIDHandle("AtomicBool", "_atomicBoolBrand"), true
		}
	case "@tynel/async":
		switch sym.Name {
		case "TaskGroup":
			return factType{
				Kind: "object",
				Name: "TaskGroup",
				Properties: []factProperty{
					{Name: "_groupBrand", Readonly: true, Type: factType{Kind: "string"}},
					{Name: "_id", Readonly: true, Type: factType{Kind: "number"}},
					{Name: "_signal", Readonly: true, Type: factType{Kind: "promise", Element: &factType{Kind: "void"}}},
				},
			}, true
		case "Timer":
			return makeIDHandle("Timer", "_timerBrand"), true
		case "Ticker":
			return makeIDHandle("Ticker", "_tickerBrand"), true
		}
	}
	return factType{}, false
}

func (b *factTypeBuilder) signature(sig *checker.Signature, depth int) ([]factField, *factType) {
	var params []factField
	for _, param := range sig.Parameters() {
		hasDefault := false
		rest := false
		if param.ValueDeclaration != nil && param.ValueDeclaration.Kind == ast.KindParameter {
			p := param.ValueDeclaration.AsParameterDeclaration()
			hasDefault = p.Initializer != nil
			rest = p.DotDotDotToken != nil
		}
		params = append(params, factField{
			Name:       param.Name,
			Optional:   param.Flags&ast.SymbolFlagsOptional != 0,
			HasDefault: hasDefault,
			Rest:       rest,
			Type:       b.build(b.checker.GetTypeOfSymbol(param), depth+1),
		})
	}
	result := b.build(b.checker.GetReturnTypeOfSignature(sig), depth+1)
	return params, &result
}

// fallback 在预算耗尽或遇到递归类型时保留一个名字，避免把有意义的类型名
// 也压成 other。匿名类型没有名字，只能返回 other。
func (b *factTypeBuilder) fallback(t *checker.Type) factType {
	if name := b.symbolName(t); name != "" {
		return factType{Kind: "named", Name: name}
	}
	return factType{Kind: "other"}
}

// symbolName 只返回用户可见的类型名。上游用 \xFE 前缀标记 call、type 这类
// 内部符号名，它不是合法 UTF-8，写进 JSON 会变成替换字符；这类匿名类型应该
// 由对象属性或结构本身描述，而不是伪造一个名字。
func (b *factTypeBuilder) symbolName(t *checker.Type) string {
	if t == nil {
		return ""
	}
	sym := t.Symbol()
	if sym == nil || sym.Name == "" {
		return ""
	}
	if strings.HasPrefix(sym.Name, ast.InternalSymbolNamePrefix) {
		return ""
	}
	if sym.Name == "default" && sym.ValueDeclaration != nil {
		if name := sym.ValueDeclaration.Name(); name != nil && name.Text() != "" {
			return name.Text()
		}
	}
	return sym.Name
}

// bodyNode 把一个语句或表达式转成语法骨架。
//
// 递归时只保留语句、表达式和变量声明：类型节点（a: number 的 number）、
// 修饰符和名字令牌都被跳过，所以树里不会出现类型名冒充的引用。
func (b *factBuilder) bodyNode(node *ast.Node) *factNode {
	if node == nil {
		return nil
	}
	out := &factNode{
		Kind:   kindName(node.Kind),
		Start:  b.startOf(node),
		Length: node.End() - b.startOf(node),
	}
	if ast.IsImportDeclaration(node) {
		impDecl := node.AsImportDeclaration()
		if impDecl.ModuleSpecifier != nil && ast.IsStringLiteralLike(impDecl.ModuleSpecifier) {
			out.Name = impDecl.ModuleSpecifier.Text()
		}
		out.TypeOnly = importIsTypeOnly(impDecl.ImportClause)
		out.ImportKind = importKind(impDecl)
		if impDecl.Attributes != nil {
			out.Children = append(out.Children, b.buildImportAttributesNode(impDecl.Attributes))
		}
	}
	if ast.IsExpression(node) {
		typ := b.typeOf(b.checker.GetTypeAtLocation(node))
		// 空数组字面量的自身类型是 never[]，注解或参数位置的目标类型只存在于
		// 上下文里。数组和元组进入静态布局需要目标形状，所以有上下文时优先
		// 使用它；没有上下文时仍用检查器推断出的普通数组类型。
		if ast.IsArrayLiteralExpression(node) {
			if contextual := b.checker.GetContextualType(node, checker.ContextFlagsNone); contextual != nil {
				candidate := b.typeOf(contextual)
				if (candidate.Kind == "array" || candidate.Kind == "tuple") && !factTypeContainsAny(&candidate) {
					typ = candidate
				}
			}
		}
		out.Type = &typ
	}
	// 可选链的 `?.` 不是独立节点，而是属性访问、元素访问或调用上的
	// QuestionDotToken。用 op 记录它，让能力检查和降低不必再从类型反推。
	switch {
	case ast.IsPropertyAccessExpression(node):
		if node.AsPropertyAccessExpression().QuestionDotToken != nil {
			out.Op = "?."
		}
	case ast.IsElementAccessExpression(node):
		if node.AsElementAccessExpression().QuestionDotToken != nil {
			out.Op = "?."
		}
	case ast.IsCallExpression(node):
		ce := node.AsCallExpression()
		if ce.QuestionDotToken != nil {
			out.Op = "?."
		}
		if ce.TypeArguments != nil {
			for _, ta := range ce.TypeArguments.Nodes {
				out.TypeArgs = append(out.TypeArgs, b.typeOf(b.checker.GetTypeAtLocation(ta)))
			}
		}
	}
	switch {
	case ast.IsParenthesizedExpression(node):
		// 括号不改变求值顺序，也不该在骨架里占一层；直接返回里面的表达式。
		return b.bodyNode(node.AsParenthesizedExpression().Expression)
	case node.Kind == ast.KindSatisfiesExpression:
		se := node.AsSatisfiesExpression()
		if se.Expression != nil {
			if child := b.bodyNode(se.Expression); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		if se.Type != nil {
			target := b.typeOf(b.checker.GetTypeAtLocation(se.Type))
			if target.Kind == "other" && isTypeLevelTypeNode(se.Type) {
				target = b.typeFromNode(se.Type, nil, 0)
			}
			out.TargetType = &target
		}
		return out
	case node.Kind == ast.KindTaggedTemplateExpression:
		te := node.AsTaggedTemplateExpression()
		if te.Tag != nil {
			if child := b.bodyNode(te.Tag); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		if te.Template != nil {
			tplStart := b.startOf(te.Template)
			tplLen := te.Template.End() - tplStart
			if tplLen <= 0 {
				tplLen = 1
			}
			strArrType := factType{Kind: "array", Element: &factType{Kind: "string"}}
			stringsNode := factNode{
				Kind:   "ArrayLiteralExpression",
				Start:  tplStart,
				Length: tplLen,
				Type:   &strArrType,
			}
			var exprNodes []factNode
			if te.Template.Kind == ast.KindNoSubstitutionTemplateLiteral {
				strType := factType{Kind: "string"}
				stringsNode.Children = append(stringsNode.Children, factNode{
					Kind:   "StringLiteral",
					Start:  tplStart,
					Length: tplLen,
					Name:   te.Template.Text(),
					Type:   &strType,
				})
			} else if te.Template.Kind == ast.KindTemplateExpression {
				tpl := te.Template.AsTemplateExpression()
				if tpl.Head != nil {
					hStart := b.startOf(tpl.Head)
					hLen := tpl.Head.End() - hStart
					if hLen <= 0 {
						hLen = 1
					}
					strType := factType{Kind: "string"}
					stringsNode.Children = append(stringsNode.Children, factNode{
						Kind:   "StringLiteral",
						Start:  hStart,
						Length: hLen,
						Name:   tpl.Head.Text(),
						Type:   &strType,
					})
				}
				if tpl.TemplateSpans != nil {
					for _, spanNode := range tpl.TemplateSpans.Nodes {
						span := spanNode.AsTemplateSpan()
						if span.Expression != nil {
							if exprNode := b.bodyNode(span.Expression); exprNode != nil {
								exprNodes = append(exprNodes, *exprNode)
							}
						}
						if span.Literal != nil {
							lStart := b.startOf(span.Literal)
							lLen := span.Literal.End() - lStart
							if lLen <= 0 {
								lLen = 1
							}
							strType := factType{Kind: "string"}
							stringsNode.Children = append(stringsNode.Children, factNode{
								Kind:   "StringLiteral",
								Start:  lStart,
								Length: lLen,
								Name:   span.Literal.Text(),
								Type:   &strType,
							})
						}
					}
				}
			}
			out.Children = append(out.Children, stringsNode)
			out.Children = append(out.Children, exprNodes...)
		}
		return out
	case ast.IsArrowFunction(node), ast.IsFunctionExpression(node), ast.IsFunctionDeclaration(node), ast.IsMethodDeclaration(node):
		if ast.HasSyntacticModifier(node, ast.ModifierFlagsAsync) {
			out.Op = "async"
		}
		if ast.IsFunctionExpression(node) && node.AsFunctionExpression().AsteriskToken != nil {
			out.Op = out.Op + "*"
		} else if ast.IsFunctionDeclaration(node) && node.AsFunctionDeclaration().AsteriskToken != nil {
			out.Op = out.Op + "*"
		} else if ast.IsMethodDeclaration(node) && node.AsMethodDeclaration().AsteriskToken != nil {
			out.Op = out.Op + "*"
		}
		if ast.IsFunctionDeclaration(node) {
			if name := node.Name(); name != nil {
				out.Name = name.Text()
				out.Decl = b.lookup(b.checker.GetSymbolAtLocation(name))
				fnTyp := b.typeOf(b.checker.GetTypeAtLocation(name))
				out.Type = &fnTyp
			}
		} else if ast.IsMethodDeclaration(node) {
			out.Name = propertyName(node.Name())
			if out.Type == nil || out.Type.Kind != "function" {
				fnTyp := b.typeOf(b.checker.GetTypeAtLocation(node))
				out.Type = &fnTyp
			}
		}
		// 函数体的 Block 被 ast.IsStatement 当成「函数体」排除，不会出现在通用
		// 子节点遍历里；这里显式收一次。若参数带默认值或解构模式，紧随函数体
		// 之后附带 Parameter 骨架节点，不破坏既有单子节点约定。
		if body := node.Body(); body != nil {
			if child := b.bodyNode(body); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		hasExtraParam := false
		for _, p := range node.Parameters() {
			pd := p.AsParameterDeclaration()
			if pd.Initializer != nil || ast.IsBindingPattern(p.Name()) {
				hasExtraParam = true
				break
			}
		}
		if hasExtraParam {
			for idx, p := range node.Parameters() {
				pd := p.AsParameterDeclaration()
				pNode := factNode{
					Kind:   "Parameter",
					Start:  b.startOf(p),
					Length: p.End() - b.startOf(p),
				}
				if pd.DotDotDotToken != nil {
					pNode.Op = "..."
				}
				if ast.IsBindingPattern(p.Name()) {
					pNode.Name = fmt.Sprintf("$p%d", idx)
					if pat := b.bodyNode(p.Name()); pat != nil {
						pNode.Children = append(pNode.Children, *pat)
					}
				} else if p.Name() != nil {
					pNode.Name = p.Name().Text()
				}
				if pd.Initializer != nil {
					if init := b.bodyNode(pd.Initializer); init != nil {
						pNode.Children = append(pNode.Children, *init)
					}
				}
				out.Children = append(out.Children, pNode)
			}
		}
		return out
	case ast.IsGetAccessorDeclaration(node):
		out.Name = propertyName(node.Name())
		out.Op = "get"
		var retTyp factType
		if sig := b.checker.GetSignatureFromDeclaration(node); sig != nil {
			retTyp = b.typeOf(b.checker.GetReturnTypeOfSignature(sig))
		} else {
			retTyp = b.typeOf(b.checker.GetTypeAtLocation(node))
		}
		fnTyp := factType{Kind: "function", Result: &retTyp}
		out.Type = &fnTyp
		if body := node.Body(); body != nil {
			if child := b.bodyNode(body); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case ast.IsSetAccessorDeclaration(node):
		out.Name = propertyName(node.Name())
		out.Op = "set"
		voidTyp := factType{Kind: "void"}
		var params []factField
		for idx, p := range node.Parameters() {
			pName := fmt.Sprintf("p%d", idx)
			if p.Name() != nil && ast.IsIdentifier(p.Name()) {
				pName = p.Name().Text()
			}
			pTyp := b.typeOf(b.checker.GetTypeAtLocation(p))
			params = append(params, factField{Name: pName, Type: pTyp})
		}
		fnTyp := factType{Kind: "function", Params: params, Result: &voidTyp}
		out.Type = &fnTyp
		if body := node.Body(); body != nil {
			if child := b.bodyNode(body); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case node.Kind == ast.KindMetaProperty:
		mp := node.AsMetaProperty()
		if mp.KeywordToken == ast.KindNewKeyword && mp.Name() != nil && mp.Name().Text() == "target" {
			out.Name = "new.target"
			out.Op = "new.target"
		} else if mp.KeywordToken == ast.KindImportKeyword && mp.Name() != nil && mp.Name().Text() == "meta" {
			out.Name = "import.meta"
			out.Op = "import.meta"
		}
		return out
	case ast.IsClassExpression(node), ast.IsClassDeclaration(node):
		clsID := b.declareClassExpression(node)
		out.Decl = clsID
		if name := node.Name(); name != nil {
			out.Name = name.Text()
			if ast.IsClassDeclaration(node) {
				ctorTyp := b.typeOf(b.checker.GetTypeAtLocation(name))
				out.Type = &ctorTyp
			}
		}
		return out
	case ast.IsEnumDeclaration(node):
		enumID := b.declareEnum(node, false)
		out.Decl = enumID
		if name := node.Name(); name != nil {
			out.Name = name.Text()
		}
		return out
	case ast.IsIdentifier(node):
		out.Name = node.Text()
		if !b.declNameNodes[node] {
			sym := b.checker.GetSymbolAtLocation(node)
			out.Target = b.lookup(sym)
			if out.Target != 0 && b.declIsError(out.Target) && (out.Type == nil || out.Type.Kind == "any") {
				errTyp := factType{Kind: "error"}
				out.Type = &errTyp
			}
			if out.Target == 0 && out.Type != nil {
				if targetMod, _ := b.target(sym); strings.HasSuffix(strings.ToLower(targetMod), ".json") {
					markDeepReadonly(out.Type)
				}
			}
		}
	case ast.IsBinaryExpression(node):
		if token := node.AsBinaryExpression().OperatorToken; token != nil {
			out.Op = operatorText(token.Kind)
		}
	case ast.IsPrefixUnaryExpression(node):
		out.Op = operatorText(node.AsPrefixUnaryExpression().Operator)
	case ast.IsPostfixUnaryExpression(node):
		out.Op = operatorText(node.AsPostfixUnaryExpression().Operator)
	case ast.IsPropertyAccessExpression(node):
		// 只收对象那一侧。属性名本身也是 Identifier，通用递归会把它一起收进来，
		// 让 console.log 看起来有两个子节点。
		access := node.AsPropertyAccessExpression()
		if name := access.Name(); name != nil {
			if name.Kind == ast.KindPrivateIdentifier {
				if sym := b.checker.GetSymbolAtLocation(name); sym != nil {
					if ownerID, raw, ok := b.privateOwnerClassID(sym); ok && ownerID > 0 {
						out.Name = privateMemberName(ownerID, raw)
					} else {
						out.Name = name.Text()
					}
				} else {
					out.Name = name.Text()
				}
			} else {
				out.Name = name.Text()
				if access.QuestionDotToken == nil {
					if sym := b.checker.GetSymbolAtLocation(name); sym != nil {
						if id := b.lookup(sym); id != 0 && b.namespaceDecls[id] {
							out.Target = id
						}
					}
				}
			}
		}
		if access.Expression != nil {
			if child := b.bodyNode(access.Expression); child != nil {
				out.Children = append(out.Children, *child)
				if child.Type != nil && child.Type.Kind == "error" {
					switch out.Name {
					case "name", "message", "stack":
						strTyp := factType{Kind: "string"}
						out.Type = &strTyp
					}
				} else if child.Type != nil && child.Type.Kind == "object" && child.Type.Name == "PromiseRejectedResult" && out.Name == "reason" && (out.Type == nil || out.Type.Kind == "any") {
					errTyp := factType{Kind: "error"}
					out.Type = &errTyp
				} else if child.Type != nil && child.Type.Kind == "object" && child.Type.Name == "IteratorResult" && out.Name == "done" {
					boolTyp := factType{Kind: "boolean"}
					out.Type = &boolTyp
				} else if child.Type != nil && child.Type.Kind == "object" && child.Type.Name == "IteratorResult" && out.Name == "value" && (out.Type == nil || out.Type.Kind == "any") {
					for _, prop := range child.Type.Properties {
						if prop.Name == "value" {
							valTyp := prop.Type
							out.Type = &valTyp
							break
						}
					}
				} else if child.Type != nil && child.Type.Kind == "string" && out.Name == "length" && (out.Type == nil || out.Type.Kind == "any") {
					numTyp := factType{Kind: "number"}
					out.Type = &numTyp
				}
			}
		}
		return out
	case node.Kind == ast.KindYieldExpression:
		ye := node.AsYieldExpression()
		if ye.AsteriskToken != nil {
			out.Op = "*"
		}
		if ye.Expression != nil {
			if child := b.bodyNode(ye.Expression); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case node.Kind == ast.KindForOfStatement:
		if node.AsForInOrOfStatement().AwaitModifier != nil {
			out.Op = "await"
		}
	case node.Kind == ast.KindVariableDeclarationList:
		if vk := varListKind(node.Flags); vk == "using" || vk == "await-using" {
			out.Op = vk
		}
	case node.Kind == ast.KindTryStatement:
		ts := node.AsTryStatement()
		if ts.TryBlock != nil {
			if child := b.bodyNode(ts.TryBlock); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		if ts.CatchClause != nil {
			if child := b.bodyNode(ts.CatchClause); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		if ts.FinallyBlock != nil {
			if child := b.bodyNode(ts.FinallyBlock); child != nil {
				child.Name = "finally"
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case node.Kind == ast.KindCatchClause:
		cc := node.AsCatchClause()
		if vd := cc.VariableDeclaration; vd != nil {
			if name := vd.Name(); name != nil && ast.IsIdentifier(name) {
				out.Name = name.Text()
				out.Decl = b.lookup(b.checker.GetSymbolAtLocation(name))
			}
			if typeNode := vd.AsVariableDeclaration().Type; typeNode != nil {
				typ := b.typeOf(b.checker.GetTypeAtLocation(typeNode))
				out.Type = &typ
			}
		}
		if cc.Block != nil {
			if child := b.bodyNode(cc.Block); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case ast.IsPropertyAssignment(node):
		// 属性名是语法，不是值引用；只保留初始化表达式，顺序就是求值顺序。
		// 计算属性名（[expr]: value）不是静态字段，留空让能力检查拒绝；
		// 直接调 Text() 会在 ComputedPropertyName 上 panic。
		out.Name = propertyName(node.Name())
		if init := node.AsPropertyAssignment().Initializer; init != nil {
			if child := b.bodyNode(init); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case ast.IsShorthandPropertyAssignment(node):
		nameNode := node.Name()
		out.Name = nameNode.Text()
		out.Op = "shorthand"
		if node.AsShorthandPropertyAssignment().ObjectAssignmentInitializer == nil && nameNode != nil {
			sym := b.checker.GetShorthandAssignmentValueSymbol(node)
			if sym == nil {
				sym = b.checker.GetSymbolAtLocation(nameNode)
			}
			valType := b.typeOf(b.checker.GetTypeAtLocation(nameNode))
			target := b.lookup(sym)
			if target != 0 && b.declIsError(target) && valType.Kind == "any" {
				valType = factType{Kind: "error"}
			}
			out.Children = append(out.Children, factNode{
				Kind:   "Identifier",
				Start:  b.startOf(nameNode),
				Length: nameNode.End() - b.startOf(nameNode),
				Name:   nameNode.Text(),
				Target: target,
				Type:   &valType,
			})
		}
		return out
	case node.Kind == ast.KindSpreadAssignment:
		if expr := node.AsSpreadAssignment().Expression; expr != nil {
			if child := b.bodyNode(expr); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		return out
	case ast.IsNumericLiteral(node):
		bits, err := numericBits(node.Text())
		if err != nil {
			b.err = fmt.Errorf("数字字面量 %q 无法解析：%w", node.Text(), err)
			return out
		}
		out.Bits = fmt.Sprintf("0x%016x", bits)
	case ast.IsStringLiteralLike(node):
		// 字符串字面量和无插值模板都只保留文本内容；引号与反引号属于语法，
		// 不进入 NIR。
		out.Name = node.Text()
	case ast.IsRegularExpressionLiteral(node):
		out.Name = node.Text()
	case ast.IsTemplateExpression(node):
		tpl := node.AsTemplateExpression()
		if tpl.Head != nil {
			headStart := b.startOf(tpl.Head)
			headLen := tpl.Head.End() - headStart
			if headLen <= 0 {
				headLen = 1
			}
			out.Children = append(out.Children, factNode{
				Kind:   "TemplateHead",
				Start:  headStart,
				Length: headLen,
				Name:   tpl.Head.Text(),
			})
		}
		if tpl.TemplateSpans != nil {
			for _, spanNode := range tpl.TemplateSpans.Nodes {
				span := spanNode.AsTemplateSpan()
				if span.Expression != nil {
					if exprNode := b.bodyNode(span.Expression); exprNode != nil {
						out.Children = append(out.Children, *exprNode)
					}
				}
				if span.Literal != nil {
					litStart := b.startOf(span.Literal)
					litLen := span.Literal.End() - litStart
					if litLen <= 0 {
						litLen = 1
					}
					out.Children = append(out.Children, factNode{
						Kind:   kindName(span.Literal.Kind),
						Start:  litStart,
						Length: litLen,
						Name:   span.Literal.Text(),
					})
				}
			}
		}
		return out
	case node.Kind == ast.KindOmittedExpression:
		if out.Length <= 0 {
			out.Length = 1
		}
		return out
	case ast.IsBindingElement(node):
		elem := node.AsBindingElement()
		if elem.Name() == nil && elem.PropertyName == nil && elem.DotDotDotToken == nil && elem.Initializer == nil {
			out.Kind = "OmittedExpression"
			if out.Length <= 0 {
				out.Length = 1
			}
			return out
		}
		if elem.DotDotDotToken != nil {
			out.Op = "..."
		}
		if elem.PropertyName != nil {
			out.Name = propertyName(elem.PropertyName)
		} else if elem.Name() != nil && ast.IsIdentifier(elem.Name()) {
			out.Name = elem.Name().Text()
		}
		if name := elem.Name(); name != nil {
			if ast.IsBindingPattern(name) {
				if pat := b.bodyNode(name); pat != nil {
					out.Children = append(out.Children, *pat)
				}
			} else if ast.IsIdentifier(name) {
				b.declNameNodes[name] = true
				out.Decl = b.lookup(b.checker.GetSymbolAtLocation(name))
			}
		}
		if elem.Initializer != nil {
			if init := b.bodyNode(elem.Initializer); init != nil {
				out.Children = append(out.Children, *init)
			}
		}
		return out
	case ast.IsForStatement(node):
		fs := node.AsForStatement()
		bits := [3]byte{'0', '0', '0'}
		if fs.Initializer != nil {
			if child := b.bodyNode(fs.Initializer); child != nil {
				bits[0] = '1'
				out.Children = append(out.Children, *child)
			}
		}
		if fs.Condition != nil {
			if child := b.bodyNode(fs.Condition); child != nil {
				bits[1] = '1'
				out.Children = append(out.Children, *child)
			}
		}
		if fs.Incrementor != nil {
			if child := b.bodyNode(fs.Incrementor); child != nil {
				bits[2] = '1'
				out.Children = append(out.Children, *child)
			}
		}
		if fs.Statement != nil {
			if child := b.bodyNode(fs.Statement); child != nil {
				out.Children = append(out.Children, *child)
			}
		}
		out.Op = "for:" + string(bits[:])
		return out
	case ast.IsVariableDeclaration(node):
		name := node.Name()
		if name != nil && ast.IsBindingPattern(name) {
			if pat := b.bodyNode(name); pat != nil {
				out.Children = append(out.Children, *pat)
			}
			if init := node.AsVariableDeclaration().Initializer; init != nil {
				if child := b.bodyNode(init); child != nil {
					out.Children = append(out.Children, *child)
				}
			}
			return out
		}
		if name != nil {
			b.declNameNodes[name] = true
			out.Decl = b.lookup(b.checker.GetSymbolAtLocation(name))
		}
		// 只收初始化表达式。名字本身是声明，不是引用；把它留在 Children 里
		// 会让降低阶段多出一个无意义的标识符。
		if init := node.AsVariableDeclaration().Initializer; init != nil {
			if child := b.bodyNode(init); child != nil {
				out.Children = append(out.Children, *child)
				if out.Decl != 0 && child.Type != nil && child.Type.Kind != "any" {
					b.refineAnyDecl(out.Decl, *child.Type)
				}
			}
		}
		return out
	}
	node.ForEachChild(func(child *ast.Node) bool {
		if !isStructure(child) {
			return false
		}
		if c := b.bodyNode(child); c != nil {
			out.Children = append(out.Children, *c)
		}
		return false
	})
	if out.Kind == "BinaryExpression" && out.Type != nil && out.Type.Kind == "any" && len(out.Children) == 2 {
		if refined := refineBinaryType(out.Op, out.Children[0].Type, out.Children[1].Type); refined != nil {
			out.Type = refined
		}
	}
	return out
}

func (b *factBuilder) refineAnyDecl(id int, typ factType) {
	for i := range b.payload.Declarations {
		d := &b.payload.Declarations[i]
		if d.ID == id && d.Type != nil && d.Type.Kind == "any" {
			cp := typ
			d.Type = &cp
			return
		}
	}
}

func refineBinaryType(op string, left, right *factType) *factType {
	if left == nil || right == nil {
		return nil
	}
	switch op {
	case "+":
		if left.Kind == "number" && right.Kind == "number" {
			return &factType{Kind: "number"}
		}
		if left.Kind == "string" && right.Kind == "string" {
			return &factType{Kind: "string"}
		}
	case "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>":
		if left.Kind == "number" && right.Kind == "number" {
			return &factType{Kind: "number"}
		}
	case "===", "!==", "<", "<=", ">", ">=", "&&", "||", "instanceof", "in":
		return &factType{Kind: "boolean"}
	case "=":
		if right.Kind != "any" {
			cp := *right
			return &cp
		}
	}
	return nil
}

func (b *factBuilder) declIsError(id int) bool {
	for i := range b.payload.Declarations {
		d := &b.payload.Declarations[i]
		if d.ID == id && d.Type != nil && d.Type.Kind == "error" {
			return true
		}
	}
	return false
}

// isStructure 报告一个子节点是否属于语法骨架。
func isStructure(node *ast.Node) bool {
	if ast.IsStatement(node) || ast.IsExpression(node) {
		return true
	}
	switch node.Kind {
	case ast.KindSuperKeyword,
		ast.KindVariableDeclaration, ast.KindVariableDeclarationList,
		ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment, ast.KindSpreadAssignment,
		ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor,
		ast.KindCaseBlock, ast.KindCaseClause, ast.KindDefaultClause,
		ast.KindCatchClause,
		ast.KindObjectBindingPattern, ast.KindArrayBindingPattern,
		ast.KindBindingElement, ast.KindOmittedExpression, ast.KindSpreadElement:
		return true
	}
	return false
}

// propertyName 只接受能直接当作静态字段名的属性名节点。标识符、字符串、
// 数字和无插值模板都有文本；计算属性名没有，返回空串交给能力检查拒绝。
func propertyName(node *ast.Node) string {
	if node == nil {
		return ""
	}
	switch node.Kind {
	case ast.KindIdentifier, ast.KindStringLiteral, ast.KindNumericLiteral,
		ast.KindNoSubstitutionTemplateLiteral:
		return node.Text()
	}
	return ""
}

// kindName 去掉 stringer 生成的 Kind 前缀：KindBlock 变成 Block。
func kindName(k ast.Kind) string {
	return strings.TrimPrefix(k.String(), "Kind")
}

// operatorText 把运算符 token 换成符号文本。
//
// 不能对 token 调 Text()：上游对 *ast.Token 没有实现这条路径，会 panic。
// 未知的运算符保留种类名，能力检查会按「不在支持范围内」拒绝。
func operatorText(k ast.Kind) string {
	switch k {
	case ast.KindCommaToken:
		return ","
	case ast.KindPlusToken:
		return "+"
	case ast.KindMinusToken:
		return "-"
	case ast.KindAsteriskToken:
		return "*"
	case ast.KindSlashToken:
		return "/"
	case ast.KindPercentToken:
		return "%"
	case ast.KindAsteriskAsteriskToken:
		return "**"
	case ast.KindExclamationToken:
		return "!"
	case ast.KindTildeToken:
		return "~"
	case ast.KindLessThanToken:
		return "<"
	case ast.KindLessThanEqualsToken:
		return "<="
	case ast.KindGreaterThanToken:
		return ">"
	case ast.KindGreaterThanEqualsToken:
		return ">="
	case ast.KindLessThanLessThanToken:
		return "<<"
	case ast.KindGreaterThanGreaterThanToken:
		return ">>"
	case ast.KindGreaterThanGreaterThanGreaterThanToken:
		return ">>>"
	case ast.KindEqualsEqualsToken:
		return "=="
	case ast.KindEqualsEqualsEqualsToken:
		return "==="
	case ast.KindExclamationEqualsToken:
		return "!="
	case ast.KindExclamationEqualsEqualsToken:
		return "!=="
	case ast.KindAmpersandAmpersandToken:
		return "&&"
	case ast.KindBarBarToken:
		return "||"
	case ast.KindQuestionQuestionToken:
		return "??"
	case ast.KindAmpersandToken:
		return "&"
	case ast.KindBarToken:
		return "|"
	case ast.KindCaretToken:
		return "^"
	case ast.KindEqualsToken:
		return "="
	case ast.KindPlusEqualsToken:
		return "+="
	case ast.KindMinusEqualsToken:
		return "-="
	case ast.KindAsteriskEqualsToken:
		return "*="
	case ast.KindSlashEqualsToken:
		return "/="
	case ast.KindPercentEqualsToken:
		return "%="
	case ast.KindAsteriskAsteriskEqualsToken:
		return "**="
	case ast.KindAmpersandEqualsToken:
		return "&="
	case ast.KindBarEqualsToken:
		return "|="
	case ast.KindCaretEqualsToken:
		return "^="
	case ast.KindLessThanLessThanEqualsToken:
		return "<<="
	case ast.KindGreaterThanGreaterThanEqualsToken:
		return ">>="
	case ast.KindGreaterThanGreaterThanGreaterThanEqualsToken:
		return ">>>="
	case ast.KindAmpersandAmpersandEqualsToken:
		return "&&="
	case ast.KindBarBarEqualsToken:
		return "||="
	case ast.KindQuestionQuestionEqualsToken:
		return "??="
	case ast.KindPlusPlusToken:
		return "++"
	case ast.KindMinusMinusToken:
		return "--"
	case ast.KindInstanceOfKeyword:
		return "instanceof"
	case ast.KindInKeyword:
		return "in"
	}
	return kindName(k)
}

// numericBits 把 TypeScript 的数字字面量文本转成 binary64 位模式。
//
// 转换规则与检查器给字面量类型取值时用的是同一个 jsnum.FromString：
// 任意精度的整数按最近偶数舍入到 binary64，上溢得到 Infinity。不能用
// ParseUint/ParseFloat 自行解析——前者把合法的大字面量误判为溢出，后者
// 把 1e400 这样的合法上溢写成错误。扫描器通常已把文本归一化成十进制，
// 但这里不依赖这一点：原始写法进来也得到同样的位模式。
//
// 只在字面量上做这件事：值就写在源码里，按字面量的写法解析不会丢信息。
// 类型字符串不这样处理——那需要理解类型语义，本阶段不做。
func numericBits(text string) (uint64, error) {
	// jsnum.FromString 不认识数字分隔符；扫描器会剥掉，直接调用时可能还在。
	v := jsnum.FromString(strings.ReplaceAll(text, "_", ""))
	if v.IsNaN() {
		return 0, fmt.Errorf("不是合法的数字文本 %q", text)
	}
	return math.Float64bits(float64(v)), nil
}

// extractTypeParams 提取类、方法、函数或类型别名上的类型参数名及变型标注（in / out / inout）。
func extractTypeParams(node *ast.Node) ([]string, []string) {
	if node == nil {
		return nil, nil
	}
	tps := node.TypeParameters()
	if len(tps) == 0 {
		return nil, nil
	}
	var names []string
	var variances []string
	hasVariance := false
	for _, tp := range tps {
		if tp == nil || tp.Name() == nil || tp.Name().Text() == "" {
			continue
		}
		names = append(names, tp.Name().Text())
		isIn := ast.HasSyntacticModifier(tp, ast.ModifierFlagsIn)
		isOut := ast.HasSyntacticModifier(tp, ast.ModifierFlagsOut)
		v := ""
		switch {
		case isIn && isOut:
			v = "inout"
			hasVariance = true
		case isIn:
			v = "in"
			hasVariance = true
		case isOut:
			v = "out"
			hasVariance = true
		}
		variances = append(variances, v)
	}
	if !hasVariance {
		variances = nil
	}
	return names, variances
}

func isBundledSymbol(sym *ast.Symbol) bool {
	if sym == nil || len(sym.Declarations) == 0 {
		return false
	}
	for _, decl := range sym.Declarations {
		if file := ast.GetSourceFileOfNode(decl); file != nil && strings.HasPrefix(file.FileName(), "bundled:") {
			return true
		}
	}
	return false
}
