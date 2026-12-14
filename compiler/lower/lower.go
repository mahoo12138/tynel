// Package lower 把前端事实降低成 NIR。
//
// 它是编译流程里唯一同时认识「事实」和「NIR」的地方：前端的事实按源码顺序
// 被摊平成 NIR 语句，模块级 const 变成局部值，函数体变成 return 与 print。
// 降低发生在检查会话关闭之后，只依赖事实里的普通数据。
//
// 降低不重复做类型检查，但它不假设事实一定合法：类型不对、操作数个数不对、
// 引用了作用域外的名字、嵌套过深，都会在这里报错并返回 nil 模块。任何一步
// 失败都不会留下半份可用的 NIR。
package lower

import (
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// EntryName 是模块入口的名字。用户函数不能占用它。
const EntryName = "main"

// mergedInitName 是合并降低里共享的初始化函数名。所有模块体按顺序降进它，
// 模块级 const 在其中求值一次，供后续模块读取。
const mergedInitName = "__init"

// maxDepth 是表达式嵌套的降低上限。事实校验已经限制过一次，这里再兜一层：
// 降低是递归的，深树会先把栈吃光。
const maxDepth = 100

// Lower 把事实降低成模块。失败时返回 nil，不返回半个模块。
func Lower(snapshot *source.Snapshot, facts *frontend.Facts) (*nir.Module, error) {
	if snapshot == nil || facts == nil {
		return nil, diagnostic.New(diagnostic.Internal, "lower.missing-input", "降低缺少源码快照或事实")
	}
	if err := facts.Validate(); err != nil {
		return nil, err
	}

	l := &lowerer{
		snapshot:           snapshot,
		facts:              facts,
		names:              make(map[int]string, len(facts.Declarations)),
		globals:            make(map[int]string),
		enumGlobals:        make(map[int]map[string]string),
		enumLocals:         make(map[int]map[string]string),
		initializedGlobals: make(map[int]bool),
		types:              newTypeTable(facts),
		debug:              &nir.DebugInfo{},
		genericInstances:   make(map[string]*genericInstance),
	}
	l.reserveNames(facts)
	l.indexRefsAndCalls()
	l.indexClasses()
	l.scanFirstClassUsage()
	if err := l.registerHierarchyTypes(); err != nil {
		return nil, err
	}
	l.scanObjectLiteralAccessors([]*frontend.Node{facts.Module})
	module := &nir.Module{SchemaVersion: nir.SchemaVersion, Types: []nir.TypeDef{}, Entry: EntryName}

	globals, err := l.registerGlobals(facts.Module, facts.ModulePath, "")
	if err != nil {
		return nil, err
	}
	module.Globals = append(module.Globals, globals...)
	if err := l.checkInitTDZ([]*frontend.Node{facts.Module}, []string{facts.ModulePath}); err != nil {
		return nil, err
	}

	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		if decl.Kind != frontend.DeclFunction {
			continue
		}
		if decl.Name == EntryName {
			return nil, l.fail(decl.Start, "lower.entry-conflict", "用户函数占用了入口名 %q", EntryName)
		}
		l.names[decl.ID] = decl.Name
	}

	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		if decl.Kind != frontend.DeclFunction {
			continue
		}
		if len(facts.TypeParametersOf(decl)) > 0 {
			continue
		}
		fn, err := l.function(decl)
		if err != nil {
			return nil, err
		}
		module.Functions = append(module.Functions, *fn)
	}

	classFns, err := l.lowerClassFunctions()
	if err != nil {
		return nil, err
	}
	module.Functions = append(module.Functions, classFns...)

	entry, err := l.entry()
	if err != nil {
		return nil, err
	}
	l.finalizeClassValGlobals(module, entry)
	module.Functions = append(module.Functions, l.lifted...)
	module.Functions = append(module.Functions, *entry)
	if len(l.debug.Functions) > 0 {
		module.Debug = l.debug
	}
	module.Types = l.types.defs

	if err := nir.Verify(module); err != nil {
		// 走到这里说明降低产出了自己都不认的模块，属于内部故障。
		return nil, diagnostic.New(diagnostic.Internal, "lower.invalid-output", "降低产出的 NIR 没有通过验证").WithDetail(err.Error())
	}
	return module, nil
}

// LowerMerged 把一个或多个模块的事实降低成单个 NIR。所有模块体按 order 降进
// 同一个初始化函数 __init，共享一个作用域：模块级 const 求值一次并绑定成带
// 模块前缀的局部值，跨模块读取按声明 ID 命中同一个局部值，不会重新执行初始化
// 表达式。入口 main 调用 __init；函数名已经由 merge 加了模块前缀。
func LowerMerged(facts *frontend.Facts, snapshots map[string]*source.Snapshot, bodies map[string]*frontend.Node, order []string) (*nir.Module, error) {
	if facts == nil || len(order) == 0 {
		return nil, diagnostic.New(diagnostic.Internal, "lower.missing-input", "合并降低缺少事实或模块顺序")
	}
	if err := facts.Validate(); err != nil {
		return nil, err
	}
	l := &lowerer{
		snapshots:          snapshots,
		facts:              facts,
		names:              make(map[int]string, len(facts.Declarations)),
		globals:            make(map[int]string),
		enumGlobals:        make(map[int]map[string]string),
		enumLocals:         make(map[int]map[string]string),
		initializedGlobals: make(map[int]bool),
		types:              newTypeTable(facts),
		debug:              &nir.DebugInfo{},
		genericInstances:   make(map[string]*genericInstance),
	}
	l.reserveNames(facts)
	l.indexRefsAndCalls()
	l.indexClasses()
	l.scanFirstClassUsage()
	if err := l.registerHierarchyTypes(); err != nil {
		return nil, err
	}
	var allRoots []*frontend.Node
	for _, path := range order {
		allRoots = append(allRoots, bodies[path])
	}
	l.scanObjectLiteralAccessors(allRoots)
	if len(snapshots) > 0 {
		l.snapshot = snapshots[order[0]]
	}
	module := &nir.Module{SchemaVersion: nir.SchemaVersion, Types: []nir.TypeDef{}, Entry: EntryName}

	orderedBodies := make([]*frontend.Node, len(order))
	for i, path := range order {
		orderedBodies[i] = bodies[path]
		globals, err := l.registerGlobals(bodies[path], path, fmt.Sprintf("m%d$", i))
		if err != nil {
			return nil, err
		}
		module.Globals = append(module.Globals, globals...)
	}
	if err := l.checkInitTDZ(orderedBodies, order); err != nil {
		return nil, err
	}

	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		if decl.Kind == frontend.DeclFunction {
			l.names[decl.ID] = decl.Name
		}
	}
	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		if decl.Kind != frontend.DeclFunction {
			continue
		}
		if len(facts.TypeParametersOf(decl)) > 0 {
			continue
		}
		fn, err := l.function(decl)
		if err != nil {
			return nil, err
		}
		module.Functions = append(module.Functions, *fn)
	}

	classFns, err := l.lowerClassFunctions()
	if err != nil {
		return nil, err
	}
	module.Functions = append(module.Functions, classFns...)

	initFn := &nir.Function{Name: mergedInitName, Result: nir.TypeVoid}
	// __init 的根作用域以第一个模块体为准；函数降低可能已经把 l.snapshot
	// 切到别的文件，必须先切回来，否则根作用域的行列会落到错误的快照上。
	if snapshot := snapshots[order[0]]; snapshot != nil {
		l.snapshot = snapshot
	}
	l.beginDebugFunction(mergedInitName)
	start, length := 0, 0
	if body := bodies[order[0]]; body != nil {
		start, length = body.Start, body.Length
	}
	sc := l.rootScope(start, length)
	sc.params = map[int]string{}
	l.inInit = true
	for i, path := range order {
		// 模块前缀让不同模块的同名常量在共享作用域里不冲突；声明 ID 仍是
		// 全局唯一身份，跨模块读取按 ID 命中同一个局部值。
		stmts, err := l.initBody(bodies[path], path, sc, fmt.Sprintf("m%d$", i))
		if err != nil {
			return nil, err
		}
		initFn.Body = append(initFn.Body, stmts...)
	}
	l.inInit = false
	l.finishDebugFunction()
	initFn.Body = append(initFn.Body, nir.Stmt{Op: nir.OpReturn})
	l.finalizeClassValGlobals(module, initFn)
	module.Functions = append(module.Functions, l.lifted...)
	module.Functions = append(module.Functions, *initFn)

	mainFn := &nir.Function{Name: EntryName, Result: nir.TypeVoid}
	mainFn.Body = append(mainFn.Body, nir.Stmt{
		Op:    nir.OpDiscard,
		Value: &nir.Expr{Op: nir.OpCall, Function: mergedInitName},
	})
	mainFn.Body = append(mainFn.Body, nir.Stmt{Op: nir.OpReturn})
	module.Functions = append(module.Functions, *mainFn)
	if len(l.debug.Functions) > 0 {
		module.Debug = l.debug
	}
	module.Types = l.types.defs

	if err := nir.Verify(module); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "lower.invalid-output", "合并降低产出的 NIR 没有通过验证").WithDetail(err.Error())
	}
	return module, nil
}

type lowerer struct {
	snapshot           *source.Snapshot
	snapshots          map[string]*source.Snapshot
	facts              *frontend.Facts
	refsByStart        map[int][]*frontend.Reference
	callsByStart       map[int][]*frontend.Call
	currentModule      string
	inInit             bool
	names              map[int]string            // 函数声明 ID → NIR 函数名
	globals            map[int]string            // 模块级 const 声明 ID → NIR 全局槽位名
	enumGlobals        map[int]map[string]string // 顶层 enum 声明 ID + 成员名 → NIR 全局槽位名
	enumLocals         map[int]map[string]string // 局部 enum 声明 ID + 成员名 → NIR 局部槽位名
	initializedGlobals map[int]bool              // 初始化体中已完成写入的 const 声明 ID
	types              *typeTable      // 事实类型 → NIR 类型 ID
	result             int             // 当前正在降低的函数的返回类型 ID
	inAsync            bool            // 当前函数/方法/箭头函数是否为 async
	inGenerator        bool            // 当前函数/方法是否为生成器
	genBufName         string          // 生成器隐藏列表缓冲区局部名
	genElemType        int             // 生成器 yield 元素 NIR 类型 ID
	genResultType      int             // 生成器返回值 NIR 对象类型 ID
	temp               int             // 短路结果与实参物化的临时名序号
	reserved           map[string]bool // 用户声明占用的名字，临时名必须绕开
	loops              []loopFrame     // 当前函数内由内到外的循环
	nextLoopLabels     []string        // 待由下一层循环消费的标签
	nextLoop           int             // 下一个循环 id
	nextFor            int             // 下一个 for 循环变量的 NIR 名序号
	debug              *nir.DebugInfo  // 整个模块的调试段
	debugFn            *nir.DebugFunction
	nextScope          int                         // 当前函数内下一个作用域 id
	lifted             []nir.Function                 // 由箭头函数提升出的合成函数
	nextArrow          int                            // 下一个箭头函数名序号
	arrowParams        []map[string]bool              // 正在降低的箭头函数的参数名栈
	arrowParamLocals   []map[string]string            // 箭头函数默认参数名 → 局部值名
	arrowParamBindings []map[string]arrowParamBinding // 箭头函数形参（含捕获的外层箭头形参）绑定栈
	boxedDecls         map[int]bool                   // 被内层匿名函数捕获的可变 DeclLet ID 集合
	genericInstances   map[string]*genericInstance    // 单态化实例缓存
	genericDepth       int                            // 当前嵌套单态化深度
	classesByID           map[int]*frontend.Declaration
	classByName           map[string][]*frontend.Declaration
	classMembers          map[int][]*frontend.Declaration
	classRoot             map[int]int
	classIsError          map[int]bool
	classBuiltinErrorBase map[int]string
	classSubtree          map[int][]int
	classObjID            map[int]int
	errorObjIDs           map[int]bool
	virtualMethods        map[int]map[string]string
	classExprIDs          map[int]bool
	classValGlobals       map[int]string
	classValTypeID        map[int]int
	firstClassDecls       map[int]bool
	pendingClassVals      []pendingClassVal
	currentClass          int
	currentEnum           *frontend.Declaration
	inStaticMethod        bool
	inConstructor         bool
	thisName              string
	thisIsParam           bool
	thisType              int
	objLitGetters         map[int]map[string]objAccessorSlot
	objLitSetters         map[int]map[string]objAccessorSlot
	objLitHiddenFields    map[int]map[string]bool
	enumParams            map[int]map[string]string
	usedLocals            map[string]bool
	usedLocalsStack       []map[string]bool
}

// loopFrame 是当前函数里的一个循环。while 没有更新表达式；for 记录更新，
// 以便在 continue 跳转前补执行一次。for...of 没有源码更新表达式，用
// continues 保存隐藏下标的递增语句。do...while 用 check 保存尾部条件，
// continue 跳转前要先检查条件。
type boxedForVar struct {
	name string // 堆单元指针局部名
	cell int    // 对应堆单元类型 ID
	elem int    // 对应循环变量值类型 ID
}

type loopFrame struct {
	id          int
	labels      []string
	update      *frontend.Node
	headerScope *scope
	continues   []nir.Stmt
	check       *frontend.Node
	isSwitch    bool
	isBlock     bool
	boxedFor    []boxedForVar // 若经典 for 的循环变量被闭包捕获，记录每个堆单元指针局部名与类型
}

// takeLabels 取走悬挂在循环语句上的标签。标签语句在降低内层语句之前登记，
// 循环构造器建立循环帧时消费一次；嵌套标签因此按由外到内的顺序累积。
func (l *lowerer) takeLabels() []string {
	labels := l.nextLoopLabels
	l.nextLoopLabels = nil
	return labels
}

// genericInstance 是一次泛型函数的单态化结果。函数体可能正在降低，缓存项
// 先登记名字，递归调用才能复用同一个实例。
type genericInstance struct {
	name string
	fn   *nir.Function
}

// scope 是当前可见的声明。用声明 ID 而不是名字做键：两个函数里同名的参数是
// 两个声明，按名字查会把它们混成一个。params 只在函数根作用域出现；locals
// 按语句块分层，子块可以遮蔽父块，退出子块后声明不可见。
type scope struct {
	parent      *scope
	id          int
	path        string
	params      map[int]string
	locals      map[int]string
	mutable     map[int]bool
	boxed       map[int]boxedBinding
	childCounts map[string]int
}

func (s *scope) lookup(id int) (string, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if name, ok := cur.locals[id]; ok {
			return name, true
		}
	}
	return "", false
}

func (s *scope) lookupBoxed(id int) (boxedBinding, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.boxed == nil {
			continue
		}
		if b, ok := cur.boxed[id]; ok {
			return b, true
		}
	}
	return boxedBinding{}, false
}

func (s *scope) defineBoxed(id int, b boxedBinding) bool {
	if s.boxed == nil {
		s.boxed = make(map[int]boxedBinding)
	}
	if _, exists := s.boxed[id]; exists {
		return false
	}
	if _, exists := s.locals[id]; exists {
		return false
	}
	s.boxed[id] = b
	return true
}

func (s *scope) lookupParam(id int) (string, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.params == nil {
			continue
		}
		if name, ok := cur.params[id]; ok {
			return name, true
		}
	}
	return "", false
}

func (s *scope) define(id int, name string, mutable bool) bool {
	if _, exists := s.locals[id]; exists {
		return false
	}
	s.locals[id] = name
	s.mutable[id] = mutable
	return true
}

func (s *scope) isMutable(id int) bool {
	for cur := s; cur != nil; cur = cur.parent {
		if _, ok := cur.locals[id]; ok {
			return cur.mutable[id]
		}
	}
	return false
}

// beginDebugFunction 开始记录一个函数的调试信息。根作用域由 rootScope 建立；
// 函数结束前必须调用 finishDebugFunction，否则调试段不会进入模块。
func (l *lowerer) beginDebugFunction(name string) {
	l.debugFn = &nir.DebugFunction{Function: name}
	l.nextScope = 0
	l.usedLocalsStack = append(l.usedLocalsStack, l.usedLocals)
	l.usedLocals = make(map[string]bool)
}

func (l *lowerer) finishDebugFunction() {
	if len(l.usedLocalsStack) > 0 {
		l.usedLocals = l.usedLocalsStack[len(l.usedLocalsStack)-1]
		l.usedLocalsStack = l.usedLocalsStack[:len(l.usedLocalsStack)-1]
	} else {
		l.usedLocals = nil
	}
	if l.debugFn == nil {
		return
	}
	l.debug.Functions = append(l.debug.Functions, *l.debugFn)
	l.debugFn = nil
}

// uniqueLocalName 为当前函数内的局部变量分配不与已声明形参/外层同名局部冲突的 NIR 名称。
func (l *lowerer) uniqueLocalName(base string) string {
	if l.usedLocals == nil {
		l.usedLocals = make(map[string]bool)
	}
	if !l.usedLocals[base] {
		l.usedLocals[base] = true
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s$%d", base, i)
		if !l.usedLocals[cand] && !l.reserved[cand] {
			l.usedLocals[cand] = true
			return cand
		}
	}
}

// rootScope 建立函数根作用域，id 固定为 1。
func (l *lowerer) rootScope(start, length int) *scope {
	return l.newScope(nil, nir.DebugScopeFunction, "function", start, length)
}

// childScope 建立子作用域。node 提供源码范围；node 为空时退化为零长度范围，
// 只用于不来自源码的合成作用域。
func (l *lowerer) childScope(parent *scope, kind string, node *frontend.Node) *scope {
	if node == nil {
		return l.newScope(parent, kind, l.debugPath(parent, kind), 0, 0)
	}
	return l.newScope(parent, kind, l.debugPath(parent, kind), node.Start, node.Length)
}

func (l *lowerer) newScope(parent *scope, kind, path string, start, length int) *scope {
	l.nextScope++
	id := l.nextScope
	parentID := 0
	if parent != nil {
		parentID = parent.id
	}
	l.debugFn.Scopes = append(l.debugFn.Scopes, nir.DebugScope{
		ID:     id,
		Parent: parentID,
		Path:   path,
		Kind:   kind,
		Start:  l.pos(start),
		End:    l.pos(start + length),
	})
	return &scope{
		parent:  parent,
		id:      id,
		path:    path,
		locals:  make(map[int]string),
		mutable: make(map[int]bool),
	}
}

// debugPath 生成人类可读的作用域路径。序号只在同一父作用域、同一 kind 内
// 递增；它不是跨版本稳定标识，只用于同一次编译结果里的阅读和排查。
func (l *lowerer) debugPath(parent *scope, kind string) string {
	if parent == nil {
		return "function"
	}
	if parent.childCounts == nil {
		parent.childCounts = make(map[string]int, 2)
	}
	parent.childCounts[kind]++
	return fmt.Sprintf("%s/%s#%d", parent.path, kind, parent.childCounts[kind])
}

func (l *lowerer) addDebugLocal(sc *scope, name, sourceName, kind string, typ int, pos *nir.Pos, mutable bool) {
	if l.usedLocals == nil {
		l.usedLocals = make(map[string]bool)
	}
	l.usedLocals[name] = true
	if l.debugFn == nil || sc == nil {
		return
	}
	l.debugFn.Locals = append(l.debugFn.Locals, nir.DebugLocal{
		Name:       name,
		SourceName: sourceName,
		Kind:       kind,
		Type:       typ,
		Scope:      sc.id,
		Pos:        pos,
		Mutable:    mutable,
	})
}

// emitLet 同时生成 NIR let 和调试局部值。所有 let 都应经过这里，避免执行
// 语句和调试信息两条路径各自维护。
func (l *lowerer) emitLet(sc *scope, name string, value *nir.Expr, pos *nir.Pos, sourceName, kind string, typ int, mutable bool) nir.Stmt {
	l.addDebugLocal(sc, name, sourceName, kind, typ, pos, mutable)
	return nir.Stmt{Op: nir.OpLet, Name: name, Value: value, Mutable: mutable, Pos: pos}
}

func (l *lowerer) emitTemp(sc *scope, name string, value *nir.Expr, pos *nir.Pos, typ int) nir.Stmt {
	return l.emitLet(sc, name, value, pos, "", nir.DebugLocalTemporary, typ, false)
}

func (l *lowerer) addTempBinding(sc *scope, name string, typ int, pos *nir.Pos) {
	l.addDebugLocal(sc, name, "", nir.DebugLocalTemporary, typ, pos, false)
}

func (l *lowerer) function(decl *frontend.Declaration) (*nir.Function, error) {
	l.loops = nil
	l.nextLoopLabels = nil
	l.currentModule = decl.Module
	if snapshot := l.snapshots[decl.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	if decl.Result == nil {
		return nil, l.fail(decl.Start, "lower.bad-type", "函数 %q 缺少返回类型摘要", decl.Name)
	}
	l.collectBoxedDecls(decl.Body)
	resultID, err := l.types.id(decl.Result)
	if err != nil {
		return nil, l.fail(decl.Start, "lower.bad-type", "函数 %q 的返回类型：%v", decl.Name, err)
	}
	fn := &nir.Function{
		Name:   decl.Name,
		Result: resultID,
		Async:  decl.Async,
		Pos:    l.pos(decl.Start),
	}
	bodyResult := fn.Result
	genElemID := 0
	genResultID := fn.Result
	if decl.Generator && decl.Async {
		genObjID, elemID, ok := l.types.asyncGeneratorElemID(fn.Result)
		if !ok {
			return nil, l.fail(decl.Start, "lower.bad-type", "异步生成器函数 %q 返回类型必须是 AsyncGenerator<T>", decl.Name)
		}
		genElemID = elemID
		genResultID = genObjID
		bodyResult = nir.TypeVoid
	} else if decl.Generator {
		elemID, ok := l.types.generatorElemID(fn.Result)
		if !ok {
			return nil, l.fail(decl.Start, "lower.bad-type", "生成器函数 %q 返回类型必须是 Generator<T>", decl.Name)
		}
		genElemID = elemID
		bodyResult = nir.TypeVoid
	} else if decl.Async {
		pDef := l.types.promiseDef(fn.Result)
		if pDef == nil {
			return nil, l.fail(decl.Start, "lower.bad-type", "async 函数 %q 返回类型必须是 Promise<T>", decl.Name)
		}
		bodyResult = pDef.Element
	}
	l.beginDebugFunction(decl.Name)
	sc := l.rootScope(decl.Start, decl.Length)
	sc.params = make(map[int]string, len(decl.Parameters))
	type paramEntry struct {
		decl     *frontend.Declaration
		rawName  string
		rawType  int
		valType  int
	}
	entries := make([]paramEntry, 0, len(decl.Parameters))
	for _, id := range decl.Parameters {
		param, ok := l.facts.Declaration(id)
		if !ok || param.Kind != frontend.DeclParameter {
			return nil, l.fail(decl.Start, "lower.unknown-param", "函数 %q 的参数 ID %d 不存在", decl.Name, id)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, l.fail(param.Start, "lower.bad-type", "参数 %q：%v", param.Name, err)
		}
		if paramID == nir.TypeVoid {
			return nil, l.fail(param.Start, "lower.bad-type", "参数 %q 不能是 void", param.Name)
		}
		rawName := param.Name
		rawType := paramID
		if param.HasDefault {
			rawName = l.uniqueRawParamName(param.Name)
			rawType = l.types.unionWithUndefined(paramID)
		}
		fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
		if !param.HasDefault && param.Pattern == nil {
			sc.params[id] = rawName
		}
		l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
		entries = append(entries, paramEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
	}
	if decl.Body == nil {
		return nil, l.fail(decl.Start, "lower.missing-body", "函数 %q 没有函数体", decl.Name)
	}
	l.result = bodyResult
	l.inAsync = decl.Async
	l.inGenerator = decl.Generator
	l.genElemType = genElemID
	l.genResultType = genResultID
	defer func() {
		l.result = 0
		l.inAsync = false
		l.inGenerator = false
		l.genBufName = ""
		l.genElemType = 0
		l.genResultType = 0
	}()
	var prologue []nir.Stmt
	if decl.Generator {
		bufName, bufStmt := l.emitGeneratorPrologue(sc, genElemID, decl.Start)
		l.genBufName = bufName
		prologue = append(prologue, bufStmt)
	}
	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				return nil, err
			}
			prologue = append(prologue, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				return nil, err
			}
			prologue = append(prologue, bindStmts...)
		}
	}
	var body []nir.Stmt
	if decl.Generator {
		body, err = l.blockStmts(decl.Body, sc)
		if err != nil {
			return nil, err
		}
		if !nir.BlockReturns(body) {
			body = append(body, l.emitGeneratorReturn(sc, decl.Start)...)
		}
	} else {
		body, err = l.block(decl.Body, sc, bodyResult)
		if err != nil {
			return nil, err
		}
	}
	fn.Body = append(prologue, body...)
	l.finishDebugFunction()
	return fn, nil
}

// entry 把模块体降低成入口函数：顶层 const 按源码顺序求值并绑定成局部值。
func (l *lowerer) entry() (*nir.Function, error) {
	return l.entryWith(EntryName, l.facts.Module, l.facts.ModulePath)
}

func (l *lowerer) entryWith(name string, body *frontend.Node, module string) (*nir.Function, error) {
	fn := &nir.Function{Name: name, Result: nir.TypeVoid}
	l.beginDebugFunction(name)
	start, length := 0, 0
	if body != nil {
		start, length = body.Start, body.Length
	}
	sc := l.rootScope(start, length)
	sc.params = map[int]string{}
	l.inInit = true
	defer func() { l.inInit = false }()
	stmts, err := l.initBody(body, module, sc, "")
	if err != nil {
		return nil, err
	}
	fn.Body = append(stmts, nir.Stmt{Op: nir.OpReturn})
	l.finishDebugFunction()
	return fn, nil
}

// registerGlobals 预先按模块初始化顺序登记所有顶层 const 的 NIR 全局槽位，
// 使函数体在降低阶段即可按声明 ID 解析到对应的 OpGlobal。
func (l *lowerer) registerGlobals(body *frontend.Node, module, prefix string) ([]nir.Global, error) {
	if snapshot := l.snapshots[module]; snapshot != nil {
		l.snapshot = snapshot
	}
	l.currentModule = module
	if body == nil {
		return nil, nil
	}
	var out []nir.Global
	for i := range body.Children {
		stmt := &body.Children[i]
		if stmt.Kind == "ClassDeclaration" && stmt.Decl != 0 {
			if cls, ok := l.classesByID[stmt.Decl]; ok {
				sGlobals, err := l.registerClassStaticGlobals(cls)
				if err != nil {
					return nil, err
				}
				out = append(out, sGlobals...)
			}
			continue
		}
		if stmt.Kind == "EnumDeclaration" && stmt.Decl != 0 {
			decl, ok := l.facts.Declaration(stmt.Decl)
			if !ok || decl.Kind != frontend.DeclEnum {
				return nil, l.fail(stmt.Start, "lower.unknown-enum", "枚举声明 ID %d 不存在", stmt.Decl)
			}
			for mi := range decl.EnumMembers {
				m := &decl.EnumMembers[mi]
				if m.Init == nil {
					continue
				}
				wantID := nir.TypeNumber
				if m.Kind == frontend.KindString {
					wantID = nir.TypeString
				}
				gName := fmt.Sprintf("$enum$%d$%s", decl.ID, m.Name)
				l.reserved[gName] = true
				if l.enumGlobals[decl.ID] == nil {
					l.enumGlobals[decl.ID] = make(map[string]string)
				}
				l.enumGlobals[decl.ID][m.Name] = gName
				out = append(out, nir.Global{Name: gName, Type: wantID, Pos: l.pos(m.Start)})
			}
			continue
		}
		if stmt.Kind == "VariableStatement" {
			var walkPat func(n *frontend.Node) error
			walkPat = func(n *frontend.Node) error {
				if n == nil {
					return nil
				}
				if n.Kind == "BindingElement" && n.Decl != 0 {
					decl, ok := l.facts.Declaration(n.Decl)
					if !ok || decl.Kind != frontend.DeclConst {
						return nil
					}
					if _, exists := l.globals[decl.ID]; exists {
						return l.fail(n.Start, "lower.duplicate-const", "常量 %q 重复定义", decl.Name)
					}
					if decl.Type == nil {
						return l.fail(n.Start, "lower.bad-type", "常量 %q 缺少类型摘要", decl.Name)
					}
					wantID, err := l.valueTypeID(decl.Type)
					if err != nil {
						return l.fail(n.Start, "lower.bad-type", "常量 %q：%v", decl.Name, err)
					}
					name := prefix + decl.Name
					l.globals[decl.ID] = name
					l.reserved[name] = true
					out = append(out, nir.Global{Name: name, Type: wantID, Pos: l.pos(n.Start)})
					return nil
				}
				for j := range n.Children {
					ch := &n.Children[j]
					if ch.Kind == "VariableDeclarationList" || ch.Kind == "VariableDeclaration" || ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" || ch.Kind == "BindingElement" {
						if err := walkPat(ch); err != nil {
							return err
						}
					}
				}
				return nil
			}
			if err := walkPat(stmt); err != nil {
				return nil, err
			}
			continue
		}
		if stmt.Kind != "Const" {
			continue
		}
		decl, ok := l.facts.Declaration(stmt.Decl)
		if !ok || decl.Kind != frontend.DeclConst {
			return nil, l.fail(stmt.Start, "lower.unknown-const", "模块语句引用的常量 ID %d 不存在", stmt.Decl)
		}
		if _, exists := l.globals[decl.ID]; exists {
			return nil, l.fail(stmt.Start, "lower.duplicate-const", "常量 %q 重复定义", decl.Name)
		}
		if decl.Body == nil {
			return nil, l.fail(stmt.Start, "lower.missing-value", "常量 %q 没有初始值", decl.Name)
		}
		if decl.Type == nil {
			return nil, l.fail(stmt.Start, "lower.bad-type", "常量 %q 缺少类型摘要", decl.Name)
		}
		wantID, err := l.valueTypeID(decl.Type)
		if err != nil {
			return nil, l.fail(stmt.Start, "lower.bad-type", "常量 %q：%v", decl.Name, err)
		}
		name := prefix + decl.Name
		l.globals[decl.ID] = name
		l.reserved[name] = true
		out = append(out, nir.Global{Name: name, Type: wantID, Pos: l.pos(stmt.Start)})
	}
	return out, nil
}

// initBody 把一个模块体降低成初始化语句。模块级 const 求值一次并通过
// setGlobal 写入预先登记的全局槽位，声明 ID 是它的身份；跨模块读取按同一个
// ID 命中同一个全局槽位，因此不会重新执行初始化表达式。
func (l *lowerer) initBody(body *frontend.Node, module string, sc *scope, prefix string) ([]nir.Stmt, error) {
	if snapshot := l.snapshots[module]; snapshot != nil {
		l.snapshot = snapshot
	}
	l.currentModule = module
	if body == nil {
		return nil, nil
	}
	l.collectBoxedDecls(body)
	var out []nir.Stmt
	for i := range body.Children {
		stmt := &body.Children[i]
		switch stmt.Kind {
		case "TypeAliasDeclaration", "InterfaceDeclaration", "ModuleDeclaration":
			// 类型声明与纯类型模块增强不产生运行时值；能力检查已经核对过类别。
			continue
		case "ImportDeclaration", "ExportDeclaration", "ExportAssignment", "EmptyStatement", "DebuggerStatement":
			// 导入、再导出、默认导出绑定、空语句与 debugger 语句不产生运行时语句。
			continue
		case "EnumDeclaration":
			eStmts, err := l.initEnumDecl(stmt, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, eStmts...)
		case "ClassDeclaration":
			cls, ok := l.classesByID[stmt.Decl]
			if !ok {
				return nil, l.fail(stmt.Start, "lower.unknown-class", "类声明 ID %d 不存在", stmt.Decl)
			}
			sStmts, err := l.initClassStatics(cls, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, sStmts...)
		case "Const":
			decl, ok := l.facts.Declaration(stmt.Decl)
			if !ok || decl.Kind != frontend.DeclConst {
				return nil, l.fail(stmt.Start, "lower.unknown-const", "模块语句引用的常量 ID %d 不存在", stmt.Decl)
			}
			if l.initializedGlobals[decl.ID] {
				return nil, l.fail(stmt.Start, "lower.duplicate-const", "常量 %q 重复定义", decl.Name)
			}
			if decl.Body == nil {
				return nil, l.fail(stmt.Start, "lower.missing-value", "常量 %q 没有初始值", decl.Name)
			}
			if decl.Type == nil {
				return nil, l.fail(stmt.Start, "lower.bad-type", "常量 %q 缺少类型摘要", decl.Name)
			}
			wantID, err := l.valueTypeID(decl.Type)
			if err != nil {
				return nil, l.fail(stmt.Start, "lower.bad-type", "常量 %q：%v", decl.Name, err)
			}
			l.collectBoxedDecls(decl.Body)
			value, pre, err := l.valueAs(decl.Body, wantID, "常量 "+decl.Name+" ", sc, 1)
			if err != nil {
				return nil, err
			}
			name, ok := l.globals[decl.ID]
			if !ok {
				name = prefix + decl.Name
				l.globals[decl.ID] = name
			}
			out = append(out, pre...)
			out = append(out, nir.Stmt{Op: nir.OpSetGlobal, Name: name, Value: value, Pos: l.pos(stmt.Start)})
			l.initializedGlobals[decl.ID] = true
		case "VariableStatement", "ExpressionStatement", "IfStatement", "WhileStatement", "DoStatement",
			"ForStatement", "ForOfStatement", "ForInStatement", "LabeledStatement", "Block":
			s, err := l.statement(stmt, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, s...)
		default:
			return nil, l.fail(stmt.Start, "lower.unsupported-statement", "模块级语句 %s 不在本阶段子集内", stmt.Kind)
		}
	}
	return out, nil
}

func (l *lowerer) block(block *frontend.Node, sc *scope, result int) ([]nir.Stmt, error) {
	body, err := l.blockStmts(block, sc)
	if err != nil {
		return nil, err
	}
	if result == nir.TypeVoid {
		// void 函数正常结束等价于一条空 return；如果分支已经覆盖所有路径，
		// 不再补一条不可达的 return。
		if !nir.BlockReturns(body) {
			body = append(body, nir.Stmt{Op: nir.OpReturn})
		}
		return body, nil
	}
	if !nir.BlockReturns(body) {
		pos := nir.FirstMissingReturn(body)
		return nil, l.failNir(pos, block.Start, "lower.missing-return", "返回 %s 的函数有路径没有 return", l.typeLabel(result))
	}
	return body, nil
}

// blockStmts 降低一个语句块，不负责补 return。if 的分支用它：分支里是否
// 返回由源码决定，补齐函数返回值是函数体自己的事。
func (l *lowerer) blockStmts(block *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if block.Kind != "Block" {
		return nil, l.fail(block.Start, "lower.bad-body", "语句块是 %s，应为 Block", block.Kind)
	}
	return l.lowerStmtSlice(block.Children, sc)
}

func (l *lowerer) statement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	switch stmt.Kind {
	case "ReturnStatement":
		if l.inGenerator {
			return l.emitGeneratorReturn(sc, stmt.Start), nil
		}
		if len(stmt.Children) == 0 {
			if l.inConstructor {
				return []nir.Stmt{{Op: nir.OpReturn, Value: localExpr(l.thisName, l.pos(stmt.Start)), Pos: l.pos(stmt.Start)}}, nil
			}
			if l.result != nir.TypeVoid {
				return nil, l.fail(stmt.Start, "lower.missing-value", "返回 %s 的函数里 return 必须带值", l.typeLabel(l.result))
			}
			return []nir.Stmt{{Op: nir.OpReturn, Pos: l.pos(stmt.Start)}}, nil
		}
		if len(stmt.Children) > 1 {
			return nil, l.fail(stmt.Start, "lower.bad-arity", "return 有 %d 个值", len(stmt.Children))
		}
		if l.result == nir.TypeVoid {
			if stmt.Children[0].Kind == "VoidExpression" {
				_, pre, err := l.expr(&stmt.Children[0], sc, 1)
				if err != nil {
					return nil, err
				}
				return append(pre, nir.Stmt{Op: nir.OpReturn, Pos: l.pos(stmt.Start)}), nil
			}
			if l.inAsync && stmt.Children[0].Type != nil && l.facts.ResolveType(stmt.Children[0].Type).Kind == frontend.KindPromise {
				val, pre, err := l.expr(&stmt.Children[0], sc, 1)
				if err != nil {
					return nil, err
				}
				pre = append(pre, nir.Stmt{Op: nir.OpDiscard, Value: &nir.Expr{Op: nir.OpAwait, Type: nir.TypeVoid, Operand: val, Pos: l.pos(stmt.Start)}, Pos: l.pos(stmt.Start)})
				return append(pre, nir.Stmt{Op: nir.OpReturn, Pos: l.pos(stmt.Start)}), nil
			}
			return nil, l.fail(stmt.Start, "lower.void-value", "void 函数的 return 不能带返回值")
		}
		var value *nir.Expr
		var pre []nir.Stmt
		var err error
		if l.inAsync {
			value, pre, err = l.asyncReturnValue(&stmt.Children[0], l.result, "返回值", sc, 1)
		} else {
			value, pre, err = l.valueAs(&stmt.Children[0], l.result, "返回值", sc, 1)
		}
		if err != nil {
			return nil, err
		}
		return append(pre, nir.Stmt{Op: nir.OpReturn, Value: value, Pos: l.pos(stmt.Start)}), nil
	case "ExpressionStatement":
		if len(stmt.Children) != 1 {
			return nil, l.fail(stmt.Start, "lower.bad-arity", "表达式语句有 %d 个子节点", len(stmt.Children))
		}
		inner := &stmt.Children[0]
		switch {
		case inner.Kind == "YieldExpression":
			return l.lowerYieldStmt(inner, sc)
		case inner.Kind == "BinaryExpression" && inner.Op == "=":
			return l.assignment(inner, sc)
		case inner.Kind == "BinaryExpression" && isSupportedCompoundAssignment(inner.Op):
			return l.compoundAssignment(inner, sc)
		case isIncDec(inner):
			return l.incDecStatement(inner, sc)
		case inner.Kind == "VoidExpression":
			_, pre, err := l.expr(inner, sc, 1)
			return pre, err
		}
		arg, ok, err := l.consoleLog(inner)
		if err != nil {
			return nil, err
		}
		if ok {
			if arg.Type == nil || !isValueKind(arg.Type.Kind) {
				return nil, l.fail(arg.Start, "lower.bad-type", "console.log 的参数不是 number、boolean 或 string")
			}
			value, pre, err := l.expr(arg, sc, 1)
			if err != nil {
				return nil, err
			}
			return append(pre, nir.Stmt{Op: nir.OpPrint, Value: value, Pos: l.pos(stmt.Start)}), nil
		}
		// 其余表达式语句求值后丢弃结果：`f();` 的副作用要保留，`answer;`
		// 不打印任何东西。两条要求都落在 discard 上。
		value, pre, err := l.expr(inner, sc, 1)
		if err != nil {
			return nil, err
		}
		return append(pre, nir.Stmt{Op: nir.OpDiscard, Value: value, Pos: l.pos(stmt.Start)}), nil
	case "IfStatement":
		return l.ifStatement(stmt, sc)
	case "SwitchStatement":
		return l.switchStatement(stmt, sc)
	case "ThrowStatement":
		return l.throwStatement(stmt, sc)
	case "TryStatement":
		return l.tryStatement(stmt, sc)
	case "WhileStatement":
		return l.whileStatement(stmt, sc)
	case "ForStatement":
		return l.forStatement(stmt, sc)
	case "ForOfStatement":
		return l.forOfStatement(stmt, sc)
	case "ForInStatement":
		return l.forInStatement(stmt, sc)
	case "DoStatement":
		return l.doStatement(stmt, sc)
	case "LabeledStatement":
		return l.labeledStatement(stmt, sc)
	case "BreakStatement", "ContinueStatement":
		return l.jumpStatement(stmt, sc)
	case "VariableStatement":
		return l.localDeclaration(stmt, sc)
	case "FunctionDeclaration":
		return l.localFunctionDeclaration(stmt, sc)
	case "ClassDeclaration":
		return l.localClassDeclaration(stmt, sc)
	case "EnumDeclaration":
		return l.localEnumDeclaration(stmt, sc)
	case "EmptyStatement", "DebuggerStatement":
		return nil, nil
	case "Block":
		return l.blockStmts(stmt, l.childScope(sc, nir.DebugScopeBranch, stmt))
	default:
		return nil, l.fail(stmt.Start, "lower.unsupported-statement", "语句 %s 不在本阶段子集内", stmt.Kind)
	}
}

// ifStatement 降低 if / else / else if。条件在调用方的作用域里求值一次；
// 两条分支各自开一个子作用域，分支里的 let 不会泄漏到外面。
func (l *lowerer) ifStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(stmt.Children) < 2 || len(stmt.Children) > 3 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "if 有 %d 个子节点", len(stmt.Children))
	}
	condNode := &stmt.Children[0]
	if err := l.typedOperand(condNode, frontend.KindBoolean, "if 的条件"); err != nil {
		return nil, err
	}
	cond, pre, err := l.expr(condNode, sc, 1)
	if err != nil {
		return nil, err
	}
	then, err := l.branchStmts(&stmt.Children[1], l.childScope(sc, nir.DebugScopeBranch, &stmt.Children[1]))
	if err != nil {
		return nil, err
	}
	var els []nir.Stmt
	if len(stmt.Children) == 3 {
		els, err = l.branchStmts(&stmt.Children[2], l.childScope(sc, nir.DebugScopeBranch, &stmt.Children[2]))
		if err != nil {
			return nil, err
		}
	}
	return append(pre, nir.Stmt{Op: nir.OpIf, Cond: cond, Then: then, Else: els, Pos: l.pos(stmt.Start)}), nil
}

// branchStmts 降低一条分支。带花括号的分支是 Block；单条语句（包括 else if）
// 也合法，包成只有一个元素的语句列表。
func (l *lowerer) branchStmts(node *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if node.Kind == "Block" {
		return l.blockStmts(node, sc)
	}
	return l.statement(node, sc)
}

// whileStatement 降低 `while (cond) { body }`。条件的准备语句放进 CondPre，
// 验证器和 bridge 会在每一轮重新执行它们；循环体单独开一个子作用域。
func (l *lowerer) whileStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	if len(stmt.Children) != 2 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "while 有 %d 个子节点", len(stmt.Children))
	}
	condNode, bodyNode := &stmt.Children[0], &stmt.Children[1]
	if err := l.typedOperand(condNode, frontend.KindBoolean, "while 的条件"); err != nil {
		return nil, err
	}
	condScope := l.childScope(sc, nir.DebugScopePrelude, condNode)
	cond, condPre, err := l.expr(condNode, condScope, 1)
	if err != nil {
		return nil, err
	}
	id := l.nextLoop + 1
	l.nextLoop = id
	l.loops = append(l.loops, loopFrame{id: id, labels: labels})
	body, err := l.branchStmts(bodyNode, l.childScope(sc, nir.DebugScopeLoop, bodyNode))
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	return []nir.Stmt{{
		Op:      nir.OpWhile,
		CondPre: condPre,
		Cond:    cond,
		Body:    body,
		ID:      id,
		Pos:     l.pos(stmt.Start),
	}}, nil
}

// doStatement 降低 do { body } while (cond)。它不新增 NIR 操作：循环体先
// 无条件执行一次，再在每轮末尾检查条件，假值用 break 退出。continue 不能
// 直接跳回循环开头，否则会跳过条件；循环栈记录尾部条件，continue 前先执行
// 同一检查。
func (l *lowerer) doStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	if len(stmt.Children) != 2 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "do...while 有 %d 个子节点；需要循环体和条件", len(stmt.Children))
	}
	bodyNode, condNode := &stmt.Children[0], &stmt.Children[1]
	if err := l.typedOperand(condNode, frontend.KindBoolean, "do...while 的条件"); err != nil {
		return nil, err
	}
	id := l.nextLoop + 1
	l.nextLoop = id
	l.loops = append(l.loops, loopFrame{id: id, labels: labels, check: condNode})
	body, err := l.branchStmts(bodyNode, l.childScope(sc, nir.DebugScopeLoop, bodyNode))
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	condScope := l.childScope(sc, nir.DebugScopePrelude, condNode)
	cond, condPre, err := l.expr(condNode, condScope, 1)
	if err != nil {
		return nil, err
	}
	body = append(body, condPre...)
	body = append(body, nir.Stmt{
		Op:   nir.OpIf,
		Cond: &nir.Expr{Op: nir.OpNot, Operand: cond, Pos: l.pos(condNode.Start)},
		Then: []nir.Stmt{{Op: nir.OpBreak, Target: id, Pos: l.pos(condNode.Start)}},
		Pos:  l.pos(condNode.Start),
	})
	return []nir.Stmt{{
		Op:   nir.OpWhile,
		Cond: boolExpr(true, l.pos(stmt.Start)),
		Body: body,
		ID:   id,
		Pos:  l.pos(stmt.Start),
	}}, nil
}

// forStatement 降低经典 for (init?; cond?; update?) body。初始化可选，条件省略时
// 降级为恒真 OpWhile，循环体末尾追加更新；continue 的位置由 jumpStatement 补更新。
func (l *lowerer) forStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	initNode, condNode, update, bodyNode, ok := frontend.ParseForParts(stmt)
	if !ok {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "for 有 %d 个子节点，结构非法", len(stmt.Children))
	}
	if update != nil && !isSupportedForUpdate(update) {
		return nil, l.fail(update.Start, "lower.bad-operator", "for 的更新表达式只支持赋值、复合赋值与自增自减")
	}
	if condNode != nil {
		if err := l.typedOperand(condNode, frontend.KindBoolean, "for 的条件"); err != nil {
			return nil, err
		}
	}
	headerScope := l.childScope(sc, nir.DebugScopeBranch, stmt)
	var init []nir.Stmt
	var boxedFor []boxedForVar
	if initNode != nil {
		var err error
		init, boxedFor, err = l.forInit(initNode, headerScope)
		if err != nil {
			return nil, err
		}
	}
	var cond *nir.Expr
	var condPre []nir.Stmt
	if condNode != nil {
		condScope := l.childScope(headerScope, nir.DebugScopePrelude, condNode)
		var err error
		cond, condPre, err = l.expr(condNode, condScope, 1)
		if err != nil {
			return nil, err
		}
	} else {
		t := nir.Bool(true)
		t.Pos = l.pos(stmt.Start)
		cond = &t
	}
	id := l.nextLoop + 1
	l.nextLoop = id
	l.loops = append(l.loops, loopFrame{
		id:          id,
		labels:      labels,
		update:      update,
		headerScope: headerScope,
		boxedFor:    boxedFor,
	})
	bodyScope := l.childScope(headerScope, nir.DebugScopeLoop, bodyNode)
	body, err := l.branchStmts(bodyNode, bodyScope)
	if err == nil {
		for _, bf := range boxedFor {
			body = append(body, l.cloneBoxedForVar(bf.name, bf.cell, bf.elem, bodyScope, stmt.Start)...)
		}
		if update != nil {
			var updateStmts []nir.Stmt
			updateStmts, err = l.forUpdate(update, headerScope)
			body = append(body, updateStmts...)
		}
	}
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	return append(init, nir.Stmt{
		Op:      nir.OpWhile,
		CondPre: condPre,
		Cond:    cond,
		Body:    body,
		ID:      id,
		Pos:     l.pos(stmt.Start),
	}), nil
}

// forInit 降低 for 的初始化声明或初始化表达式。支持多个 let 循环变量（含未初始化 let）
// 以及普通赋值/复合赋值/自增自减初始化；被闭包捕获的循环变量各自装箱为独立堆单元。
func (l *lowerer) forInit(list *frontend.Node, sc *scope) ([]nir.Stmt, []boxedForVar, error) {
	if list.Kind != "VariableDeclarationList" {
		stmts, err := l.forUpdate(list, sc)
		return stmts, nil, err
	}
	if len(list.Children) == 0 {
		return nil, nil, l.fail(list.Start, "lower.bad-declaration", "for 的初始化声明列表为空")
	}
	var out []nir.Stmt
	var boxed []boxedForVar
	for i := range list.Children {
		declNode := &list.Children[i]
		if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
			return nil, nil, l.fail(declNode.Start, "lower.bad-declaration", "for 的初始化缺少声明身份")
		}
		decl, ok := l.facts.Declaration(declNode.Decl)
		if !ok || decl.Kind != frontend.DeclLet {
			return nil, nil, l.fail(declNode.Start, "lower.bad-declaration", "for 的循环变量必须是 let")
		}
		wantID, err := l.valueTypeID(decl.Type)
		if err != nil {
			return nil, nil, l.fail(decl.Start, "lower.bad-type", "for 的循环变量 %q：%v", decl.Name, err)
		}
		var value *nir.Expr
		var pre []nir.Stmt
		switch len(declNode.Children) {
		case 0:
			value, pre, err = l.zeroValue(wantID, sc, declNode.Start)
		case 1:
			value, pre, err = l.valueAs(&declNode.Children[0], wantID, "for 的循环变量 "+decl.Name, sc, 1)
		default:
			return nil, nil, l.fail(declNode.Start, "lower.missing-value", "for 的循环变量 %q 初始值数量非法", decl.Name)
		}
		if err != nil {
			return nil, nil, err
		}
		out = append(out, pre...)
		l.nextFor++
		name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)
		if l.boxedDecls[decl.ID] {
			boxStmts, err := l.emitBoxedDecl(sc, decl, name, value, wantID, declNode.Start, true)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, boxStmts...)
			boxed = append(boxed, boxedForVar{name: name, cell: l.types.cellType(wantID), elem: wantID})
			continue
		}
		if !sc.define(decl.ID, name, true) {
			return nil, nil, l.fail(decl.Start, "lower.duplicate-name", "for 的循环变量 %q 重复定义", decl.Name)
		}
		out = append(out, l.emitLet(sc, name, value, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, wantID, true))
	}
	return out, boxed, nil
}

// forUpdate 降低 for 的更新表达式。支持简单赋值、+= / -= / *= / /=、++ / --
// 以及逗号分隔的多个更新表达式，与独立语句共用同一套目标、可变性和类型检查。
func (l *lowerer) forUpdate(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	switch {
	case n.Kind == "BinaryExpression" && n.Op == "," && len(n.Children) == 2:
		left, err := l.forUpdate(&n.Children[0], sc)
		if err != nil {
			return nil, err
		}
		right, err := l.forUpdate(&n.Children[1], sc)
		if err != nil {
			return nil, err
		}
		return append(left, right...), nil
	case n.Kind == "BinaryExpression" && n.Op == "=":
		return l.assignment(n, sc)
	case n.Kind == "BinaryExpression" && isSupportedCompoundAssignment(n.Op):
		return l.compoundAssignment(n, sc)
	case isIncDec(n):
		return l.incDecStatement(n, sc)
	default:
		return nil, l.fail(n.Start, "lower.bad-operator", "for 的更新表达式只支持赋值、复合赋值与自增自减")
	}
}

// bindForOfTarget 将 for...of / for await...of 当前轮的元素值绑定到单个循环变量或解构模式。
func (l *lowerer) bindForOfTarget(declNode *frontend.Node, decl *frontend.Declaration, bindExpr *nir.Expr, bindTypeID int, bodyScope *scope) ([]nir.Stmt, error) {
	if decl == nil {
		pat := &declNode.Children[0]
		var pre []nir.Stmt
		if bindExpr.Op != nir.OpLocal {
			srcName := l.tempName()
			pre = append(pre, l.emitTemp(bodyScope, srcName, bindExpr, l.pos(declNode.Start), bindTypeID))
			bindExpr = localExpr(srcName, l.pos(declNode.Start))
		}
		bindStmts, err := l.lowerBindingPattern(pat, bindExpr, bindTypeID, bodyScope)
		if err != nil {
			return nil, err
		}
		return append(pre, bindStmts...), nil
	}
	l.nextFor++
	name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)
	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		return l.emitBoxedDecl(bodyScope, decl, name, bindExpr, bindTypeID, declNode.Start, false)
	}
	l.reserved[name] = true
	if !bodyScope.define(decl.ID, name, decl.Mutable) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "for...of 的循环变量 %q 重复定义", decl.Name)
	}
	return []nir.Stmt{l.emitLet(bodyScope, name, bindExpr, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, bindTypeID, decl.Mutable)}, nil
}

// forOfStatement 降低 for (const x of xs) 以及解构目标 for (const [k, v] of pairs)。
// 可迭代对象只求值一次并物化成临时数组/生成器/迭代器；每轮取出元素并绑定到
// 单个循环变量或解构模式，continue 跳转前先推进下标。
func (l *lowerer) forOfStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	if len(stmt.Children) != 3 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "for...of 有 %d 个子节点；需要循环变量、可迭代对象和循环体", len(stmt.Children))
	}
	list, iterable, bodyNode := &stmt.Children[0], &stmt.Children[1], &stmt.Children[2]
	if list.Kind != "VariableDeclarationList" || len(list.Children) != 1 {
		return nil, l.fail(list.Start, "lower.bad-declaration", "for...of 的循环变量只支持一个声明")
	}
	declNode := &list.Children[0]
	isDestructured := declNode.Kind == "VariableDeclaration" && declNode.Decl == 0 && len(declNode.Children) == 1 &&
		(declNode.Children[0].Kind == "ObjectBindingPattern" || declNode.Children[0].Kind == "ArrayBindingPattern")
	var decl *frontend.Declaration
	declID := 0
	if !isDestructured {
		if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
			return nil, l.fail(declNode.Start, "lower.bad-declaration", "for...of 的循环变量缺少声明身份")
		}
		var ok bool
		decl, ok = l.facts.Declaration(declNode.Decl)
		if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
			return nil, l.fail(declNode.Start, "lower.bad-declaration", "for...of 的循环变量必须是 const 或 let")
		}
		if decl.Type == nil {
			return nil, l.fail(declNode.Start, "lower.bad-type", "for...of 的循环变量缺少类型摘要")
		}
		var err error
		declID, err = l.types.id(decl.Type)
		if err != nil {
			return nil, l.fail(decl.Start, "lower.bad-type", "for...of 的循环变量 %q：%v", decl.Name, err)
		}
	}
	if iterable.Type == nil {
		return nil, l.fail(iterable.Start, "lower.bad-type", "for...of 的可迭代对象缺少类型摘要")
	}
	isForAwait := stmt.Op == "await"
	resolvedIter := l.resolvedBaseTypeForNode(iterable)
	arrayID, err := l.types.id(resolvedIter)
	if err != nil {
		return nil, l.fail(iterable.Start, "lower.bad-type", "for...of 的可迭代对象：%v", err)
	}
	if isForAwait {
		if genObjID, elemID, ok := l.types.asyncGeneratorElemID(arrayID); ok {
			genPromiseVal, genPre, err := l.expr(iterable, sc, 1)
			if err != nil {
				return nil, err
			}
			targetID := declID
			if targetID == 0 {
				targetID = elemID
				if pDef := l.types.promiseDef(elemID); pDef != nil {
					targetID = pDef.Element
				}
			}
			awaitedGen := &nir.Expr{Op: nir.OpAwait, Type: genObjID, Operand: genPromiseVal, Pos: l.pos(iterable.Start)}
			return l.forOfGenerator(stmt, declNode, decl, iterable, bodyNode, awaitedGen, genPre, genObjID, elemID, targetID, sc, labels)
		}
	}
	if elemID, ok := l.types.generatorElemID(arrayID); ok {
		genVal, genPre, err := l.expr(iterable, sc, 1)
		if err != nil {
			return nil, err
		}
		targetID := declID
		if targetID == 0 {
			targetID = elemID
			if isForAwait {
				if pDef := l.types.promiseDef(elemID); pDef != nil {
					targetID = pDef.Element
				}
			}
		}
		return l.forOfGenerator(stmt, declNode, decl, iterable, bodyNode, genVal, genPre, arrayID, elemID, targetID, sc, labels)
	}
	array := l.types.arrayDef(arrayID)
	if array == nil {
		if resolvedIter != nil && resolvedIter.Kind == frontend.KindObject && resolvedIter.Name != "" {
			if isForAwait && l.hasSymbolAsyncIterator(iterable, resolvedIter) {
				return l.forAwaitCustomAsyncIterable(stmt, declNode, decl, iterable, bodyNode, resolvedIter, declID, sc, labels)
			}
			return l.forOfCustomIterable(stmt, declNode, decl, iterable, bodyNode, resolvedIter, declID, sc, labels)
		}
		return nil, l.fail(iterable.Start, "lower.bad-type", "for...of 只支持数组、Generator、AsyncGenerator 或实现 [Symbol.iterator]()/[Symbol.asyncIterator]() 的类")
	}
	awaitArrayElem := false
	if declID == 0 {
		declID = array.Element
		if isForAwait {
			if pDef := l.types.promiseDef(array.Element); pDef != nil {
				declID = pDef.Element
				awaitArrayElem = true
			}
		}
	} else if declID != array.Element {
		if isForAwait {
			if pDef := l.types.promiseDef(array.Element); pDef != nil && pDef.Element == declID {
				awaitArrayElem = true
			}
		}
		if !awaitArrayElem {
			return nil, l.fail(decl.Start, "lower.bad-type", "for...of 的循环变量类型与数组元素类型不一致")
		}
	}
	value, pre, err := l.expr(iterable, sc, 1)
	if err != nil {
		return nil, err
	}
	arrayName := l.tempName()
	pre = append(pre, l.emitTemp(sc, arrayName, value, l.pos(iterable.Start), arrayID))
	indexName := l.tempName()
	// 隐藏下标必须可变；用带 mutable 的 let 而不是 emitTemp 的只读临时值。
	pre = append(pre, l.emitLet(sc, indexName, numberExpr(0, l.pos(stmt.Start)), l.pos(stmt.Start), "", nir.DebugLocalTemporary, nir.TypeNumber, true))

	id := l.nextLoop + 1
	l.nextLoop = id
	indexNext := nir.Stmt{
		Op:   nir.OpSet,
		Name: indexName,
		Value: &nir.Expr{
			Op:       nir.OpBinary,
			Operator: "+",
			Left:     localExpr(indexName, l.pos(stmt.Start)),
			Right:    numberExpr(1, l.pos(stmt.Start)),
			Pos:      l.pos(stmt.Start),
		},
		Pos: l.pos(stmt.Start),
	}
	bodyScope := l.childScope(sc, nir.DebugScopeLoop, bodyNode)
	elementName := l.tempName()
	l.addTempBinding(bodyScope, elementName, array.Element, l.pos(declNode.Start))
	// index 绑定的是只读元素；循环变量或解构叶节点另建成普通 let（若被闭包捕获则每轮
	// 分配独立堆单元），let 才能在循环体里重新赋值，const 仍保持只读。
	body := []nir.Stmt{{
		Op:    nir.OpIndex,
		Name:  elementName,
		Type:  array.Element,
		Value: localExpr(arrayName, l.pos(iterable.Start)),
		Index: localExpr(indexName, l.pos(stmt.Start)),
		Pos:   l.pos(declNode.Start),
	}}
	bindExpr := localExpr(elementName, l.pos(declNode.Start))
	if awaitArrayElem {
		awaitedName := l.tempName()
		body = append(body, l.emitTemp(bodyScope, awaitedName, &nir.Expr{
			Op:      nir.OpAwait,
			Type:    declID,
			Operand: bindExpr,
			Pos:     l.pos(declNode.Start),
		}, l.pos(declNode.Start), declID))
		bindExpr = localExpr(awaitedName, l.pos(declNode.Start))
	}
	bindStmts, err := l.bindForOfTarget(declNode, decl, bindExpr, declID, bodyScope)
	if err != nil {
		return nil, err
	}
	body = append(body, bindStmts...)
	l.loops = append(l.loops, loopFrame{id: id, labels: labels, continues: []nir.Stmt{indexNext}})
	stmts, err := l.branchStmts(bodyNode, bodyScope)
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	body = append(body, stmts...)
	body = append(body, indexNext)
	cond := &nir.Expr{
		Op:       nir.OpCompare,
		Operator: "<",
		Left:     localExpr(indexName, l.pos(stmt.Start)),
		Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(arrayName, l.pos(iterable.Start)), Pos: l.pos(stmt.Start)},
		Pos:      l.pos(stmt.Start),
	}
	return append(pre, nir.Stmt{
		Op:   nir.OpWhile,
		Cond: cond,
		Body: body,
		ID:   id,
		Pos:  l.pos(stmt.Start),
	}), nil
}

// forInStatement 降低 for (const k in obj)。目标对象只求值一次，按静态对象/类
// 形状的可枚举属性顺序物化键数组（跳过 $classId、$err 与 #private 编码字段）；
// 若对象含可选属性，同步生成运行时存在性掩码以跳过值为 undefined 的缺省可选字段。
// 零 NIR Schema 6 扩展，Go Fork 与 C99 后端原生一致。
func (l *lowerer) forInStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	if len(stmt.Children) != 3 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "for...in 有 %d 个子节点；需要循环变量、目标对象和循环体", len(stmt.Children))
	}
	list, target, bodyNode := &stmt.Children[0], &stmt.Children[1], &stmt.Children[2]
	if list.Kind != "VariableDeclarationList" || len(list.Children) != 1 {
		return nil, l.fail(list.Start, "lower.bad-declaration", "for...in 的循环变量只支持一个声明")
	}
	declNode := &list.Children[0]
	if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
		return nil, l.fail(declNode.Start, "lower.bad-declaration", "for...in 的循环变量缺少声明身份")
	}
	decl, ok := l.facts.Declaration(declNode.Decl)
	if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
		return nil, l.fail(declNode.Start, "lower.bad-declaration", "for...in 的循环变量必须是 const 或 let")
	}
	if decl.Type == nil {
		return nil, l.fail(declNode.Start, "lower.bad-type", "for...in 的循环变量缺少类型摘要")
	}
	declID, err := l.types.id(decl.Type)
	if err != nil || declID != nir.TypeString {
		return nil, l.fail(declNode.Start, "lower.bad-type", "for...in 的循环变量类型必须为 string")
	}
	if target.Type == nil {
		return nil, l.fail(target.Start, "lower.bad-type", "for...in 的目标对象缺少类型摘要")
	}
	targetType := l.resolvedBaseTypeForNode(target)
	if targetType != nil && targetType.Kind == frontend.KindIntersection {
		flat, err := l.facts.FlattenIntersection(targetType)
		if err != nil {
			return nil, l.fail(target.Start, "lower.bad-type", "for...in 的目标交叉类型：%v", err)
		}
		targetType = flat
	}
	if targetType == nil || targetType.Kind != frontend.KindObject {
		return nil, l.fail(target.Start, "lower.bad-type", "for...in 只支持静态形状对象、类实例或对象交叉类型")
	}
	objID, err := l.types.id(targetType)
	if err != nil {
		return nil, l.fail(target.Start, "lower.bad-type", "for...in 的目标对象：%v", err)
	}
	objDef := l.types.objectDef(objID)
	if objDef == nil {
		return nil, l.fail(target.Start, "lower.bad-type", "for...in 的目标对象没有静态布局")
	}
	nirProps := make(map[string]*nir.TypeProperty, len(objDef.Properties))
	for i := range objDef.Properties {
		nirProps[objDef.Properties[i].Name] = &objDef.Properties[i]
	}
	propByName := make(map[string]*frontend.Property, len(targetType.Properties))
	for i := range targetType.Properties {
		propByName[targetType.Properties[i].Name] = &targetType.Properties[i]
	}
	type enumProp struct {
		name     string
		optional bool
	}
	var enumProps []enumProp
	seenProp := make(map[string]bool, len(targetType.Properties))
	hasOptional := false
	addProp := func(name string) {
		if name == "" || seenProp[name] || name == "$classId" || name == "$classDesc" || name == "$err" || strings.HasPrefix(name, "$priv$") {
			return
		}
		np := nirProps[name]
		if np == nil {
			return
		}
		seenProp[name] = true
		p := propByName[name]
		opt := p != nil && p.Optional && l.types.isUnionMember(np.Type, nir.TypeUndefined)
		if opt {
			hasOptional = true
		}
		enumProps = append(enumProps, enumProp{name: name, optional: opt})
	}
	// 类实例按继承链从基类到派生类的构造顺序枚举字段（与 JS super() 后初始化子类字段一致）。
	if targetType.Name != "" && len(l.classByName[targetType.Name]) > 0 {
		cls := l.classByName[targetType.Name][0]
		var chain []*frontend.Declaration
		visited := make(map[int]bool)
		for cur := cls; cur != nil && !visited[cur.ID]; {
			visited[cur.ID] = true
			chain = append(chain, cur)
			if cur.BaseClass == 0 {
				break
			}
			cur = l.classesByID[cur.BaseClass]
		}
		for i := len(chain) - 1; i >= 0; i-- {
			for _, m := range l.classMembers[chain[i].ID] {
				if m.Kind == frontend.DeclField {
					addProp(m.Name)
				}
			}
		}
	}
	for i := range targetType.Properties {
		addProp(targetType.Properties[i].Name)
	}

	// 始终求值目标表达式一次以保留副作用。
	objVal, pre, err := l.expr(target, sc, 1)
	if err != nil {
		return nil, err
	}
	objName := l.tempName()
	pre = append(pre, l.emitTemp(sc, objName, objVal, l.pos(target.Start), objID))

	// 物化静态键数组 keys: string[]。
	keyArrayID := l.types.arrayOf(nir.TypeString)
	keyItems := make([]nir.Expr, 0, len(enumProps))
	for _, ep := range enumProps {
		s := nir.String(ep.name)
		s.Pos = l.pos(stmt.Start)
		keyItems = append(keyItems, s)
	}
	keysName := l.tempName()
	l.addTempBinding(sc, keysName, keyArrayID, l.pos(stmt.Start))
	pre = append(pre, nir.Stmt{
		Op:    nir.OpArray,
		Name:  keysName,
		Type:  keyArrayID,
		Items: keyItems,
		Pos:   l.pos(stmt.Start),
	})

	// 若含可选属性，同步物化存在性数组 present: boolean[]，跳过运行时为 undefined 的可选属性。
	presentName := ""
	if hasOptional {
		boolArrayID := l.types.arrayOf(nir.TypeBool)
		presentItems := make([]nir.Expr, 0, len(enumProps))
		for _, ep := range enumProps {
			if !ep.optional {
				presentItems = append(presentItems, *boolExpr(true, l.pos(stmt.Start)))
				continue
			}
			fieldExpr := &nir.Expr{
				Op:      nir.OpField,
				Name:    ep.name,
				Operand: localExpr(objName, l.pos(target.Start)),
				Pos:     l.pos(stmt.Start),
			}
			isUndef := &nir.Expr{
				Op:      nir.OpIs,
				Type:    nir.TypeUndefined,
				Operand: fieldExpr,
				Pos:     l.pos(stmt.Start),
			}
			presentItems = append(presentItems, nir.Expr{
				Op:      nir.OpNot,
				Operand: isUndef,
				Pos:     l.pos(stmt.Start),
			})
		}
		presentName = l.tempName()
		l.addTempBinding(sc, presentName, boolArrayID, l.pos(stmt.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpArray,
			Name:  presentName,
			Type:  boolArrayID,
			Items: presentItems,
			Pos:   l.pos(stmt.Start),
		})
	}

	indexName := l.tempName()
	pre = append(pre, l.emitLet(sc, indexName, numberExpr(0, l.pos(stmt.Start)), l.pos(stmt.Start), "", nir.DebugLocalTemporary, nir.TypeNumber, true))

	id := l.nextLoop + 1
	l.nextLoop = id
	indexNext := nir.Stmt{
		Op:   nir.OpSet,
		Name: indexName,
		Value: &nir.Expr{
			Op:       nir.OpBinary,
			Operator: "+",
			Left:     localExpr(indexName, l.pos(stmt.Start)),
			Right:    numberExpr(1, l.pos(stmt.Start)),
			Pos:      l.pos(stmt.Start),
		},
		Pos: l.pos(stmt.Start),
	}

	bodyScope := l.childScope(sc, nir.DebugScopeLoop, bodyNode)
	var body []nir.Stmt
	if presentName != "" {
		flagName := l.tempName()
		l.addTempBinding(bodyScope, flagName, nir.TypeBool, l.pos(stmt.Start))
		body = append(body, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  flagName,
			Type:  nir.TypeBool,
			Value: localExpr(presentName, l.pos(stmt.Start)),
			Index: localExpr(indexName, l.pos(stmt.Start)),
			Pos:   l.pos(stmt.Start),
		})
		body = append(body, nir.Stmt{
			Op:   nir.OpIf,
			Cond: &nir.Expr{Op: nir.OpNot, Operand: localExpr(flagName, l.pos(stmt.Start)), Pos: l.pos(stmt.Start)},
			Then: []nir.Stmt{
				indexNext,
				{Op: nir.OpContinue, Target: id, Pos: l.pos(stmt.Start)},
			},
			Pos: l.pos(stmt.Start),
		})
	}

	l.nextFor++
	name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)
	keyName := l.tempName()
	l.addTempBinding(bodyScope, keyName, nir.TypeString, l.pos(declNode.Start))
	body = append(body, nir.Stmt{
		Op:    nir.OpIndex,
		Name:  keyName,
		Type:  nir.TypeString,
		Value: localExpr(keysName, l.pos(stmt.Start)),
		Index: localExpr(indexName, l.pos(stmt.Start)),
		Pos:   l.pos(declNode.Start),
	})
	bindExpr := localExpr(keyName, l.pos(declNode.Start))
	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		boxStmts, err := l.emitBoxedDecl(bodyScope, decl, name, bindExpr, nir.TypeString, declNode.Start, false)
		if err != nil {
			return nil, err
		}
		body = append(body, boxStmts...)
	} else {
		if !bodyScope.define(decl.ID, name, decl.Mutable) {
			return nil, l.fail(decl.Start, "lower.duplicate-name", "for...in 的循环变量 %q 重复定义", decl.Name)
		}
		body = append(body, l.emitLet(bodyScope, name, bindExpr, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, nir.TypeString, decl.Mutable))
	}

	l.loops = append(l.loops, loopFrame{id: id, labels: labels, continues: []nir.Stmt{indexNext}})
	stmts, err := l.branchStmts(bodyNode, bodyScope)
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	body = append(body, stmts...)
	body = append(body, indexNext)
	cond := &nir.Expr{
		Op:       nir.OpCompare,
		Operator: "<",
		Left:     localExpr(indexName, l.pos(stmt.Start)),
		Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(keysName, l.pos(stmt.Start)), Pos: l.pos(stmt.Start)},
		Pos:      l.pos(stmt.Start),
	}
	return append(pre, nir.Stmt{
		Op:   nir.OpWhile,
		Cond: cond,
		Body: body,
		ID:   id,
		Pos:  l.pos(stmt.Start),
	}), nil
}

// labeledStatement 降低 `label: 语句`。循环与 switch 标签由对应构造器消费；
// 块与 if 标签降低为一次执行的 OpWhile(true) + 尾部 OpBreak，零 NIR 扩展支持 break label。
func (l *lowerer) labeledStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(stmt.Children) != 2 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "标签语句有 %d 个子节点；需要标签名和一条语句", len(stmt.Children))
	}
	label := &stmt.Children[0]
	if label.Kind != "Identifier" || label.Name == "" {
		return nil, l.fail(label.Start, "lower.bad-label", "标签语句缺少标签名")
	}
	inner := &stmt.Children[1]
	switch inner.Kind {
	case "LabeledStatement", "WhileStatement", "DoStatement", "ForStatement", "ForOfStatement", "ForInStatement", "SwitchStatement", "Block", "IfStatement":
	default:
		return nil, l.fail(inner.Start, "lower.bad-label", "标签 %q 只能用于循环、switch、语句块或 if 语句", label.Name)
	}
	prev := l.nextLoopLabels
	l.nextLoopLabels = append(append([]string(nil), prev...), label.Name)
	defer func() { l.nextLoopLabels = prev }()
	if inner.Kind == "Block" || inner.Kind == "IfStatement" {
		labels := l.takeLabels()
		id := l.nextLoop + 1
		l.nextLoop = id
		l.loops = append(l.loops, loopFrame{id: id, labels: labels, isBlock: true})
		body, err := l.branchStmts(inner, l.childScope(sc, nir.DebugScopeBranch, inner))
		l.loops = l.loops[:len(l.loops)-1]
		if err != nil {
			return nil, err
		}
		if !nir.BlockReturns(body) {
			body = append(body, nir.Stmt{Op: nir.OpBreak, Target: id, Pos: l.pos(stmt.Start)})
		}
		return []nir.Stmt{{
			Op:   nir.OpWhile,
			ID:   id,
			Cond: boolExpr(true, l.pos(stmt.Start)),
			Body: body,
			Pos:  l.pos(stmt.Start),
		}}, nil
	}
	return l.statement(inner, sc)
}

// jumpStatement 降低 break / continue。不带标签时目标是当前最内层循环；
// 带标签时从循环栈由内向外找带该标签的循环。continue 跳到下一轮条件检查
// 之前，需要按目标循环补执行更新、隐藏下标递增或 do...while 的尾部条件。
func (l *lowerer) jumpStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	frame, err := l.jumpTarget(stmt)
	if err != nil {
		return nil, err
	}
	op := nir.OpBreak
	var out []nir.Stmt
	if stmt.Kind == "ContinueStatement" {
		op = nir.OpContinue
		steps, err := l.continueSteps(frame, sc, stmt.Start)
		if err != nil {
			return nil, err
		}
		out = append(out, steps...)
	}
	return append(out, nir.Stmt{
		Op:     op,
		Target: frame.id,
		Pos:    l.pos(stmt.Start),
	}), nil
}

// jumpTarget 解析跳转目标。无标签 break 跳过块标签指向栈顶循环或 switch；无标签 continue
// 跳过 switch 与块标签指向最近的外层循环；带标签时从内向外匹配 labels，continue 拒绝非循环目标。
func (l *lowerer) jumpTarget(stmt *frontend.Node) (loopFrame, error) {
	if len(stmt.Children) == 0 {
		if stmt.Kind == "ContinueStatement" {
			for i := len(l.loops) - 1; i >= 0; i-- {
				if !l.loops[i].isSwitch && !l.loops[i].isBlock {
					return l.loops[i], nil
				}
			}
			return loopFrame{}, l.fail(stmt.Start, "lower.loop-target", "continue 不在循环里")
		}
		for i := len(l.loops) - 1; i >= 0; i-- {
			if !l.loops[i].isBlock {
				return l.loops[i], nil
			}
		}
		return loopFrame{}, l.fail(stmt.Start, "lower.loop-target", "%s 不在循环或 switch 里", stmt.Kind)
	}
	if len(stmt.Children) != 1 {
		return loopFrame{}, l.fail(stmt.Start, "lower.bad-arity", "%s 有 %d 个标签子节点", stmt.Kind, len(stmt.Children))
	}
	label := &stmt.Children[0]
	if label.Kind != "Identifier" || label.Name == "" {
		return loopFrame{}, l.fail(label.Start, "lower.bad-label", "%s 的标签名缺失", stmt.Kind)
	}
	for i := len(l.loops) - 1; i >= 0; i-- {
		for _, name := range l.loops[i].labels {
			if name == label.Name {
				if stmt.Kind == "ContinueStatement" && (l.loops[i].isSwitch || l.loops[i].isBlock) {
					return loopFrame{}, l.fail(label.Start, "lower.bad-label", "continue 的目标标签 %q 不是循环语句", label.Name)
				}
				return l.loops[i], nil
			}
		}
	}
	return loopFrame{}, l.fail(label.Start, "lower.bad-label", "%s 引用了未知标签 %q", stmt.Kind, label.Name)
}

// continueSteps 生成 continue 在跳到下一轮条件检查前必须执行的步骤。
// JavaScript 的 continue 先走目标循环的更新：for 的更新表达式、for...of 的
// 隐藏下标递增或 do...while 的尾部条件。每次 continue 独立降低，临时名不会
// 与正常路径的更新冲突。
func (l *lowerer) continueSteps(frame loopFrame, sc *scope, offset int) ([]nir.Stmt, error) {
	var out []nir.Stmt
	for _, bf := range frame.boxedFor {
		out = append(out, l.cloneBoxedForVar(bf.name, bf.cell, bf.elem, sc, offset)...)
	}
	if frame.update != nil {
		updateScope := sc
		if frame.headerScope != nil {
			updateScope = frame.headerScope
		}
		update, err := l.forUpdate(frame.update, updateScope)
		if err != nil {
			return nil, err
		}
		out = append(out, update...)
	}
	out = append(out, frame.continues...)
	if frame.check != nil {
		if err := l.typedOperand(frame.check, frontend.KindBoolean, "do...while 的条件"); err != nil {
			return nil, err
		}
		checkScope := l.childScope(sc, nir.DebugScopePrelude, frame.check)
		cond, condPre, err := l.expr(frame.check, checkScope, 1)
		if err != nil {
			return nil, err
		}
		out = append(out, condPre...)
		out = append(out, nir.Stmt{
			Op:   nir.OpIf,
			Cond: &nir.Expr{Op: nir.OpNot, Operand: cond, Pos: l.pos(offset)},
			Then: []nir.Stmt{{Op: nir.OpBreak, Target: frame.id, Pos: l.pos(offset)}},
			Pos:  l.pos(offset),
		})
	}
	return out, nil
}

// assignment 降低 `target = value;`。支持局部可变 let、对象字段和数组元素；
// 保持「先求值基址 → 再求值下标（如有）→ 再求值右值 → 最后写入」的从左到右顺序。
func (l *lowerer) assignment(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, l.fail(n.Start, "lower.bad-arity", "赋值有 %d 个子节点", len(n.Children))
	}
	target, rhs := &n.Children[0], &n.Children[1]
	switch target.Kind {
	case "Identifier":
		if boxed, ok := l.mutableBoxedTarget(target, sc); ok {
			value, pre, err := l.valueAs(rhs, boxed.elemType, "赋值右侧", sc, 1)
			if err != nil {
				return nil, err
			}
			return append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: boxed.cellExpr(l.pos(target.Start)),
				Name:   "v",
				Value:  value,
				Pos:    l.pos(n.Start),
			}), nil
		}
		name, wantID, err := l.mutableTarget(target, sc)
		if err != nil {
			return nil, err
		}
		value, pre, err := l.valueAs(rhs, wantID, "赋值右侧", sc, 1)
		if err != nil {
			return nil, err
		}
		return append(pre, nir.Stmt{Op: nir.OpSet, Name: name, Value: value, Pos: l.pos(n.Start)}), nil
	case "PropertyAccessExpression":
		if stmts, handled, err := l.tryErrorSubclassSetName(n, target, rhs, sc); handled {
			return stmts, err
		}
		if stmts, handled, err := l.tryAccessorWrite(n, target, rhs, sc); handled {
			return stmts, err
		}
		if st, handled, err := l.resolveStaticFieldWriteTarget(target); handled {
			if err != nil {
				return nil, err
			}
			value, pre, err := l.valueAs(rhs, st.wantID, "赋值右侧", sc, 1)
			if err != nil {
				return nil, err
			}
			return append(pre, st.writeStmt(value, l.pos(n.Start))), nil
		}
		if stmts, handled, err := l.tryConstructorStaticWrite(n, target, rhs, sc); handled {
			return stmts, err
		}
		baseName, prop, pre, err := l.lowerFieldTarget(target, sc)
		if err != nil {
			return nil, err
		}
		value, valPre, err := l.valueAs(rhs, prop.Type, "赋值右侧", sc, 1)
		if err != nil {
			return nil, err
		}
		pre = append(pre, valPre...)
		return append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Name:   prop.Name,
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	case "ElementAccessExpression":
		baseName, indexName, elemID, pre, err := l.lowerIndexTarget(target, sc)
		if err != nil {
			return nil, err
		}
		value, valPre, err := l.valueAs(rhs, elemID, "赋值右侧", sc, 1)
		if err != nil {
			return nil, err
		}
		pre = append(pre, valPre...)
		return append(pre, nir.Stmt{
			Op:     nir.OpSetIndex,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index:  localExpr(indexName, l.pos(target.Children[1].Start)),
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	default:
		return nil, l.fail(target.Start, "lower.assign-target", "赋值目标必须是局部 let、对象字段或数组元素")
	}
}

// lowerFieldTarget 降低对象字段写入目标，先求值并物化基址对象。
func (l *lowerer) lowerFieldTarget(target *frontend.Node, sc *scope) (string, *nir.TypeProperty, []nir.Stmt, error) {
	if target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return "", nil, nil, l.fail(target.Start, "lower.assign-target", "属性写入目标不合法")
	}
	base := &target.Children[0]
	if base.Type == nil {
		return "", nil, nil, l.fail(base.Start, "lower.bad-type", "属性写入的对象缺少类型摘要")
	}
	baseType := l.facts.ResolveType(base.Type)
	if baseType.Kind == frontend.KindTypeParameter && len(l.types.subst) > 0 {
		if sub, err := l.substituteCurrent(baseType); err == nil && sub != nil {
			baseType = l.facts.ResolveType(sub)
		}
	}
	if baseType.Kind == frontend.KindIntersection {
		flat, err := l.facts.FlattenIntersection(baseType)
		if err != nil {
			return "", nil, nil, l.fail(base.Start, "lower.bad-type", "属性写入对象的交叉类型：%v", err)
		}
		baseType = flat
	}
	if baseType.Kind != frontend.KindObject {
		return "", nil, nil, l.fail(target.Start, "lower.assign-target", "属性写入只支持静态对象，实际为 %s", baseType.Kind)
	}
	baseID, err := l.types.id(baseType)
	if err != nil {
		return "", nil, nil, l.fail(base.Start, "lower.bad-type", "属性写入的对象：%v", err)
	}
	def := l.types.objectDef(baseID)
	if def == nil {
		return "", nil, nil, l.fail(base.Start, "lower.bad-type", "属性写入的对象没有静态布局")
	}
	var prop *nir.TypeProperty
	for i := range def.Properties {
		if def.Properties[i].Name == target.Name {
			prop = &def.Properties[i]
			break
		}
	}
	if prop == nil {
		return "", nil, nil, l.fail(target.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(baseID), target.Name)
	}
	baseVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return "", nil, nil, err
	}
	baseName := l.tempName()
	pre = append(pre, l.emitTemp(sc, baseName, baseVal, l.pos(base.Start), baseID))
	return baseName, prop, pre, nil
}

// lowerIndexTarget 降低数组元素写入目标，依次求值并物化数组对象与下标。
func (l *lowerer) lowerIndexTarget(target *frontend.Node, sc *scope) (string, string, int, []nir.Stmt, error) {
	if target.Op == "?." || len(target.Children) != 2 {
		return "", "", 0, nil, l.fail(target.Start, "lower.assign-target", "索引写入目标不合法")
	}
	base, index := &target.Children[0], &target.Children[1]
	if base.Type == nil {
		return "", "", 0, nil, l.fail(base.Start, "lower.bad-type", "索引写入的对象缺少类型摘要")
	}
	baseType := l.facts.ResolveType(base.Type)
	if baseType.Kind != frontend.KindArray {
		return "", "", 0, nil, l.fail(target.Start, "lower.assign-target", "索引写入只支持数组，实际为 %s", baseType.Kind)
	}
	baseID, err := l.types.id(baseType)
	if err != nil {
		return "", "", 0, nil, l.fail(base.Start, "lower.bad-type", "索引写入的对象：%v", err)
	}
	def := l.types.arrayDef(baseID)
	if def == nil {
		return "", "", 0, nil, l.fail(base.Start, "lower.bad-type", "索引写入的对象不是数组")
	}
	if err := l.typedValue(index, nir.TypeNumber, "数组写入下标"); err != nil {
		return "", "", 0, nil, err
	}
	baseVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return "", "", 0, nil, err
	}
	baseName := l.tempName()
	pre = append(pre, l.emitTemp(sc, baseName, baseVal, l.pos(base.Start), baseID))

	indexVal, indexPre, err := l.expr(index, sc, 1)
	if err != nil {
		return "", "", 0, nil, err
	}
	pre = append(pre, indexPre...)
	indexName := l.tempName()
	pre = append(pre, l.emitTemp(sc, indexName, indexVal, l.pos(index.Start), nir.TypeNumber))
	return baseName, indexName, def.Element, pre, nil
}

// mutableTarget 解析标识符赋值目标，返回 NIR 局部名和值类型 ID。
func (l *lowerer) mutableTarget(target *frontend.Node, sc *scope) (string, int, error) {
	if target == nil || target.Kind != "Identifier" {
		return "", 0, l.fail(nodeStart(target), "lower.assign-target", "赋值目标必须是直接名字")
	}
	decl, ok := l.facts.Declaration(target.Target)
	if !ok || target.Target == 0 {
		return "", 0, l.fail(target.Start, "lower.unknown-name", "赋值目标 %q 不是本文件里的声明", target.Name)
	}
	if decl.Kind != frontend.DeclLet {
		return "", 0, l.fail(target.Start, "lower.assign-immutable", "赋值目标 %q 不是可变的 let", target.Name)
	}
	wantID, err := l.valueTypeID(decl.Type)
	if err != nil {
		return "", 0, l.fail(decl.Start, "lower.bad-type", "赋值目标 %q：%v", decl.Name, err)
	}
	name, ok := sc.lookup(decl.ID)
	if !ok {
		return "", 0, l.fail(target.Start, "lower.unknown-name", "赋值目标 %q 不在当前作用域", target.Name)
	}
	if !sc.isMutable(decl.ID) {
		return "", 0, l.fail(target.Start, "lower.assign-immutable", "赋值目标 %q 不是可变的 let", target.Name)
	}
	return name, wantID, nil
}

// compoundOpExpr 根据目标类型与运算符构造复合赋值的新值表达式，并求值右操作数。
func (l *lowerer) compoundOpExpr(n *frontend.Node, op string, wantID int, left *nir.Expr, rhs *frontend.Node, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if n.Op == "+=" && wantID == nir.TypeString {
		if err := l.typedOperand(rhs, frontend.KindString, "复合赋值 += 的右侧"); err != nil {
			return nil, nil, err
		}
		right, pre, err := l.expr(rhs, sc, 1)
		if err != nil {
			return nil, nil, err
		}
		return &nir.Expr{
			Op:    nir.OpConcat,
			Left:  left,
			Right: right,
			Pos:   l.pos(n.Start),
		}, pre, nil
	}
	if wantID != nir.TypeNumber {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "复合赋值 %q 只支持 number 或 string，实际为 %s", n.Op, l.typeLabel(wantID))
	}
	if err := l.typedOperand(rhs, frontend.KindNumber, "复合赋值 "+n.Op+" 的右侧"); err != nil {
		return nil, nil, err
	}
	right, pre, err := l.expr(rhs, sc, 1)
	if err != nil {
		return nil, nil, err
	}
	if op == "**" {
		return &nir.Expr{
			Op:       nir.OpNative,
			Function: "tynel.math.pow",
			Args:     []nir.Expr{*left, *right},
			Type:     nir.TypeNumber,
			Pos:      l.pos(n.Start),
		}, pre, nil
	}
	return &nir.Expr{
		Op:       nir.OpBinary,
		Operator: op,
		Left:     left,
		Right:    right,
		Pos:      l.pos(n.Start),
	}, pre, nil
}

// compoundAssignment 降低独立语句或 for 更新里的复合赋值。
// 逻辑复合赋值（||=、&&=、??=）按短路求值降级为 OpIf + OpSet*；
// `+=` 在目标是 string 时生成 concat，其余算术/位运算生成 binary，最后写回目标。
func (l *lowerer) compoundAssignment(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, l.fail(n.Start, "lower.bad-arity", "复合赋值 %q 有 %d 个子节点", n.Op, len(n.Children))
	}
	if isLogicalCompoundAssignment(n.Op) {
		return l.logicalCompoundAssignment(n, sc)
	}
	op, ok := compoundBinaryOperator(n.Op)
	if !ok {
		return nil, l.fail(n.Start, "lower.bad-operator", "不支持的复合赋值运算符 %q", n.Op)
	}
	target, rhs := &n.Children[0], &n.Children[1]
	switch target.Kind {
	case "Identifier":
		if boxed, ok := l.mutableBoxedTarget(target, sc); ok {
			oldName := l.tempName()
			oldExpr := &nir.Expr{Op: nir.OpField, Name: "v", Operand: boxed.cellExpr(l.pos(target.Start)), Pos: l.pos(target.Start)}
			pre := []nir.Stmt{l.emitTemp(sc, oldName, oldExpr, l.pos(target.Start), boxed.elemType)}
			value, rhsPre, err := l.compoundOpExpr(n, op, boxed.elemType, localExpr(oldName, l.pos(target.Start)), rhs, sc)
			if err != nil {
				return nil, err
			}
			pre = append(pre, rhsPre...)
			return append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: boxed.cellExpr(l.pos(target.Start)),
				Name:   "v",
				Value:  value,
				Pos:    l.pos(n.Start),
			}), nil
		}
		name, wantID, err := l.mutableTarget(target, sc)
		if err != nil {
			return nil, err
		}
		oldName := l.tempName()
		pre := []nir.Stmt{l.emitTemp(sc, oldName, localExpr(name, l.pos(target.Start)), l.pos(target.Start), wantID)}
		value, rhsPre, err := l.compoundOpExpr(n, op, wantID, localExpr(oldName, l.pos(target.Start)), rhs, sc)
		if err != nil {
			return nil, err
		}
		pre = append(pre, rhsPre...)
		return append(pre, nir.Stmt{Op: nir.OpSet, Name: name, Value: value, Pos: l.pos(n.Start)}), nil
	case "PropertyAccessExpression":
		if stmts, handled, err := l.tryAccessorCompoundWrite(n, target, rhs, op, sc); handled {
			return stmts, err
		}
		if st, handled, err := l.resolveStaticFieldWriteTarget(target); handled {
			if err != nil {
				return nil, err
			}
			oldName := l.tempName()
			pre := []nir.Stmt{l.emitTemp(sc, oldName, st.readExpr(l.pos(target.Start)), l.pos(target.Start), st.wantID)}
			value, rhsPre, err := l.compoundOpExpr(n, op, st.wantID, localExpr(oldName, l.pos(target.Start)), rhs, sc)
			if err != nil {
				return nil, err
			}
			pre = append(pre, rhsPre...)
			return append(pre, st.writeStmt(value, l.pos(n.Start))), nil
		}
		baseName, prop, pre, err := l.lowerFieldTarget(target, sc)
		if err != nil {
			return nil, err
		}
		// 按 ECMA-262 顺序在求值右操作数前读取旧值。
		oldName := l.tempName()
		oldRead := &nir.Expr{
			Op:      nir.OpField,
			Name:    prop.Name,
			Operand: localExpr(baseName, l.pos(target.Children[0].Start)),
			Pos:     l.pos(target.Start),
		}
		pre = append(pre, l.emitTemp(sc, oldName, oldRead, l.pos(target.Start), prop.Type))
		value, rhsPre, err := l.compoundOpExpr(n, op, prop.Type, localExpr(oldName, l.pos(target.Start)), rhs, sc)
		if err != nil {
			return nil, err
		}
		pre = append(pre, rhsPre...)
		return append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Name:   prop.Name,
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	case "ElementAccessExpression":
		baseName, indexName, elemID, pre, err := l.lowerIndexTarget(target, sc)
		if err != nil {
			return nil, err
		}
		oldName := l.tempName()
		l.addTempBinding(sc, oldName, elemID, l.pos(target.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  oldName,
			Type:  elemID,
			Value: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index: localExpr(indexName, l.pos(target.Children[1].Start)),
			Pos:   l.pos(target.Start),
		})
		value, rhsPre, err := l.compoundOpExpr(n, op, elemID, localExpr(oldName, l.pos(target.Start)), rhs, sc)
		if err != nil {
			return nil, err
		}
		pre = append(pre, rhsPre...)
		return append(pre, nir.Stmt{
			Op:     nir.OpSetIndex,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index:  localExpr(indexName, l.pos(target.Children[1].Start)),
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	default:
		return nil, l.fail(target.Start, "lower.assign-target", "赋值目标必须是局部 let、对象字段或数组元素")
	}
}

// logicalAssignCond 为短路逻辑复合赋值生成「是否需要执行右侧求值并写回」的条件表达式。
// 当目标类型在静态上不可能满足触发条件（例如非空具体类型上的 ??=）时返回 alwaysSkip=true。
func (l *lowerer) logicalAssignCond(op string, oldRef *nir.Expr, valTypeID int, offset int, sc *scope) (*nir.Expr, []nir.Stmt, bool, error) {
	pos := l.pos(offset)
	switch op {
	case "||=":
		if valTypeID != nir.TypeBool {
			return nil, nil, false, l.fail(offset, "lower.bad-type", "复合赋值 %q 只支持 boolean，实际为 %s", op, l.typeLabel(valTypeID))
		}
		return &nir.Expr{Op: nir.OpNot, Operand: oldRef, Pos: pos}, nil, false, nil
	case "&&=":
		if valTypeID != nir.TypeBool {
			return nil, nil, false, l.fail(offset, "lower.bad-type", "复合赋值 %q 只支持 boolean，实际为 %s", op, l.typeLabel(valTypeID))
		}
		return oldRef, nil, false, nil
	case "??=":
		def := l.types.unionDef(valTypeID)
		if def == nil {
			if valTypeID == nir.TypeNull || valTypeID == nir.TypeUndefined {
				return nil, nil, false, l.fail(offset, "lower.bad-type", "复合赋值 \"??=\" 的目标不能是纯空值 %s", l.typeLabel(valTypeID))
			}
			return nil, nil, true, nil
		}
		var checks []*nir.Expr
		for _, m := range def.Members {
			if m == nir.TypeNull || m == nir.TypeUndefined {
				checks = append(checks, &nir.Expr{Op: nir.OpIs, Type: m, Operand: oldRef, Pos: pos})
			}
		}
		if len(checks) == 0 {
			return nil, nil, true, nil
		}
		cond, condPre := l.combineOr(checks, sc, offset)
		return cond, condPre, false, nil
	default:
		return nil, nil, false, l.fail(offset, "lower.bad-operator", "不支持的逻辑复合赋值运算符 %q", op)
	}
}

// logicalCompoundAssignment 按 ECMA-262 短路语义降低 ||=、&&=、??=：
// 1. 左值接收者与下标只求值一次；
// 2. 读取旧值并按条件分支；
// 3. 仅当条件成立时才求值右操作数并执行写回（或调用 setter）。
func (l *lowerer) logicalCompoundAssignment(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	target, rhs := &n.Children[0], &n.Children[1]
	buildIf := func(pre []nir.Stmt, oldRef *nir.Expr, valTypeID int, makeWrite func(rhsVal *nir.Expr) nir.Stmt) ([]nir.Stmt, error) {
		cond, condPre, alwaysSkip, err := l.logicalAssignCond(n.Op, oldRef, valTypeID, n.Start, sc)
		if err != nil {
			return nil, err
		}
		pre = append(pre, condPre...)
		if alwaysSkip {
			return pre, nil
		}
		thenScope := l.childScope(sc, nir.DebugScopePrelude, rhs)
		rhsVal, rhsPre, err := l.valueAs(rhs, valTypeID, "复合赋值 "+n.Op+" 的右侧", thenScope, 1)
		if err != nil {
			return nil, err
		}
		thenBody := append(rhsPre, makeWrite(rhsVal))
		return append(pre, nir.Stmt{
			Op:   nir.OpIf,
			Cond: cond,
			Then: thenBody,
			Pos:  l.pos(n.Start),
		}), nil
	}
	switch target.Kind {
	case "Identifier":
		if boxed, ok := l.mutableBoxedTarget(target, sc); ok {
			oldName := l.tempName()
			oldRead := &nir.Expr{Op: nir.OpField, Name: "v", Operand: boxed.cellExpr(l.pos(target.Start)), Pos: l.pos(target.Start)}
			pre := []nir.Stmt{l.emitTemp(sc, oldName, oldRead, l.pos(target.Start), boxed.elemType)}
			return buildIf(pre, localExpr(oldName, l.pos(target.Start)), boxed.elemType, func(rhsVal *nir.Expr) nir.Stmt {
				return nir.Stmt{
					Op:     nir.OpSetField,
					Object: boxed.cellExpr(l.pos(target.Start)),
					Name:   "v",
					Value:  rhsVal,
					Pos:    l.pos(n.Start),
				}
			})
		}
		name, wantID, err := l.mutableTarget(target, sc)
		if err != nil {
			return nil, err
		}
		return buildIf(nil, localExpr(name, l.pos(target.Start)), wantID, func(rhsVal *nir.Expr) nir.Stmt {
			return nir.Stmt{Op: nir.OpSet, Name: name, Value: rhsVal, Pos: l.pos(n.Start)}
		})
	case "PropertyAccessExpression":
		if stmts, handled, err := l.tryAccessorLogicalCompoundWrite(n, target, rhs, sc); handled {
			return stmts, err
		}
		if st, handled, err := l.resolveStaticFieldWriteTarget(target); handled {
			if err != nil {
				return nil, err
			}
			oldName := l.tempName()
			oldRead := st.readExpr(l.pos(target.Start))
			pre := []nir.Stmt{l.emitTemp(sc, oldName, oldRead, l.pos(target.Start), st.wantID)}
			return buildIf(pre, localExpr(oldName, l.pos(target.Start)), st.wantID, func(rhsVal *nir.Expr) nir.Stmt {
				return st.writeStmt(rhsVal, l.pos(n.Start))
			})
		}
		baseName, prop, pre, err := l.lowerFieldTarget(target, sc)
		if err != nil {
			return nil, err
		}
		oldName := l.tempName()
		oldRead := &nir.Expr{
			Op:      nir.OpField,
			Name:    prop.Name,
			Operand: localExpr(baseName, l.pos(target.Children[0].Start)),
			Pos:     l.pos(target.Start),
		}
		pre = append(pre, l.emitTemp(sc, oldName, oldRead, l.pos(target.Start), prop.Type))
		return buildIf(pre, localExpr(oldName, l.pos(target.Start)), prop.Type, func(rhsVal *nir.Expr) nir.Stmt {
			return nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(baseName, l.pos(target.Children[0].Start)),
				Name:   prop.Name,
				Value:  rhsVal,
				Pos:    l.pos(n.Start),
			}
		})
	case "ElementAccessExpression":
		baseName, indexName, elemID, pre, err := l.lowerIndexTarget(target, sc)
		if err != nil {
			return nil, err
		}
		oldName := l.tempName()
		l.addTempBinding(sc, oldName, elemID, l.pos(target.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  oldName,
			Type:  elemID,
			Value: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index: localExpr(indexName, l.pos(target.Children[1].Start)),
			Pos:   l.pos(target.Start),
		})
		return buildIf(pre, localExpr(oldName, l.pos(target.Start)), elemID, func(rhsVal *nir.Expr) nir.Stmt {
			return nir.Stmt{
				Op:     nir.OpSetIndex,
				Object: localExpr(baseName, l.pos(target.Children[0].Start)),
				Index:  localExpr(indexName, l.pos(target.Children[1].Start)),
				Value:  rhsVal,
				Pos:    l.pos(n.Start),
			}
		})
	default:
		return nil, l.fail(target.Start, "lower.assign-target", "赋值目标必须是局部 let、对象字段或数组元素")
	}
}

// incDecStatement 降低独立语句或 for 更新里的 `x++`、`++x`、`x--`、`--x`。
// 语句位置不读取表达式返回值，前/后缀都直接降成 `target = target ± 1`。
func (l *lowerer) incDecStatement(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(n.Children) != 1 {
		return nil, l.fail(n.Start, "lower.bad-arity", "自增自减 %q 有 %d 个操作数", n.Op, len(n.Children))
	}
	var op string
	switch n.Op {
	case "++":
		op = "+"
	case "--":
		op = "-"
	default:
		return nil, l.fail(n.Start, "lower.bad-operator", "不支持的自增自减运算符 %q", n.Op)
	}
	target := &n.Children[0]
	switch target.Kind {
	case "Identifier":
		if boxed, ok := l.mutableBoxedTarget(target, sc); ok {
			if boxed.elemType != nir.TypeNumber {
				return nil, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(boxed.elemType))
			}
			value := &nir.Expr{
				Op:       nir.OpBinary,
				Operator: op,
				Left:     &nir.Expr{Op: nir.OpField, Name: "v", Operand: boxed.cellExpr(l.pos(target.Start)), Pos: l.pos(target.Start)},
				Right:    numberExpr(1, l.pos(n.Start)),
				Pos:      l.pos(n.Start),
			}
			return []nir.Stmt{{
				Op:     nir.OpSetField,
				Object: boxed.cellExpr(l.pos(target.Start)),
				Name:   "v",
				Value:  value,
				Pos:    l.pos(n.Start),
			}}, nil
		}
		name, wantID, err := l.mutableTarget(target, sc)
		if err != nil {
			return nil, err
		}
		if wantID != nir.TypeNumber {
			return nil, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(wantID))
		}
		value := &nir.Expr{
			Op:       nir.OpBinary,
			Operator: op,
			Left:     localExpr(name, l.pos(target.Start)),
			Right:    numberExpr(1, l.pos(n.Start)),
			Pos:      l.pos(n.Start),
		}
		return []nir.Stmt{{Op: nir.OpSet, Name: name, Value: value, Pos: l.pos(n.Start)}}, nil
	case "PropertyAccessExpression":
		if stmts, handled, err := l.tryAccessorIncDec(n, target, op, sc); handled {
			return stmts, err
		}
		if st, handled, err := l.resolveStaticFieldWriteTarget(target); handled {
			if err != nil {
				return nil, err
			}
			if st.wantID != nir.TypeNumber {
				return nil, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(st.wantID))
			}
			value := &nir.Expr{
				Op:       nir.OpBinary,
				Operator: op,
				Left:     st.readExpr(l.pos(target.Start)),
				Right:    numberExpr(1, l.pos(n.Start)),
				Pos:      l.pos(n.Start),
			}
			return []nir.Stmt{st.writeStmt(value, l.pos(n.Start))}, nil
		}
		baseName, prop, pre, err := l.lowerFieldTarget(target, sc)
		if err != nil {
			return nil, err
		}
		if prop.Type != nir.TypeNumber {
			return nil, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(prop.Type))
		}
		value := &nir.Expr{
			Op:       nir.OpBinary,
			Operator: op,
			Left: &nir.Expr{
				Op:      nir.OpField,
				Name:    prop.Name,
				Operand: localExpr(baseName, l.pos(target.Children[0].Start)),
				Pos:     l.pos(target.Start),
			},
			Right: numberExpr(1, l.pos(n.Start)),
			Pos:   l.pos(n.Start),
		}
		return append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Name:   prop.Name,
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	case "ElementAccessExpression":
		baseName, indexName, elemID, pre, err := l.lowerIndexTarget(target, sc)
		if err != nil {
			return nil, err
		}
		if elemID != nir.TypeNumber {
			return nil, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(elemID))
		}
		oldName := l.tempName()
		l.addTempBinding(sc, oldName, nir.TypeNumber, l.pos(target.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  oldName,
			Type:  nir.TypeNumber,
			Value: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index: localExpr(indexName, l.pos(target.Children[1].Start)),
			Pos:   l.pos(target.Start),
		})
		value := &nir.Expr{
			Op:       nir.OpBinary,
			Operator: op,
			Left:     localExpr(oldName, l.pos(target.Start)),
			Right:    numberExpr(1, l.pos(n.Start)),
			Pos:      l.pos(n.Start),
		}
		return append(pre, nir.Stmt{
			Op:     nir.OpSetIndex,
			Object: localExpr(baseName, l.pos(target.Children[0].Start)),
			Index:  localExpr(indexName, l.pos(target.Children[1].Start)),
			Value:  value,
			Pos:    l.pos(n.Start),
		}), nil
	default:
		return nil, l.fail(target.Start, "lower.assign-target", "赋值目标必须是局部 let、对象字段或数组元素")
	}
}

// localDeclaration 降低分支里的局部 const。骨架是
// VariableStatement → VariableDeclarationList → VariableDeclaration（支持单条或多条声明、
// 解构绑定以及未初始化的 let x: T;）。
func (l *lowerer) localDeclaration(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	list := variableList(stmt)
	if list == nil {
		return nil, l.fail(stmt.Start, "lower.bad-declaration", "局部变量语句缺少声明列表")
	}
	if len(list.Children) == 0 {
		return nil, l.fail(stmt.Start, "lower.bad-declaration", "局部变量声明列表为空")
	}
	var out []nir.Stmt
	for i := range list.Children {
		declNode := &list.Children[i]
		if declNode.Kind != "VariableDeclaration" {
			return nil, l.fail(declNode.Start, "lower.bad-declaration", "局部变量声明节点类型异常：%s", declNode.Kind)
		}
		if len(declNode.Children) == 2 && (declNode.Children[0].Kind == "ObjectBindingPattern" || declNode.Children[0].Kind == "ArrayBindingPattern") {
			dStmts, err := l.lowerDestructuringDecl(declNode, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, dStmts...)
			continue
		}
		if declNode.Decl == 0 {
			return nil, l.fail(declNode.Start, "lower.bad-declaration", "局部变量缺少声明身份；只支持 const 与 let")
		}
		decl, ok := l.facts.Declaration(declNode.Decl)
		if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
			return nil, l.fail(declNode.Start, "lower.bad-declaration", "局部变量的声明身份 %d 不对", declNode.Decl)
		}
		wantID, err := l.valueTypeID(decl.Type)
		if err != nil {
			return nil, l.fail(decl.Start, "lower.bad-type", "局部值 %q：%v", decl.Name, err)
		}
		var value *nir.Expr
		var pre []nir.Stmt
		switch len(declNode.Children) {
		case 0:
			if decl.Kind != frontend.DeclLet {
				return nil, l.fail(declNode.Start, "lower.missing-value", "局部值 %q 缺少初始值", decl.Name)
			}
			value, pre, err = l.zeroValue(wantID, sc, declNode.Start)
		case 1:
			value, pre, err = l.valueAs(&declNode.Children[0], wantID, "局部值 "+decl.Name, sc, 1)
		default:
			return nil, l.fail(declNode.Start, "lower.missing-value", "局部值 %q 初始值数量非法", decl.Name)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, pre...)
		if boxed, ok := sc.lookupBoxed(decl.ID); ok {
			pos := l.pos(declNode.Start)
			out = append(out, nir.Stmt{
				Op:     nir.OpSetField,
				Object: boxed.cellExpr(pos),
				Name:   "v",
				Value:  value,
				Pos:    pos,
			})
			continue
		}
		if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
			nirName := l.uniqueLocalName(decl.Name)
			boxStmts, err := l.emitBoxedDecl(sc, decl, nirName, value, wantID, declNode.Start, false)
			if err != nil {
				return nil, err
			}
			out = append(out, boxStmts...)
			continue
		}
		nirName := l.uniqueLocalName(decl.Name)
		if !sc.define(decl.ID, nirName, decl.Mutable) {
			return nil, l.fail(decl.Start, "lower.duplicate-name", "局部值 %q 在同一个块里重复定义", decl.Name)
		}
		out = append(out, l.emitLet(sc, nirName, value, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, wantID, decl.Mutable))
	}
	return out, nil
}

// zeroValue 为未初始化的 `let x: T;` 生成类型精确且 GC 安全的零值表达式（零 NIR/ABI 变更）。
// TS 与 SEMA 的必然赋值分析确保该零值在首次显式赋值前不会被读取。
func (l *lowerer) zeroValue(wantID int, sc *scope, offset int) (*nir.Expr, []nir.Stmt, error) {
	pos := l.pos(offset)
	switch wantID {
	case nir.TypeNumber:
		e := nir.Number(0)
		e.Pos = pos
		return &e, nil, nil
	case nir.TypeBool:
		e := nir.Bool(false)
		e.Pos = pos
		return &e, nil, nil
	case nir.TypeString:
		e := nir.String("")
		e.Pos = pos
		return &e, nil, nil
	case nir.TypeNull:
		return &nir.Expr{Op: nir.OpNull, Pos: pos}, nil, nil
	case nir.TypeUndefined:
		return &nir.Expr{Op: nir.OpUndefined, Pos: pos}, nil, nil
	}
	if l.types.arrayDef(wantID) != nil {
		name := l.tempName()
		l.addTempBinding(sc, name, wantID, pos)
		return localExpr(name, pos), []nir.Stmt{{Op: nir.OpArray, Name: name, Type: wantID, Pos: pos}}, nil
	}
	if l.types.objectDef(wantID) != nil {
		name := l.tempName()
		l.addTempBinding(sc, name, wantID, pos)
		return localExpr(name, pos), []nir.Stmt{{Op: nir.OpAlloc, Name: name, Type: wantID, Pos: pos}}, nil
	}
	if def := l.types.tupleDef(wantID); def != nil {
		var pre []nir.Stmt
		items := make([]nir.Expr, len(def.Elements))
		for i, elemID := range def.Elements {
			ev, ep, err := l.zeroValue(elemID, sc, offset)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, ep...)
			items[i] = *ev
		}
		name := l.tempName()
		l.addTempBinding(sc, name, wantID, pos)
		pre = append(pre, nir.Stmt{Op: nir.OpTuple, Name: name, Type: wantID, Items: items, Pos: pos})
		return localExpr(name, pos), pre, nil
	}
	if def := l.types.unionDef(wantID); def != nil && len(def.Members) > 0 {
		memberID := def.Members[0]
		for _, m := range def.Members {
			if m == nir.TypeUndefined || m == nir.TypeNull {
				memberID = m
				break
			}
		}
		mv, mp, err := l.zeroValue(memberID, sc, offset)
		if err != nil {
			return nil, nil, err
		}
		name := l.tempName()
		l.addTempBinding(sc, name, wantID, pos)
		mp = append(mp, nir.Stmt{Op: nir.OpWrap, Name: name, Type: wantID, Value: mv, Pos: pos})
		return localExpr(name, pos), mp, nil
	}
	// 其余不透明/引用类型（Function/List/Map/Set/Error/Promise/Bytes/StringBuilder 等）：
	// 通过 OpAlloc 分配零初始化单字段容器 `{ v: wantID }` 再读取 `.v`，双后端均 GC 安全。
	cellID := l.types.cellType(wantID)
	cellName := l.tempName()
	l.addTempBinding(sc, cellName, cellID, pos)
	valName := l.tempName()
	pre := []nir.Stmt{
		{Op: nir.OpAlloc, Name: cellName, Type: cellID, Pos: pos},
		l.emitTemp(sc, valName, &nir.Expr{Op: nir.OpField, Name: "v", Operand: localExpr(cellName, pos), Pos: pos}, pos, wantID),
	}
	return localExpr(valName, pos), pre, nil
}

func variableList(stmt *frontend.Node) *frontend.Node {
	if stmt.Kind != "VariableStatement" {
		return nil
	}
	for i := range stmt.Children {
		if stmt.Children[i].Kind == "VariableDeclarationList" {
			return &stmt.Children[i]
		}
	}
	return nil
}

// consoleLog 识别 console.log(x) 并返回实参。ok=false 表示这不是一次受限输出。
func (l *lowerer) consoleLog(call *frontend.Node) (*frontend.Node, bool, error) {
	if call.Kind != "CallExpression" || len(call.Children) != 2 {
		return nil, false, nil
	}
	callee := &call.Children[0]
	if callee.Kind != "PropertyAccessExpression" || callee.Name != "log" || len(callee.Children) != 1 {
		return nil, false, nil
	}
	base := &callee.Children[0]
	if base.Kind != "Identifier" || base.Name != "console" || !l.builtinConsole(base) {
		return nil, false, nil
	}
	return &call.Children[1], true, nil
}

// builtinConsole 与能力检查同一判据：本地声明让 Target 非 0；内置 console 的
// 名称引用解析到声明库（bundled lib），导入绑定解析到项目模块或没有目标。
// 没有名称引用时按内置处理，兜底手写事实；真实事实总会记录引用。
func (l *lowerer) builtinConsole(base *frontend.Node) bool {
	if base.Target != 0 {
		return false
	}
	for _, ref := range l.refsByStart[base.Start] {
		if ref.Name == base.Name {
			return strings.HasPrefix(ref.TargetModule, "bundled:")
		}
	}
	return true
}

func (l *lowerer) expr(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n == nil {
		return nil, nil, l.fail(0, "lower.missing-expr", "表达式为空")
	}
	if depth > maxDepth {
		return nil, nil, l.fail(n.Start, "lower.too-deep", "表达式嵌套超过 %d 层", maxDepth)
	}
	switch n.Kind {
	case "ThisKeyword":
		if l.thisName == "" {
			return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "this 不在实例方法或构造器作用域内")
		}
		if l.thisIsParam {
			return &nir.Expr{Op: nir.OpParam, Name: l.thisName, Pos: l.pos(n.Start)}, nil, nil
		}
		return localExpr(l.thisName, l.pos(n.Start)), nil, nil
	case "SatisfiesExpression":
		if len(n.Children) != 1 {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "satisfies 表达式有 %d 个子节点", len(n.Children))
		}
		return l.expr(&n.Children[0], sc, depth+1)
	case "Identifier":
		return l.identifier(n, sc, depth)
	case "NumericLiteral":
		if n.Bits == "" {
			return nil, nil, l.fail(n.Start, "lower.bad-literal", "数字字面量缺少位模式")
		}
		return &nir.Expr{Op: nir.OpNumber, Bits: n.Bits, Pos: l.pos(n.Start)}, nil, nil
	case "NullKeyword":
		return &nir.Expr{Op: nir.OpNull, Pos: l.pos(n.Start)}, nil, nil
	case "UndefinedKeyword":
		return &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)}, nil, nil
	case "ArrowFunction", "FunctionExpression":
		return l.liftArrow(n, sc, depth)
	case "StringLiteral", "NoSubstitutionTemplateLiteral":
		if n.Type == nil || n.Type.Kind != frontend.KindString {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "字符串字面量缺少 string 类型摘要")
		}
		literal := nir.String(n.Name)
		literal.Pos = l.pos(n.Start)
		return &literal, nil, nil
	case "RegularExpressionLiteral":
		return l.lowerRegexLiteral(n, sc)
	case "TemplateExpression":
		return l.templateExpression(n, sc, depth)
	case "TrueKeyword", "FalseKeyword":
		literal := nir.Bool(n.Kind == "TrueKeyword")
		literal.Pos = l.pos(n.Start)
		return &literal, nil, nil
	case "BinaryExpression":
		if n.Op == "=" || isSupportedCompoundAssignment(n.Op) {
			return nil, nil, l.fail(n.Start, "lower.assignment-value", "赋值只能作为独立语句，不能出现在表达式里")
		}
		if n.Op == "??" {
			return l.nullish(n, sc, depth)
		}
		if n.Op == "instanceof" {
			return l.lowerInstanceof(n, sc, depth)
		}
		if n.Op == "in" {
			return l.lowerInExpr(n, sc, depth)
		}
		if n.Op == "&&" || n.Op == "||" {
			return l.shortCircuit(n, sc, depth)
		}
		if isCompare(n.Op) {
			return l.compare(n, sc, depth)
		}
		if !isArithmetic(n.Op) {
			return nil, nil, l.fail(n.Start, "lower.bad-operator", "运算符 %q 不在 + - * / 与比较之内", n.Op)
		}
		if len(n.Children) != 2 {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "二元运算有 %d 个操作数", len(n.Children))
		}
		if n.Op == "+" && (isStringKind(&n.Children[0]) || isStringKind(&n.Children[1])) {
			// string + string 是拼接；混合类型属于能力限制，能力检查会先拒绝，
			// 这里再兜一层，避免生成既不像算术也不像拼接的节点。
			if !isStringKind(&n.Children[0]) || !isStringKind(&n.Children[1]) {
				return nil, nil, l.fail(n.Start, "lower.bad-type", "字符串拼接要求两侧都是 string")
			}
			left, right, pre, err := l.pairOperands(&n.Children[0], &n.Children[1], sc, depth)
			if err != nil {
				return nil, nil, err
			}
			return &nir.Expr{Op: nir.OpConcat, Left: left, Right: right, Pos: l.pos(n.Start)}, pre, nil
		}
		for i := range n.Children {
			if err := l.typedOperand(&n.Children[i], frontend.KindNumber, "运算符 "+n.Op+" 的操作数"); err != nil {
				return nil, nil, err
			}
		}
		left, right, pre, err := l.pairOperands(&n.Children[0], &n.Children[1], sc, depth)
		if err != nil {
			return nil, nil, err
		}
		if n.Op == "**" {
			return &nir.Expr{
				Op:       nir.OpNative,
				Function: "tynel.math.pow",
				Args:     []nir.Expr{*left, *right},
				Type:     nir.TypeNumber,
				Pos:      l.pos(n.Start),
			}, pre, nil
		}
		return &nir.Expr{Op: nir.OpBinary, Operator: n.Op, Left: left, Right: right, Pos: l.pos(n.Start)}, pre, nil
	case "PrefixUnaryExpression":
		return l.unary(n, sc, depth)
	case "TypeOfExpression":
		return l.typeofExpr(n, sc, depth)
	case "ConditionalExpression":
		return l.conditional(n, sc, depth)
	case "VoidExpression":
		if len(n.Children) != 1 {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "void 表达式有 %d 个操作数", len(n.Children))
		}
		val, pre, err := l.expr(&n.Children[0], sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		if val != nil {
			pre = append(pre, nir.Stmt{Op: nir.OpDiscard, Value: val, Pos: l.pos(n.Start)})
		}
		return &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)}, pre, nil
	case "CallExpression", "TaggedTemplateExpression":
		return l.call(n, sc, depth)
	case "AwaitExpression":
		return l.awaitExpr(n, sc, depth)
	case "NewExpression":
		return l.newExpression(n, sc, depth)
	case "ClassExpression":
		return l.lowerClassExpression(n, sc, depth)
	case "MetaProperty":
		return l.lowerMetaProperty(n, sc)
	case "ObjectLiteralExpression":
		return l.objectLiteral(n, sc, depth)
	case "ArrayLiteralExpression":
		return l.arrayLiteral(n, sc, depth)
	case "ElementAccessExpression":
		return l.indexAccess(n, sc, depth)
	case "PropertyAccessExpression":
		if len(n.Children) == 1 && n.Children[0].Kind == "MetaProperty" &&
			(n.Children[0].Name == "import.meta" || n.Children[0].Op == "import.meta") {
			modPath := l.currentModule
			if modPath == "" {
				modPath = l.facts.ModulePath
			}
			var val string
			switch n.Name {
			case "url":
				slash := filepath.ToSlash(modPath)
				if !strings.HasPrefix(slash, "/") {
					slash = "/" + slash
				}
				val = (&url.URL{Scheme: "file", Path: slash}).String()
			case "filename":
				val = modPath
			case "dirname":
				val = filepath.Dir(modPath)
			default:
				return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "不支持的 import.meta.%s", n.Name)
			}
			lit := nir.String(val)
			lit.Pos = l.pos(n.Start)
			return &lit, nil, nil
		}
		if n.Op == "?." {
			return l.optionalAccess(n, sc, depth)
		}
		if eExpr, handled, err := l.tryEnumMemberRead(n); handled {
			return eExpr, nil, err
		}
		if aExpr, aPre, handled, err := l.tryAccessorRead(n, sc, depth); handled {
			return aExpr, aPre, err
		}
		if gExpr, handled, err := l.tryStaticFieldRead(n); handled {
			return gExpr, nil, err
		}
		if cExpr, cPre, handled, err := l.tryConstructorStaticRead(n, sc, depth); handled {
			return cExpr, cPre, err
		}
		if n.Target != 0 {
			return l.namespaceMemberExpr(n, sc, depth)
		}
		if len(n.Children) == 1 && n.Children[0].Kind == "Identifier" && n.Children[0].Target == 0 {
			if exp, ok := l.namespaceStdlibExport(n.Children[0].Name, n.Name); ok {
				return l.lowerStdlibConst(n, exp)
			}
		}
		if rExpr, rPre, handled, err := l.tryRegexPropertyRead(n, sc, depth); handled {
			return rExpr, rPre, err
		}
		if n.Name == "length" && baseNode(n) != nil && baseNode(n).Type != nil {
			switch l.facts.ResolveType(baseNode(n).Type).Kind {
			case frontend.KindString:
				return l.stringLength(n, sc, depth)
			case frontend.KindArray:
				return l.arrayLength(n, sc, depth)
			}
		}
		return l.objectField(n, sc, depth)
	default:
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "表达式 %s 不在本阶段子集内", n.Kind)
	}
}

func (l *lowerer) identifier(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Target == 0 {
		if l.currentEnum != nil {
			if expr, found, err := l.enumMemberValueExpr(l.currentEnum, n.Name, n.Start); found || err != nil {
				return expr, nil, err
			}
		}
		if len(l.arrowParamBindings) > 0 {
			if b, ok := l.arrowParamBindings[len(l.arrowParamBindings)-1][n.Name]; ok {
				return b.expr(l.pos(n.Start)), nil, nil
			}
		}
		if len(l.arrowParamLocals) > 0 {
			if localName, ok := l.arrowParamLocals[len(l.arrowParamLocals)-1][n.Name]; ok {
				return localExpr(localName, l.pos(n.Start)), nil, nil
			}
		}
		if len(l.arrowParams) > 0 && l.arrowParams[len(l.arrowParams)-1][n.Name] {
			return &nir.Expr{Op: nir.OpParam, Name: n.Name, Pos: l.pos(n.Start)}, nil, nil
		}
	}
	if n.Target == 0 && n.Type != nil {
		switch n.Type.Kind {
		case frontend.KindUndefined:
			if n.Name == "undefined" {
				return &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)}, nil, nil
			}
		case frontend.KindNull:
			if n.Name == "null" {
				return &nir.Expr{Op: nir.OpNull, Pos: l.pos(n.Start)}, nil, nil
			}
		}
	}
	decl, ok := l.facts.Declaration(n.Target)
	if !ok || n.Target == 0 {
		if exp, ok := l.stdlibIdentifier(n); ok {
			return l.lowerStdlibConst(n, exp)
		}
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "名称 %q 不是本文件里的声明", n.Name)
	}
	switch decl.Kind {
	case frontend.DeclStdlib:
		exp, ok := l.stdlibDeclExport(decl)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "标准库声明 %s.%s 不存在", decl.Module, decl.Name)
		}
		return l.lowerStdlibConst(n, exp)
	case frontend.DeclParameter:
		if name, ok := sc.lookup(decl.ID); ok {
			return l.narrowedRead(n, decl, localExpr(name, l.pos(n.Start)), sc)
		}
		name, ok := sc.lookupParam(decl.ID)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "参数 %q 不属于当前函数", n.Name)
		}
		return l.narrowedRead(n, decl, &nir.Expr{Op: nir.OpParam, Name: name, Pos: l.pos(n.Start)}, sc)
	case frontend.DeclConst:
		name, ok := l.globals[decl.ID]
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "模块常量 %q 在初始化作用域里不可见", n.Name)
		}
		if l.inInit && !l.initializedGlobals[decl.ID] {
			return nil, nil, l.failSource(n.Start, "lower.const-tdz", "模块初始化期间读取了尚未初始化的常量 %q", decl.Name)
		}
		return l.narrowedRead(n, decl, &nir.Expr{Op: nir.OpGlobal, Name: name, Pos: l.pos(n.Start)}, sc)
	case frontend.DeclLocal, frontend.DeclLet:
		if boxed, ok := sc.lookupBoxed(decl.ID); ok {
			cellRead := &nir.Expr{Op: nir.OpField, Name: "v", Operand: boxed.cellExpr(l.pos(n.Start)), Pos: l.pos(n.Start)}
			return l.narrowedRead(n, decl, cellRead, sc)
		}
		if name, ok := sc.lookup(decl.ID); ok {
			return l.narrowedRead(n, decl, &nir.Expr{Op: nir.OpLocal, Name: name, Pos: l.pos(n.Start)}, sc)
		}
		if name, ok := sc.lookupParam(decl.ID); ok {
			return l.narrowedRead(n, decl, &nir.Expr{Op: nir.OpParam, Name: name, Pos: l.pos(n.Start)}, sc)
		}
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "局部值 %q 不在当前作用域内", n.Name)
	case frontend.DeclFunction:
		if len(l.facts.TypeParametersOf(decl)) > 0 {
			return nil, nil, l.fail(n.Start, "lower.function-value", "泛型函数 %q 必须先实例化后才能作为值", n.Name)
		}
		if n.Type == nil || n.Type.Kind != frontend.KindFunction {
			return nil, nil, l.fail(n.Start, "lower.function-value", "函数 %q 作为值使用时缺少函数类型摘要", n.Name)
		}
		id, err := l.types.id(n.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "函数 %q 作为值：%v", n.Name, err)
		}
		return &nir.Expr{Op: nir.OpFunc, Function: decl.Name, Type: id, Pos: l.pos(n.Start)}, nil, nil
	case frontend.DeclClass:
		if l.classExprIDs[decl.ID] {
			if name, ok := sc.lookup(decl.ID); ok {
				return localExpr(name, l.pos(n.Start)), nil, nil
			}
			if name, ok := sc.lookupParam(decl.ID); ok {
				return &nir.Expr{Op: nir.OpParam, Name: name, Pos: l.pos(n.Start)}, nil, nil
			}
		}
		if len(decl.TypeParams) > 0 {
			return nil, nil, l.fail(n.Start, "lower.generic-class-value", "泛型类 %q 必须先实例化后才能作为值", n.Name)
		}
		gName, err := l.ensureClassValGlobal(decl, n.Type)
		if err != nil {
			return nil, nil, err
		}
		return &nir.Expr{Op: nir.OpGlobal, Name: gName, Pos: l.pos(n.Start)}, nil, nil
	default:
		return nil, nil, l.fail(n.Start, "lower.function-value", "函数 %q 作为值使用", n.Name)
	}
}

// narrowedRead 在读取联合类型存储时按当前表达式类型拆箱。前端已经完成控制
// 流缩窄，`n.Type` 是缩窄后的类型；这里只把标签检查后的值取出来。
func (l *lowerer) narrowedRead(n *frontend.Node, decl *frontend.Declaration, value *nir.Expr, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if decl.Type == nil || n.Type == nil {
		return value, nil, nil
	}
	storage, err := l.types.id(decl.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "读取 %q：%v", n.Name, err)
	}
	got, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "读取 %q：%v", n.Name, err)
	}
	if storage == got || got == nir.TypeNull || got == nir.TypeUndefined {
		return value, nil, nil
	}
	if l.types.isError(storage) && l.errorObjIDs[got] {
		name := l.tempName()
		l.addTempBinding(sc, name, got, l.pos(n.Start))
		return localExpr(name, l.pos(n.Start)), []nir.Stmt{{
			Op:    nir.OpErrorUnwrap,
			Name:  name,
			Type:  got,
			Value: value,
			Pos:   l.pos(n.Start),
		}}, nil
	}
	if l.types.isUnionMember(storage, got) {
		name := l.tempName()
		l.addTempBinding(sc, name, got, l.pos(n.Start))
		return localExpr(name, l.pos(n.Start)), []nir.Stmt{{
			Op:    nir.OpUnwrap,
			Name:  name,
			Type:  got,
			Value: value,
			Pos:   l.pos(n.Start),
		}}, nil
	}
	if l.types.isSubUnion(got, storage) {
		return l.rewrapUnion(value, storage, got, n.Start, sc, nil)
	}
	return value, nil, nil
}

// objectLiteral 降低静态形状对象字面量。字段按源码顺序求值并各自物化成
// 临时值，随后由 object 语句一次性构造对象；这样后续字段的准备语句不会
// 提前到前面字段之前。字段名和类型由 NIR 验证器按目标类型复核。
func (l *lowerer) objectLiteral(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "对象字面量缺少类型摘要")
	}
	id, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "对象字面量：%v", err)
	}
	def := l.types.objectDef(id)
	if def == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "对象字面量的类型不是 object")
	}
	return l.objectLiteralAs(n, id, def, sc, depth)
}

// objectLiteralAs 按目标对象布局降低字面量。已写出的字段按源码顺序求值，
// 每个字段都按属性类型装箱；目标带可选属性时，省略的字段补 wrap undefined。
// 这样对象字面量的自身类型可以只包含写出来的字段，而运行时布局仍是固定
// 字段，读取可选属性总会得到 T | undefined。
func (l *lowerer) objectLiteralAs(n *frontend.Node, typeID int, def *nir.TypeDef, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if hasSpreadNode(n.Children) {
		return l.objectLiteralSpreadAs(n, typeID, def, sc, depth)
	}
	if objectLiteralHasMethodOrAccessor(n.Children) {
		return l.objectLiteralWithMethodsOrAccessors(n, typeID, def, sc, depth)
	}
	props := make(map[string]*nir.TypeProperty, len(def.Properties))
	for i := range def.Properties {
		props[def.Properties[i].Name] = &def.Properties[i]
	}
	var pre []nir.Stmt
	fields := make([]nir.ObjectField, 0, len(def.Properties))
	seen := make(map[string]bool, len(n.Children))
	for i := range n.Children {
		child := &n.Children[i]
		if (child.Kind != "PropertyAssignment" && child.Kind != "ShorthandPropertyAssignment") || child.Name == "" || len(child.Children) != 1 {
			return nil, nil, l.fail(child.Start, "lower.unsupported-object", "对象字段必须是 name: value 或简写属性形式")
		}
		if seen[child.Name] {
			return nil, nil, l.fail(child.Start, "lower.duplicate-name", "对象字段 %q 重复", child.Name)
		}
		seen[child.Name] = true
		prop := props[child.Name]
		if prop == nil {
			return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
		}
		valueNode := &child.Children[0]
		value, valuePre, err := l.valueAs(valueNode, prop.Type, "对象字段 "+child.Name, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, valuePre...)
		name := l.tempName()
		pre = append(pre, l.emitTemp(sc, name, value, l.pos(valueNode.Start), prop.Type))
		fields = append(fields, nir.ObjectField{Name: child.Name, Value: *localExpr(name, l.pos(valueNode.Start))})
	}
	for i := range def.Properties {
		prop := &def.Properties[i]
		if seen[prop.Name] {
			continue
		}
		if !prop.Optional {
			return nil, nil, l.fail(n.Start, "lower.missing-field", "对象字面量缺少必填字段 %q", prop.Name)
		}
		name := l.tempName()
		l.addTempBinding(sc, name, prop.Type, l.pos(n.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  name,
			Type:  prop.Type,
			Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
			Pos:   l.pos(n.Start),
		})
		fields = append(fields, nir.ObjectField{Name: prop.Name, Value: *localExpr(name, l.pos(n.Start))})
	}
	name := l.tempName()
	l.addTempBinding(sc, name, typeID, l.pos(n.Start))
	pre = append(pre, nir.Stmt{Op: nir.OpObject, Name: name, Type: typeID, Fields: fields, Pos: l.pos(n.Start)})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// objectField 降低对象属性读取。字段必须存在于静态形状里，且当前切片只
// 支持必填属性；可选属性要等 undefined 表示。
func (l *lowerer) objectField(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Name == "" || len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "属性访问缺少名字或对象")
	}
	base := &n.Children[0]
	if base.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性访问的对象缺少类型摘要")
	}
	baseType := l.facts.ResolveType(base.Type)
	if baseType.Kind == frontend.KindTypeParameter && len(l.types.subst) > 0 {
		if sub, err := l.substituteCurrent(baseType); err == nil && sub != nil {
			baseType = l.facts.ResolveType(sub)
		}
	}
	if baseType.Kind == frontend.KindIntersection {
		flat, err := l.facts.FlattenIntersection(baseType)
		if err != nil {
			return nil, nil, l.fail(base.Start, "lower.bad-type", "属性访问对象的交叉类型：%v", err)
		}
		baseType = flat
	}
	if baseType.Kind == frontend.KindError {
		return l.errorField(n, base, sc, depth)
	}
	if baseType.Kind != frontend.KindObject && baseType.Kind != frontend.KindUnion {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性访问只支持对象、Error 或对象联合，实际为 %s", baseType.Kind)
	}
	baseID, err := l.types.id(baseType)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性访问的对象：%v", err)
	}
	if l.errorObjIDs[baseID] && (n.Name == "name" || n.Name == "message" || n.Name == "stack") {
		value, pre, err := l.expr(base, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		errExpr := &nir.Expr{Op: nir.OpField, Name: "$err", Operand: value, Pos: l.pos(n.Start)}
		return &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: errExpr, Pos: l.pos(n.Start)}, pre, nil
	}
	if l.types.unionDef(baseID) != nil {
		return l.unionObjectField(n, base, baseID, sc, depth)
	}
	def := l.types.objectDef(baseID)
	if def == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性访问的对象没有静态布局")
	}
	var prop *nir.TypeProperty
	for i := range def.Properties {
		if def.Properties[i].Name == n.Name {
			prop = &def.Properties[i]
			break
		}
	}
	if prop == nil {
		return nil, nil, l.fail(n.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(baseID), n.Name)
	}
	got := l.nodeNirType(n)
	if got != prop.Type && !l.types.isUnionMember(prop.Type, got) && !l.types.isSubUnion(got, prop.Type) {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性 %q 的类型与静态布局不一致", n.Name)
	}
	value, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	fieldExpr := &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: value, Pos: l.pos(n.Start)}
	if got == prop.Type || got == nir.TypeNull || got == nir.TypeUndefined {
		return fieldExpr, pre, nil
	}
	if l.types.isSubUnion(got, prop.Type) {
		return l.rewrapUnion(fieldExpr, prop.Type, got, n.Start, sc, pre)
	}
	// 前端已把可空/可选属性缩窄为非空成员类型，这里显式拆箱。
	name := l.tempName()
	l.addTempBinding(sc, name, got, l.pos(n.Start))
	pre = append(pre, nir.Stmt{
		Op:    nir.OpUnwrap,
		Name:  name,
		Type:  got,
		Value: fieldExpr,
		Pos:   l.pos(n.Start),
	})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// optionalAccess 降低 obj?.field 与 s?.length。左侧只求值一次；select 的非空
// 分支先拆箱再取字段/长度，空值分支把 undefined 包成结果联合。
func (l *lowerer) optionalAccess(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Name == "" || len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "可选属性访问缺少名字或对象")
	}
	base := &n.Children[0]
	if base.Type == nil || n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问缺少类型摘要")
	}
	resultID, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的结果：%v", err)
	}
	resultDef := l.types.unionDef(resultID)
	if resultDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的结果不是联合类型")
	}
	payloadID, resultNullish, ok := nullishMembers(resultDef)
	if !ok || resultNullish != nir.TypeUndefined {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的结果需要 T | undefined")
	}
	baseReadID, err := l.valueReadType(base)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的对象：%v", err)
	}
	baseDef := l.types.unionDef(baseReadID)
	if baseDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的左侧不是可空联合")
	}
	basePayloadID, baseNullishID, ok := nullishMembers(baseDef)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性访问的左侧需要两成员可空联合")
	}
	value, pre, err := l.storageValue(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	pre = append(pre, l.emitTemp(sc, name, value, l.pos(base.Start), baseReadID))
	baseRef := localExpr(name, l.pos(base.Start))

	thenScope := l.childScope(sc, nir.DebugScopePrelude, n)
	valueName := l.tempName()
	l.addTempBinding(thenScope, valueName, basePayloadID, l.pos(n.Start))
	thenPre := []nir.Stmt{{
		Op:    nir.OpUnwrap,
		Name:  valueName,
		Type:  basePayloadID,
		Value: baseRef,
		Pos:   l.pos(n.Start),
	}}
	var access *nir.Expr
	optionalProp := false
	switch {
	case l.types.objectDef(basePayloadID) != nil:
		def := l.types.objectDef(basePayloadID)
		var prop *nir.TypeProperty
		for i := range def.Properties {
			if def.Properties[i].Name == n.Name {
				prop = &def.Properties[i]
				break
			}
		}
		if prop == nil {
			return nil, nil, l.fail(n.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(basePayloadID), n.Name)
		}
		if prop.Optional {
			// 可选属性已按 T | undefined 存储，读出的联合就是结果类型。
			if prop.Type != resultID {
				return nil, nil, l.fail(n.Start, "lower.bad-type", "可选属性 %q 的类型与可选访问结果不一致", n.Name)
			}
			optionalProp = true
		} else if prop.Type != payloadID {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "属性 %q 的类型与可选访问结果不一致", n.Name)
		}
		access = &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: localExpr(valueName, l.pos(n.Start)), Pos: l.pos(n.Start)}
	case basePayloadID == nir.TypeString && n.Name == "length":
		if payloadID != nir.TypeNumber {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "可选 length 的结果需要 number | undefined")
		}
		access = &nir.Expr{Op: nir.OpStrlen, Operand: localExpr(valueName, l.pos(n.Start)), Pos: l.pos(n.Start)}
	case l.types.arrayDef(basePayloadID) != nil && n.Name == "length":
		if payloadID != nir.TypeNumber {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "可选 length 的结果需要 number | undefined")
		}
		access = &nir.Expr{Op: nir.OpLen, Operand: localExpr(valueName, l.pos(n.Start)), Pos: l.pos(n.Start)}
	default:
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "可选属性访问 %q 只支持对象字段、string 或数组的 length", n.Name)
	}
	accessName := l.tempName()
	if optionalProp {
		// 字段值已经是结果联合，直接绑定；不能再 wrap 一层。
		thenPre = append(thenPre, l.emitTemp(thenScope, accessName, access, l.pos(n.Start), resultID))
	} else {
		l.addTempBinding(thenScope, accessName, resultID, l.pos(n.Start))
		thenPre = append(thenPre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  accessName,
			Type:  resultID,
			Value: access,
			Pos:   l.pos(n.Start),
		})
	}

	elseScope := l.childScope(sc, nir.DebugScopePrelude, n)
	undefinedName := l.tempName()
	l.addTempBinding(elseScope, undefinedName, resultID, l.pos(n.Start))
	elsePre := []nir.Stmt{{
		Op:    nir.OpWrap,
		Name:  undefinedName,
		Type:  resultID,
		Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
		Pos:   l.pos(n.Start),
	}}

	resultName := l.tempName()
	l.addTempBinding(sc, resultName, resultID, l.pos(n.Start))
	test := &nir.Expr{Op: nir.OpIs, Type: baseNullishID, Operand: baseRef, Pos: l.pos(n.Start)}
	pre = append(pre, nir.Stmt{
		Op:        nir.OpSelect,
		Name:      resultName,
		Cond:      &nir.Expr{Op: nir.OpNot, Operand: test, Pos: l.pos(n.Start)},
		Then:      thenPre,
		ThenValue: localExpr(accessName, l.pos(n.Start)),
		Else:      elsePre,
		ElseValue: localExpr(undefinedName, l.pos(n.Start)),
		Type:      resultID,
		Pos:       l.pos(n.Start),
	})
	return localExpr(resultName, l.pos(n.Start)), pre, nil
}

// optionalIndex 降低 xs?.[i]。左侧只求值一次；下标只放在 select 的非空分支里，
// 所以左侧为空时下标表达式不会执行。非空分支拆箱后生成 index，再装箱成结果
// 联合；空值分支装箱 undefined。
func (l *lowerer) optionalIndex(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 || n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.unsupported-array", "可选元素访问缺少对象、下标或结果类型")
	}
	base, index := &n.Children[0], &n.Children[1]
	if base.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的对象缺少类型摘要")
	}
	resultID, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的结果：%v", err)
	}
	resultDef := l.types.unionDef(resultID)
	if resultDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的结果不是联合类型")
	}
	payloadID, resultNullish, ok := nullishMembers(resultDef)
	if !ok || resultNullish != nir.TypeUndefined {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的结果需要 T | undefined")
	}
	baseReadID, err := l.valueReadType(base)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的对象：%v", err)
	}
	baseDef := l.types.unionDef(baseReadID)
	if baseDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的左侧不是可空联合")
	}
	basePayloadID, baseNullishID, ok := nullishMembers(baseDef)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问的左侧需要两成员可空联合")
	}
	isString := false
	if basePayloadID == nir.TypeString {
		if payloadID != nir.TypeString {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "可选字符串索引结果必须为 string | undefined")
		}
		isString = true
	} else {
		array := l.types.arrayDef(basePayloadID)
		if array == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "可选元素访问只支持数组或字符串")
		}
		if array.Element != payloadID {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "数组元素类型与可选元素访问结果不一致")
		}
	}
	if err := l.typedValue(index, nir.TypeNumber, "可选元素访问的下标"); err != nil {
		return nil, nil, err
	}
	value, pre, err := l.storageValue(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	pre = append(pre, l.emitTemp(sc, name, value, l.pos(base.Start), baseReadID))
	baseRef := localExpr(name, l.pos(base.Start))

	thenScope := l.childScope(sc, nir.DebugScopePrelude, n)
	arrayName := l.tempName()
	l.addTempBinding(thenScope, arrayName, basePayloadID, l.pos(n.Start))
	thenPre := []nir.Stmt{{
		Op:    nir.OpUnwrap,
		Name:  arrayName,
		Type:  basePayloadID,
		Value: baseRef,
		Pos:   l.pos(n.Start),
	}}
	indexValue, indexPre, err := l.expr(index, thenScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	thenPre = append(thenPre, indexPre...)
	indexName := l.tempName()
	thenPre = append(thenPre, l.emitTemp(thenScope, indexName, indexValue, l.pos(index.Start), nir.TypeNumber))
	elementName := l.tempName()
	if isString {
		thenPre = append(thenPre, l.emitTemp(thenScope, elementName, &nir.Expr{
			Op:       nir.OpNative,
			Function: "tynel.text.char_at",
			Args:     []nir.Expr{*localExpr(arrayName, l.pos(n.Start)), *localExpr(indexName, l.pos(index.Start))},
			Type:     nir.TypeString,
			Pos:      l.pos(n.Start),
		}, l.pos(n.Start), nir.TypeString))
	} else {
		l.addTempBinding(thenScope, elementName, payloadID, l.pos(n.Start))
		thenPre = append(thenPre, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  elementName,
			Type:  payloadID,
			Value: localExpr(arrayName, l.pos(n.Start)),
			Index: localExpr(indexName, l.pos(index.Start)),
			Pos:   l.pos(n.Start),
		})
	}
	accessName := l.tempName()
	l.addTempBinding(thenScope, accessName, resultID, l.pos(n.Start))
	thenPre = append(thenPre, nir.Stmt{
		Op:    nir.OpWrap,
		Name:  accessName,
		Type:  resultID,
		Value: localExpr(elementName, l.pos(n.Start)),
		Pos:   l.pos(n.Start),
	})

	elseScope := l.childScope(sc, nir.DebugScopePrelude, n)
	undefinedName := l.tempName()
	l.addTempBinding(elseScope, undefinedName, resultID, l.pos(n.Start))
	elsePre := []nir.Stmt{{
		Op:    nir.OpWrap,
		Name:  undefinedName,
		Type:  resultID,
		Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
		Pos:   l.pos(n.Start),
	}}

	resultName := l.tempName()
	l.addTempBinding(sc, resultName, resultID, l.pos(n.Start))
	test := &nir.Expr{Op: nir.OpIs, Type: baseNullishID, Operand: baseRef, Pos: l.pos(n.Start)}
	pre = append(pre, nir.Stmt{
		Op:        nir.OpSelect,
		Name:      resultName,
		Cond:      &nir.Expr{Op: nir.OpNot, Operand: test, Pos: l.pos(n.Start)},
		Then:      thenPre,
		ThenValue: localExpr(accessName, l.pos(n.Start)),
		Else:      elsePre,
		ElseValue: localExpr(undefinedName, l.pos(n.Start)),
		Type:      resultID,
		Pos:       l.pos(n.Start),
	})
	return localExpr(resultName, l.pos(n.Start)), pre, nil
}

// arrayLiteral 降低数组或元组字面量。每个元素先按源码顺序求值并物化成临时
// 值，再生成一条 array/tuple 语句；这样后面的元素不会因为准备语句提前而跑到
// 前面元素之前。
func (l *lowerer) arrayLiteral(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "数组字面量缺少类型摘要")
	}
	typ := l.facts.ResolveType(n.Type)
	id, err := l.types.id(typ)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "数组字面量：%v", err)
	}
	switch typ.Kind {
	case frontend.KindArray:
		def := l.types.arrayDef(id)
		if def == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "数组字面量的类型不是 array")
		}
		return l.arrayLiteralAs(n, id, def.Element, sc, depth)
	case frontend.KindTuple:
		def := l.types.tupleDef(id)
		if def == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "元组字面量的类型不是 tuple")
		}
		if hasSpreadNode(n.Children) {
			return l.lowerTupleSpread(n, id, def, sc, depth)
		}
		if len(n.Children) > len(def.Elements) {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "元组字面量有 %d 个元素，类型需要 %d 个", len(n.Children), len(def.Elements))
		}
		var pre []nir.Stmt
		items := make([]nir.Expr, 0, len(def.Elements))
		for i := range n.Children {
			child := &n.Children[i]
			if child.Kind == "SpreadElement" || child.Kind == "OmittedExpression" {
				return nil, nil, l.fail(child.Start, "lower.unsupported-array", "元组字面量只接受逐个列出的元素")
			}
			value, valuePre, err := l.valueAs(child, def.Elements[i], "元组元素", sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, valuePre...)
			name := l.tempName()
			pre = append(pre, l.emitTemp(sc, name, value, l.pos(child.Start), def.Elements[i]))
			items = append(items, *localExpr(name, l.pos(child.Start)))
		}
		if len(items) < len(def.Elements) {
			items, pre, err = l.padOptionalTupleTrailing(items, pre, def.Elements, n.Start, sc)
			if err != nil {
				return nil, nil, err
			}
		}
		name := l.tempName()
		l.addTempBinding(sc, name, id, l.pos(n.Start))
		pre = append(pre, nir.Stmt{Op: nir.OpTuple, Name: name, Type: id, Items: items, Pos: l.pos(n.Start)})
		return localExpr(name, l.pos(n.Start)), pre, nil
	}
	return nil, nil, l.fail(n.Start, "lower.bad-type", "数组字面量的类型是 %s", typ.Kind)
}

// arrayLiteralAs 按目标数组类型降低元素。目标元素带可选属性时，元素字面量
// 会继续按目标形状降低，省略字段由 objectLiteralAs 补 undefined。
func (l *lowerer) arrayLiteralAs(n *frontend.Node, typeID, elementID int, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Kind != "ArrayLiteralExpression" {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "数组字面量节点是 %s", n.Kind)
	}
	if hasSpreadNode(n.Children) {
		return l.lowerArraySpreadNodes(n.Children, typeID, elementID, sc, depth, n.Start)
	}
	var pre []nir.Stmt
	items := make([]nir.Expr, 0, len(n.Children))
	for i := range n.Children {
		child := &n.Children[i]
		if child.Kind == "SpreadElement" || child.Kind == "OmittedExpression" {
			return nil, nil, l.fail(child.Start, "lower.unsupported-array", "数组字面量只接受逐个列出的元素")
		}
		value, valuePre, err := l.valueAs(child, elementID, "数组元素", sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, valuePre...)
		name := l.tempName()
		pre = append(pre, l.emitTemp(sc, name, value, l.pos(child.Start), elementID))
		items = append(items, *localExpr(name, l.pos(child.Start)))
	}
	name := l.tempName()
	l.addTempBinding(sc, name, typeID, l.pos(n.Start))
	pre = append(pre, nir.Stmt{Op: nir.OpArray, Name: name, Type: typeID, Items: items, Pos: l.pos(n.Start)})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// arrayLength 降低数组的 length。结果按当前元素个数计数，类型是 number。
func (l *lowerer) arrayLength(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	base := baseNode(n)
	if base == nil || base.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "数组 length 缺少对象")
	}
	baseType := l.facts.ResolveType(base.Type)
	if baseType.Kind != frontend.KindArray {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "length 只支持 string 或数组，实际为 %s", baseType.Kind)
	}
	value, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{Op: nir.OpLen, Operand: value, Pos: l.pos(n.Start)}, pre, nil
}

// indexAccess 降低数组和元组的索引读取。数组索引先求值对象再求值下标，随后
// 由 index 语句做运行时边界检查；元组索引必须是编译期整数，越界在降低前拒绝。
func (l *lowerer) indexAccess(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Op == "?." {
		return l.optionalIndex(n, sc, depth)
	}
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-array", "索引访问有 %d 个子节点", len(n.Children))
	}
	base, index := &n.Children[0], &n.Children[1]
	if base.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "索引访问的对象缺少类型摘要")
	}
	baseType := l.facts.ResolveType(base.Type)
	baseID, err := l.types.id(baseType)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "索引访问的对象：%v", err)
	}
	var resultID int
	var indexNode nir.Expr
	isDynamicIndex := false
	isString := false
	switch baseType.Kind {
	case frontend.KindArray:
		def := l.types.arrayDef(baseID)
		if def == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "索引访问的对象不是数组")
		}
		if err := l.typedValue(index, nir.TypeNumber, "数组索引"); err != nil {
			return nil, nil, err
		}
		if err := l.typedValue(n, def.Element, "数组索引结果"); err != nil {
			return nil, nil, err
		}
		isDynamicIndex = true
		resultID = def.Element
	case frontend.KindTuple:
		def := l.types.tupleDef(baseID)
		if def == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "索引访问的对象不是元组")
		}
		slot, ok := integerLiteral(index)
		if !ok {
			return nil, nil, l.fail(index.Start, "lower.unsupported-array", "元组索引必须是非负整数数字字面量")
		}
		if slot >= len(def.Elements) {
			return nil, nil, l.fail(index.Start, "lower.index-bounds", "元组索引 %d 越界；长度是 %d", slot, len(def.Elements))
		}
		if err := l.typedValue(n, def.Elements[slot], "元组索引结果"); err != nil {
			return nil, nil, err
		}
		indexNode = nir.Number(float64(slot))
		resultID = def.Elements[slot]
	case frontend.KindString:
		if err := l.typedValue(index, nir.TypeNumber, "字符串索引"); err != nil {
			return nil, nil, err
		}
		if err := l.typedValue(n, nir.TypeString, "字符串索引结果"); err != nil {
			return nil, nil, err
		}
		isDynamicIndex = true
		isString = true
		resultID = nir.TypeString
	default:
		return nil, nil, l.fail(n.Start, "lower.bad-type", "索引访问只支持数组、元组和字符串，实际为 %s", baseType.Kind)
	}

	baseValue, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	if isDynamicIndex {
		// 动态下标可能带准备语句；先把对象物化，保证对象在源码里先于下标求值。
		baseName := l.tempName()
		pre = append(pre, l.emitTemp(sc, baseName, baseValue, l.pos(base.Start), baseID))
		baseValue = localExpr(baseName, l.pos(base.Start))

		indexValue, indexPre, err := l.expr(index, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, indexPre...)
		indexName := l.tempName()
		pre = append(pre, l.emitTemp(sc, indexName, indexValue, l.pos(index.Start), nir.TypeNumber))
		indexNode = *localExpr(indexName, l.pos(index.Start))
	}
	name := l.tempName()
	if isString {
		pre = append(pre, l.emitTemp(sc, name, &nir.Expr{
			Op:       nir.OpNative,
			Function: "tynel.text.char_at",
			Args:     []nir.Expr{*baseValue, indexNode},
			Type:     nir.TypeString,
			Pos:      l.pos(n.Start),
		}, l.pos(n.Start), nir.TypeString))
		return localExpr(name, l.pos(n.Start)), pre, nil
	}
	l.addTempBinding(sc, name, resultID, l.pos(n.Start))
	pre = append(pre, nir.Stmt{
		Op:    nir.OpIndex,
		Name:  name,
		Type:  resultID,
		Value: baseValue,
		Index: &indexNode,
		Pos:   l.pos(n.Start),
	})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// integerLiteral 取出元组索引要求的非负整数数字字面量。
func integerLiteral(n *frontend.Node) (int, bool) {
	if n == nil || n.Kind != "NumericLiteral" || n.Bits == "" {
		return 0, false
	}
	bits, err := parseBits(n.Bits)
	if err != nil {
		return 0, false
	}
	v := math.Float64frombits(bits)
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 1<<31-1 {
		return 0, false
	}
	return int(v), true
}

// baseNode 返回属性访问的对象侧；手写事实可能缺子节点。
func baseNode(n *frontend.Node) *frontend.Node {
	if n == nil || len(n.Children) == 0 {
		return nil
	}
	return &n.Children[0]
}

// localExpr 构造一个引用局部值的表达式。
func localExpr(name string, pos *nir.Pos) *nir.Expr {
	return &nir.Expr{Op: nir.OpLocal, Name: name, Pos: pos}
}

// numberExpr 构造一个 number 字面量表达式。
func numberExpr(value float64, pos *nir.Pos) *nir.Expr {
	return &nir.Expr{Op: nir.OpNumber, Bits: nir.BitsOf(value), Pos: pos}
}

// boolExpr 构造一个 boolean 字面量表达式。
func boolExpr(value bool, pos *nir.Pos) *nir.Expr {
	e := nir.Bool(value)
	e.Pos = pos
	return &e
}

// stringLength 降低 `s.length`。它只接受 string 上的 length 属性；结果按
// UTF-16 code unit 计数，类型是 number。
func (l *lowerer) stringLength(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Name != "length" || len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "只支持 string 上的 length 属性")
	}
	base := &n.Children[0]
	if !isStringKind(base) {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "length 的属性基不是 string")
	}
	if n.Type == nil || n.Type.Kind != frontend.KindNumber {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "length 的结果不是 number")
	}
	value, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{Op: nir.OpStrlen, Operand: value, Pos: l.pos(n.Start)}, pre, nil
}

// isStringKind 报告一个表达式节点的类型摘要是不是 string。缺摘要时不按
// string 处理，让 typedOperand 给出明确的坏类型诊断。
func isStringKind(n *frontend.Node) bool {
	return n != nil && n.Type != nil && n.Type.Kind == frontend.KindString
}

// compare 降低有序比较与严格相等。有序比较只接受 number；严格相等要求两侧
// 是同一个标量类型。操作数顺序原样保留，求值顺序由后端负责。
func (l *lowerer) compare(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "比较运算有 %d 个操作数", len(n.Children))
	}
	leftNode, rightNode := &n.Children[0], &n.Children[1]
	if nir.IsOrderingOperator(n.Op) {
		if err := l.typedOperand(leftNode, frontend.KindNumber, "比较的左操作数"); err != nil {
			return nil, nil, err
		}
		if err := l.typedOperand(rightNode, frontend.KindNumber, "比较的右操作数"); err != nil {
			return nil, nil, err
		}
	} else {
		if leftNode.Kind == "TypeOfExpression" {
			return l.typeofCompare(n, leftNode, rightNode, sc, depth)
		}
		if rightNode.Kind == "TypeOfExpression" {
			return l.typeofCompare(n, rightNode, leftNode, sc, depth)
		}
		if isNullishNode(leftNode) || isNullishNode(rightNode) {
			return l.nullCompare(n, leftNode, rightNode, sc, depth)
		}
		if leftNode.Type == nil || rightNode.Type == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "严格相等的操作数缺少类型摘要")
		}
		leftID, err := l.types.id(leftNode.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "严格相等的左操作数：%v", err)
		}
		rightID, err := l.types.id(rightNode.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "严格相等的右操作数：%v", err)
		}
		if leftID != rightID {
			if (l.errorObjIDs[leftID] && l.types.isError(rightID)) || (l.errorObjIDs[rightID] && l.types.isError(leftID)) {
				left, right, pre, err := l.pairOperands(leftNode, rightNode, sc, depth)
				if err != nil {
					return nil, nil, err
				}
				if l.errorObjIDs[leftID] {
					left = &nir.Expr{Op: nir.OpField, Name: "$err", Operand: left, Pos: l.pos(leftNode.Start)}
				}
				if l.errorObjIDs[rightID] {
					right = &nir.Expr{Op: nir.OpField, Name: "$err", Operand: right, Pos: l.pos(rightNode.Start)}
				}
				return &nir.Expr{Op: nir.OpCompare, Operator: n.Op, Left: left, Right: right, Pos: l.pos(n.Start)}, pre, nil
			}
			if (l.types.isUnionMember(leftID, rightID) && l.types.comparable(rightID)) ||
				(l.types.isUnionMember(rightID, leftID) && l.types.comparable(leftID)) {
				return l.unionScalarCompare(n, leftNode, rightNode, leftID, rightID, sc, depth)
			}
			return nil, nil, l.fail(n.Start, "lower.bad-type", "严格相等需要两侧同类型，实际为 %s 与 %s", l.typeLabel(leftID), l.typeLabel(rightID))
		}
		if !l.types.comparable(leftID) {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "严格相等不支持类型 %s", l.typeLabel(leftID))
		}
	}
	left, right, pre, err := l.pairOperands(leftNode, rightNode, sc, depth)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{Op: nir.OpCompare, Operator: n.Op, Left: left, Right: right, Pos: l.pos(n.Start)}, pre, nil
}

// isNullishNode 报告节点是不是 null / undefined 字面量。类型摘要也参与判断，
// 手写事实可能缺 Kind 细节。
func isNullishNode(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind == "NullKeyword" || n.Kind == "UndefinedKeyword" {
		return true
	}
	return n.Type != nil && (n.Type.Kind == frontend.KindNull || n.Type.Kind == frontend.KindUndefined)
}

// nullCompare 降低联合值与 null / undefined 的严格相等。联合值不拆箱，只读取
// 标签；`!==` 在结果上取反。两侧同时是空值时折叠成常量。
func (l *lowerer) nullCompare(n *frontend.Node, leftNode, rightNode *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	leftNull, rightNull := isNullishNode(leftNode), isNullishNode(rightNode)
	if leftNull && rightNull {
		value := nir.Bool(n.Op == "===")
		value.Pos = l.pos(n.Start)
		return &value, nil, nil
	}
	unionNode, nullNode := leftNode, rightNode
	if rightNull {
		unionNode, nullNode = leftNode, rightNode
	} else if leftNull {
		unionNode, nullNode = rightNode, leftNode
	}
	if unionNode.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "空值比较的联合值缺少类型摘要")
	}
	unionID, err := l.types.id(unionNode.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "空值比较的联合值：%v", err)
	}
	if l.types.unionDef(unionID) == nil {
		// 前端已经把变量缩窄成非联合类型；比较结果固定，但仍然要求值。
		val, pre, err := l.expr(unionNode, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		member, hasMember := nullishID(nullNode)
		sameNull := hasMember && ((member == nir.TypeUndefined && val.Op == nir.OpUndefined) || (member == nir.TypeNull && val.Op == nir.OpNull))
		eq := sameNull
		if n.Op == "!==" {
			eq = !eq
		}
		result := nir.Bool(eq)
		result.Pos = l.pos(n.Start)
		return &result, pre, nil
	}
	member, ok := nullishID(nullNode)
	if !ok || !l.types.isUnionMember(unionID, member) {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "联合类型 %s 不包含 %s", l.typeLabel(unionID), nullNode.Kind)
	}
	value, pre, err := l.expr(unionNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	test := &nir.Expr{Op: nir.OpIs, Type: member, Operand: value, Pos: l.pos(n.Start)}
	if n.Op == "!==" {
		return &nir.Expr{Op: nir.OpNot, Operand: test, Pos: l.pos(n.Start)}, pre, nil
	}
	return test, pre, nil
}

// nullish 降低 value ?? fallback。左侧只求值一次并物化成临时值；select 的
// 条件读取联合标签，只有标签是空值时才执行右侧准备语句。NIR 不需要新操作：
// is 判断空值，unwrap 取出可执行成员，select 选择结果。
func (l *lowerer) nullish(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "?? 有 %d 个操作数", len(n.Children))
	}
	leftNode, rightNode := &n.Children[0], &n.Children[1]
	if leftNode.Type == nil || rightNode.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "?? 的操作数缺少类型摘要")
	}
	readID, err := l.valueReadType(leftNode)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "?? 的左操作数：%v", err)
	}
	def := l.types.unionDef(readID)
	if def == nil {
		if readID == nir.TypeNull || readID == nir.TypeUndefined {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "?? 的左侧已经是空值")
		}
		// 左侧已缩窄成非空具体类型，右侧不会执行。
		return l.expr(leftNode, sc, depth+1)
	}
	payload, nullish, ok := nullishMembers(def)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "?? 的左侧需要两成员可空联合，实际为 %s", l.typeLabel(readID))
	}
	left, leftPre, err := l.storageValue(leftNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	pre := append(leftPre, l.emitTemp(sc, name, left, l.pos(leftNode.Start), readID))
	leftRef := localExpr(name, l.pos(leftNode.Start))

	thenScope := l.childScope(sc, nir.DebugScopePrelude, leftNode)
	elseScope := l.childScope(sc, nir.DebugScopePrelude, rightNode)
	valueName := l.tempName()
	l.addTempBinding(thenScope, valueName, payload, l.pos(n.Start))
	thenPre := []nir.Stmt{{
		Op:    nir.OpUnwrap,
		Name:  valueName,
		Type:  payload,
		Value: leftRef,
		Pos:   l.pos(n.Start),
	}}
	right, rightPre, err := l.valueAs(rightNode, payload, "?? 的右操作数", elseScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	resultName := l.tempName()
	l.addTempBinding(sc, resultName, payload, l.pos(n.Start))
	test := &nir.Expr{Op: nir.OpIs, Type: nullish, Operand: leftRef, Pos: l.pos(n.Start)}
	pre = append(pre, nir.Stmt{
		Op:        nir.OpSelect,
		Name:      resultName,
		Cond:      &nir.Expr{Op: nir.OpNot, Operand: test, Pos: l.pos(n.Start)},
		Then:      thenPre,
		ThenValue: localExpr(valueName, l.pos(n.Start)),
		Else:      rightPre,
		ElseValue: right,
		Type:      payload,
		Pos:       l.pos(n.Start),
	})
	return localExpr(resultName, l.pos(n.Start)), pre, nil
}

// storageValue 读取一个值的存储形态，不按前端缩窄拆箱。`??` 必须先看联合
// 标签再决定是否拆箱，不能走 narrowedRead：那会在检查标签之前就把值取成
// 成员类型，空值路径无法生成 select。
func (l *lowerer) storageValue(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Kind == "PropertyAccessExpression" && n.Op != "?." && n.Name != "" && len(n.Children) == 1 {
		base := &n.Children[0]
		if base.Type != nil {
			baseType := l.facts.ResolveType(base.Type)
			if baseType.Kind == frontend.KindObject {
				value, pre, err := l.expr(base, sc, depth+1)
				if err != nil {
					return nil, nil, err
				}
				return &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: value, Pos: l.pos(n.Start)}, pre, nil
			}
		}
	}
	if n.Kind != "Identifier" || n.Target == 0 {
		return l.expr(n, sc, depth)
	}
	decl, ok := l.facts.Declaration(n.Target)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "名称 %q 不是本文件里的声明", n.Name)
	}
	switch decl.Kind {
	case frontend.DeclParameter:
		if name, ok := sc.lookup(decl.ID); ok {
			return localExpr(name, l.pos(n.Start)), nil, nil
		}
		name, ok := sc.lookupParam(decl.ID)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "参数 %q 不属于当前函数", n.Name)
		}
		return &nir.Expr{Op: nir.OpParam, Name: name, Pos: l.pos(n.Start)}, nil, nil
	case frontend.DeclConst:
		name, ok := l.globals[decl.ID]
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "模块常量 %q 在初始化作用域里不可见", n.Name)
		}
		if l.inInit && !l.initializedGlobals[decl.ID] {
			return nil, nil, l.failSource(n.Start, "lower.const-tdz", "模块初始化期间读取了尚未初始化的常量 %q", decl.Name)
		}
		return &nir.Expr{Op: nir.OpGlobal, Name: name, Pos: l.pos(n.Start)}, nil, nil
	case frontend.DeclLocal, frontend.DeclLet:
		if boxed, ok := sc.lookupBoxed(decl.ID); ok {
			return &nir.Expr{Op: nir.OpField, Name: "v", Operand: boxed.cellExpr(l.pos(n.Start)), Pos: l.pos(n.Start)}, nil, nil
		}
		if name, ok := sc.lookup(decl.ID); ok {
			return localExpr(name, l.pos(n.Start)), nil, nil
		}
		if name, ok := sc.lookupParam(decl.ID); ok {
			return &nir.Expr{Op: nir.OpParam, Name: name, Pos: l.pos(n.Start)}, nil, nil
		}
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "局部值 %q 不在当前作用域内", n.Name)
	default:
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "?? 的左侧存储不支持声明种类 %s", decl.Kind)
	}
}

// nullishMembers 拆出两成员可空联合的空值成员和可执行成员。
func nullishMembers(def *nir.TypeDef) (payload, nullish int, ok bool) {
	for _, member := range def.Members {
		if member == nir.TypeNull || member == nir.TypeUndefined {
			if nullish != 0 {
				return 0, 0, false
			}
			nullish = member
			continue
		}
		if payload != 0 {
			return 0, 0, false
		}
		payload = member
	}
	return payload, nullish, payload != 0 && nullish != 0
}

// nullishID 返回空值节点对应的内置类型 ID。
func nullishID(n *frontend.Node) (int, bool) {
	if n == nil {
		return 0, false
	}
	switch n.Kind {
	case "NullKeyword":
		return nir.TypeNull, true
	case "UndefinedKeyword":
		return nir.TypeUndefined, true
	}
	if n.Type != nil {
		switch n.Type.Kind {
		case frontend.KindNull:
			return nir.TypeNull, true
		case frontend.KindUndefined:
			return nir.TypeUndefined, true
		}
	}
	return 0, false
}

// unary 处理一元运算。`!` 直接降成 not；一元正负号只接受数字字面量，并在
// 降低时折成位模式。
//
// 这样 -0 会被写成 0x8000000000000000，而不是「0 再取负」：后者依赖运行时的
// 取负语义，而常量折叠在编译期就可能把符号位抹掉。
func (l *lowerer) unary(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "一元运算有 %d 个操作数", len(n.Children))
	}
	operand := &n.Children[0]
	if n.Op == "!" {
		if err := l.typedOperand(operand, frontend.KindBoolean, "! 的操作数"); err != nil {
			return nil, nil, err
		}
		value, pre, err := l.expr(operand, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		return &nir.Expr{Op: nir.OpNot, Operand: value, Pos: l.pos(n.Start)}, pre, nil
	}
	if n.Op != "-" && n.Op != "+" && n.Op != "~" {
		return nil, nil, l.fail(n.Start, "lower.bad-operator", "一元运算符 %q 不在本阶段子集内", n.Op)
	}
	if (n.Op == "-" || n.Op == "+") && operand.Kind == "NumericLiteral" && operand.Bits != "" {
		bits, err := parseBits(operand.Bits)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-literal", "位模式 %q 不合法", operand.Bits)
		}
		if n.Op == "-" {
			bits ^= 1 << 63
		}
		return &nir.Expr{Op: nir.OpNumber, Bits: formatBits(bits), Pos: l.pos(n.Start)}, nil, nil
	}
	if err := l.typedOperand(operand, frontend.KindNumber, "一元 "+n.Op+" 的操作数"); err != nil {
		return nil, nil, err
	}
	value, pre, err := l.expr(operand, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	if n.Op == "+" {
		return value, pre, nil
	}
	return &nir.Expr{Op: nir.OpUnary, Operator: n.Op, Operand: value, Pos: l.pos(n.Start)}, pre, nil
}

func (l *lowerer) call(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n.Op == "?." {
		return l.optionalCall(n, sc, depth)
	}
	if len(n.Children) == 0 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "调用没有实参列表")
	}
	callee := &n.Children[0]
	if callee.Kind == "Identifier" {
		if decl, ok := l.facts.Declaration(callee.Target); ok {
			switch decl.Kind {
			case frontend.DeclFunction:
				return l.directCall(n, callee, decl, sc, depth)
			case frontend.DeclStdlib:
				exp, ok := l.stdlibDeclExport(decl)
				if !ok || exp.Kind != stdlib.ExportNative {
					return nil, nil, l.fail(n.Start, "lower.unknown-callee", "标准库成员 %s.%s 不是可调用原生函数", decl.Module, decl.Name)
				}
				return l.nativeCall(n, exp.NativeID, sc, depth)
			}
		} else if callee.Target == 0 {
			if exp, ok := l.stdlibCall(n, callee.Name); ok {
				if exp.Kind != stdlib.ExportNative {
					return nil, nil, l.fail(n.Start, "lower.unknown-callee", "标准库成员 %q 不是可调用原生函数", exp.Name)
				}
				return l.nativeCall(n, exp.NativeID, sc, depth)
			}
		}
	} else if callee.Kind == "PropertyAccessExpression" {
		if res, pre, handled, err := l.tryPromiseStaticCall(n, callee, sc, depth); handled {
			return res, pre, err
		}
		if res, pre, handled, err := l.tryGeneratorCall(n, callee, sc, depth); handled {
			return res, pre, err
		}
		if res, pre, handled, err := l.tryRegexMethodCall(n, callee, sc, depth); handled {
			return res, pre, err
		}
		if res, pre, handled, err := l.tryClassMethodCall(n, callee, sc, depth); handled {
			return res, pre, err
		}
		if callee.Target != 0 {
			if decl, ok := l.facts.Declaration(callee.Target); ok {
				switch decl.Kind {
				case frontend.DeclFunction:
					return l.directCall(n, callee, decl, sc, depth)
				case frontend.DeclStdlib:
					exp, ok := l.stdlibDeclExport(decl)
					if !ok || exp.Kind != stdlib.ExportNative {
						return nil, nil, l.fail(n.Start, "lower.unknown-callee", "标准库成员 %s.%s 不是可调用原生函数", decl.Module, decl.Name)
					}
					return l.nativeCall(n, exp.NativeID, sc, depth)
				}
			}
		} else if len(callee.Children) == 1 && callee.Children[0].Kind == "Identifier" && callee.Children[0].Target == 0 {
			if exp, ok := l.namespaceStdlibExport(callee.Children[0].Name, callee.Name); ok {
				if exp.Kind != stdlib.ExportNative {
					return nil, nil, l.fail(n.Start, "lower.unknown-callee", "标准库成员 %q 不是可调用原生函数", exp.Name)
				}
				return l.nativeCall(n, exp.NativeID, sc, depth)
			}
		}
	}
	if callee.Type != nil && callee.Type.Kind == frontend.KindFunction {
		return l.indirectCall(n, callee, sc, depth)
	}
	return nil, nil, l.fail(n.Start, "lower.unknown-callee", "调用目标 %q 不是函数值", callee.Name)
}

func (l *lowerer) hasStdlibImport(module, exported, local string) bool {
	if module == "" || exported == "" || local == "" {
		return false
	}
	for _, imp := range l.facts.Imports {
		if !imp.TypeOnly && imp.Module == module && imp.Imported == exported && imp.Local == local {
			return true
		}
	}
	return false
}

func (l *lowerer) indexRefsAndCalls() {
	l.refsByStart = make(map[int][]*frontend.Reference, len(l.facts.References))
	for i := range l.facts.References {
		ref := &l.facts.References[i]
		l.refsByStart[ref.Start] = append(l.refsByStart[ref.Start], ref)
	}
	l.callsByStart = make(map[int][]*frontend.Call, len(l.facts.Calls))
	for i := range l.facts.Calls {
		call := &l.facts.Calls[i]
		l.callsByStart[call.Start] = append(l.callsByStart[call.Start], call)
	}
}

func (l *lowerer) stdlibIdentifier(n *frontend.Node) (stdlib.Export, bool) {
	for _, ref := range l.refsByStart[n.Start] {
		if ref.Name == n.Name && l.hasStdlibImport(ref.TargetModule, ref.TargetName, n.Name) {
			_, exp, ok := stdlib.LookupExport(ref.TargetModule, ref.TargetName)
			return exp, ok
		}
	}
	return stdlib.Export{}, false
}

func (l *lowerer) stdlibCall(n *frontend.Node, local string) (stdlib.Export, bool) {
	for _, call := range l.callsByStart[n.Start] {
		if l.hasStdlibImport(call.CalleeModule, call.CalleeName, local) {
			_, exp, ok := stdlib.LookupExport(call.CalleeModule, call.CalleeName)
			return exp, ok
		}
	}
	return stdlib.Export{}, false
}

func (l *lowerer) stdlibDeclExport(decl *frontend.Declaration) (stdlib.Export, bool) {
	_, exp, ok := stdlib.LookupExport(decl.Module, decl.Name)
	return exp, ok
}

func (l *lowerer) lowerStdlibConst(n *frontend.Node, exp stdlib.Export) (*nir.Expr, []nir.Stmt, error) {
	if exp.Kind != stdlib.ExportConstant {
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "标准库导出 %q 不能作为常量读取", exp.Name)
	}
	switch exp.TypeKind {
	case frontend.KindNumber:
		if exp.Bits != "" {
			return &nir.Expr{Op: nir.OpNumber, Bits: exp.Bits, Pos: l.pos(n.Start)}, nil, nil
		}
	case frontend.KindString:
		literal := nir.String(exp.StringValue)
		literal.Pos = l.pos(n.Start)
		return &literal, nil, nil
	}
	return nil, nil, l.fail(n.Start, "lower.unknown-name", "标准库导出 %q 缺少常量表示", exp.Name)
}

func (l *lowerer) nativeCall(n *frontend.Node, nativeID string, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	binding, ok := natives.Lookup(nativeID)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unknown-callee", "未知的原生绑定 %q", nativeID)
	}
	paramPats, err := binding.ParamPatterns()
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.unknown-callee", "原生绑定 %q 参数模式无效：%v", nativeID, err)
	}
	resultPat, err := binding.ResultPattern()
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.unknown-callee", "原生绑定 %q 返回模式无效：%v", nativeID, err)
	}
	args := n.Children[1:]
	hasSpread := hasSpreadNode(args)
	var flatArgTypes []*frontend.Type
	if hasSpread {
		flatArgTypes = make([]*frontend.Type, 0, len(paramPats))
		for i := range args {
			arg := &args[i]
			if arg.Kind != "SpreadElement" {
				if arg.Type == nil {
					return nil, nil, l.fail(arg.Start, "lower.bad-type", "原生调用 %q 实参缺少类型摘要", nativeID)
				}
				resolved, err := l.substituteCurrent(l.facts.ResolveType(arg.Type))
				if err != nil {
					return nil, nil, l.fail(arg.Start, "lower.bad-type", "原生调用 %q 实参：%v", nativeID, err)
				}
				flatArgTypes = append(flatArgTypes, resolved)
				continue
			}
			if len(arg.Children) != 1 || arg.Children[0].Type == nil {
				return nil, nil, l.fail(arg.Start, "lower.bad-type", "原生调用 %q 展开实参缺少类型摘要", nativeID)
			}
			resolved, err := l.substituteCurrent(l.facts.ResolveType(arg.Children[0].Type))
			if err != nil {
				return nil, nil, l.fail(arg.Start, "lower.bad-type", "原生调用 %q 展开实参：%v", nativeID, err)
			}
			if resolved.Kind != frontend.KindTuple {
				return nil, nil, l.fail(arg.Start, "lower.bad-type", "原生调用 %q 固定参数只支持展开定长元组", nativeID)
			}
			for mi := range resolved.Elements {
				m := resolved.Elements[mi]
				flatArgTypes = append(flatArgTypes, &m)
			}
		}
		if len(flatArgTypes) != len(paramPats) {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "原生调用 %q 展开后给了 %d 个实参，声明需要 %d 个", nativeID, len(flatArgTypes), len(paramPats))
		}
	} else if len(args) != len(paramPats) {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "原生调用 %q 给了 %d 个实参，声明需要 %d 个", nativeID, len(args), len(paramPats))
	}
	var subst map[string]frontend.Type
	var typeArgs []int
	if len(binding.TypeParams) > 0 {
		argTypes := flatArgTypes
		if !hasSpread {
			argTypes = make([]*frontend.Type, len(args))
			for i := range args {
				if args[i].Type == nil {
					return nil, nil, l.fail(args[i].Start, "lower.bad-type", "原生调用 %q 实参缺少类型摘要", nativeID)
				}
				resolved, err := l.substituteCurrent(l.facts.ResolveType(args[i].Type))
				if err != nil {
					return nil, nil, l.fail(args[i].Start, "lower.bad-type", "原生调用 %q 实参：%v", nativeID, err)
				}
				argTypes[i] = resolved
			}
		}
		var callResult *frontend.Type
		if n.Type != nil {
			resolved, err := l.substituteCurrent(l.facts.ResolveType(n.Type))
			if err != nil {
				return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 返回类型：%v", nativeID, err)
			}
			callResult = resolved
		}
		var ok bool
		subst, ok = frontend.InferNativeTypeParams(l.facts, binding.TypeParams, paramPats, resultPat, argTypes, callResult)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "无法推断原生调用 %q 的类型实参", nativeID)
		}
		typeArgs = make([]int, 0, len(binding.TypeParams))
		for _, tp := range binding.TypeParams {
			bound := subst[tp]
			var id int
			var err error
			if natives.AllowsVoidTypeArg(binding.ID) && l.facts.ResolveType(&bound).Kind == frontend.KindVoid {
				id = nir.TypeVoid
			} else {
				id, err = l.valueTypeID(&bound)
			}
			if err != nil {
				return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 类型实参 %q：%v", nativeID, tp, err)
			}
			typeArgs = append(typeArgs, id)
		}
	}
	var resultID int
	if patternHasJsonValue(resultPat) && n.Type != nil {
		resultID, err = l.types.id(n.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 返回类型：%v", nativeID, err)
		}
	}
	paramIDs := make([]int, len(paramPats))
	for i, pat := range paramPats {
		if patternHasJsonValue(pat) {
			if hasSpread {
				if flatArgTypes[i] != nil {
					_, _ = l.types.id(flatArgTypes[i])
				}
			} else if args[i].Type != nil {
				_, _ = l.types.id(args[i].Type)
			}
			jvID := l.types.findOrCreateJsonValueID()
			switch pat.Kind {
			case natives.PatternJsonValue:
				paramIDs[i] = jvID
			case natives.PatternList:
				paramIDs[i] = l.types.intern(nir.TypeDef{Kind: nir.TypeKindList, Element: jvID}, fmt.Sprintf("list{%d}", jvID))
			case natives.PatternMap:
				paramIDs[i] = l.types.intern(nir.TypeDef{Kind: nir.TypeKindMap, Key: nir.TypeString, Element: jvID}, fmt.Sprintf("map{4,%d}", jvID))
			default:
				return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 不支持的 JsonValue 参数模式", nativeID)
			}
			continue
		}
		typ, err := frontend.InstantiateNativePattern(pat, subst)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 参数类型：%v", nativeID, err)
		}
		id, err := l.valueTypeID(typ)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 参数类型：%v", nativeID, err)
		}
		paramIDs[i] = id
	}
	if resultID == 0 {
		resType, err := frontend.InstantiateNativePattern(resultPat, subst)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 返回类型：%v", nativeID, err)
		}
		resultID, err = l.types.id(resType)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "原生调用 %q 返回类型：%v", nativeID, err)
		}
	}
	var exprs []nir.Expr
	var pre []nir.Stmt
	if hasSpread {
		exprs, pre, err = l.lowerCallArgsWithSpread(args, paramIDs, nil, nil, -1, sc, depth, n.Start)
	} else {
		exprs, pre, err = l.callArguments(args, paramIDs, sc, depth)
	}
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{
		Op:       nir.OpNative,
		Function: binding.ID,
		Args:     exprs,
		TypeArgs: typeArgs,
		Type:     resultID,
		Pos:      l.pos(n.Start),
	}, pre, nil
}

func patternHasJsonValue(pat natives.TypePattern) bool {
	if pat.Kind == natives.PatternJsonValue {
		return true
	}
	if pat.Key != nil && patternHasJsonValue(*pat.Key) {
		return true
	}
	if pat.Element != nil && patternHasJsonValue(*pat.Element) {
		return true
	}
	if pat.Result != nil && patternHasJsonValue(*pat.Result) {
		return true
	}
	for _, p := range pat.Params {
		if patternHasJsonValue(p) {
			return true
		}
	}
	for _, f := range pat.Fields {
		if patternHasJsonValue(f.Type) {
			return true
		}
	}
	return false
}

// directCall 降低对具名函数的直接调用。
func (l *lowerer) directCall(n, callee *frontend.Node, decl *frontend.Declaration, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(l.facts.TypeParametersOf(decl)) > 0 {
		return l.genericDirectCall(n, decl, sc, depth)
	}
	args := n.Children[1:]
	if !hasSpreadNode(args) {
		if arity := l.facts.ArityOf(decl); !arity.Allows(len(args)) {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "调用 %q 给了 %d 个实参，声明需要 %d 到 %d 个", decl.Name, len(args), arity.Required, arity.Total)
		}
	}
	paramIDs := make([]int, 0, len(decl.Parameters))
	hasDefault := make([]bool, len(decl.Parameters))
	optional := make([]bool, len(decl.Parameters))
	restIdx := -1
	for i := range decl.Parameters {
		param, ok := l.facts.Declaration(decl.Parameters[i])
		if !ok || param.Type == nil {
			return nil, nil, l.fail(n.Start, "lower.unknown-param", "函数 %q 的第 %d 个参数没有类型摘要", decl.Name, i+1)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "函数 %q 的参数：%v", decl.Name, err)
		}
		if param.HasDefault {
			paramID = l.types.unionWithUndefined(paramID)
			hasDefault[i] = true
		}
		optional[i] = param.Optional
		if param.Rest {
			restIdx = i
		}
		paramIDs = append(paramIDs, paramID)
	}
	exprs, pre, err := l.lowerCallWithDefaultsAndRest(args, paramIDs, hasDefault, optional, restIdx, sc, depth, n.Start)
	if err != nil {
		return nil, nil, err
	}
	callExpr := &nir.Expr{Op: nir.OpCall, Function: decl.Name, Args: exprs, Pos: l.pos(n.Start)}
	return l.coerceCallResult(n, decl, callExpr, pre, sc)
}

// fillOptionalArgs 为省略的尾部可选参数补一个 undefined，并包成参数声明的
// 可空联合。省略的参数没有求值顺序问题，补值放在所有已给实参之后即可。
func (l *lowerer) fillOptionalArgs(decl *frontend.Declaration, provided int, paramIDs []int, exprs []nir.Expr, pre []nir.Stmt, sc *scope, offset int) ([]nir.Expr, []nir.Stmt, error) {
	pos := l.pos(offset)
	for i := provided; i < len(decl.Parameters); i++ {
		param, ok := l.facts.Declaration(decl.Parameters[i])
		if !ok || param.Type == nil {
			return nil, nil, l.fail(offset, "lower.unknown-param", "函数 %q 的第 %d 个参数没有类型摘要", decl.Name, i+1)
		}
		if !param.Optional {
			return nil, nil, l.fail(offset, "lower.bad-arity", "调用 %q 缺少必填参数 %q", decl.Name, param.Name)
		}
		if !l.types.isUnionMember(paramIDs[i], nir.TypeUndefined) {
			return nil, nil, l.fail(offset, "lower.bad-type", "可选参数 %q 的类型不是包含 undefined 的联合", param.Name)
		}
		name := l.tempName()
		l.addTempBinding(sc, name, paramIDs[i], pos)
		pre = append(pre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  name,
			Type:  paramIDs[i],
			Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
			Pos:   pos,
		})
		exprs = append(exprs, *localExpr(name, pos))
	}
	return exprs, pre, nil
}

// genericDirectCall 在调用点推断类型实参，取得（或创建）对应的单态化实例，
// 再按实例的具体参数类型降低实参（支持可选、默认、剩余参数与展开 ...args）。
func (l *lowerer) genericDirectCall(n *frontend.Node, decl *frontend.Declaration, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	args := n.Children[1:]
	if !hasSpreadNode(args) {
		if arity := l.facts.ArityOf(decl); !arity.Allows(len(args)) {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "调用 %q 给了 %d 个实参，声明需要 %d 到 %d 个", decl.Name, len(args), arity.Required, arity.Total)
		}
	}
	params := make([]frontend.Type, 0, len(decl.Parameters))
	names := l.facts.TypeParametersOf(decl)
	// 被调用函数自己的类型参数不能被调用方的实参替换掉，否则递归调用
	// down<T> 会把形参 T 提前变成外层实例的 number，推断就失去了变量。
	paramSubst := make(map[string]frontend.Type, len(l.types.subst))
	for name, value := range l.types.subst {
		paramSubst[name] = value
	}
	for _, name := range names {
		delete(paramSubst, name)
	}
	for _, id := range decl.Parameters {
		param, ok := l.facts.Declaration(id)
		if !ok || param.Type == nil {
			return nil, nil, l.fail(n.Start, "lower.unknown-param", "泛型函数 %q 的参数没有类型摘要", decl.Name)
		}
		resolved, err := l.substituteWith(param.Type, paramSubst)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "泛型函数 %q 的参数：%v", decl.Name, err)
		}
		params = append(params, *resolved)
	}
	actuals := make([]frontend.Type, len(args))
	for i := range args {
		argType := args[i].Type
		if args[i].Kind == "SpreadElement" && len(args[i].Children) == 1 {
			argType = args[i].Children[0].Type
		}
		if argType == nil {
			return nil, nil, l.fail(args[i].Start, "lower.bad-type", "泛型调用 %q 的实参缺少类型摘要", decl.Name)
		}
		resolved, err := l.substituteCurrent(argType)
		if err != nil {
			return nil, nil, l.fail(args[i].Start, "lower.bad-type", "泛型调用 %q 的实参：%v", decl.Name, err)
		}
		actuals[i] = *resolved
	}
	var callResult *frontend.Type
	if n.Type != nil {
		if resolved, err := l.substituteCurrent(n.Type); err == nil {
			callResult = resolved
		}
	}
	var explicitTypeArgs []frontend.Type
	for i := range n.TypeArgs {
		if resolved, err := l.substituteCurrent(&n.TypeArgs[i]); err == nil && resolved != nil {
			explicitTypeArgs = append(explicitTypeArgs, *resolved)
		}
	}
	subst, ok := l.facts.InferGenericCallTypeParams(decl, params, args, actuals, callResult, explicitTypeArgs...)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "无法从实参推断泛型函数 %q 的类型实参", decl.Name)
	}
	typeIDs := make([]int, 0, len(names))
	for _, name := range names {
		value, ok := subst[name]
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "泛型函数 %q 的类型参数 %q 无法推断", decl.Name, name)
		}
		id, err := l.types.id(&value)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "泛型函数 %q 的类型实参：%v", decl.Name, err)
		}
		typeIDs = append(typeIDs, id)
	}
	instance, err := l.instantiate(decl, subst, typeIDs, depth)
	if err != nil {
		return nil, nil, err
	}
	paramIDs := make([]int, len(instance.fn.Params))
	hasDefault := make([]bool, len(decl.Parameters))
	optional := make([]bool, len(decl.Parameters))
	restIdx := -1
	for i := range instance.fn.Params {
		paramIDs[i] = instance.fn.Params[i].Type
	}
	for i, id := range decl.Parameters {
		if param, ok := l.facts.Declaration(id); ok {
			hasDefault[i] = param.HasDefault
			optional[i] = param.Optional
			if param.Rest {
				restIdx = i
			}
		}
	}
	exprs, pre, err := l.lowerCallWithDefaultsAndRest(args, paramIDs, hasDefault, optional, restIdx, sc, depth, n.Start)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{Op: nir.OpCall, Function: instance.name, Args: exprs, Pos: l.pos(n.Start)}, pre, nil
}

// instantiate 为一次泛型调用生成具体函数。缓存项先登记名字和参数表，再降低
// 函数体，递归或相互递归的泛型调用因此不会无限展开。
func (l *lowerer) instantiate(decl *frontend.Declaration, subst map[string]frontend.Type, typeIDs []int, depth int) (*genericInstance, error) {
	key := fmt.Sprintf("%d", decl.ID)
	for _, id := range typeIDs {
		key += fmt.Sprintf(":%d", id)
	}
	if instance, ok := l.genericInstances[key]; ok {
		return instance, nil
	}
	if l.genericDepth >= maxGenericInstantiationDepth {
		return nil, l.failSource(decl.Start, "lower.generic-recursion-limit", "泛型函数 %q 递归单态化深度超过上限 %d", decl.Name, maxGenericInstantiationDepth)
	}
	if len(l.genericInstances) >= maxGenericInstances {
		return nil, l.failSource(decl.Start, "lower.generic-recursion-limit", "单态化泛型实例总数超过上限 %d（触发点：函数 %q）", maxGenericInstances, decl.Name)
	}
	name := l.instanceName(decl.Name, typeIDs)
	fn := &nir.Function{Name: name, Async: decl.Async, Pos: l.pos(decl.Start)}
	instance := &genericInstance{name: name, fn: fn}
	l.genericInstances[key] = instance

	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedSnapshot, savedModule, savedInit := l.snapshot, l.currentModule, l.inInit
	savedSubst, savedArrows, savedArrowLocals, savedArrowBindings := l.types.subst, l.arrowParams, l.arrowParamLocals, l.arrowParamBindings
	l.genericDepth++
	restore := func() {
		l.genericDepth--
		l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels = savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels
		l.snapshot, l.currentModule, l.inInit = savedSnapshot, savedModule, savedInit
		l.types.subst, l.arrowParams, l.arrowParamLocals, l.arrowParamBindings = savedSubst, savedArrows, savedArrowLocals, savedArrowBindings
	}
	l.loops = nil
	l.nextLoopLabels = nil
	l.inInit = false
	l.arrowParams = nil
	l.arrowParamLocals = nil
	l.arrowParamBindings = nil
	if snapshot := l.snapshots[decl.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	l.currentModule = decl.Module
	l.types.subst = subst
	l.collectBoxedDecls(decl.Body)
	l.beginDebugFunction(name)
	if decl.Body == nil {
		l.finishDebugFunction()
		restore()
		return nil, l.fail(decl.Start, "lower.missing-body", "泛型函数 %q 没有函数体", decl.Name)
	}
	if decl.Result == nil {
		l.finishDebugFunction()
		restore()
		return nil, l.fail(decl.Start, "lower.bad-type", "泛型函数 %q 缺少返回类型摘要", decl.Name)
	}
	resultID, err := l.types.id(decl.Result)
	if err != nil {
		l.finishDebugFunction()
		restore()
		return nil, l.fail(decl.Start, "lower.bad-type", "泛型函数 %q 的返回类型：%v", decl.Name, err)
	}
	fn.Result = resultID
	bodyResult := resultID
	genElemID := 0
	genResultID := resultID
	if decl.Generator && decl.Async {
		genObjID, elemID, ok := l.types.asyncGeneratorElemID(resultID)
		if !ok {
			l.finishDebugFunction()
			restore()
			return nil, l.fail(decl.Start, "lower.bad-type", "异步生成器泛型函数 %q 返回类型必须是 AsyncGenerator<T>", decl.Name)
		}
		genElemID = elemID
		genResultID = genObjID
		bodyResult = nir.TypeVoid
	} else if decl.Generator {
		elemID, ok := l.types.generatorElemID(resultID)
		if !ok {
			l.finishDebugFunction()
			restore()
			return nil, l.fail(decl.Start, "lower.bad-type", "生成器泛型函数 %q 返回类型必须是 Generator<T>", decl.Name)
		}
		genElemID = elemID
		bodyResult = nir.TypeVoid
	} else if decl.Async {
		pDef := l.types.promiseDef(resultID)
		if pDef == nil {
			l.finishDebugFunction()
			restore()
			return nil, l.fail(decl.Start, "lower.bad-type", "async 泛型函数 %q 返回类型必须是 Promise<T>", decl.Name)
		}
		bodyResult = pDef.Element
	}
	sc := l.rootScope(decl.Start, decl.Length)
	sc.params = make(map[int]string, len(decl.Parameters))
	type genericParamEntry struct {
		decl    *frontend.Declaration
		rawName string
		rawType int
		valType int
	}
	entries := make([]genericParamEntry, 0, len(decl.Parameters))
	for _, id := range decl.Parameters {
		param, ok := l.facts.Declaration(id)
		if !ok || param.Type == nil {
			l.finishDebugFunction()
			restore()
			return nil, l.fail(decl.Start, "lower.unknown-param", "泛型函数 %q 的参数 ID %d 不存在", decl.Name, id)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			l.finishDebugFunction()
			restore()
			return nil, l.fail(param.Start, "lower.bad-type", "泛型函数 %q 的参数 %q：%v", decl.Name, param.Name, err)
		}
		rawName := param.Name
		rawType := paramID
		if param.HasDefault {
			rawName = l.uniqueRawParamName(param.Name)
			rawType = l.types.unionWithUndefined(paramID)
		}
		fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
		if !param.HasDefault && param.Pattern == nil {
			sc.params[id] = rawName
		}
		l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
		entries = append(entries, genericParamEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
	}
	savedGen, savedGenBuf, savedGenElem, savedGenRes := l.inGenerator, l.genBufName, l.genElemType, l.genResultType
	l.result = bodyResult
	l.inAsync = decl.Async
	l.inGenerator = decl.Generator
	l.genElemType = genElemID
	l.genResultType = genResultID
	var prologue []nir.Stmt
	if decl.Generator {
		bufName, bufStmt := l.emitGeneratorPrologue(sc, genElemID, decl.Start)
		l.genBufName = bufName
		prologue = append(prologue, bufStmt)
	}
	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedGen, savedGenBuf, savedGenElem, savedGenRes
				l.finishDebugFunction()
				restore()
				return nil, err
			}
			prologue = append(prologue, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedGen, savedGenBuf, savedGenElem, savedGenRes
				l.finishDebugFunction()
				restore()
				return nil, err
			}
			prologue = append(prologue, bindStmts...)
		}
	}
	var body []nir.Stmt
	if decl.Generator {
		body, err = l.blockStmts(decl.Body, sc)
	} else {
		body, err = l.block(decl.Body, sc, bodyResult)
	}
	if err != nil {
		l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedGen, savedGenBuf, savedGenElem, savedGenRes
		l.finishDebugFunction()
		restore()
		return nil, err
	}
	if decl.Generator && !nir.BlockReturns(body) {
		body = append(body, l.emitGeneratorReturn(sc, decl.Start)...)
	}
	l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedGen, savedGenBuf, savedGenElem, savedGenRes
	fn.Body = append(prologue, body...)
	l.finishDebugFunction()
	restore()
	l.lifted = append(l.lifted, *fn)
	return instance, nil
}

// substituteCurrent 把当前实例的类型实参应用到类型摘要上；没有实例时原样
// 返回。它用于在推断前把外层泛型函数的 T 变成具体类型。
func (l *lowerer) substituteCurrent(t *frontend.Type) (*frontend.Type, error) {
	return l.substituteWith(t, l.types.subst)
}

func (l *lowerer) substituteWith(t *frontend.Type, subst map[string]frontend.Type) (*frontend.Type, error) {
	if t == nil {
		return nil, fmt.Errorf("缺少类型摘要")
	}
	if len(subst) == 0 {
		return t, nil
	}
	return frontend.SubstituteType(t, subst)
}

// instanceName 用具体类型 ID 生成稳定的实例名。类型 ID 在同一个模块内稳定；
// 名字冲突时追加序号，避免用户声明占用同名。
func (l *lowerer) instanceName(base string, typeIDs []int) string {
	var b strings.Builder
	b.WriteString(base)
	b.WriteString("$t")
	for i, id := range typeIDs {
		if i > 0 {
			b.WriteByte('_')
		}
		fmt.Fprintf(&b, "%d", id)
	}
	name := b.String()
	if !l.reserved[name] {
		l.reserved[name] = true
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s$%d", name, i)
		if !l.reserved[candidate] {
			l.reserved[candidate] = true
			return candidate
		}
	}
}

// indirectCall 降低通过函数值发起的调用。被调用者先于实参求值；实参顺序与
// 直接调用共用同一套物化规则。
func (l *lowerer) indirectCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	calleeID, err := l.types.id(callee.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "间接调用的函数值：%v", err)
	}
	def := l.types.functionDef(calleeID)
	if def == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "间接调用的目标不是函数类型")
	}
	resolved := l.facts.ResolveType(callee.Type)
	hasDefault := make([]bool, len(def.Params))
	optional := make([]bool, len(def.Params))
	restIdx := -1
	for i := range resolved.Params {
		if i < len(def.Params) {
			hasDefault[i] = resolved.Params[i].HasDefault
			optional[i] = resolved.Params[i].Optional
			if resolved.Params[i].Rest {
				restIdx = i
			}
		}
	}
	args := n.Children[1:]
	base, basePre, err := l.expr(callee, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	exprs, argPre, err := l.lowerCallWithDefaultsAndRest(args, def.Params, hasDefault, optional, restIdx, sc, depth, n.Start)
	if err != nil {
		return nil, nil, err
	}
	pre := basePre
	if (len(argPre) > 0 && (exprMayHaveEffect(base) || exprReadsMutableState(base))) || (anyExprHasEffect(exprs) && exprReadsMutableState(base)) {
		name := l.tempName()
		pre = append(pre, l.emitTemp(sc, name, base, l.pos(callee.Start), calleeID))
		base = localExpr(name, l.pos(callee.Start))
	}
	pre = append(pre, argPre...)
	return &nir.Expr{Op: nir.OpInvoke, Callee: base, Args: exprs, Type: def.Result, Pos: l.pos(n.Start)}, pre, nil
}

// optionalCall 降低 fn?.(args)。被调用者只求值一次；实参只放在 select 的
// 非空分支里，因此左侧为空时不会被求值。非空分支先拆箱出函数值，再按源码
// 顺序降低实参并生成 invoke，最后把结果装箱成 T | undefined；空值分支只装箱
// undefined。
func (l *lowerer) optionalCall(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) == 0 || n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "可选调用缺少被调用者或结果类型")
	}
	callee, args := &n.Children[0], n.Children[1:]
	if callee.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的被调用者缺少类型摘要")
	}
	resultID, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的结果：%v", err)
	}
	resultDef := l.types.unionDef(resultID)
	if resultDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的结果不是联合类型")
	}
	payloadID, resultNullish, ok := nullishMembers(resultDef)
	if !ok || resultNullish != nir.TypeUndefined {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的结果需要 T | undefined")
	}
	calleeReadID, err := l.valueReadType(callee)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的被调用者：%v", err)
	}
	calleeDef := l.types.unionDef(calleeReadID)
	if calleeDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的被调用者不是可空联合")
	}
	funcID, calleeNullishID, ok := nullishMembers(calleeDef)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的被调用者需要两成员可空联合")
	}
	def := l.types.functionDef(funcID)
	if def == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "可选调用的被调用者不是函数值")
	}
	if def.Result == nir.TypeVoid {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "void 函数值的可选调用不在本阶段子集内")
	}
	if def.Result != payloadID {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "函数返回类型与可选调用结果不一致")
	}
	if len(args) != len(def.Params) {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "可选调用给了 %d 个实参，函数类型需要 %d 个", len(args), len(def.Params))
	}
	value, pre, err := l.storageValue(callee, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	pre = append(pre, l.emitTemp(sc, name, value, l.pos(callee.Start), calleeReadID))
	baseRef := localExpr(name, l.pos(callee.Start))

	thenScope := l.childScope(sc, nir.DebugScopePrelude, n)
	functionName := l.tempName()
	l.addTempBinding(thenScope, functionName, funcID, l.pos(n.Start))
	thenPre := []nir.Stmt{{
		Op:    nir.OpUnwrap,
		Name:  functionName,
		Type:  funcID,
		Value: baseRef,
		Pos:   l.pos(n.Start),
	}}
	exprs, argPre, err := l.callArguments(args, def.Params, thenScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	thenPre = append(thenPre, argPre...)
	callName := l.tempName()
	thenPre = append(thenPre, l.emitTemp(thenScope, callName, &nir.Expr{
		Op:     nir.OpInvoke,
		Callee: localExpr(functionName, l.pos(n.Start)),
		Args:   exprs,
		Type:   def.Result,
		Pos:    l.pos(n.Start),
	}, l.pos(n.Start), def.Result))
	accessName := l.tempName()
	l.addTempBinding(thenScope, accessName, resultID, l.pos(n.Start))
	thenPre = append(thenPre, nir.Stmt{
		Op:    nir.OpWrap,
		Name:  accessName,
		Type:  resultID,
		Value: localExpr(callName, l.pos(n.Start)),
		Pos:   l.pos(n.Start),
	})

	elseScope := l.childScope(sc, nir.DebugScopePrelude, n)
	undefinedName := l.tempName()
	l.addTempBinding(elseScope, undefinedName, resultID, l.pos(n.Start))
	elsePre := []nir.Stmt{{
		Op:    nir.OpWrap,
		Name:  undefinedName,
		Type:  resultID,
		Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
		Pos:   l.pos(n.Start),
	}}

	resultName := l.tempName()
	l.addTempBinding(sc, resultName, resultID, l.pos(n.Start))
	test := &nir.Expr{Op: nir.OpIs, Type: calleeNullishID, Operand: baseRef, Pos: l.pos(n.Start)}
	pre = append(pre, nir.Stmt{
		Op:        nir.OpSelect,
		Name:      resultName,
		Cond:      &nir.Expr{Op: nir.OpNot, Operand: test, Pos: l.pos(n.Start)},
		Then:      thenPre,
		ThenValue: localExpr(accessName, l.pos(n.Start)),
		Else:      elsePre,
		ElseValue: localExpr(undefinedName, l.pos(n.Start)),
		Type:      resultID,
		Pos:       l.pos(n.Start),
	})
	return localExpr(resultName, l.pos(n.Start)), pre, nil
}

// callArguments 按源码顺序降低实参，并在某个实参带准备语句时先把前面的实参
// 物化，避免后面的副作用跑到前面。
func (l *lowerer) callArguments(args []frontend.Node, paramIDs []int, sc *scope, depth int) ([]nir.Expr, []nir.Stmt, error) {
	exprs := make([]nir.Expr, len(args))
	var pre []nir.Stmt
	var pending []int
	flushPending := func() {
		for _, j := range pending {
			name := l.tempName()
			value := exprs[j]
			// valueAs 已经按形参类型装箱；字面量的自身类型可能比目标窄，
			// 物化时使用形参类型，调试信息才不会写出错误的局部类型。
			pre = append(pre, l.emitTemp(sc, name, &value, l.pos(args[j].Start), paramIDs[j]))
			exprs[j] = nir.Expr{Op: nir.OpLocal, Name: name}
		}
		pending = nil
	}
	for i := range args {
		arg, argPre, err := l.valueAs(&args[i], paramIDs[i], "调用的实参", sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		exprs[i] = *arg
		if len(argPre) > 0 {
			flushPending()
			pre = append(pre, argPre...)
			name := l.tempName()
			value := exprs[i]
			pre = append(pre, l.emitTemp(sc, name, &value, l.pos(args[i].Start), paramIDs[i]))
			exprs[i] = nir.Expr{Op: nir.OpLocal, Name: name}
			continue
		}
		if exprMayHaveEffect(arg) {
			needFlush := false
			for _, j := range pending {
				if exprReadsMutableState(&exprs[j]) {
					needFlush = true
					break
				}
			}
			if needFlush {
				flushPending()
			}
		}
		pending = append(pending, i)
	}
	return exprs, pre, nil
}

// liftArrow 把箭头函数或匿名函数表达式提升成合成具名函数：无捕获时返回 OpFunc，
// 有捕获时把捕获变量作为提升函数的前置形参并通过 OpClosure 打包成原生函数值。
func (l *lowerer) liftArrow(n *frontend.Node, outerSc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	label := "箭头函数"
	switch n.Kind {
	case "FunctionExpression":
		label = "函数表达式"
	case "FunctionDeclaration":
		label = "嵌套函数"
	case "MethodDeclaration":
		label = "对象方法"
	case "GetAccessor":
		label = "对象 getter"
	case "SetAccessor":
		label = "对象 setter"
	}
	if n.Type == nil || n.Type.Kind != frontend.KindFunction {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "%s缺少函数类型摘要", label)
	}
	funcID, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "%s：%v", label, err)
	}
	def := l.types.functionDef(funcID)
	if def == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "%s的类型不是 function 类型", label)
	}
	resolved := l.facts.ResolveType(n.Type)
	if len(n.Children) < 1 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-arrow", "%s缺少函数体", label)
	}
	bodyNode := &n.Children[0]
	if n.Kind != "ArrowFunction" && bodyNode.Kind != "Block" {
		return nil, nil, l.fail(n.Start, "lower.unsupported-arrow", "%s必须有块体", label)
	}
	extraParams := n.Children[1:]

	params := make(map[string]bool, len(resolved.Params))
	for i := range resolved.Params {
		paramName := resolved.Params[i].Name
		if paramName == "" {
			paramName = fmt.Sprintf("p%d", i)
		}
		if params[paramName] {
			return nil, nil, l.fail(n.Start, "lower.duplicate-name", "%s参数 %q 重复", label, paramName)
		}
		params[paramName] = true
	}
	captures, err := l.analyzeCaptures(n, params, outerSc)
	if err != nil {
		return nil, nil, err
	}

	isAsync := strings.Contains(n.Op, "async")
	isGen := strings.Contains(n.Op, "*")
	bodyResult := def.Result
	genElemID := 0
	genResultID := def.Result
	if isGen && isAsync {
		genObjID, elemID, ok := l.types.asyncGeneratorElemID(def.Result)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "异步生成器%s返回类型必须是 AsyncGenerator<T>", label)
		}
		genElemID = elemID
		genResultID = genObjID
		bodyResult = nir.TypeVoid
	} else if isGen {
		elemID, ok := l.types.generatorElemID(def.Result)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "生成器%s返回类型必须是 Generator<T>", label)
		}
		genElemID = elemID
		bodyResult = nir.TypeVoid
	} else if isAsync {
		pDef := l.types.promiseDef(def.Result)
		if pDef == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "async %s返回类型必须是 Promise<T>", label)
		}
		bodyResult = pDef.Element
	}
	name := l.arrowName()
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	l.loops = nil
	l.nextLoopLabels = nil
	l.beginDebugFunction(name)
	fn := &nir.Function{Name: name, Result: def.Result, Async: isAsync, Pos: l.pos(n.Start)}
	sc := l.rootScope(n.Start, n.Length)
	sc.params = map[int]string{}
	paramLocals := make(map[string]string)
	paramBindings := make(map[string]arrowParamBinding, len(resolved.Params)+len(captures))

	savedThisName, savedThisParam, savedThisType, savedInCtor := l.thisName, l.thisIsParam, l.thisType, l.inConstructor
	savedInGen, savedGenBuf, savedGenElem, savedGenRes := l.inGenerator, l.genBufName, l.genElemType, l.genResultType
	savedEnumParams := l.enumParams
	l.inConstructor = false
	l.inGenerator = isGen
	l.genBufName = ""
	l.genElemType = genElemID
	l.genResultType = genResultID
	l.enumParams = make(map[int]map[string]string)
	defer func() {
		l.thisName, l.thisIsParam, l.thisType, l.inConstructor = savedThisName, savedThisParam, savedThisType, savedInCtor
		l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedInGen, savedGenBuf, savedGenElem, savedGenRes
		l.enumParams = savedEnumParams
	}()
	// 捕获参数置于提升函数形参列表前端。
	for _, capItem := range captures {
		fn.Params = append(fn.Params, nir.Param{Name: capItem.paramName, Type: capItem.typeID, Pos: capItem.pos})
		l.addDebugLocal(sc, capItem.paramName, capItem.paramName, nir.DebugLocalParameter, capItem.typeID, capItem.pos, false)
		if capItem.isThis {
			l.thisName = capItem.paramName
			l.thisIsParam = true
			l.thisType = capItem.typeID
		} else if capItem.enumDeclID != 0 {
			if l.enumParams[capItem.enumDeclID] == nil {
				l.enumParams[capItem.enumDeclID] = make(map[string]string)
			}
			l.enumParams[capItem.enumDeclID][capItem.enumMember] = capItem.paramName
		} else if capItem.declID != 0 {
			if capItem.boxed {
				sc.defineBoxed(capItem.declID, boxedBinding{
					name:     capItem.paramName,
					isParam:  true,
					cellType: capItem.typeID,
					elemType: capItem.elemTypeID,
				})
			} else {
				sc.params[capItem.declID] = capItem.paramName
			}
		} else if capItem.arrowName != "" {
			paramBindings[capItem.arrowName] = arrowParamBinding{name: capItem.paramName, isLocal: false, typeID: capItem.typeID}
		}
	}

	type arrowParamEntry struct {
		name    string
		rawName string
		rawType int
		valType int
		init    *frontend.Node
		pattern *frontend.Node
		offset  int
	}
	entries := make([]arrowParamEntry, 0, len(resolved.Params))
	for i := range resolved.Params {
		paramName := resolved.Params[i].Name
		if paramName == "" {
			paramName = fmt.Sprintf("p%d", i)
		}
		valTypeID, err := l.types.id(&resolved.Params[i].Type)
		if err != nil {
			l.finishDebugFunction()
			l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
			return nil, nil, l.fail(n.Start, "lower.bad-type", "%s参数：%v", label, err)
		}
		if valTypeID == nir.TypeVoid {
			l.finishDebugFunction()
			l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
			return nil, nil, l.fail(n.Start, "lower.bad-type", "%s参数不能是 void", label)
		}
		var initNode, patNode *frontend.Node
		offset := n.Start
		if i < len(extraParams) && extraParams[i].Kind == "Parameter" {
			offset = extraParams[i].Start
			for j := range extraParams[i].Children {
				ch := &extraParams[i].Children[j]
				if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" {
					patNode = ch
				} else {
					initNode = ch
				}
			}
		}
		rawName := paramName
		rawTypeID := valTypeID
		if resolved.Params[i].HasDefault {
			rawName = l.uniqueRawParamName(paramName)
			rawTypeID = l.types.unionWithUndefined(valTypeID)
		}
		fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawTypeID, Pos: l.pos(offset)})
		l.addDebugLocal(sc, rawName, paramName, nir.DebugLocalParameter, rawTypeID, l.pos(offset), false)
		paramBindings[paramName] = arrowParamBinding{name: rawName, isLocal: false, typeID: valTypeID}
		entries = append(entries, arrowParamEntry{
			name:    paramName,
			rawName: rawName,
			rawType: rawTypeID,
			valType: valTypeID,
			init:    initNode,
			pattern: patNode,
			offset:  offset,
		})
	}
	l.arrowParams = append(l.arrowParams, params)
	l.arrowParamLocals = append(l.arrowParamLocals, paramLocals)
	l.arrowParamBindings = append(l.arrowParamBindings, paramBindings)
	popArrow := func() {
		l.arrowParams = l.arrowParams[:len(l.arrowParams)-1]
		l.arrowParamLocals = l.arrowParamLocals[:len(l.arrowParamLocals)-1]
		l.arrowParamBindings = l.arrowParamBindings[:len(l.arrowParamBindings)-1]
	}
	l.result = bodyResult
	l.inAsync = isAsync
	var prologue []nir.Stmt
	for _, pe := range entries {
		var valExpr *nir.Expr
		if pe.init != nil {
			targetName := pe.name
			if pe.pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, pe.init, targetName, pe.name, sc, pe.offset)
			if err != nil {
				popArrow()
				l.finishDebugFunction()
				l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
				return nil, nil, err
			}
			prologue = append(prologue, stmts...)
			if pe.pattern == nil {
				paramLocals[pe.name] = targetName
				paramBindings[pe.name] = arrowParamBinding{name: targetName, isLocal: true, typeID: pe.valType}
			}
			valExpr = localExpr(targetName, l.pos(pe.offset))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(pe.offset)}
		}
		if pe.pattern != nil {
			bindStmts, err := l.lowerBindingPattern(pe.pattern, valExpr, pe.valType, sc)
			if err != nil {
				popArrow()
				l.finishDebugFunction()
				l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
				return nil, nil, err
			}
			prologue = append(prologue, bindStmts...)
		}
	}
	if isGen {
		bufName, bufStmt := l.emitGeneratorPrologue(sc, genElemID, n.Start)
		l.genBufName = bufName
		prologue = append(prologue, bufStmt)
	}
	if bodyNode.Kind == "Block" {
		var body []nir.Stmt
		var err error
		if isGen {
			body, err = l.blockStmts(bodyNode, sc)
			if err == nil && !nir.BlockReturns(body) {
				body = append(body, l.emitGeneratorReturn(sc, n.Start)...)
			}
		} else {
			body, err = l.block(bodyNode, sc, bodyResult)
		}
		popArrow()
		if err != nil {
			l.finishDebugFunction()
			l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
			return nil, nil, err
		}
		fn.Body = append(prologue, body...)
	} else if bodyResult == nir.TypeVoid {
		arg, isLog, err := l.consoleLog(bodyNode)
		if err != nil {
			popArrow()
			l.finishDebugFunction()
			l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
			return nil, nil, err
		}
		if isLog {
			value, pre, err := l.expr(arg, sc, depth+1)
			popArrow()
			if err != nil {
				l.finishDebugFunction()
				l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
				return nil, nil, err
			}
			fn.Body = append(prologue, pre...)
			fn.Body = append(fn.Body,
				nir.Stmt{Op: nir.OpPrint, Value: value, Pos: l.pos(bodyNode.Start)},
				nir.Stmt{Op: nir.OpReturn, Pos: l.pos(n.Start)},
			)
		} else {
			value, pre, err := l.expr(bodyNode, sc, depth+1)
			popArrow()
			if err != nil {
				l.finishDebugFunction()
				l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
				return nil, nil, err
			}
			if isAsync && bodyNode.Type != nil && l.facts.ResolveType(bodyNode.Type).Kind == frontend.KindPromise {
				value = &nir.Expr{Op: nir.OpAwait, Type: nir.TypeVoid, Operand: value, Pos: l.pos(bodyNode.Start)}
			}
			fn.Body = append(prologue, pre...)
			fn.Body = append(fn.Body,
				nir.Stmt{Op: nir.OpDiscard, Value: value, Pos: l.pos(bodyNode.Start)},
				nir.Stmt{Op: nir.OpReturn, Pos: l.pos(n.Start)},
			)
		}
	} else {
		var value *nir.Expr
		var pre []nir.Stmt
		var err error
		if isAsync {
			value, pre, err = l.asyncReturnValue(bodyNode, bodyResult, label+"返回值", sc, depth+1)
		} else {
			value, pre, err = l.valueAs(bodyNode, bodyResult, label+"返回值", sc, depth+1)
		}
		popArrow()
		if err != nil {
			l.finishDebugFunction()
			l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
			return nil, nil, err
		}
		fn.Body = append(prologue, pre...)
		fn.Body = append(fn.Body, nir.Stmt{Op: nir.OpReturn, Value: value, Pos: l.pos(bodyNode.Start)})
	}
	l.finishDebugFunction()
	l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
	l.lifted = append(l.lifted, *fn)
	if len(captures) == 0 {
		return &nir.Expr{Op: nir.OpFunc, Function: name, Type: funcID, Pos: l.pos(n.Start)}, nil, nil
	}
	items := make([]nir.Expr, len(captures))
	for i, capItem := range captures {
		items[i] = *capItem.valueExpr
	}
	cloName := l.tempName()
	l.addTempBinding(outerSc, cloName, funcID, l.pos(n.Start))
	pre := []nir.Stmt{{
		Op:       nir.OpClosure,
		Name:     cloName,
		Function: name,
		Type:     funcID,
		Items:    items,
		Pos:      l.pos(n.Start),
	}}
	return localExpr(cloName, l.pos(n.Start)), pre, nil
}

func (l *lowerer) restoreFunctionState(result int, inAsync bool, debug *nir.DebugFunction, scope int, loops []loopFrame, labels []string) {
	l.result = result
	l.inAsync = inAsync
	l.debugFn = debug
	l.nextScope = scope
	l.loops = loops
	l.nextLoopLabels = labels
}

// arrowName 分配一个不与用户声明冲突的合成函数名。
func (l *lowerer) arrowName() string {
	for {
		l.nextArrow++
		name := fmt.Sprintf("_arrow_%d", l.nextArrow)
		if !l.reserved[name] {
			l.reserved[name] = true
			return name
		}
	}
}

// shortCircuit 降低 && 与 ||。左侧的准备工作在外层执行；右侧的准备工作与
// 右值一起放进 short 的 right 列表，只有真正需要求值右侧时才执行。结果绑定
// 到一个临时值，后续表达式用 local 读取它。
func (l *lowerer) shortCircuit(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "短路运算有 %d 个操作数", len(n.Children))
	}
	leftNode, rightNode := &n.Children[0], &n.Children[1]
	if err := l.typedOperand(leftNode, frontend.KindBoolean, "运算符 "+n.Op+" 的左操作数"); err != nil {
		return nil, nil, err
	}
	if err := l.typedOperand(rightNode, frontend.KindBoolean, "运算符 "+n.Op+" 的右操作数"); err != nil {
		return nil, nil, err
	}
	left, leftPre, err := l.expr(leftNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	rightScope := l.childScope(sc, nir.DebugScopePrelude, rightNode)
	right, rightPre, err := l.expr(rightNode, rightScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	l.addTempBinding(sc, name, nir.TypeBool, l.pos(n.Start))
	pre := append(leftPre, nir.Stmt{
		Op:       nir.OpShort,
		Name:     name,
		Operator: n.Op,
		Left:     left,
		Right:    rightPre,
		Value:    right,
		Pos:      l.pos(n.Start),
	})
	return &nir.Expr{Op: nir.OpLocal, Name: name, Pos: l.pos(n.Start)}, pre, nil
}

// reserveNames 登记这份事实里所有声明名。NIR 的局部值按名字寻址，参数、
// 局部值和模块常量都可能叫 _tmp_1；_tmp_ 不是语言保留字，编译器不能占用
// 用户的标识符空间。登记整个降低单元的名字（而不是当前作用域）是安全的：
// 多绕开几个名字只改变临时名序号，不会改变任何用户代码的含义。
func (l *lowerer) reserveNames(facts *frontend.Facts) {
	l.reserved = make(map[string]bool, len(facts.Declarations))
	for _, decl := range facts.Declarations {
		l.reserved[decl.Name] = true
	}
}

// tempName 分配一个不与用户名字冲突的临时名。序号在整个降低单元里单调
// 递增，所以临时值之间也不会重名。
func (l *lowerer) tempName() string {
	for {
		l.temp++
		name := fmt.Sprintf("_tmp_%d", l.temp)
		if !l.reserved[name] {
			return name
		}
	}
}

// pairOperands 降低二元运算的两个操作数。只要右侧带准备语句，左侧最终值
// 就必须在左侧准备之后、右侧准备之前物化：左侧若还是一次没求值的调用，
// 它的副作用会被推迟到整个二元表达式求值时，跑到右侧准备的后面。左侧自己
// 带准备语句时同样要物化——准备语句只算出了中间量，最终调用仍未执行。
func (l *lowerer) pairOperands(leftNode, rightNode *frontend.Node, sc *scope, depth int) (*nir.Expr, *nir.Expr, []nir.Stmt, error) {
	left, leftPre, err := l.expr(leftNode, sc, depth+1)
	if err != nil {
		return nil, nil, nil, err
	}
	right, rightPre, err := l.expr(rightNode, sc, depth+1)
	if err != nil {
		return nil, nil, nil, err
	}
	pre := leftPre
	if len(rightPre) > 0 || (exprMayHaveEffect(right) && exprReadsMutableState(left)) {
		name := l.tempName()
		value := *left
		pre = append(pre, l.emitTemp(sc, name, &value, l.pos(leftNode.Start), l.nodeNirType(leftNode)))
		left = &nir.Expr{Op: nir.OpLocal, Name: name, Pos: l.pos(leftNode.Start)}
	}
	pre = append(pre, rightPre...)
	return left, right, pre, nil
}

func exprMayHaveEffect(e *nir.Expr) bool {
	if e == nil {
		return false
	}
	switch e.Op {
	case nir.OpCall, nir.OpInvoke, nir.OpNative, nir.OpAwait:
		return true
	}
	if exprMayHaveEffect(e.Left) || exprMayHaveEffect(e.Right) || exprMayHaveEffect(e.Operand) || exprMayHaveEffect(e.Callee) {
		return true
	}
	for i := range e.Args {
		if exprMayHaveEffect(&e.Args[i]) {
			return true
		}
	}
	return false
}

func anyExprHasEffect(exprs []nir.Expr) bool {
	for i := range exprs {
		if exprMayHaveEffect(&exprs[i]) {
			return true
		}
	}
	return false
}

func exprReadsMutableState(e *nir.Expr) bool {
	if e == nil {
		return false
	}
	switch e.Op {
	case nir.OpField, nir.OpGlobal, nir.OpLen:
		return true
	case nir.OpCall, nir.OpInvoke, nir.OpNative, nir.OpAwait:
		return false
	}
	return exprReadsMutableState(e.Left) || exprReadsMutableState(e.Right) || exprReadsMutableState(e.Operand)
}

// conditional 降低 cond ? then : else。条件在外层求值一次；两条分支各自带
// 准备语句，只有被选中的一条执行，结果绑定到临时值。
func (l *lowerer) conditional(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 3 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "三元式有 %d 个子节点", len(n.Children))
	}
	condNode, thenNode, elseNode := &n.Children[0], &n.Children[1], &n.Children[2]
	if err := l.typedOperand(condNode, frontend.KindBoolean, "三元式的条件"); err != nil {
		return nil, nil, err
	}
	if thenNode.Type == nil || elseNode.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "三元式的分支缺少类型摘要")
	}
	thenID, err := l.valueTypeID(thenNode.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "三元式的分支：%v", err)
	}
	elseID, err := l.valueTypeID(elseNode.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "三元式的分支：%v", err)
	}
	resultType := thenID
	if thenID != elseID {
		if n.Type == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "三元式两条分支类型不同：%s 与 %s", l.typeLabel(thenID), l.typeLabel(elseID))
		}
		resultType, err = l.valueTypeID(n.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "三元式结果：%v", err)
		}
	}
	cond, condPre, err := l.expr(condNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	thenScope := l.childScope(sc, nir.DebugScopePrelude, thenNode)
	elseScope := l.childScope(sc, nir.DebugScopePrelude, elseNode)
	then, thenPre, err := l.valueAs(thenNode, resultType, "三元式分支", thenScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	els, elsePre, err := l.valueAs(elseNode, resultType, "三元式分支", elseScope, depth+1)
	if err != nil {
		return nil, nil, err
	}
	name := l.tempName()
	l.addTempBinding(sc, name, resultType, l.pos(n.Start))
	pre := append(condPre, nir.Stmt{
		Op:        nir.OpSelect,
		Name:      name,
		Cond:      cond,
		Then:      thenPre,
		ThenValue: then,
		Else:      elsePre,
		ElseValue: els,
		Type:      resultType,
		Pos:       l.pos(n.Start),
	})
	return &nir.Expr{Op: nir.OpLocal, Name: name, Pos: l.pos(n.Start)}, pre, nil
}

// typedOperand 检查一个表达式的类型摘要是不是 want。降低不重新推导类型，
// 但也不能盲信：事实里的类型摘要与结构对不上时，生成的 NIR 会通不过验证，
// 到那时再报错已经离原因很远了。
func (l *lowerer) typedOperand(n *frontend.Node, want frontend.Kind, what string) error {
	if n == nil || n.Type == nil {
		return l.fail(nodeStart(n), "lower.bad-type", "%s 缺少类型摘要", what)
	}
	if n.Type.Kind != want {
		return l.fail(n.Start, "lower.bad-type", "%s是 %s，需要 %s", what, n.Type.Kind, want)
	}
	return nil
}

// valueTypeID 返回一个可用于值位置（参数、局部值、返回值）的类型 ID。
// void 只属于函数结果，不能出现在这里。
func (l *lowerer) valueTypeID(t *frontend.Type) (int, error) {
	id, err := l.types.id(t)
	if err != nil {
		return 0, err
	}
	if id == nir.TypeVoid {
		return 0, fmt.Errorf("void 不是值类型")
	}
	return id, nil
}

// valueAs 降低一个值位置，并在目标类型是联合时把成员值包成联合。它替代
// 「先 typedValue 再 expr」的组合，因为联合成员到联合需要一个显式的 wrap
// 语句，不能只做类型核对。
func (l *lowerer) valueAs(n *frontend.Node, want int, what string, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	for n != nil && n.Kind == "SatisfiesExpression" && len(n.Children) == 1 {
		n = &n.Children[0]
	}
	if n == nil || n.Type == nil {
		return nil, nil, l.fail(nodeStart(n), "lower.bad-type", "%s 缺少类型摘要", what)
	}
	// 字面量的自身形状只包含写出来的字段；目标带可选属性或为多成员联合时，
	// 必须按匹配的目标对象/数组形状构造，缺失字段才能补 undefined。
	if n.Kind == "ObjectLiteralExpression" {
		if def := l.types.objectDef(want); def != nil {
			return l.objectLiteralAs(n, want, def, sc, depth)
		}
		if target, def, ok := l.matchUnionObjectTarget(n, want); ok {
			value, pre, err := l.objectLiteralAs(n, target, def, sc, depth)
			if err != nil {
				return nil, nil, err
			}
			return l.wrapValue(value, want, n.Start, sc, pre)
		}
	}
	if n.Kind == "ArrayLiteralExpression" {
		if def := l.types.arrayDef(want); def != nil {
			return l.arrayLiteralAs(n, want, def.Element, sc, depth)
		}
		if target, def, ok := l.matchUnionArrayTarget(n, want); ok {
			value, pre, err := l.arrayLiteralAs(n, target, def.Element, sc, depth)
			if err != nil {
				return nil, nil, err
			}
			return l.wrapValue(value, want, n.Start, sc, pre)
		}
	}
	if l.types.isPromise(want) && l.isPromiseRejectCall(n) {
		val, pre, _, err := l.lowerPromiseReject(n, n.Children[1:], want, sc, depth)
		return val, pre, err
	}
	got, err := l.valueReadType(n)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "%s：%v", what, err)
	}
	if got == want {
		return l.expr(n, sc, depth)
	}
	if l.errorObjIDs[got] && l.types.isError(want) {
		value, pre, err := l.expr(n, sc, depth)
		if err != nil {
			return nil, nil, err
		}
		return &nir.Expr{Op: nir.OpField, Name: "$err", Operand: value, Pos: l.pos(n.Start)}, pre, nil
	}
	if l.errorObjIDs[got] && l.types.isUnionMember(want, l.types.errorType()) {
		value, pre, err := l.expr(n, sc, depth)
		if err != nil {
			return nil, nil, err
		}
		errExpr := &nir.Expr{Op: nir.OpField, Name: "$err", Operand: value, Pos: l.pos(n.Start)}
		return l.wrapValue(errExpr, want, n.Start, sc, pre)
	}
	if l.types.isSubUnion(got, want) {
		value, pre, err := l.expr(n, sc, depth)
		if err != nil {
			return nil, nil, err
		}
		return l.rewrapUnion(value, got, want, n.Start, sc, pre)
	}
	if !l.types.isUnionMember(want, got) {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "%s是 %s，需要 %s", what, l.typeLabel(got), l.typeLabel(want))
	}
	value, pre, err := l.expr(n, sc, depth)
	if err != nil {
		return nil, nil, err
	}
	return l.wrapValue(value, want, n.Start, sc, pre)
}

// wrapValue 把一个可执行成员装箱成可空联合，并物化成临时值。
func (l *lowerer) wrapValue(value *nir.Expr, want int, offset int, sc *scope, pre []nir.Stmt) (*nir.Expr, []nir.Stmt, error) {
	name := l.tempName()
	l.addTempBinding(sc, name, want, l.pos(offset))
	pre = append(pre, nir.Stmt{Op: nir.OpWrap, Name: name, Type: want, Value: value, Pos: l.pos(offset)})
	return localExpr(name, l.pos(offset)), pre, nil
}

// valueReadType 返回一个值位置实际会产生的类型 ID。标识符可能被前端缩窄成
// null / undefined，但它的存储仍是联合；读取时 narrowedRead 会返回联合局部值，
// 因此这里按存储类型处理，避免把它再包一层联合。
func (l *lowerer) valueReadType(n *frontend.Node) (int, error) {
	if n == nil || n.Type == nil {
		return 0, fmt.Errorf("缺少类型摘要")
	}
	if n.Kind == "Identifier" && n.Target != 0 {
		if decl, ok := l.facts.Declaration(n.Target); ok && decl.Type != nil {
			storage, err := l.types.id(decl.Type)
			if err == nil && l.types.unionDef(storage) != nil {
				got, err := l.types.id(n.Type)
				if err != nil {
					return 0, err
				}
				if got == nir.TypeNull || got == nir.TypeUndefined || got == storage {
					return storage, nil
				}
			}
		}
	}
	if n.Kind == "PropertyAccessExpression" && n.Op != "?." && n.Name != "" && len(n.Children) == 1 {
		base := &n.Children[0]
		if base.Type != nil {
			baseType := l.facts.ResolveType(base.Type)
			if baseType.Kind == frontend.KindObject {
				if baseID, err := l.types.id(baseType); err == nil {
					if def := l.types.objectDef(baseID); def != nil {
						for i := range def.Properties {
							if def.Properties[i].Name == n.Name && l.types.unionDef(def.Properties[i].Type) != nil {
								got, err := l.types.id(n.Type)
								if err != nil {
									return 0, err
								}
								if got == nir.TypeNull || got == nir.TypeUndefined || got == def.Properties[i].Type {
									return def.Properties[i].Type, nil
								}
							}
						}
					}
				}
			}
		}
	}
	return l.types.id(n.Type)
}

// typedValue 核对表达式的类型 ID。结构类型已经在类型表里去重，因此这里直接
// 比较 ID，不再按名字判断。
func (l *lowerer) typedValue(n *frontend.Node, want int, what string) error {
	if n == nil || n.Type == nil {
		return l.fail(nodeStart(n), "lower.bad-type", "%s 缺少类型摘要", what)
	}
	got, err := l.types.id(n.Type)
	if err != nil {
		return l.fail(n.Start, "lower.bad-type", "%s：%v", what, err)
	}
	if got != want {
		return l.fail(n.Start, "lower.bad-type", "%s是 %s，需要 %s", what, l.typeLabel(got), l.typeLabel(want))
	}
	return nil
}

// typeLabel 返回诊断里的类型短名。对象类型使用类型表里的名字或 ID。
func (l *lowerer) typeLabel(id int) string {
	if name := nir.BuiltinTypeName(id); name != "" {
		return name
	}
	for i := range l.types.defs {
		def := &l.types.defs[i]
		if def.ID == id {
			switch def.Kind {
			case nir.TypeKindArray:
				return fmt.Sprintf("array#%d", id)
			case nir.TypeKindList:
				return fmt.Sprintf("list#%d", id)
			case nir.TypeKindMap:
				return fmt.Sprintf("map#%d", id)
			case nir.TypeKindSet:
				return fmt.Sprintf("set#%d", id)
			case nir.TypeKindStringBuilder:
				return "StringBuilder"
			case nir.TypeKindBytes:
				return "Bytes"
			case nir.TypeKindError:
				return "Error"
			case nir.TypeKindPromise:
				return fmt.Sprintf("promise#%d", id)
			case nir.TypeKindTuple:
				return fmt.Sprintf("tuple#%d", id)
			case nir.TypeKindUnion:
				return fmt.Sprintf("union#%d", id)
			}
			if def.Name != "" {
				return def.Name
			}
			return fmt.Sprintf("object#%d", id)
		}
	}
	return fmt.Sprintf("type#%d", id)
}

func nodeStart(n *frontend.Node) int {
	if n == nil {
		return 0
	}
	return n.Start
}

func (l *lowerer) pos(offset int) *nir.Pos {
	pos, err := l.snapshot.Position(offset)
	if err != nil {
		return nil
	}
	return &nir.Pos{File: l.snapshot.Path(), Line: pos.Line, Column: pos.Column}
}

func (l *lowerer) fail(offset int, code, format string, args ...any) error {
	d := diagnostic.New(diagnostic.Internal, code, format, args...)
	if l.snapshot != nil {
		if pos, err := l.snapshot.Position(offset); err == nil {
			d.At(l.snapshot.Path(), pos.Line, pos.Column)
		}
	}
	return d
}

func (l *lowerer) failSource(offset int, code, format string, args ...any) error {
	d := diagnostic.New(diagnostic.Source, code, format, args...)
	if l.snapshot != nil {
		if pos, err := l.snapshot.Position(offset); err == nil {
			d.At(l.snapshot.Path(), pos.Line, pos.Column)
		}
	}
	return d
}

// failNir 用 NIR 位置报错。返回路径的缺口来自 NIR 语句，位置已经由降低填好；
// 没有位置时退回源码偏移。
func (l *lowerer) failNir(pos *nir.Pos, offset int, code, format string, args ...any) error {
	if pos != nil {
		return diagnostic.New(diagnostic.Internal, code, format, args...).At(pos.File, pos.Line, pos.Column)
	}
	return l.fail(offset, code, format, args...)
}

// nodeNirType 返回表达式节点在 NIR 里的类型 ID。调用方已经核对过类型，这里
// 只用于临时值的调试信息；缺类型时退回 number。
func (l *lowerer) nodeNirType(n *frontend.Node) int {
	if n != nil && n.Type != nil {
		if id, err := l.types.id(n.Type); err == nil {
			return id
		}
	}
	return nir.TypeNumber
}

// isValueKind 报告一个事实类型能否作为当前阶段的标量值：number、boolean
// 或 string。void 只用于函数结果。
func isValueKind(k frontend.Kind) bool {
	switch k {
	case frontend.KindNumber, frontend.KindBoolean, frontend.KindString:
		return true
	}
	return false
}

func isArithmetic(op string) bool {
	switch op {
	case "+", "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>":
		return true
	}
	return false
}

func isSupportedCompoundAssignment(op string) bool {
	if isLogicalCompoundAssignment(op) {
		return true
	}
	_, ok := compoundBinaryOperator(op)
	return ok
}

func isLogicalCompoundAssignment(op string) bool {
	switch op {
	case "&&=", "||=", "??=":
		return true
	}
	return false
}

func compoundBinaryOperator(op string) (string, bool) {
	switch op {
	case "+=":
		return "+", true
	case "-=":
		return "-", true
	case "*=":
		return "*", true
	case "/=":
		return "/", true
	case "%=":
		return "%", true
	case "**=":
		return "**", true
	case "&=":
		return "&", true
	case "|=":
		return "|", true
	case "^=":
		return "^", true
	case "<<=":
		return "<<", true
	case ">>=":
		return ">>", true
	case ">>>=":
		return ">>>", true
	}
	return "", false
}

func isIncDec(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case "PrefixUnaryExpression", "PostfixUnaryExpression":
		return n.Op == "++" || n.Op == "--"
	}
	return false
}

func isSupportedForUpdate(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind == "BinaryExpression" && n.Op == "," && len(n.Children) == 2 {
		return isSupportedForUpdate(&n.Children[0]) && isSupportedForUpdate(&n.Children[1])
	}
	if n.Kind == "BinaryExpression" && (n.Op == "=" || isSupportedCompoundAssignment(n.Op)) {
		return true
	}
	return isIncDec(n)
}

func isCompare(op string) bool {
	return nir.IsCompareOperator(op)
}

func parseBits(s string) (uint64, error) {
	var bits uint64
	if _, err := fmt.Sscanf(s, "0x%016x", &bits); err != nil {
		return 0, err
	}
	return bits, nil
}

func formatBits(bits uint64) string {
	return fmt.Sprintf("0x%016x", bits)
}
