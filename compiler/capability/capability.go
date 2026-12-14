// Package capability 判断一份程序是否落在原生后端的当前子集内。
//
// 它回答的问题和类型检查不同：TypeScript 接受这段代码，不代表 Tynel 能把它
// 变成机器码。类型检查通过之后，这里再走一遍所有函数体——包括没有被调用的
// 函数——按白名单核对语法、类型和调用目标，把「暂时不支持」的写法挑出来。
//
// 它不做可达性分析。一个没人调用的函数里写了对象字面量，同样会被拒绝：今天
// 不可达不代表以后不会被调用，而「因为没调用所以没检查」是最难排查的一类漏。
package capability

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// Check 遍历事实里的每一个声明与函数体，返回能力限制诊断。
//
// 诊断类别是 Capability（退出 3），与源码错误（退出 1）分开：前者是「写法合法
// 但后端还没实现」，后者是「代码本身有问题」。
func Check(snapshot *source.Snapshot, facts *frontend.Facts) ([]*diagnostic.Diagnostic, error) {
	// 先确认事实自洽。能力检查会按 ID 查声明，如果 ID 本身有问题，后面的
	// 结论都不可信。
	if err := facts.Validate(); err != nil {
		return nil, err
	}
	localValueImports := make(map[string]bool, len(facts.Imports))
	for _, imp := range facts.Imports {
		if !imp.TypeOnly && !imp.Namespace {
			localValueImports[imp.Local] = true
		}
	}
	refsByStart := make(map[int][]*frontend.Reference, len(facts.References))
	for i := range facts.References {
		ref := &facts.References[i]
		refsByStart[ref.Start] = append(refsByStart[ref.Start], ref)
	}
	callsByStart := make(map[int][]*frontend.Call, len(facts.Calls))
	for i := range facts.Calls {
		call := &facts.Calls[i]
		callsByStart[call.Start] = append(callsByStart[call.Start], call)
	}
	c := &checker{
		snapshot:          snapshot,
		facts:             facts,
		isDeclarationFile: strings.HasSuffix(facts.File, ".d.ts"),
		imports:           valueImports(facts),
		localValueImports: localValueImports,
		refsByStart:       refsByStart,
		callsByStart:       callsByStart,
		namespaces:         namespaceImports(facts),
		typeParams:         make(map[string]bool),
		genericParams:      make(map[int]bool),
		destructuredConsts: collectDestructuredConsts(facts.Module),
	}
	for _, imp := range facts.Imports {
		if !imp.TypeOnly && strings.HasSuffix(imp.Module, ".d.ts") {
			c.report(imp.Start, "cap.ambient-value-import", "不能从声明文件 %q 导入运行时值 %q；.d.ts 仅提供编译期类型，请改用 import type", imp.Module, imp.Imported)
		}
	}
	c.indexClasses()
	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		switch decl.Kind {
		case frontend.DeclFunction, frontend.DeclClass, frontend.DeclMethod:
			names := facts.TypeParametersOf(decl)
			for _, name := range names {
				c.typeParams[name] = true
			}
			if decl.Kind == frontend.DeclFunction && len(names) > 0 {
				for _, id := range decl.Parameters {
					c.genericParams[id] = true
				}
			}
		}
	}
	for _, alias := range facts.Aliases {
		// 泛型接口与泛型类型别名允许在声明体内引用自身的类型参数；
		// 校验期间临时绑定其类型参数名，结束后恢复作用域。
		var addedParams []string
		paramNames := alias.TypeParams
		if len(paramNames) == 0 && alias.Type != nil {
			paramNames = facts.TypeParametersInType(alias.Type)
		}
		for _, tp := range paramNames {
			if !c.typeParams[tp] {
				c.typeParams[tp] = true
				addedParams = append(addedParams, tp)
			}
		}
		restoreParams := func() {
			for _, tp := range addedParams {
				delete(c.typeParams, tp)
			}
		}
		switch alias.Kind {
		case frontend.KindNumber, frontend.KindBoolean, frontend.KindString:
			// 基础别名只活在类型空间，不产生运行时值。
		case frontend.KindTypeParameter:
			if alias.Type == nil || !c.typeParams[alias.Type.Name] {
				c.report(alias.Start, "cap.bad-type", "类型别名 %q 是未绑定的类型参数", alias.Name)
			}
		case frontend.KindObject:
			if reason := c.objectProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "对象类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindArray:
			if reason := c.arrayProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "数组类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindList:
			if reason := c.listProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "列表类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindMap:
			if reason := c.mapProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "映射类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindSet:
			if reason := c.setProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "集合类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError:
		case frontend.KindPromise:
			if reason := c.promiseProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "Promise 类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindGenerator:
			if reason := c.generatorProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "Generator 类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindAsyncGenerator:
			if reason := c.asyncGeneratorProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "AsyncGenerator 类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindTuple:
			hasRest := false
			if alias.Type != nil {
				for i := range alias.Type.Elements {
					if alias.Type.Elements[i].Kind == frontend.KindRest {
						hasRest = true
						break
					}
				}
			}
			if !(hasRest && len(alias.TypeParams) > 0) {
				if reason := c.tupleProblem(alias.Type, 0); reason != "" {
					c.report(alias.Start, "cap.bad-type", "元组类型 %q 的%s", alias.Name, reason)
				}
			}
		case frontend.KindUnion:
			// 纯字面量联合（如 "a" | "b" 或 1 | 2）在前端去重后会坍缩为底层标量类型。
			if alias.Type != nil && c.facts.ResolveType(alias.Type).Kind != frontend.KindUnion {
				if reason := c.valueProblem(alias.Type, 0); reason != "" {
					c.report(alias.Start, "cap.bad-type", "联合类型 %q 的%s", alias.Name, reason)
				}
			} else if reason := c.unionProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "联合类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindIntersection:
			flat, err := c.facts.FlattenIntersection(alias.Type)
			if err != nil {
				c.report(alias.Start, "cap.bad-type", "交叉类型 %q：%v", alias.Name, err)
			} else if reason := c.objectProblem(flat, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "交叉类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindFunction:
			if reason := c.functionProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "函数类型 %q 的%s", alias.Name, reason)
			}
		case frontend.KindConstructor:
			if reason := c.constructorProblem(alias.Type, 0); reason != "" {
				c.report(alias.Start, "cap.bad-type", "构造器类型 %q 的%s", alias.Name, reason)
			}
		case "interface":
			if alias.Type == nil {
				c.report(alias.Start, "cap.interface", "接口 %q 没有可读取的结构摘要", alias.Name)
				restoreParams()
				continue
			}
			resolved := c.facts.ResolveType(alias.Type)
			switch resolved.Kind {
			case frontend.KindObject:
				if reason := c.objectProblem(alias.Type, 0); reason != "" {
					c.report(alias.Start, "cap.bad-type", "接口 %q 的%s", alias.Name, reason)
				}
			case frontend.KindFunction:
				if reason := c.functionProblem(alias.Type, 0); reason != "" {
					c.report(alias.Start, "cap.bad-type", "可调用接口 %q 的%s", alias.Name, reason)
				}
			case frontend.KindConstructor:
				if reason := c.constructorProblem(alias.Type, 0); reason != "" {
					c.report(alias.Start, "cap.bad-type", "构造器接口 %q 的%s", alias.Name, reason)
				}
			default:
				c.report(alias.Start, "cap.interface", "接口 %q 最终是 %s，本阶段只支持对象、函数或构造器形状", alias.Name, describeType(resolved))
			}
		case frontend.KindConditional, frontend.KindInfer, frontend.KindMapped,
			frontend.KindKeyOf, frontend.KindIndexedAccess, frontend.KindTemplateLiteral,
			frontend.KindNonPrimitive, frontend.KindUnknown, frontend.KindNever, frontend.KindNull,
			frontend.KindUndefined, frontend.KindVoid:
			// 类型级计算别名及安全顶层类型 unknown 只活在类型空间，不分配运行时值；具体实例化在值声明处接受严格校验。
		case frontend.KindNamed:
			if len(alias.TypeParams) == 0 {
				description := string(alias.Kind)
				if alias.Type != nil {
					description = alias.Type.String()
				}
				c.report(alias.Start, "cap.bad-type", "类型别名 %q 最终是 %s，本阶段只支持标量与对象类型", alias.Name, description)
			}
		case frontend.KindAny:
			c.report(alias.Start, "cap.any", "类型别名 %q 是 any；Tynel 严格禁止 any 类型逃逸", alias.Name)
		default:
			description := string(alias.Kind)
			if alias.Type != nil {
				description = alias.Type.String()
			}
			c.report(alias.Start, "cap.bad-type", "类型别名 %q 最终是 %s，本阶段只支持标量与对象类型", alias.Name, description)
		}
		restoreParams()
	}
	paramOwner := make(map[int]*frontend.Declaration)
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		if (d.Kind == frontend.DeclMethod || d.Kind == frontend.DeclConstructor) && d.Owner != 0 {
			for _, pid := range d.Parameters {
				paramOwner[pid] = d
			}
		}
	}
	for i := range facts.Declarations {
		decl := &facts.Declarations[i]
		c.declaration(decl)
		switch decl.Kind {
		case frontend.DeclClass, frontend.DeclEnum:
			// DeclClass.Body 与 DeclEnum.Body 存放不受支持特性标记，已在 declaration 阶段检查。
		case frontend.DeclParameter:
			if owner := paramOwner[decl.ID]; owner != nil {
				c.currentClass = owner.Owner
				c.inStaticMethod = owner.Static
			}
			if decl.Pattern != nil && decl.Type != nil {
				c.inFunction = true
				c.bindingPattern(decl.Pattern, decl.Type, "参数 "+decl.Name)
				c.inFunction = false
			}
			if decl.Body != nil {
				c.inFunction = true
				c.typedValue(decl.Body, decl.Type, "参数 "+decl.Name+" 的默认值")
				c.inFunction = false
			}
			c.currentClass = 0
			c.inStaticMethod = false
		case frontend.DeclField:
			if decl.Body != nil {
				c.currentClass = decl.Owner
				c.inStaticMethod = false
				c.inFunction = true
				c.typedValue(decl.Body, decl.Type, "实例字段 "+decl.Name)
				c.inFunction = false
				c.currentClass = 0
			}
		case frontend.DeclStaticField:
			if decl.Body != nil {
				c.currentClass = decl.Owner
				c.inStaticMethod = true
				c.inFunction = false
				c.typedValue(decl.Body, decl.Type, "静态字段 "+decl.Name)
				c.currentClass = 0
				c.inStaticMethod = false
			}
		case frontend.DeclStaticBlock:
			if decl.Body != nil {
				c.currentClass = decl.Owner
				c.inStaticMethod = true
				c.inFunction = true
				c.loopDepth = 0
				c.switchDepth = 0
				c.labels = nil
				c.resultType = &frontend.Type{Kind: frontend.KindVoid}
				c.node(decl.Body)
				c.inFunction = false
				c.resultType = nil
				c.currentClass = 0
				c.inStaticMethod = false
			}
		case frontend.DeclConstructor:
			if decl.Body != nil {
				c.currentClass = decl.Owner
				c.inStaticMethod = false
				c.inConstructor = true
				c.inFunction = true
				c.loopDepth = 0
				c.switchDepth = 0
				c.labels = nil
				c.resultType = &frontend.Type{Kind: frontend.KindVoid}
				c.node(decl.Body)
				c.inFunction = false
				c.inConstructor = false
				c.resultType = nil
				c.currentClass = 0
			}
		case frontend.DeclMethod:
			if decl.Body != nil {
				c.currentClass = decl.Owner
				c.inStaticMethod = decl.Static
				c.inFunction = true
				c.inAsync = decl.Async
				c.inGenerator = decl.Generator
				c.genElemType = nil
				c.loopDepth = 0
				c.switchDepth = 0
				c.labels = nil
				if decl.Generator {
					c.genElemType = c.generatorUnwrapElement(decl.Result)
					c.resultType = &frontend.Type{Kind: frontend.KindVoid}
				} else if decl.Async {
					c.resultType = c.asyncUnwrapResult(decl.Result)
				} else {
					c.resultType = decl.Result
				}
				c.node(decl.Body)
				c.inFunction = false
				c.inAsync = false
				c.inGenerator = false
				c.genElemType = nil
				c.resultType = nil
				c.currentClass = 0
				c.inStaticMethod = false
			}
		default:
			if decl.Body != nil {
				c.inFunction = decl.Kind == frontend.DeclFunction
				c.inAsync = decl.Kind == frontend.DeclFunction && decl.Async
				c.inGenerator = decl.Kind == frontend.DeclFunction && decl.Generator
				c.genElemType = nil
				c.loopDepth = 0
				c.switchDepth = 0
				c.labels = nil
				if c.inGenerator {
					c.genElemType = c.generatorUnwrapElement(decl.Result)
					c.resultType = &frontend.Type{Kind: frontend.KindVoid}
				} else if c.inAsync {
					c.resultType = c.asyncUnwrapResult(decl.Result)
				} else {
					c.resultType = decl.Result
				}
				c.node(decl.Body)
				c.inFunction = false
				c.inAsync = false
				c.inGenerator = false
				c.genElemType = nil
				c.resultType = nil
			}
		}
		if c.err != nil {
			return nil, c.err
		}
	}
	if facts.Module != nil {
		c.inFunction = false
		c.loopDepth = 0
		c.switchDepth = 0
		c.labels = nil
		c.node(facts.Module)
		c.checkModuleConstTDZ()
	}
	return c.findings, c.err
}

type checker struct {
	snapshot          *source.Snapshot
	facts             *frontend.Facts
	isDeclarationFile bool
	imports           map[importKey]bool
	namespaces     map[string]string
	findings       []*diagnostic.Diagnostic
	err            error
	inFunction     bool
	inAsync        bool
	inGenerator    bool
	genElemType    *frontend.Type
	loopDepth      int
	switchDepth    int
	labels         []labelInfo
	resultType     *frontend.Type
	arrowParams    []map[string]bool
	typeParams     map[string]bool
	genericParams  map[int]bool
	classesByID    map[int]*frontend.Declaration
	classByName    map[string][]*frontend.Declaration
	classMembers   map[int][]*frontend.Declaration
	localValueImports  map[string]bool
	refsByStart        map[int][]*frontend.Reference
	callsByStart       map[int][]*frontend.Call
	destructuredConsts map[int]bool
	currentClass       int
	currentEnum        *frontend.Declaration
	inObjectMethod     bool
	inStaticMethod     bool
	inConstructor      bool
}

func collectDestructuredConsts(mod *frontend.Node) map[int]bool {
	out := make(map[int]bool)
	if mod == nil {
		return out
	}
	var walkPat func(n *frontend.Node)
	walkPat = func(n *frontend.Node) {
		if n == nil {
			return
		}
		if n.Kind == "BindingElement" && n.Decl != 0 {
			out[n.Decl] = true
		}
		for i := range n.Children {
			ch := &n.Children[i]
			if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" || ch.Kind == "BindingElement" {
				walkPat(ch)
			}
		}
	}
	for i := range mod.Children {
		st := &mod.Children[i]
		if st.Kind != "VariableStatement" {
			continue
		}
		if list := variableList(st); list != nil {
			for j := range list.Children {
				dn := &list.Children[j]
				if dn.Kind == "VariableDeclaration" && len(dn.Children) == 2 && (dn.Children[0].Kind == "ObjectBindingPattern" || dn.Children[0].Kind == "ArrayBindingPattern") {
					walkPat(&dn.Children[0])
				}
			}
		}
	}
	return out
}

type labelInfo struct {
	name   string
	isLoop bool
}

// importKey 是一条值导入绑定的完整身份：目标模块的解析后路径、那个模块
// 导出表里的名字、以及本文件里写出来的本地名。少任何一段都会把不同来源的
// 符号混成一个。
type importKey struct {
	module   string
	exported string
	local    string
}

// valueImports 收集本文件的值导入。类型导入只在类型空间里存在，不能当作
// 运行时调用或值的来源；这里就把它排除掉。
func valueImports(facts *frontend.Facts) map[importKey]bool {
	out := make(map[importKey]bool, len(facts.Imports))
	for _, imp := range facts.Imports {
		if imp.TypeOnly {
			continue
		}
		out[importKey{module: imp.Module, exported: imp.Imported, local: imp.Local}] = true
	}
	return out
}

// EntryName 是固定宿主入口使用的名字。用户函数不能占用它；这不是 TypeScript
// 规则，因此必须在能力层明确拒绝，而不是让降低阶段报内部故障。
const EntryName = "main"

func (c *checker) declaration(d *frontend.Declaration) {
	// 纯声明文件（.d.ts）不进入运行时初始化与 NIR 降低，允许包含环境声明签名；
	// 任何从 .ts 向 .d.ts 发起的值导入已在导入表入口被 cap.ambient-value-import 拦截。
	if c.isDeclarationFile && d.Body == nil {
		switch d.Kind {
		case frontend.DeclFunction, frontend.DeclConst, frontend.DeclModuleLet, frontend.DeclVar,
			frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclClass, frontend.DeclEnum,
			frontend.DeclParameter, frontend.DeclField, frontend.DeclStaticField:
			return
		}
	}
	switch d.Kind {
	case frontend.DeclFunction:
		if d.Name == EntryName {
			c.report(d.Start, "cap.entry-name", "用户函数不能占用固定入口名 %q", EntryName)
			return
		}
		if d.Body == nil {
			// ambient 声明与重载签名只有类型、没有实现。降低阶段需要函数体，
			// 提前在能力层拒绝，避免合法 TypeScript 写法变成内部故障。
			c.report(d.Start, "cap.unsupported-declaration", "函数 %q 只有声明没有实现（ambient 或重载签名），本阶段不支持", d.Name)
			return
		}
		c.declaredType(d.Result, d.Start, "函数 %q 的返回类型", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor, frontend.KindVoid)
	case frontend.DeclParameter:
		if d.Rest {
			if d.Type == nil || c.facts.ResolveType(d.Type).Kind != frontend.KindArray {
				c.report(d.Start, "cap.bad-type", "剩余参数 %q 的类型是 %s，需要数组类型 T[]", d.Name, describeType(d.Type))
				return
			}
		}
		if d.Optional && !d.HasDefault {
			if d.Type == nil {
				c.report(d.Start, "cap.bad-type", "可选参数 %q 缺少类型摘要", d.Name)
				return
			}
			if _, nullish, ok := nullableUnion(c.facts.ResolveType(d.Type)); !ok || nullish != frontend.KindUndefined {
				c.report(d.Start, "cap.bad-type", "可选参数 %q 的类型是 %s，需要 T | undefined", d.Name, describeType(d.Type))
				return
			}
		}
		c.declaredType(d.Type, d.Start, "参数 %q ", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor)
	case frontend.DeclConst:
		if d.Body == nil && !c.destructuredConsts[d.ID] {
			// declare const 只有类型声明，没有初始化表达式；入口降低需要值。
			c.report(d.Start, "cap.unsupported-declaration", "常量 %q 没有初始化表达式（ambient 声明），本阶段不支持", d.Name)
			return
		}
		c.declaredType(d.Type, d.Start, "常量 %q ", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor)
		if d.Body != nil && d.Body.Type != nil && d.Body.Type.Kind == frontend.KindVoid {
			c.report(d.Body.Start, "cap.void-value", "常量 %q 的初始值是 void 调用，没有可用的值", d.Name)
		}
	case frontend.DeclLocal, frontend.DeclLet:
		c.declaredType(d.Type, d.Start, "局部值 %q ", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor)
	case frontend.DeclModuleLet:
		c.report(d.Start, "cap.module-let", "模块级 let %q 不在本阶段子集内；模块体只接受 const", d.Name)
	case frontend.DeclVar:
		c.report(d.Start, "cap.unsupported-syntax", "var %q 不在本阶段子集内；局部值只支持 const 与 let", d.Name)
	case frontend.DeclClass:
		c.checkClassDecl(d)
	case frontend.DeclConstructor:
		if d.Body == nil {
			c.report(d.Start, "cap.unsupported-declaration", "构造器缺少实现体")
		}
	case frontend.DeclMethod:
		if d.Body == nil && !d.Abstract {
			c.report(d.Start, "cap.unsupported-declaration", "方法 %q 缺少实现体", d.Name)
			return
		}
		c.declaredType(d.Result, d.Start, "方法 %q 的返回类型", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor, frontend.KindVoid)
	case frontend.DeclField, frontend.DeclStaticField:
		c.declaredType(d.Type, d.Start, "字段 %q ", d.Name, frontend.KindNumber, frontend.KindBoolean, frontend.KindString, frontend.KindObject, frontend.KindIntersection, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindUnion, frontend.KindFunction, frontend.KindConstructor)
	case frontend.DeclStaticBlock:
		if d.Body == nil {
			c.report(d.Start, "cap.unsupported-syntax", "静态代码块缺少方法体")
		}
	case frontend.DeclEnum:
		c.checkEnumDecl(d)
	}
}

// declaredType 核对声明上的类型。允许的类别按阶段放开：参数与常量是 number
// 或 boolean，函数返回值再加 void。
//
// format 是带一个 %q 的主语，调用方决定「参数 X 」还是「函数 X 的返回类型」，
// 这样中文里不会出现「返回类型 是」这种多余的空格。
func (c *checker) declaredType(t *frontend.Type, offset int, format, name string, allowed ...frontend.Kind) {
	if t == nil {
		c.report(offset, "cap.bad-type", format+"缺少类型", name)
		return
	}
	if t.Kind == frontend.KindAny {
		c.report(offset, "cap.any", format+"是 any；Tynel 严格禁止 any 类型逃逸", name)
		return
	}
	if t.Kind == frontend.KindUnknown {
		c.report(offset, "cap.unknown-runtime", format+"是无界运行时 unknown；NIR Schema 6 仅在类型空间与 satisfies 约束中支持 unknown，值位置请使用具体联合类型或泛型参数", name)
		return
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind == frontend.KindTypeParameter {
		// 泛型函数签名里的类型参数在调用点才会变成具体类型；约束和可用操作
		// 由 TypeScript 检查，这里只确认名字属于某个泛型函数。
		if reason := c.valueProblem(resolved, 0); reason != "" {
			c.report(offset, "cap.bad-type", format+"的%s", name, reason)
		}
		return
	}
	for _, k := range allowed {
		if resolved.Kind == k {
			// void 只表示「没有值」，不参与值类型的递归检查。
			if resolved.Kind == frontend.KindVoid {
				return
			}
			if reason := c.valueProblem(resolved, 0); reason != "" {
				c.report(offset, "cap.bad-type", format+"的%s", name, reason)
			}
			return
		}
	}
	c.report(offset, "cap.bad-type", format+"是 %s，本阶段不支持", name, describeType(resolved))
}

func (c *checker) node(n *frontend.Node) {
	if c.err != nil || n == nil {
		return
	}
	switch n.Kind {
	case "TypeAliasDeclaration", "InterfaceDeclaration":
		// 类型声明由 Aliases 单独核对，这里不进入运行值。
		return
	case "ModuleDeclaration":
		switch n.Op {
		case "type-only":
			return
		case "augmentation-value":
			c.report(n.Start, "cap.unsupported-declaration", "非 .d.ts 文件中的 declare module 仅支持类型增强（interface/type），不支持环境值声明")
		case "ambient-value":
			c.report(n.Start, "cap.unsupported-declaration", "非 .d.ts 文件中的 declare namespace 仅支持类型声明，不支持环境值声明")
		default:
			c.report(n.Start, "cap.unsupported-syntax", "模块或命名空间声明不在当前子集内")
		}
		return
	case "ImportDeclaration":
		for i := range n.Children {
			if n.Children[i].Kind == "ImportAttributes" {
				if !isSupportedJsonImportAttributes(&n.Children[i]) || !strings.HasSuffix(strings.ToLower(n.Name), ".json") {
					c.report(n.Children[i].Start, "cap.unsupported-syntax", "导入属性仅支持 .json 模块的 ES2025 with { type: \"json\" }")
					return
				}
			}
		}
		// 命名导入、默认导入、混合导入、命名空间导入与副作用导入均由模块符号表核对。
		return
	case "ExportDeclaration":
		for i := range n.Children {
			if n.Children[i].Kind == "ImportAttributes" {
				if !isSupportedJsonImportAttributes(&n.Children[i]) || !strings.HasSuffix(strings.ToLower(n.Name), ".json") {
					c.report(n.Children[i].Start, "cap.unsupported-syntax", "导出属性仅支持 .json 模块的 ES2025 with { type: \"json\" }")
					return
				}
			}
		}
		// 具名导出、具名再导出、export * from 与 export * as ns from 均由模块符号表核对。
		return
	case "EmptyStatement", "DebuggerStatement":
		return
	case "ExportAssignment":
		if n.Op != "default" {
			c.report(n.Start, "cap.unsupported-syntax", "export = 语法不在本阶段子集内；请使用 ESM 的 export default")
		}
		return
	case "EnumDeclaration":
		if n.Decl == 0 {
			c.report(n.Start, "cap.unsupported-syntax", "局部 enum 缺少声明身份")
		}
		return
	case "Block":
		c.children(n)
	case "Const":
		// 模块级常量本身没问题；它的初始化表达式挂在声明上，已经单独检查过。
		return
	case "ClassDeclaration":
		if n.Decl == 0 {
			c.report(n.Start, "cap.unsupported-syntax", "局部类缺少声明身份")
			return
		}
		if c.inFunction {
			c.classExpression(n)
		}
		return
	case "ThisKeyword":
		if c.currentClass == 0 && !c.inObjectMethod {
			c.report(n.Start, "cap.unsupported-syntax", "this 只能在类成员或对象字面量方法/访问器中使用")
		}
		return
	case "ReturnStatement":
		if len(n.Children) > 1 {
			c.report(n.Start, "cap.unsupported-syntax", "return 有 %d 个值，超出本阶段支持的形状", len(n.Children))
			return
		}
		if len(n.Children) == 1 {
			value := &n.Children[0]
			if value.Kind == "VoidExpression" && c.resultType != nil && c.facts.ResolveType(c.resultType).Kind == frontend.KindVoid {
				c.node(value)
				return
			}
			c.valueNode(value, "返回值")
			if c.resultType != nil {
				if c.inAsync && value.Type != nil && c.facts.ResolveType(value.Type).Kind == frontend.KindPromise {
					// async 函数允许 return 另一个 Promise<T>（降低阶段自动 await 解包）。
				} else {
					c.checkSameShape(value, c.resultType, "返回值")
				}
			}
		}
	case "ExpressionStatement":
		// 结果被丢弃：表达式本身可以是 number，也可以是 void 调用。值不会被
		// 打印，只有副作用保留。
		if len(n.Children) != 1 {
			c.report(n.Start, "cap.unsupported-syntax", "表达式语句有 %d 个子节点", len(n.Children))
			return
		}
		inner := &n.Children[0]
		switch {
		case inner.Kind == "BinaryExpression" && inner.Op == "=":
			c.assignment(inner)
			return
		case inner.Kind == "BinaryExpression" && isSupportedCompoundAssignment(inner.Op):
			c.compoundAssignment(inner)
			return
		case isIncDec(inner):
			c.incDecStatement(inner)
			return
		}
		c.node(inner)
	case "IfStatement":
		if len(n.Children) < 2 || len(n.Children) > 3 {
			c.report(n.Start, "cap.unsupported-syntax", "if 有 %d 个子节点", len(n.Children))
			return
		}
		c.boolOperand(&n.Children[0], "if 的条件")
		for i := 1; i < len(n.Children); i++ {
			c.node(&n.Children[i])
		}
	case "WhileStatement":
		if len(n.Children) != 2 {
			c.report(n.Start, "cap.unsupported-syntax", "while 有 %d 个子节点", len(n.Children))
			return
		}
		c.boolOperand(&n.Children[0], "while 的条件")
		c.loopDepth++
		c.node(&n.Children[1])
		c.loopDepth--
	case "LabeledStatement":
		c.labeledStatement(n)
	case "BreakStatement", "ContinueStatement":
		if len(n.Children) > 1 {
			c.report(n.Start, "cap.unsupported-syntax", "%s 有 %d 个标签子节点", n.Kind, len(n.Children))
			return
		}
		if len(n.Children) == 1 {
			label := &n.Children[0]
			if label.Kind != "Identifier" || label.Name == "" {
				c.report(n.Start, "cap.bad-label", "%s 的标签名缺失", n.Kind)
				return
			}
			info, ok := c.lookupLabel(label.Name)
			if !ok {
				c.report(label.Start, "cap.bad-label", "%s 引用了未知标签 %q", n.Kind, label.Name)
				return
			}
			if n.Kind == "ContinueStatement" && !info.isLoop {
				c.report(label.Start, "cap.bad-label", "continue 的目标标签 %q 不是循环语句", label.Name)
			}
			return
		}
		if n.Kind == "BreakStatement" {
			if c.loopDepth == 0 && c.switchDepth == 0 {
				c.report(n.Start, "cap.loop-target", "%s 不在循环或 switch 里", n.Kind)
			}
			return
		}
		if c.loopDepth == 0 {
			c.report(n.Start, "cap.loop-target", "%s 不在循环里", n.Kind)
		}
	case "VariableStatement":
		if n.Op == "using" || n.Op == "await-using" {
			c.report(n.Start, "cap.unsupported-syntax", "模块级 %s 不在本阶段子集内，请在函数或块级作用域中使用", n.Op)
			return
		}
		if n.Decl != 0 {
			if decl, ok := c.facts.Declaration(n.Decl); ok {
				// 模块级 let/var 已经在 declaration 里报过一次，这里只跳过
				// 模块体节点，避免同一个声明产生两条诊断。
				if decl.Kind == frontend.DeclModuleLet || decl.Kind == frontend.DeclVar {
					return
				}
			}
		}
		list := variableList(n)
		if list == nil {
			c.report(n.Start, "cap.unsupported-syntax", "局部变量语句缺少声明列表")
			return
		}
		if list.Op == "using" || list.Op == "await-using" {
			c.usingStatement(n, list)
			return
		}
		if len(list.Children) == 0 {
			c.report(n.Start, "cap.unsupported-syntax", "局部变量声明列表为空")
			return
		}
		c.node(list)
	case "VariableDeclarationList":
		c.children(n)
	case "VariableDeclaration":
		if len(n.Children) == 2 && (n.Children[0].Kind == "ObjectBindingPattern" || n.Children[0].Kind == "ArrayBindingPattern") {
			c.destructuringDecl(n)
			return
		}
		if n.Decl == 0 {
			c.report(n.Start, "cap.unsupported-syntax", "局部 var 不在本阶段子集内；局部值只支持 const 与 let")
			return
		}
		decl, ok := c.facts.Declaration(n.Decl)
		if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
			c.report(n.Start, "cap.unknown-name", "局部变量没有对应的声明")
			return
		}
		if decl.Type == nil {
			c.report(n.Start, "cap.bad-type", "局部值 %q 缺少类型摘要", decl.Name)
			return
		}
		if len(n.Children) == 0 {
			if decl.Kind != frontend.DeclLet {
				c.report(n.Start, "cap.unsupported-syntax", "局部值 %q 必须有初始值", decl.Name)
				return
			}
			if reason := c.valueProblem(decl.Type, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "未初始化局部值 %q 的%s", decl.Name, reason)
			}
			return
		}
		if len(n.Children) != 1 {
			c.report(n.Start, "cap.unsupported-syntax", "局部值 %q 必须有且只有一个初始值", decl.Name)
			return
		}
		if n.Children[0].Kind != "ObjectLiteralExpression" && n.Children[0].Kind != "ArrayLiteralExpression" {
			// 字面量的目标形状由 typedValue 统一检查，避免重复报告。
			c.checkSameShape(&n.Children[0], decl.Type, "局部值 "+decl.Name)
		}
		c.typedValue(&n.Children[0], decl.Type, "局部值 "+decl.Name)
	case "PostfixUnaryExpression":
		c.report(n.Start, "cap.inc-dec", "自增自减 %q 只能作为独立语句或 for 更新，不能出现在表达式里", n.Op)
	case "ConditionalExpression":
		if len(n.Children) != 3 {
			c.report(n.Start, "cap.bad-arity", "三元式有 %d 个子节点", len(n.Children))
			return
		}
		c.boolOperand(&n.Children[0], "三元式的条件")
		thenNode, elseNode := &n.Children[1], &n.Children[2]
		if thenNode.Type == nil || elseNode.Type == nil {
			c.report(n.Start, "cap.bad-type", "三元式的分支缺少类型摘要")
			return
		}
		thenType := c.facts.ResolveType(thenNode.Type)
		elseType := c.facts.ResolveType(elseNode.Type)
		resultType := thenType
		if !c.facts.SameType(thenType, elseType) {
			if n.Type != nil {
				res := c.facts.ResolveType(n.Type)
				if (res.Kind == frontend.KindUnion || res.Kind == frontend.KindObject || res.Kind == frontend.KindError) && c.assignableTo(thenType, res) && c.assignableTo(elseType, res) {
					resultType = res
				} else {
					c.report(n.Start, "cap.bad-type", "三元式两条分支类型不同：%s 与 %s", describeType(thenType), describeType(elseType))
					return
				}
			} else {
				c.report(n.Start, "cap.bad-type", "三元式两条分支类型不同：%s 与 %s", describeType(thenType), describeType(elseType))
				return
			}
		}
		if reason := c.valueProblem(resultType, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "三元式结果的%s", reason)
			return
		}
		for i := range n.Children {
			c.node(&n.Children[i])
		}
	case "BinaryExpression":
		if n.Op == "=" || isSupportedCompoundAssignment(n.Op) {
			c.report(n.Start, "cap.assignment-value", "赋值只能作为独立语句或 for 更新，不能出现在表达式里")
			return
		}
		if isCompoundAssignment(n.Op) {
			c.report(n.Start, "cap.compound-assignment", "复合赋值 %q 不在本阶段子集内；只支持 +=、-=、*=、/=", n.Op)
			return
		}
		if len(n.Children) != 2 {
			c.report(n.Start, "cap.unsupported-syntax", "二元运算有 %d 个操作数", len(n.Children))
			return
		}
		if n.Op == "??" {
			c.nullishCoalesce(n)
			return
		}
		if n.Op == "instanceof" {
			c.instanceofExpr(n)
			return
		}
		if n.Op == "in" {
			c.inExpr(n)
			return
		}
		switch {
		case n.Op == "+" && (isStringOperand(&n.Children[0]) || isStringOperand(&n.Children[1])):
			// string + string 是拼接；其余组合（"a" + 1）在 TypeScript 里合法
			// 但会触发隐式转换，本阶段明确拒绝，不生成 toString 调用。
			if !isStringOperand(&n.Children[0]) || !isStringOperand(&n.Children[1]) {
				c.report(n.Start, "cap.bad-type", "运算符 \"+\" 只支持两个 number 或两个 string，实际为 %s 与 %s", describeType(n.Children[0].Type), describeType(n.Children[1].Type))
				return
			}
			c.node(&n.Children[0])
			c.node(&n.Children[1])
		case isArithmetic(n.Op):
			for i := range n.Children {
				c.numberOperand(&n.Children[i], "运算符 "+n.Op+" 的操作数")
			}
		case nir.IsOrderingOperator(n.Op):
			for i := range n.Children {
				c.numberOperand(&n.Children[i], "比较 "+n.Op+" 的操作数")
			}
		case nir.IsEqualityOperator(n.Op):
			left, right := &n.Children[0], &n.Children[1]
			if left.Kind == "TypeOfExpression" {
				c.typeofCompare(n, left, right)
				return
			}
			if right.Kind == "TypeOfExpression" {
				c.typeofCompare(n, right, left)
				return
			}
			if _, ok := nullishKind(left); ok {
				c.nullCompare(n, left, right)
				return
			}
			if _, ok := nullishKind(right); ok {
				c.nullCompare(n, left, right)
				return
			}
			if left.Type == nil || right.Type == nil {
				c.report(n.Start, "cap.bad-type", "严格相等 %q 需要两侧同类型", n.Op)
				return
			}
			leftType := c.facts.ResolveType(left.Type)
			rightType := c.facts.ResolveType(right.Type)
			if leftType.Kind == frontend.KindUnion && isValueKind(rightType.Kind) && c.unionContainsKind(leftType, rightType.Kind) {
				c.node(left)
				c.node(right)
				return
			}
			if rightType.Kind == frontend.KindUnion && isValueKind(leftType.Kind) && c.unionContainsKind(rightType, leftType.Kind) {
				c.node(left)
				c.node(right)
				return
			}
			if !c.facts.SameType(leftType, rightType) && !c.isTypeSubclassOf(leftType, rightType) && !c.isTypeSubclassOf(rightType, leftType) {
				c.report(n.Start, "cap.bad-type", "严格相等 %q 需要两侧同类型，实际为 %s 与 %s", n.Op, describeType(leftType), describeType(rightType))
				return
			}
			if !isValueKind(leftType.Kind) && leftType.Kind != frontend.KindObject && leftType.Kind != frontend.KindList && leftType.Kind != frontend.KindMap && leftType.Kind != frontend.KindSet && leftType.Kind != frontend.KindStringBuilder && leftType.Kind != frontend.KindBytes && leftType.Kind != frontend.KindError && leftType.Kind != frontend.KindPromise && leftType.Kind != frontend.KindConstructor {
				c.report(n.Start, "cap.bad-type", "严格相等 %q 只支持标量、对象引用或集合引用；数组和元组尚未实现身份比较，实际为 %s", n.Op, describeType(leftType))
				return
			}
			if leftType.Kind == frontend.KindObject {
				if reason := c.objectProblem(leftType, 0); reason != "" {
					c.report(n.Start, "cap.bad-type", "对象比较的%s", reason)
					return
				}
			}
			if leftType.Kind == frontend.KindList {
				if reason := c.listProblem(leftType, 0); reason != "" {
					c.report(n.Start, "cap.bad-type", "列表比较的%s", reason)
					return
				}
			}
			if leftType.Kind == frontend.KindMap {
				if reason := c.mapProblem(leftType, 0); reason != "" {
					c.report(n.Start, "cap.bad-type", "映射比较的%s", reason)
					return
				}
			}
			if leftType.Kind == frontend.KindSet {
				if reason := c.setProblem(leftType, 0); reason != "" {
					c.report(n.Start, "cap.bad-type", "集合比较的%s", reason)
					return
				}
			}
			c.node(left)
			c.node(right)
		case n.Op == "&&" || n.Op == "||":
			for i := range n.Children {
				c.boolOperand(&n.Children[i], "运算符 "+n.Op+" 的操作数")
			}
		case n.Op == "==" || n.Op == "!=":
			c.report(n.Start, "cap.bad-operator", "宽松相等 %q 不在本阶段子集内，请使用 ===", n.Op)
		default:
			c.report(n.Start, "cap.bad-operator", "运算符 %q 不在本阶段支持的 + - * / 与比较之内", n.Op)
		}
	case "PrefixUnaryExpression":
		if n.Op == "++" || n.Op == "--" {
			c.report(n.Start, "cap.inc-dec", "自增自减 %q 只能作为独立语句或 for 更新，不能出现在表达式里", n.Op)
			return
		}
		if n.Op == "!" {
			if len(n.Children) != 1 {
				c.report(n.Start, "cap.unsupported-syntax", "一元运算有 %d 个操作数", len(n.Children))
				return
			}
			c.boolOperand(&n.Children[0], "! 的操作数")
			return
		}
		if n.Op != "-" && n.Op != "+" && n.Op != "~" {
			c.report(n.Start, "cap.bad-operator", "一元运算符 %q 不在本阶段支持的范围之内", n.Op)
			return
		}
		if len(n.Children) != 1 {
			c.report(n.Start, "cap.unsupported-syntax", "一元运算有 %d 个操作数", len(n.Children))
			return
		}
		operand := &n.Children[0]
		if (n.Op == "-" || n.Op == "+") && operand.Kind == "NumericLiteral" && operand.Bits != "" {
			return
		}
		c.numberOperand(operand, "一元 "+n.Op+" 的操作数")
	case "Identifier":
		c.identifier(n)
	case "NumericLiteral", "TrueKeyword", "FalseKeyword":
		return
	case "VoidExpression":
		if len(n.Children) != 1 {
			c.report(n.Start, "cap.unsupported-syntax", "void 表达式有 %d 个操作数", len(n.Children))
			return
		}
		c.node(&n.Children[0])
	case "CallExpression", "TaggedTemplateExpression":
		c.call(n)
	case "PropertyAccessExpression":
		if len(n.Children) == 1 && n.Children[0].Kind == "MetaProperty" &&
			(n.Children[0].Name == "import.meta" || n.Children[0].Op == "import.meta") {
			if n.Op == "?." {
				c.report(n.Start, "cap.unsupported-syntax", "import.meta 不支持可选链访问")
				return
			}
			switch n.Name {
			case "url", "filename", "dirname":
				return
			default:
				c.report(n.Start, "cap.unsupported-syntax", "import.meta.%s 不在当前子集内；仅支持 url、filename、dirname", n.Name)
				return
			}
		}
		if n.Op == "?." {
			c.optionalAccess(n)
			return
		}
		if c.enumMemberRead(n) {
			return
		}
		if c.namespaceField(n) {
			return
		}
		if c.classPropertyRead(n) {
			return
		}
		base := baseNode(n)
		if n.Name == "source" && base != nil && base.Type != nil && frontend.IsRegExpObjectType(c.facts.ResolveType(base.Type)) {
			c.valueNode(base, "RegExp.source 的接收者")
			return
		}
		if n.Name == "length" && base != nil && base.Type != nil {
			switch c.facts.ResolveType(base.Type).Kind {
			case frontend.KindString:
				c.stringLength(n)
				return
			case frontend.KindArray:
				c.arrayLength(n)
				return
			}
		}
		c.objectField(n)
	case "AsExpression", "TypeAssertionExpression", "NonNullExpression":
		c.report(n.Start, "cap.type-escape", "类型断言 %s 绕过了类型检查，本阶段不支持", n.Kind)
	case "SatisfiesExpression":
		if len(n.Children) != 1 {
			c.report(n.Start, "cap.unsupported-syntax", "satisfies 表达式有 %d 个子节点", len(n.Children))
			return
		}
		if n.TargetType != nil && typeContainsAny(n.TargetType, 0) {
			c.report(n.Start, "cap.any", "satisfies 目标类型包含 any；请改用 unknown 或具体类型")
			return
		}
		c.valueNode(&n.Children[0], "satisfies 表达式")
	case "ObjectLiteralExpression":
		c.objectLiteral(n)
	case "ArrayLiteralExpression":
		c.arrayLiteral(n)
	case "ElementAccessExpression":
		if n.Op == "?." {
			c.optionalIndex(n)
			return
		}
		c.indexAccess(n)
	case "NullKeyword", "UndefinedKeyword":
		// 空值本身只有类型；它只能出现在联合赋值、返回和空值比较里。
		return
	case "StringLiteral", "NoSubstitutionTemplateLiteral":
		return
	case "RegularExpressionLiteral":
		if _, _, errCode, errMsg := frontend.ParseRegexLiteral(n.Name); errCode != "" {
			c.report(n.Start, errCode, "%s", errMsg)
		}
		return
	case "TemplateExpression":
		c.templateExpression(n)
	case "TypeOfExpression":
		c.typeofExpr(n)
	case "ForStatement":
		c.forStatement(n)
	case "ForOfStatement":
		c.forOfStatement(n)
	case "DoStatement":
		c.doStatement(n)
	case "SwitchStatement":
		c.switchStatement(n)
	case "TryStatement":
		c.tryStatement(n)
	case "ThrowStatement":
		c.throwStatement(n)
	case "AwaitExpression":
		c.awaitExpression(n)
	case "YieldExpression":
		c.yieldExpression(n)
	case "ForInStatement":
		c.forInStatement(n)
	case "NewExpression":
		c.newExpression(n)
	case "ArrowFunction", "FunctionExpression":
		c.anonymousFunction(n)
	case "ClassExpression":
		c.classExpression(n)
	case "MetaProperty":
		if n.Name == "new.target" || n.Op == "new.target" {
			if !c.inConstructor && !c.inFunction {
				c.report(n.Start, "cap.unsupported-syntax", "new.target 只能在类构造器或函数体内使用")
			}
			return
		}
		if n.Name == "import.meta" || n.Op == "import.meta" {
			c.report(n.Start, "cap.unsupported-syntax", "import.meta 仅支持读取 url、filename、dirname 属性，不能作为运行时对象使用")
			return
		}
		c.report(n.Start, "cap.unsupported-syntax", "元属性 %s 不在当前子集内", n.Name)
	case "FunctionDeclaration":
		if !c.inFunction || n.Decl == 0 || n.Name == "" {
			c.report(n.Start, "cap.unsupported-syntax", "函数声明不在本阶段子集内；只支持顶层或块内具名函数声明")
			return
		}
		c.anonymousFunction(n)
	default:
		c.report(n.Start, "cap.unsupported-syntax", "语法 %s 不在本阶段子集内", n.Kind)
	}
}

// valueNode 检查一个处在「需要值」位置的表达式。void 调用只能单独成句或作为
// 丢弃结果的对象；出现在这里说明有人想用它的值，必须拒绝。
func (c *checker) valueNode(n *frontend.Node, what string) {
	if n == nil {
		return
	}
	if n.Type != nil && n.Type.Kind == frontend.KindVoid {
		c.report(n.Start, "cap.void-value", "%s需要一个值，但这里是 void 调用", what)
		return
	}
	c.node(n)
}

// boolOperand 要求一个表达式是 boolean。TypeScript 允许对任意值取反（!5 是
// false），但本阶段只把 boolean 的取反映射到原生指令，其余类型先拒绝。
func (c *checker) boolOperand(n *frontend.Node, what string) {
	c.typedOperand(n, frontend.KindBoolean, what)
}

// numberOperand 要求一个表达式是 number。算术与有序比较都靠它把「类型摘要
// 对不上」的伪造事实挡在降低之前。
func (c *checker) numberOperand(n *frontend.Node, what string) {
	c.typedOperand(n, frontend.KindNumber, what)
}

func (c *checker) typedOperand(n *frontend.Node, want frontend.Kind, what string) {
	if n == nil {
		return
	}
	if n.Type != nil && n.Type.Kind == frontend.KindVoid {
		c.report(n.Start, "cap.void-value", "%s需要一个值，但这里是 void 调用", what)
		return
	}
	if n.Type == nil || n.Type.Kind != want {
		c.report(n.Start, "cap.bad-type", "%s是 %s，需要 %s", what, describeType(n.Type), want)
		return
	}
	c.node(n)
}

// typedValue 检查一个值位置是否可以赋给目标类型。它比 typedOperand 多认识
// 联合成员到联合的赋值；对象、数组和元组的形状仍由 checkSameShape 负责。
func (c *checker) typedValue(n *frontend.Node, want *frontend.Type, what string) {
	if n == nil || want == nil {
		return
	}
	if n.Type != nil && n.Type.Kind == frontend.KindVoid {
		c.report(n.Start, "cap.void-value", "%s需要一个值，但这里是 void 调用", what)
		return
	}
	// 字面量的自身形状只包含写出来的字段；目标对象带可选属性时，省略字段
	// 是合法的，不能按「相同形状」拒绝。按目标形状检查后，字面量仍按自己的
	// 类型做普通检查。
	inner := unwrapSatisfies(n)
	if inner.Kind == "ObjectLiteralExpression" || inner.Kind == "ArrayLiteralExpression" {
		c.checkSameShape(inner, want, what)
		c.node(n)
		return
	}
	if n.Type == nil || !c.assignableTo(n.Type, want) {
		c.report(n.Start, "cap.bad-type", "%s是 %s，需要 %s", what, describeType(n.Type), describeType(want))
		return
	}
	c.node(n)
}

// assignableTo 判断当前子集是否允许把 got 放进 want。它只处理同一形状和
// 「成员 -> 可空联合」两种情况；其他兼容规则留给 TypeScript。
func (c *checker) assignableTo(got, want *frontend.Type) bool {
	return c.assignableToSubst(got, want, nil)
}

func (c *checker) assignableToSubst(got, want *frontend.Type, subst map[string]frontend.Type) bool {
	if got == nil || want == nil {
		return false
	}
	if c.facts.SameTypeSubst(got, nil, want, subst) {
		return true
	}
	g := c.facts.ResolveType(got)
	w := c.facts.ResolveType(want)
	if g.Kind == frontend.KindPromise && w.Kind == frontend.KindPromise && g.Element != nil && c.facts.ResolveType(g.Element).Kind == frontend.KindNever {
		return true
	}
	if c.isTypeSubclassOf(g, w) {
		return true
	}
	if w.Kind != frontend.KindUnion {
		return false
	}
	if g.Kind == frontend.KindUnion {
		// 子联合向超联合拓宽：要求子联合的每个成员都能落入目标联合的某个成员。
		for i := range g.Members {
			if !c.assignableToSubst(&g.Members[i], w, subst) {
				return false
			}
		}
		return len(g.Members) > 0
	}
	for i := range w.Members {
		m := c.facts.ResolveType(&w.Members[i])
		if (g.Kind == frontend.KindNull || g.Kind == frontend.KindUndefined) && g.Kind == m.Kind {
			return true
		}
		if c.facts.SameTypeSubst(got, nil, &w.Members[i], subst) || c.isTypeSubclassOf(g, m) {
			return true
		}
	}
	return false
}

// nullableUnion 识别本阶段支持的两成员联合：一个可执行成员加 null 或
// undefined。成员顺序不敏感。
func nullableUnion(t *frontend.Type) (*frontend.Type, frontend.Kind, bool) {
	if t == nil || t.Kind != frontend.KindUnion || len(t.Members) != 2 {
		return nil, "", false
	}
	var payload *frontend.Type
	var nullish frontend.Kind
	for i := range t.Members {
		member := &t.Members[i]
		switch member.Kind {
		case frontend.KindNull, frontend.KindUndefined:
			if nullish != "" {
				return nil, "", false
			}
			nullish = member.Kind
		default:
			if payload != nil {
				return nil, "", false
			}
			payload = member
		}
	}
	if payload == nil || nullish == "" {
		return nil, "", false
	}
	return payload, nullish, true
}

// storageType 返回标识符或对象属性的存储类型。引用位置的类型可能已被前端缩窄；
// 需要判断运行时标签的检查必须看存储类型。
func (c *checker) storageType(n *frontend.Node) *frontend.Type {
	if n == nil {
		return nil
	}
	if n.Kind == "Identifier" && n.Target != 0 {
		decl, ok := c.facts.Declaration(n.Target)
		if !ok || decl.Type == nil {
			return nil
		}
		return c.facts.ResolveType(decl.Type)
	}
	if n.Kind == "PropertyAccessExpression" && n.Op != "?." && n.Name != "" && len(n.Children) == 1 {
		base := &n.Children[0]
		if base.Type == nil {
			return nil
		}
		baseType := c.facts.ResolveType(base.Type)
		if baseType.Kind != frontend.KindObject {
			return nil
		}
		if prop := propertyNamed(baseType, n.Name); prop != nil {
			return c.facts.ResolveType(&prop.Type)
		}
	}
	return nil
}

// nullishKind 报告节点是不是 null / undefined 值。
func nullishKind(n *frontend.Node) (frontend.Kind, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind {
	case "NullKeyword":
		return frontend.KindNull, true
	case "UndefinedKeyword":
		return frontend.KindUndefined, true
	}
	if n.Type != nil {
		switch n.Type.Kind {
		case frontend.KindNull, frontend.KindUndefined:
			return n.Type.Kind, true
		}
	}
	return "", false
}

// nullCompare 检查联合值与 null / undefined 的严格相等。两侧都是空值时由
// TypeScript 自行判定；一侧是联合时，联合必须恰好包含对应的空值成员。
func (c *checker) nullCompare(n, left, right *frontend.Node) {
	leftKind, leftNull := nullishKind(left)
	rightKind, rightNull := nullishKind(right)
	if leftNull && rightNull {
		c.node(left)
		c.node(right)
		return
	}
	unionNode := left
	kind := rightKind
	if rightNull {
		unionNode, kind = left, rightKind
	} else if leftNull {
		unionNode, kind = right, leftKind
	}
	if unionNode == nil || unionNode.Type == nil {
		c.report(n.Start, "cap.bad-type", "空值比较缺少联合值类型")
		return
	}
	unionType := c.facts.ResolveType(unionNode.Type)
	if unionType.Kind != frontend.KindUnion {
		// 已经缩窄成非联合类型时，比较结果是常量；TypeScript 已经允许。
		c.node(unionNode)
		return
	}
	if !c.unionContainsKind(unionType, kind) {
		c.report(n.Start, "cap.bad-type", "联合类型 %s 不包含 %s", describeType(unionType), kind)
		return
	}
	c.node(unionNode)
}

// nullishCoalesce 检查 value ?? fallback。左侧必须是可空联合，或已经缩窄成
// 非空具体类型；右侧必须能放进左侧的可执行成员。结果类型就是该成员，因此
// 右侧不能是 void、函数值或多成员联合这类当前无法存储的值。
func (c *checker) nullishCoalesce(n *frontend.Node) {
	left, right := &n.Children[0], &n.Children[1]
	if left.Type == nil {
		c.report(n.Start, "cap.bad-type", "?? 的左侧缺少类型摘要")
		return
	}
	payload := c.facts.ResolveType(left.Type)
	// 标识符的存储类型可能比当前缩窄类型宽：`const b: number | null = null`
	// 在引用处是 null，但存储仍是联合。降低按存储标签生成 select，能力检查
	// 也必须按存储类型判断，否则多成员联合会溜到降低阶段才报内部故障。
	if storage := c.storageType(left); storage != nil {
		payload = storage
	}
	if payload.Kind == frontend.KindUnion {
		member, _, ok := nullableUnion(payload)
		if !ok {
			c.report(n.Start, "cap.bad-type", "?? 的左侧需要 T | null 或 T | undefined，实际为 %s", describeType(payload))
			return
		}
		payload = c.facts.ResolveType(member)
	} else if _, nullish := nullishKind(left); nullish {
		// 裸 null / undefined 或没有联合存储的空值：结果恒为右侧，直接拒绝，
		// 不把「一定为空」和「可能为空」混成同一条降低路径。
		c.report(n.Start, "cap.bad-type", "?? 的左侧已经是 %s，请直接使用右侧值", describeType(payload))
		return
	}
	if right.Type == nil || !c.assignableTo(right.Type, payload) {
		c.report(right.Start, "cap.bad-type", "?? 的右操作数是 %s，需要 %s", describeType(right.Type), describeType(payload))
		return
	}
	if n.Type != nil && !c.facts.SameType(c.facts.ResolveType(n.Type), payload) {
		c.report(n.Start, "cap.bad-type", "?? 的结果类型是 %s，期望 %s", describeType(n.Type), describeType(payload))
		return
	}
	c.valueNode(left, "?? 的左操作数")
	c.valueNode(right, "?? 的右操作数")
}

// describeType 把类型摘要转成诊断里的短描述。nil 不实现 String 的判空由这里
// 兜住，避免格式化和诊断本身因为缺字段而崩溃。
func describeType(t *frontend.Type) string {
	if t == nil {
		return "缺少类型"
	}
	return t.String()
}

func (c *checker) children(n *frontend.Node) {
	for i := range n.Children {
		c.node(&n.Children[i])
	}
}

// assignment 检查一条独立的 `target = value;`。目标可以是可变的局部 let、
// 静态对象字段或同质数组元素。
func (c *checker) assignment(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.bad-arity", "赋值有 %d 个子节点", len(n.Children))
		return
	}
	target, rhs := &n.Children[0], &n.Children[1]
	targetType, ok := c.assignTarget(target)
	if !ok {
		return
	}
	c.typedValue(rhs, targetType, "赋值右侧")
}

// assignTarget 检查赋值、复合赋值和自增自减的左值目标：接受局部可变 let、
// 静态对象属性（非 ?.）或同质数组元素（非 ?.），返回目标存储类型。
func (c *checker) assignTarget(target *frontend.Node) (*frontend.Type, bool) {
	if target == nil {
		c.report(0, "cap.assign-target", "赋值目标缺失")
		return nil, false
	}
	switch target.Kind {
	case "Identifier":
		decl, ok := c.mutableTarget(target)
		if !ok {
			return nil, false
		}
		return decl.Type, true
	case "PropertyAccessExpression":
		if t, ok, handled := c.classStaticFieldWriteTarget(target); handled {
			return t, ok
		}
		if target.Op == "?." {
			c.report(target.Start, "cap.assign-target", "可选链属性不能作为赋值目标")
			return nil, false
		}
		if target.Name == "" || len(target.Children) != 1 {
			c.report(target.Start, "cap.unsupported-syntax", "属性写入 %q 缺少对象或名字", target.Name)
			return nil, false
		}
		base := &target.Children[0]
		if base.Type == nil {
			c.report(base.Start, "cap.bad-type", "属性写入的对象缺少类型摘要")
			return nil, false
		}
		baseType := c.facts.ResolveType(base.Type)
		if baseType.Kind != frontend.KindObject {
			c.report(target.Start, "cap.assign-target", "赋值目标只支持局部 let、对象字段或数组元素；不支持写入 %s 的属性 %q", describeType(baseType), target.Name)
			return nil, false
		}
		if reason := c.objectProblem(baseType, 0); reason != "" {
			c.report(base.Start, "cap.bad-type", "属性写入对象的%s", reason)
			return nil, false
		}
		prop := propertyNamed(baseType, target.Name)
		if prop == nil {
			if s := c.findInstanceAccessorByType(baseType, target.Name, "set"); s != nil {
				c.valueNode(base, "属性写入的对象")
				if len(s.Parameters) > 0 {
					if p, ok := c.facts.Declaration(s.Parameters[0]); ok && p.Type != nil {
						return p.Type, true
					}
				}
				if target.Type != nil {
					return target.Type, true
				}
			}
			c.report(target.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(baseType), target.Name)
			return nil, false
		}
		if c.findInstanceAccessorByType(baseType, target.Name, "get") != nil &&
			c.findInstanceAccessorByType(baseType, target.Name, "set") == nil {
			c.report(target.Start, "cap.assign-immutable", "只读访问器 %q 没有 setter，不能被写入", target.Name)
			return nil, false
		}
		c.valueNode(base, "属性写入的对象")
		return &prop.Type, true
	case "ElementAccessExpression":
		if target.Op == "?." {
			c.report(target.Start, "cap.assign-target", "可选链索引不能作为赋值目标")
			return nil, false
		}
		if len(target.Children) != 2 {
			c.report(target.Start, "cap.unsupported-syntax", "索引写入缺少对象或下标")
			return nil, false
		}
		base, index := &target.Children[0], &target.Children[1]
		if base.Type == nil {
			c.report(base.Start, "cap.bad-type", "索引写入的对象缺少类型摘要")
			return nil, false
		}
		baseType := c.facts.ResolveType(base.Type)
		if baseType.Kind != frontend.KindArray {
			c.report(target.Start, "cap.assign-target", "赋值目标只支持局部 let、对象字段或数组元素；不支持写入 %s 的索引", describeType(baseType))
			return nil, false
		}
		if reason := c.arrayProblem(baseType, 0); reason != "" {
			c.report(base.Start, "cap.bad-type", "数组写入对象的%s", reason)
			return nil, false
		}
		c.valueNode(base, "数组写入的对象")
		c.numberOperand(index, "数组写入下标")
		return baseType.Element, true
	default:
		c.report(target.Start, "cap.assign-target", "赋值目标必须是局部 let、对象字段或数组元素")
		return nil, false
	}
}

// mutableTarget 检查标识符左值目标：必须是直接标识符，且指向本文件里可变的局部 let。
func (c *checker) mutableTarget(target *frontend.Node) (*frontend.Declaration, bool) {
	if target == nil || target.Kind != "Identifier" {
		offset := 0
		if target != nil {
			offset = target.Start
		}
		c.report(offset, "cap.assign-target", "赋值目标必须是直接名字")
		return nil, false
	}
	decl, ok := c.facts.Declaration(target.Target)
	if !ok || target.Target == 0 {
		c.report(target.Start, "cap.unknown-name", "赋值目标 %q 不是本文件里的声明", target.Name)
		return nil, false
	}
	if decl.Kind != frontend.DeclLet {
		c.report(target.Start, "cap.assign-immutable", "赋值目标 %q 是%s，不是可变的 let", target.Name, decl.Kind)
		return nil, false
	}
	if decl.Type == nil {
		c.report(target.Start, "cap.bad-type", "赋值目标 %q 缺少类型摘要", target.Name)
		return nil, false
	}
	return decl, true
}

// compoundAssignment 检查独立语句或 for 更新里的 `+=`、`-=`、`*=`、`/=`。
// `+=` 支持两个 number 或两个 string；其余三个运算符只支持 number。
func (c *checker) compoundAssignment(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.bad-arity", "复合赋值 %q 有 %d 个子节点", n.Op, len(n.Children))
		return
	}
	target, rhs := &n.Children[0], &n.Children[1]
	rawType, ok := c.assignTarget(target)
	if !ok {
		return
	}
	targetType := c.facts.ResolveType(rawType)
	if n.Op == "||=" || n.Op == "&&=" {
		if targetType.Kind != frontend.KindBoolean {
			c.report(target.Start, "cap.bad-type", "复合赋值 %q 只支持 boolean 目标，实际为 %s", n.Op, describeType(targetType))
			return
		}
		c.boolOperand(rhs, "复合赋值 "+n.Op+" 的右侧")
		return
	}
	if n.Op == "??=" {
		if targetType.Kind == frontend.KindNull || targetType.Kind == frontend.KindUndefined {
			c.report(target.Start, "cap.bad-type", "复合赋值 \"??=\" 的目标不能是纯 %s", describeType(targetType))
			return
		}
		c.typedValue(rhs, rawType, "复合赋值 ??= 的右侧")
		return
	}
	if n.Op == "+=" {
		if targetType.Kind != frontend.KindNumber && targetType.Kind != frontend.KindString {
			c.report(target.Start, "cap.bad-type", "复合赋值 \"+=\" 只支持 number 或 string 目标，实际为 %s", describeType(targetType))
			return
		}
		if rhs.Type != nil && rhs.Type.Kind == frontend.KindVoid {
			c.report(rhs.Start, "cap.void-value", "复合赋值 \"+=\" 的右侧需要一个值，但这里是 void 调用")
			return
		}
		if rhs.Type == nil || c.facts.ResolveType(rhs.Type).Kind != targetType.Kind {
			c.report(rhs.Start, "cap.bad-type", "复合赋值 \"+=\" 需要右侧是 %s，实际为 %s", describeType(targetType), describeType(rhs.Type))
			return
		}
		c.node(rhs)
		return
	}
	if targetType.Kind != frontend.KindNumber {
		c.report(target.Start, "cap.bad-type", "复合赋值 %q 只支持 number 目标，实际为 %s", n.Op, describeType(targetType))
		return
	}
	c.numberOperand(rhs, "复合赋值 "+n.Op+" 的右侧")
}

// incDecStatement 检查独立语句或 for 更新里的 `x++`、`++x`、`x--`、`--x`。
// 目标必须是 number 类型的局部 let、对象字段或数组元素。
func (c *checker) incDecStatement(n *frontend.Node) {
	if len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "自增自减 %q 有 %d 个操作数", n.Op, len(n.Children))
		return
	}
	target := &n.Children[0]
	rawType, ok := c.assignTarget(target)
	if !ok {
		return
	}
	targetType := c.facts.ResolveType(rawType)
	if targetType.Kind != frontend.KindNumber {
		c.report(target.Start, "cap.bad-type", "自增自减 %q 只支持 number 目标，实际为 %s", n.Op, describeType(targetType))
	}
}

// labeledStatement 检查 `label: 语句`。支持循环、switch、语句块与 if 标签；
// 其中仅循环标签允许作为 continue 的目标。
func (c *checker) labeledStatement(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "标签语句有 %d 个子节点；需要标签名和一条语句", len(n.Children))
		return
	}
	label := &n.Children[0]
	if label.Kind != "Identifier" || label.Name == "" {
		c.report(n.Start, "cap.bad-label", "标签语句缺少标签名")
		return
	}
	inner := &n.Children[1]
	switch inner.Kind {
	case "LabeledStatement", "WhileStatement", "DoStatement", "ForStatement", "ForOfStatement", "ForInStatement", "SwitchStatement", "Block", "IfStatement":
	default:
		c.report(n.Start, "cap.unsupported-syntax", "标签 %q 只能用于循环、switch、语句块或 if 语句", label.Name)
		return
	}
	target := inner
	for target.Kind == "LabeledStatement" && len(target.Children) == 2 {
		target = &target.Children[1]
	}
	isLoop := false
	switch target.Kind {
	case "WhileStatement", "DoStatement", "ForStatement", "ForOfStatement", "ForInStatement":
		isLoop = true
	}
	c.labels = append(c.labels, labelInfo{name: label.Name, isLoop: isLoop})
	c.node(inner)
	c.labels = c.labels[:len(c.labels)-1]
}

// lookupLabel 在当前标签栈里由内向外查找标签及其是否为循环标签。
func (c *checker) lookupLabel(name string) (labelInfo, bool) {
	for i := len(c.labels) - 1; i >= 0; i-- {
		if c.labels[i].name == name {
			return c.labels[i], true
		}
	}
	return labelInfo{}, false
}

// doStatement 检查 do { body } while (cond)。循环体至少执行一次；条件必须是
// boolean，循环体按普通语句检查，break / continue 由 loopDepth 约束。
func (c *checker) doStatement(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "do...while 有 %d 个子节点；需要循环体和条件", len(n.Children))
		return
	}
	body, cond := &n.Children[0], &n.Children[1]
	c.boolOperand(cond, "do...while 的条件")
	c.loopDepth++
	c.node(body)
	c.loopDepth--
}

// forStatement 检查经典 for (init?; cond?; update?) body。
// 支持省略任意 init/cond/update（含 for (;;)）、多 let 初始化声明、表达式初始化以及逗号分隔更新。
func (c *checker) forStatement(n *frontend.Node) {
	init, cond, update, body, ok := frontend.ParseForParts(n)
	if !ok {
		c.report(n.Start, "cap.unsupported-syntax", "for 有 %d 个子节点，结构非法", len(n.Children))
		return
	}
	if init != nil {
		if init.Kind == "VariableDeclarationList" {
			if len(init.Children) == 0 {
				c.report(init.Start, "cap.unsupported-syntax", "for 的初始化声明列表为空")
				return
			}
			for i := range init.Children {
				declNode := &init.Children[i]
				if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
					c.report(declNode.Start, "cap.unsupported-syntax", "for 的初始化缺少局部声明")
					return
				}
				decl, ok := c.facts.Declaration(declNode.Decl)
				if !ok || decl.Kind != frontend.DeclLet {
					c.report(declNode.Start, "cap.unsupported-syntax", "for 的循环变量必须是可变的 let")
					return
				}
			}
			c.node(init)
		} else {
			c.forUpdateExpr(init, "for 的初始化表达式")
		}
	}
	if cond != nil {
		c.boolOperand(cond, "for 的条件")
	}
	if update != nil {
		c.forUpdateExpr(update, "for 的更新表达式")
	}
	c.loopDepth++
	c.node(body)
	c.loopDepth--
}

func (c *checker) forUpdateExpr(n *frontend.Node, label string) {
	switch {
	case n.Kind == "BinaryExpression" && n.Op == "," && len(n.Children) == 2:
		c.forUpdateExpr(&n.Children[0], label)
		c.forUpdateExpr(&n.Children[1], label)
	case n.Kind == "BinaryExpression" && n.Op == "=":
		c.assignment(n)
	case n.Kind == "BinaryExpression" && isSupportedCompoundAssignment(n.Op):
		c.compoundAssignment(n)
	case n.Kind == "BinaryExpression" && isCompoundAssignment(n.Op):
		c.report(n.Start, "cap.compound-assignment", "复合赋值 %q 不在本阶段子集内；只支持 +=、-=、*=、/=", n.Op)
	case isIncDec(n):
		c.incDecStatement(n)
	default:
		c.report(n.Start, "cap.unsupported-syntax", "%s只支持赋值、复合赋值与自增自减", label)
	}
}

// forOfStatement 检查 for (const x of xs) 以及解构循环变量 for (const [k, v] of pairs)。
// 可迭代对象支持数组、Generator、AsyncGenerator 及实现 [Symbol.iterator]/[Symbol.asyncIterator] 的类；
// 循环变量必须是单个 const/let 标识符或对象/数组解构模式；循环体按普通语句检查。
func (c *checker) forOfStatement(n *frontend.Node) {
	isForAwait := n.Op == "await"
	if isForAwait && !c.inAsync {
		c.report(n.Start, "cap.unsupported-syntax", "for await...of 只能在 async 函数、方法或异步生成器内部使用")
		return
	}
	if len(n.Children) != 3 {
		c.report(n.Start, "cap.unsupported-syntax", "for...of 有 %d 个子节点；需要循环变量、可迭代对象和循环体", len(n.Children))
		return
	}
	list, iterable, body := &n.Children[0], &n.Children[1], &n.Children[2]
	if list.Kind != "VariableDeclarationList" || len(list.Children) != 1 {
		c.report(list.Start, "cap.unsupported-syntax", "for...of 的循环变量只支持一个 const 或 let 声明")
		return
	}
	declNode := &list.Children[0]
	isDestructured := declNode.Kind == "VariableDeclaration" && declNode.Decl == 0 && len(declNode.Children) == 1 &&
		(declNode.Children[0].Kind == "ObjectBindingPattern" || declNode.Children[0].Kind == "ArrayBindingPattern")
	var decl *frontend.Declaration
	if !isDestructured {
		if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
			c.report(declNode.Start, "cap.unsupported-syntax", "for...of 的循环变量缺少局部声明；var 不在本阶段子集内")
			return
		}
		var ok bool
		decl, ok = c.facts.Declaration(declNode.Decl)
		if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
			c.report(declNode.Start, "cap.unsupported-syntax", "for...of 的循环变量必须是 const 或 let")
			return
		}
	}
	if iterable.Type == nil {
		c.report(iterable.Start, "cap.bad-type", "for...of 的可迭代对象缺少类型摘要")
		return
	}
	typ := c.facts.ResolveType(iterable.Type)
	var elemType *frontend.Type
	var ok bool
	if isForAwait {
		elemType, ok = c.asyncIterableElementType(typ)
		if !ok || elemType == nil {
			c.report(iterable.Start, "cap.unsupported-syntax", "for await...of 只支持 AsyncGenerator、实现 [Symbol.asyncIterator]() 的类或可迭代对象，实际为 %s", describeType(typ))
			return
		}
	} else {
		elemType, ok = c.iterableElementType(typ)
		if !ok || elemType == nil {
			c.report(iterable.Start, "cap.unsupported-syntax", "for...of 只支持数组、Generator 或实现 [Symbol.iterator]() 的类，实际为 %s", describeType(typ))
			return
		}
	}
	if isDestructured {
		c.bindingPattern(&declNode.Children[0], elemType, "for...of 循环变量")
	} else if decl.Type == nil || !c.facts.SameType(c.facts.ResolveType(decl.Type), c.facts.ResolveType(elemType)) {
		c.report(declNode.Start, "cap.bad-type", "for...of 的循环变量类型 %s 与可迭代元素类型 %s 不一致", describeType(decl.Type), describeType(elemType))
		return
	}
	c.valueNode(iterable, "for...of 的可迭代对象")
	c.loopDepth++
	c.node(body)
	c.loopDepth--
}

// forInStatement 检查 for (const k in obj)。目标必须是静态形状对象、类实例
// 或对象交叉类型；循环变量必须是单个 string 类型的 const 或 let，循环体按
// 普通语句检查，break / continue / 标签均受支持。
func (c *checker) forInStatement(n *frontend.Node) {
	if len(n.Children) != 3 {
		c.report(n.Start, "cap.unsupported-syntax", "for...in 有 %d 个子节点；需要循环变量、目标对象和循环体", len(n.Children))
		return
	}
	list, target, body := &n.Children[0], &n.Children[1], &n.Children[2]
	if list.Kind != "VariableDeclarationList" || len(list.Children) != 1 {
		c.report(list.Start, "cap.unsupported-syntax", "for...in 的循环变量只支持一个 const 或 let 声明")
		return
	}
	declNode := &list.Children[0]
	if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
		c.report(declNode.Start, "cap.unsupported-syntax", "for...in 的循环变量缺少局部声明；解构与 var 不在本阶段子集内")
		return
	}
	decl, ok := c.facts.Declaration(declNode.Decl)
	if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
		c.report(declNode.Start, "cap.unsupported-syntax", "for...in 的循环变量必须是 const 或 let")
		return
	}
	if decl.Type == nil || c.facts.ResolveType(decl.Type).Kind != frontend.KindString {
		c.report(declNode.Start, "cap.bad-type", "for...in 的循环变量类型需要 string，实际为 %s", describeType(decl.Type))
		return
	}
	if target.Type == nil {
		c.report(target.Start, "cap.bad-type", "for...in 的目标对象缺少类型摘要")
		return
	}
	typ := c.facts.ResolveType(target.Type)
	if typ.Kind == frontend.KindIntersection {
		flat, err := c.facts.FlattenIntersection(typ)
		if err != nil {
			c.report(target.Start, "cap.bad-type", "for...in 的目标交叉类型：%v", err)
			return
		}
		typ = flat
	}
	if typ.Kind != frontend.KindObject {
		c.report(target.Start, "cap.unsupported-syntax", "for...in 只支持静态形状对象、类实例或对象交叉类型，实际为 %s", describeType(typ))
		return
	}
	if reason := c.objectProblem(typ, 0); reason != "" {
		c.report(target.Start, "cap.bad-type", "for...in 的目标对象%s", reason)
		return
	}
	c.valueNode(target, "for...in 的目标对象")
	c.loopDepth++
	c.node(body)
	c.loopDepth--
}

func (c *checker) identifier(n *frontend.Node) {
	if n.Name == "undefined" && n.Target == 0 && n.Type != nil && n.Type.Kind == frontend.KindUndefined {
		return
	}
	if n.Name == "null" && n.Target == 0 && n.Type != nil && n.Type.Kind == frontend.KindNull {
		return
	}
	if n.Target == 0 && c.enclosingArrowParam(n.Name) {
		return
	}
	if n.Target == 0 && c.namespaces[n.Name] != "" {
		c.report(n.Start, "cap.unsupported-syntax", "命名空间 %q 不能作为一等值使用，请通过 %s.成员 访问", n.Name, n.Name)
		return
	}
	decl, ok := c.facts.Declaration(n.Target)
	// 标准库常量是无状态编译期常量，允许在函数体内外读取；原生绑定函数在本切片中
	// 不能直接作为一等函数值传递，需直接调用或由箭头函数包装。
	if !ok || n.Target == 0 {
		if mod, exp, ok := c.stdlibUse(n, n.Name); ok {
			if exp.Kind == stdlib.ExportConstant {
				return
			}
			c.report(n.Start, "cap.unsupported-syntax",
				"标准库原生函数 %s.%s 不能直接作为函数值使用，请直接调用或包一层箭头函数", mod.Specifier, exp.Name)
			return
		}
		// 跨模块导出 const 和函数值均可在本模块初始化体及函数体内读取。
		if c.crossModuleUse(n, n.Name) {
			return
		}
	}
	if !ok || n.Target == 0 {
		if n.Target == 0 && c.currentEnum != nil {
			for i := range c.currentEnum.EnumMembers {
				if c.currentEnum.EnumMembers[i].Name == n.Name {
					return
				}
			}
		}
		c.report(n.Start, "cap.unknown-name", "名称 %q 不是本文件里的参数或常量", n.Name)
		return
	}
	switch decl.Kind {
	case frontend.DeclFunction:
		// 顶层函数可以作为值传递；具体位置是否允许函数类型由声明、赋值和
		// 调用检查负责。没有函数类型摘要说明事实不完整。
		if len(c.facts.TypeParametersOf(decl)) > 0 {
			c.report(n.Start, "cap.unsupported-syntax", "泛型函数 %q 必须先实例化后才能作为值", n.Name)
			return
		}
		if n.Type == nil || n.Type.Kind != frontend.KindFunction {
			c.report(n.Start, "cap.bad-type", "函数 %q 作为值使用需要函数类型摘要", n.Name)
		}
	case frontend.DeclConst:
		// 模块级 const 由入口/__init 写入只读全局槽位，函数体内外均可读取。
	case frontend.DeclLocal, frontend.DeclLet:
		// 局部 const 与已初始化的 let 可以在当前块及其子块里读取；越界读取
		// 由 TypeScript 报「找不到名称」，能力检查不重复做作用域分析。
	case frontend.DeclClass:
		// Stage 23: 类作为一等构造器值可赋值给变量、作为参数传递或由函数返回。
	case frontend.DeclEnum:
		c.report(n.Start, "cap.unsupported-syntax", "枚举 %q 不能作为运行时对象值使用，请通过 %s.成员 访问", decl.Name, decl.Name)
	}
}

// crossModuleUse 判断一次引用能不能落到项目模块里真实导出的值上。
//
// 前端的 target() 从符号声明所在的文件取模块名，标准库声明文件也一样会给
// 出这个字段：`isFinite` 的 CalleeModule 是 bundled:///libs/lib.es5.d.ts，
// `Infinity` 的 TargetModule 也是它。所以「模块名非空」根本不是跨模块调用
// 的证据，只凭它放行会让降低阶段拿到一个 Target 为 0 的调用，最终报成
// lower.unknown-callee 这种内部故障。
//
// 能对上本文件的一条值导入，才说明目标模块是依赖图里解析过的真实模块、
// 名字在那个模块的导出表里解析到了声明（modules.Build 之后还会拿目标模块
// 的事实再复核一次）。Identifier 与 CallExpression 共用这套判定：前者查
// References，后者查 Calls，两者取出的 (模块, 导出名) 连源码里的本地名
// 一起交给 resolvesImport，不会出现两套不同的放行规则。
func (c *checker) crossModuleUse(n *frontend.Node, local string) bool {
	switch n.Kind {
	case "Identifier":
		for _, ref := range c.refsByStart[n.Start] {
			if ref.Name == local {
				return c.resolvesImport(ref.TargetModule, ref.TargetName, local)
			}
		}
	case "CallExpression", "TaggedTemplateExpression":
		for _, call := range c.callsByStart[n.Start] {
			return c.resolvesImport(call.CalleeModule, call.CalleeName, local)
		}
	}
	return false
}

// resolvesImport 核对一份前端解析结果是否对应本文件的一条值导入。
// 模块名等于当前模块或指向 bundled 声明库时不是跨模块引用；支持经由 barrel
// 模块重命名/转发的再导出（export { BASE as OFFSET } from "./leaf.ts"），真实
// 导出链一致性由 modules.Build 与 merge.Merge 复核。
func (c *checker) resolvesImport(module, exported, local string) bool {
	if module == "" || exported == "" || local == "" || module == c.facts.ModulePath || strings.HasPrefix(module, "bundled:") {
		return false
	}
	if c.imports[importKey{module: module, exported: exported, local: local}] {
		return true
	}
	return c.localValueImports[local]
}

// stdlibUse 判断一次引用或调用是否指向通过本文件值导入引入的内置标准库成员。
func (c *checker) stdlibUse(n *frontend.Node, local string) (*stdlib.Module, stdlib.Export, bool) {
	switch n.Kind {
	case "Identifier":
		for _, ref := range c.refsByStart[n.Start] {
			if ref.Name == local && c.resolvesImport(ref.TargetModule, ref.TargetName, local) {
				return stdlib.LookupExport(ref.TargetModule, ref.TargetName)
			}
		}
	case "CallExpression", "TaggedTemplateExpression":
		for _, call := range c.callsByStart[n.Start] {
			if c.resolvesImport(call.CalleeModule, call.CalleeName, local) {
				return stdlib.LookupExport(call.CalleeModule, call.CalleeName)
			}
		}
	}
	return nil, stdlib.Export{}, false
}

func (c *checker) stdlibCall(n *frontend.Node, mod *stdlib.Module, exp stdlib.Export, args []frontend.Node) {
	if exp.Kind != stdlib.ExportNative {
		c.report(n.Start, "cap.unknown-callee", "标准库成员 %s.%s 不是可调用函数", mod.Specifier, exp.Name)
		return
	}
	binding, ok := natives.Lookup(exp.NativeID)
	if !ok {
		c.report(n.Start, "cap.unknown-callee", "标准库函数 %s.%s 缺少原生绑定 %q", mod.Specifier, exp.Name, exp.NativeID)
		return
	}
	if !natives.SupportsTarget(binding, natives.DefaultTarget) {
		c.report(n.Start, "cap.unsupported-syntax", "原生绑定 %q 不支持当前目标 %s", binding.ID, natives.DefaultTarget)
		return
	}
	paramPats, err := binding.ParamPatterns()
	if err != nil {
		c.report(n.Start, "cap.unknown-callee", "原生绑定 %q 参数模式无效：%v", binding.ID, err)
		return
	}
	resultPat, err := binding.ResultPattern()
	if err != nil {
		c.report(n.Start, "cap.unknown-callee", "原生绑定 %q 返回模式无效：%v", binding.ID, err)
		return
	}
	hasSpread := hasSpreadArg(args)
	var flatArgTypes []*frontend.Type
	if hasSpread {
		flatArgTypes = make([]*frontend.Type, 0, len(paramPats))
		for i := range args {
			arg := &args[i]
			if arg.Kind != "SpreadElement" {
				flatArgTypes = append(flatArgTypes, arg.Type)
				continue
			}
			if len(arg.Children) != 1 || arg.Children[0].Type == nil {
				c.report(arg.Start, "cap.bad-type", "调用 %q 的展开实参缺少表达式或类型摘要", exp.Name)
				return
			}
			resolved := c.facts.ResolveType(arg.Children[0].Type)
			if resolved.Kind != frontend.KindTuple {
				c.report(arg.Start, "cap.unsupported-syntax", "标准库调用 %q 的固定参数位置只支持展开定长元组，实际为 %s", exp.Name, describeType(resolved))
				return
			}
			for mi := range resolved.Elements {
				m := resolved.Elements[mi]
				flatArgTypes = append(flatArgTypes, &m)
			}
		}
		if len(flatArgTypes) != len(paramPats) {
			c.report(n.Start, "cap.arg-count", "调用 %q 展开后给了 %d 个实参，标准库签名需要 %d 个", exp.Name, len(flatArgTypes), len(paramPats))
			return
		}
	} else if len(args) != len(paramPats) {
		c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，标准库签名需要 %d 个", exp.Name, len(args), len(paramPats))
		return
	}
	var subst map[string]frontend.Type
	if len(binding.TypeParams) > 0 {
		argTypes := flatArgTypes
		if !hasSpread {
			argTypes = make([]*frontend.Type, len(args))
			for i := range args {
				argTypes[i] = args[i].Type
			}
		}
		var ok bool
		subst, ok = frontend.InferNativeTypeParams(c.facts, binding.TypeParams, paramPats, resultPat, argTypes, n.Type)
		if !ok {
			c.report(n.Start, "cap.bad-type", "无法从调用 %q 的上下文与实参推断类型参数", exp.Name)
			return
		}
		for _, tp := range binding.TypeParams {
			bound := subst[tp]
			if natives.AllowsVoidTypeArg(binding.ID) && c.facts.ResolveType(&bound).Kind == frontend.KindVoid {
				continue
			}
			if reason := c.valueProblem(&bound, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "调用 %q 的类型实参 %s %s", exp.Name, describeType(&bound), reason)
				return
			}
		}
	}
	if hasSpread {
		paramTypes := make([]*frontend.Type, len(paramPats))
		for i := range paramPats {
			if patternHasJsonValue(paramPats[i]) {
				paramTypes[i] = flatArgTypes[i]
				continue
			}
			want, err := frontend.InstantiateNativePattern(paramPats[i], subst)
			if err != nil {
				c.report(n.Start, "cap.bad-type", "调用 %q 的第 %d 个实参类型：%v", exp.Name, i+1, err)
				return
			}
			paramTypes[i] = want
		}
		c.checkCallArgsWithSpread(n, paramTypes, nil, nil, -1, nil, exp.Name, args)
	} else {
		for i := range args {
			if patternHasJsonValue(paramPats[i]) {
				c.valueNode(&args[i], "调用 "+exp.Name+" 的实参")
				if args[i].Type != nil {
					if reason := c.valueProblem(args[i].Type, 0); reason != "" {
						c.report(args[i].Start, "cap.bad-type", "调用 %q 的实参类型%s", exp.Name, reason)
					}
				}
				continue
			}
			want, err := frontend.InstantiateNativePattern(paramPats[i], subst)
			if err != nil {
				c.report(args[i].Start, "cap.bad-type", "调用 %q 的第 %d 个实参类型：%v", exp.Name, i+1, err)
				return
			}
			c.typedValue(&args[i], want, "调用 "+exp.Name+" 的实参")
			c.checkSameShape(&args[i], want, "调用 "+exp.Name+" 的实参")
		}
	}
	if patternHasJsonValue(resultPat) {
		if n.Type != nil {
			if reason := c.valueProblem(n.Type, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "调用 %q 的结果类型%s", exp.Name, reason)
			}
		}
		return
	}
	wantResult, err := frontend.InstantiateNativePattern(resultPat, subst)
	if err == nil && n.Type != nil && wantResult.Kind != frontend.KindVoid {
		if reason := c.valueProblem(wantResult, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "调用 %q 的结果类型%s", exp.Name, reason)
		}
	}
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

func (c *checker) call(n *frontend.Node) {
	if n.Op == "?." {
		c.optionalCall(n)
		return
	}
	if len(n.Children) == 0 {
		c.report(n.Start, "cap.unsupported-syntax", "调用缺少被调用者")
		return
	}
	callee := &n.Children[0]
	args := n.Children[1:]

	switch callee.Kind {
	case "SuperKeyword":
		c.superCall(n, args)
		return
	case "Identifier":
		if callee.Name == "eval" && callee.Target == 0 {
			c.report(n.Start, "cap.forbidden-global", "eval 不在本阶段子集内")
			return
		}
		decl, ok := c.facts.Declaration(callee.Target)
		if ok && decl.Kind == frontend.DeclFunction {
			c.directFunctionCall(n, decl, args)
			return
		}
		if !ok || callee.Target == 0 {
			if mod, exp, ok := c.stdlibUse(n, callee.Name); ok {
				c.stdlibCall(n, mod, exp, args)
				return
			}
			if c.crossModuleUse(n, callee.Name) {
				c.checkCrossModuleArgsWithSpread(args, callee.Name)
				return
			}
		}
		if ok && callee.Type != nil && callee.Type.Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return
		}
		if callee.Target == 0 && c.enclosingArrowParam(callee.Name) &&
			callee.Type != nil && callee.Type.Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return
		}
		c.report(n.Start, "cap.unknown-callee", "调用目标 %q 不是本文件里声明的函数", callee.Name)
	case "PropertyAccessExpression":
		if c.promiseCall(n, callee, args) {
			return
		}
		if c.generatorCall(n, callee, args) {
			return
		}
		if c.regexMethodCall(n, callee, args) {
			return
		}
		if c.namespaceCall(n, callee, args) {
			return
		}
		if c.classMethodCall(n, callee, args) {
			return
		}
		if callee.Type != nil && c.facts.ResolveType(callee.Type).Kind == frontend.KindFunction &&
			len(callee.Children) == 1 && callee.Children[0].Type != nil && c.facts.ResolveType(callee.Children[0].Type).Kind == frontend.KindObject &&
			!(callee.Children[0].Kind == "Identifier" && callee.Children[0].Name == "console" && c.builtinConsole(&callee.Children[0])) {
			c.indirectCall(n, callee, args)
			return
		}
		c.consoleCall(n, callee, args)
	case "ArrowFunction", "CallExpression":
		if callee.Type != nil && callee.Type.Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return
		}
		c.report(n.Start, "cap.unknown-callee", "调用目标不是函数值")
	default:
		if callee.Type != nil && callee.Type.Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return
		}
		c.report(n.Start, "cap.unknown-callee", "调用目标不是直接函数名")
	}
}

// optionalCall 检查 fn?.(args)。被调用者必须按存储类型是可空联合，可执行成员
// 是返回非 void 的函数类型；结果必须是 T | undefined。实参按函数类型的参数表
// 逐个核对，但它们只在非空分支求值。
func (c *checker) optionalCall(n *frontend.Node) {
	if len(n.Children) == 0 {
		c.report(n.Start, "cap.unsupported-syntax", "可选调用缺少被调用者")
		return
	}
	callee := &n.Children[0]
	args := n.Children[1:]
	if callee.Type == nil {
		c.report(n.Start, "cap.bad-type", "可选调用的被调用者缺少类型摘要")
		return
	}
	calleeType := c.facts.ResolveType(callee.Type)
	if storage := c.storageType(callee); storage != nil {
		calleeType = storage
	}
	payload, _, ok := nullableUnion(calleeType)
	if !ok {
		c.report(n.Start, "cap.bad-type", "可选调用的被调用者需要 T | null 或 T | undefined，实际为 %s", describeType(calleeType))
		return
	}
	payload = c.facts.ResolveType(payload)
	if payload.Kind != frontend.KindFunction {
		c.report(n.Start, "cap.unsupported-syntax", "可选调用只支持可空函数值")
		return
	}
	if reason := c.functionProblem(payload, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "可选调用的函数值%s", reason)
		return
	}
	if payload.Result == nil || payload.Result.Kind == frontend.KindVoid {
		c.report(n.Start, "cap.unsupported-syntax", "void 函数值的可选调用不在本阶段子集内")
		return
	}
	if n.Type == nil {
		c.report(n.Start, "cap.bad-type", "可选调用缺少结果类型")
		return
	}
	resultType := c.facts.ResolveType(n.Type)
	resultPayload, nullish, ok := nullableUnion(resultType)
	if !ok || nullish != frontend.KindUndefined {
		c.report(n.Start, "cap.bad-type", "可选调用的结果需要 T | undefined，实际为 %s", describeType(resultType))
		return
	}
	resultPayload = c.facts.ResolveType(resultPayload)
	if !c.facts.SameType(resultPayload, c.facts.ResolveType(payload.Result)) {
		c.report(n.Start, "cap.bad-type", "可选调用的结果是 %s，函数返回 %s", describeType(resultPayload), describeType(payload.Result))
		return
	}
	if len(args) != len(payload.Params) {
		c.report(n.Start, "cap.arg-count", "可选调用给了 %d 个实参，函数类型需要 %d 个", len(args), len(payload.Params))
		return
	}
	c.node(callee)
	for i := range args {
		c.typedValue(&args[i], &payload.Params[i].Type, "可选调用的实参")
	}
}

// genericCall 从实参推断泛型函数的类型实参，再按实例化后的参数类型检查
// 实参（支持可选、默认、剩余参数以及调用点展开 ...args）。
func (c *checker) genericCall(n *frontend.Node, decl *frontend.Declaration, args []frontend.Node) {
	params := make([]frontend.Type, 0, len(decl.Parameters))
	for _, id := range decl.Parameters {
		param, ok := c.facts.Declaration(id)
		if !ok || param.Type == nil {
			c.report(decl.Start, "cap.bad-type", "泛型函数 %q 的参数缺少类型摘要", decl.Name)
			return
		}
		params = append(params, *param.Type)
	}
	actuals := make([]frontend.Type, len(args))
	for i := range args {
		argType := args[i].Type
		if args[i].Kind == "SpreadElement" && len(args[i].Children) == 1 {
			argType = args[i].Children[0].Type
		}
		if argType == nil {
			c.report(args[i].Start, "cap.bad-type", "泛型调用 %q 的实参缺少类型摘要", decl.Name)
			return
		}
		actuals[i] = *argType
	}
	subst, ok := c.facts.InferGenericCallTypeParams(decl, params, args, actuals, n.Type, n.TypeArgs...)
	if !ok {
		c.report(decl.Start, "cap.bad-type", "无法从实参推断泛型函数 %q 的类型实参", decl.Name)
		return
	}
	for _, name := range c.facts.TypeParametersOf(decl) {
		if _, ok := subst[name]; !ok {
			c.report(decl.Start, "cap.bad-type", "泛型函数 %q 的类型参数 %q 无法从实参推断", decl.Name, name)
			return
		}
	}
	if decl.Result == nil || n.Type == nil {
		c.report(decl.Start, "cap.bad-type", "泛型函数 %q 缺少返回类型摘要", decl.Name)
		return
	}
	if !c.facts.SameTypeSubst(n.Type, nil, decl.Result, subst) {
		c.report(n.Start, "cap.bad-type", "泛型调用 %q 的结果类型是 %s，与推断实例返回类型不一致", decl.Name, describeType(c.facts.ResolveType(n.Type)))
		return
	}
	instParams := make([]*frontend.Type, len(decl.Parameters))
	hasDefault := make([]bool, len(decl.Parameters))
	optional := make([]bool, len(decl.Parameters))
	restIdx := -1
	var restElem *frontend.Type
	for i, id := range decl.Parameters {
		param, _ := c.facts.Declaration(id)
		inst, err := frontend.SubstituteType(&params[i], subst)
		if err != nil {
			c.report(n.Start, "cap.bad-type", "泛型函数 %q 的第 %d 个参数实例化失败：%v", decl.Name, i+1, err)
			return
		}
		instParams[i] = inst
		hasDefault[i] = param.HasDefault
		optional[i] = param.Optional
		if param.Rest {
			restIdx = i
			if r := c.facts.ResolveType(inst); r != nil && r.Kind == frontend.KindArray {
				restElem = r.Element
			}
		}
	}
	if hasSpreadArg(args) {
		c.checkCallArgsWithSpread(n, instParams, hasDefault, optional, restIdx, restElem, decl.Name, args)
		return
	}
	arity := c.facts.ArityOf(decl)
	if !arity.Allows(len(args)) {
		if arity.Variadic {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，函数声明至少需要 %d 个", decl.Name, len(args), arity.Required)
		} else {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，函数声明需要 %d 到 %d 个", decl.Name, len(args), arity.Required, arity.Total)
		}
		return
	}
	for i := range args {
		if restIdx >= 0 && i >= restIdx {
			if args[i].Kind == "ObjectLiteralExpression" || args[i].Kind == "ArrayLiteralExpression" {
				c.node(&args[i])
				continue
			}
			c.typedValue(&args[i], restElem, "调用 "+decl.Name+" 的剩余实参")
			continue
		}
		if hasDefault[i] {
			if kind, ok := nullishKind(&args[i]); ok && kind == frontend.KindUndefined {
				continue
			}
		}
		if args[i].Kind == "ObjectLiteralExpression" || args[i].Kind == "ArrayLiteralExpression" {
			c.node(&args[i])
			continue
		}
		if !c.assignableToSubst(args[i].Type, &params[i], subst) {
			c.report(args[i].Start, "cap.bad-type", "调用 %s 的实参是 %s，需要 %s", decl.Name, describeType(args[i].Type), describeType(&params[i]))
			return
		}
		c.node(&args[i])
	}
}

// indirectCall 检查通过函数值发起的调用：被调用者本身也要是合法值，实参
// 个数和类型按函数类型的参数表核对。
func (c *checker) indirectCall(n, callee *frontend.Node, args []frontend.Node) {
	typ := c.facts.ResolveType(callee.Type)
	if typ.Kind != frontend.KindFunction {
		c.report(n.Start, "cap.unknown-callee", "调用目标不是函数值")
		return
	}
	if reason := c.functionProblem(typ, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "间接调用的函数值%s", reason)
		return
	}
	required := 0
	variadic := false
	var restElem *frontend.Type
	paramTypes := make([]*frontend.Type, len(typ.Params))
	hasDefault := make([]bool, len(typ.Params))
	optional := make([]bool, len(typ.Params))
	for i := range typ.Params {
		p := &typ.Params[i]
		paramTypes[i] = &p.Type
		hasDefault[i] = p.HasDefault
		optional[i] = p.Optional
		if p.Rest {
			variadic = true
			if r := c.facts.ResolveType(&p.Type); r.Kind == frontend.KindArray {
				restElem = r.Element
			}
			break
		}
		if !p.Optional && !p.HasDefault {
			required = i + 1
		}
	}
	restIdx := -1
	if variadic {
		restIdx = len(typ.Params) - 1
	}
	if hasSpreadArg(args) {
		c.node(callee)
		c.checkCallArgsWithSpread(n, paramTypes, hasDefault, optional, restIdx, restElem, "间接调用", args)
		return
	}
	if len(args) < required || (!variadic && len(args) > len(typ.Params)) {
		if variadic {
			c.report(n.Start, "cap.arg-count", "间接调用给了 %d 个实参，函数类型至少需要 %d 个", len(args), required)
		} else {
			c.report(n.Start, "cap.arg-count", "间接调用给了 %d 个实参，函数类型需要 %d 到 %d 个", len(args), required, len(typ.Params))
		}
		return
	}
	c.node(callee)
	for i := range args {
		if restIdx >= 0 && i >= restIdx {
			c.typedValue(&args[i], restElem, "间接调用的剩余实参")
			continue
		}
		p := &typ.Params[i]
		if p.HasDefault {
			if kind, ok := nullishKind(&args[i]); ok && kind == frontend.KindUndefined {
				continue
			}
		}
		c.typedValue(&args[i], &p.Type, "间接调用的实参")
	}
}

// consoleCall 处理受限输出。名字叫 console.log 不代表它就是内置的那个：
// 如果 console 解析到了本文件里的声明，说明它被遮蔽了，必须拒绝。
func (c *checker) consoleCall(n *frontend.Node, callee *frontend.Node, args []frontend.Node) {
	if callee.Name != "log" || len(callee.Children) != 1 {
		c.report(n.Start, "cap.unknown-callee", "只支持 console.log，收到的是 .%s", callee.Name)
		return
	}
	base := &callee.Children[0]
	if base.Kind != "Identifier" || base.Name != "console" {
		c.report(n.Start, "cap.unknown-callee", "只支持 console.log，收到的是其他对象的方法")
		return
	}
	if !c.builtinConsole(base) {
		c.report(n.Start, "cap.shadowed-console", "console 被本地声明或导入绑定遮蔽，不是内置全局对象")
		return
	}
	if len(args) != 1 {
		c.report(n.Start, "cap.bad-console-call", "console.log 只接受一个参数，收到 %d 个", len(args))
		return
	}
	if args[0].Type != nil && args[0].Type.Kind == frontend.KindVoid {
		c.report(args[0].Start, "cap.void-value", "console.log 需要一个值，但这里是 void 调用")
		return
	}
	if args[0].Type == nil || !isValueKind(args[0].Type.Kind) {
		c.report(args[0].Start, "cap.bad-console-call", "console.log 只接受 number、boolean 或 string，实际为 %s", describeType(args[0].Type))
		return
	}
	c.node(&args[0])
}

// builtinConsole 报告 console 标识符是否解析到内置全局 console。仅凭名字和
// Target==0 不够：命名导入、命名空间导入的 console 也没有本地 Target。可靠
// 的判据是符号身份——本地声明会让 Target 非 0；内置 console 的名称引用解析
// 到声明库（bundled lib），而导入绑定解析到项目模块（命名空间导入甚至没有
// 目标）。没有名称引用时按内置处理：真实事实总会记录引用，这条只兜底手写
// 事实，且导入形状已在 ImportDeclaration 处单独把关。
func (c *checker) builtinConsole(base *frontend.Node) bool {
	if base.Target != 0 {
		return false
	}
	for _, ref := range c.refsByStart[base.Start] {
		if ref.Name == base.Name {
			return strings.HasPrefix(ref.TargetModule, "bundled:")
		}
	}
	return true
}

// checkSameShape 拒绝形状不同但 TypeScript 允许的结构性放宽。对象和数组
// 字面量按目标形状检查：目标带可选属性时允许省略字段，已给字段逐个核对；
// 非字面量值仍要求相同形状。
func unwrapSatisfies(n *frontend.Node) *frontend.Node {
	for n != nil && n.Kind == "SatisfiesExpression" && len(n.Children) == 1 {
		n = &n.Children[0]
	}
	return n
}

func typeContainsAny(t *frontend.Type, depth int) bool {
	if t == nil || depth > 32 {
		return false
	}
	if t.Kind == frontend.KindAny {
		return true
	}
	if typeContainsAny(t.Element, depth+1) || typeContainsAny(t.Key, depth+1) ||
		typeContainsAny(t.Result, depth+1) || typeContainsAny(t.Constraint, depth+1) ||
		typeContainsAny(t.CheckType, depth+1) || typeContainsAny(t.ExtendsType, depth+1) ||
		typeContainsAny(t.TrueType, depth+1) || typeContainsAny(t.FalseType, depth+1) ||
		typeContainsAny(t.NameType, depth+1) {
		return true
	}
	for i := range t.Elements {
		if typeContainsAny(&t.Elements[i], depth+1) {
			return true
		}
	}
	for i := range t.Members {
		if typeContainsAny(&t.Members[i], depth+1) {
			return true
		}
	}
	for i := range t.TypeArgs {
		if typeContainsAny(&t.TypeArgs[i], depth+1) {
			return true
		}
	}
	for i := range t.Properties {
		if typeContainsAny(&t.Properties[i].Type, depth+1) {
			return true
		}
	}
	for i := range t.Params {
		if typeContainsAny(&t.Params[i].Type, depth+1) {
			return true
		}
	}
	for i := range t.TemplateTypes {
		if typeContainsAny(&t.TemplateTypes[i], depth+1) {
			return true
		}
	}
	return false
}

func (c *checker) checkSameShape(value *frontend.Node, want *frontend.Type, what string) {
	value = unwrapSatisfies(value)
	if value == nil || value.Type == nil || want == nil {
		return
	}
	gotType := c.facts.ResolveType(value.Type)
	if gotType.Kind == frontend.KindIntersection {
		if flat, err := c.facts.FlattenIntersection(gotType); err == nil && flat != nil {
			gotType = flat
		}
	}
	wantType := c.facts.ResolveType(want)
	if wantType.Kind == frontend.KindIntersection {
		if flat, err := c.facts.FlattenIntersection(wantType); err == nil && flat != nil {
			wantType = flat
		}
	}
	if c.facts.SameType(gotType, wantType) || c.isTypeSubclassOf(gotType, wantType) {
		return
	}
	if wantType.Kind == frontend.KindUnion {
		if value.Kind == "ObjectLiteralExpression" {
			if matched := c.matchUnionObjectMember(value, wantType); matched != nil {
				c.checkObjectLiteralShape(value, matched, what)
				return
			}
			c.report(value.Start, "cap.object-shape", "%s需要 %s，但对象字面量无法匹配任何联合成员", what, describeType(wantType))
			return
		}
		if value.Kind == "ArrayLiteralExpression" {
			if matched := c.matchUnionArrayMember(value, wantType); matched != nil {
				if matched.Kind == frontend.KindArray {
					c.checkArrayLiteralShape(value, matched, what)
				}
				return
			}
		}
		if c.assignableTo(gotType, wantType) {
			return
		}
		c.report(value.Start, "cap.object-shape", "%s需要 %s，实际为 %s；结构性放宽需要对象转换，本阶段只支持相同形状", what, describeType(wantType), describeType(gotType))
		return
	}
	if value.Kind == "ObjectLiteralExpression" && wantType.Kind == frontend.KindObject {
		c.checkObjectLiteralShape(value, wantType, what)
		return
	}
	if value.Kind == "ArrayLiteralExpression" && wantType.Kind == frontend.KindArray {
		c.checkArrayLiteralShape(value, wantType, what)
		return
	}
	if expectComposite(gotType.Kind) == "" && expectComposite(wantType.Kind) == "" {
		return
	}
	if c.facts.SameType(gotType, wantType) {
		return
	}
	if gotType.Kind == frontend.KindObject || wantType.Kind == frontend.KindObject {
		c.report(value.Start, "cap.object-shape", "%s需要 %s，实际为 %s；结构性放宽需要对象转换，本阶段只支持相同形状", what, describeType(wantType), describeType(gotType))
		return
	}
	c.report(value.Start, "cap.bad-type", "%s需要 %s，实际为 %s；数组和元组当前只支持相同形状", what, describeType(wantType), describeType(gotType))
}

// checkObjectLiteralShape 按目标对象形状检查一个字面量。已写出的字段必须
// 存在且逐个匹配；缺失的字段只能是可选属性。字段值的可执行性仍由字面量
// 自己的 objectLiteral 检查覆盖。
func (c *checker) checkObjectLiteralShape(value *frontend.Node, want *frontend.Type, what string) {
	if objectLiteralHasSpread(value) {
		c.checkObjectLiteralWithSpread(value, want, what, false)
		return
	}
	if reason := c.objectProblem(want, 0); reason != "" {
		c.report(value.Start, "cap.bad-type", "%s需要 %s，但目标对象%s", what, describeType(want), reason)
		return
	}
	seen := make(map[string]bool, len(value.Children))
	seenData := make(map[string]bool, len(value.Children))
	seenGet := make(map[string]bool)
	seenSet := make(map[string]bool)
	for i := range value.Children {
		field := &value.Children[i]
		switch field.Kind {
		case "PropertyAssignment", "ShorthandPropertyAssignment":
			if field.Name == "" || len(field.Children) != 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是 name: value 或简写属性形式")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象字段 %q 重复", field.Name)
				continue
			}
			seenData[field.Name] = true
			seen[field.Name] = true
			prop := propertyNamed(want, field.Name)
			if prop == nil {
				c.report(field.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(want), field.Name)
				continue
			}
			c.checkSameShape(&field.Children[0], &prop.Type, "对象字段 "+field.Name)
		case "MethodDeclaration":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象方法缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象字段 %q 重复", field.Name)
				continue
			}
			seenData[field.Name] = true
			seen[field.Name] = true
			prop := propertyNamed(want, field.Name)
			if prop == nil {
				c.report(field.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(want), field.Name)
				continue
			}
			c.checkSameShape(field, &prop.Type, "对象方法 "+field.Name)
		case "GetAccessor":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象 getter 缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象 getter %q 重复", field.Name)
				continue
			}
			seenGet[field.Name] = true
			seen[field.Name] = true
			if propertyNamed(want, field.Name) == nil {
				c.report(field.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(want), field.Name)
			}
		case "SetAccessor":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象 setter 缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象 setter %q 重复", field.Name)
				continue
			}
			seenSet[field.Name] = true
			seen[field.Name] = true
			if propertyNamed(want, field.Name) == nil {
				c.report(field.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(want), field.Name)
			}
		default:
			c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是属性、方法或访问器形式")
		}
	}
	for i := range want.Properties {
		prop := &want.Properties[i]
		if !prop.Optional && !seen[prop.Name] {
			c.report(value.Start, "cap.unsupported-syntax", "对象字面量缺少必填字段 %q", prop.Name)
		}
	}
}

// checkArrayLiteralShape 按目标数组形状检查元素。元素仍逐个走同一套形状
// 检查，因此对象元素可以借助目标形状省略可选字段。
func (c *checker) checkArrayLiteralShape(value *frontend.Node, want *frontend.Type, what string) {
	if reason := c.arrayProblem(want, 0); reason != "" {
		c.report(value.Start, "cap.bad-type", "%s需要 %s，但目标数组%s", what, describeType(want), reason)
		return
	}
	for i := range value.Children {
		child := &value.Children[i]
		if child.Kind == "OmittedExpression" {
			c.report(child.Start, "cap.unsupported-syntax", "数组字面量不支持空槽")
			continue
		}
		if child.Kind == "SpreadElement" {
			c.checkArraySpreadElem(child, want.Element, "数组展开元素")
			continue
		}
		c.checkSameShape(child, want.Element, "数组元素")
	}
}

// expectComposite 报告哪些类别需要走形状检查。标量由 TypeScript 和降低器
// 的类别核对负责，这里不重复。
func expectComposite(k frontend.Kind) frontend.Kind {
	switch k {
	case frontend.KindObject, frontend.KindArray, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple:
		return k
	}
	return ""
}

// objectLiteral 检查静态形状对象字面量。字段必须是 name: value，顺序保留；
// 简写、方法和展开不属于第一个对象切片。
func (c *checker) objectLiteral(n *frontend.Node) {
	if n.Type == nil {
		c.report(n.Start, "cap.bad-type", "对象字面量缺少类型摘要")
		return
	}
	typ := c.facts.ResolveType(n.Type)
	if typ.Kind == frontend.KindIntersection {
		flat, err := c.facts.FlattenIntersection(typ)
		if err != nil {
			c.report(n.Start, "cap.bad-type", "对象字面量的交叉类型：%v", err)
			return
		}
		typ = flat
	}
	if typ.Kind != frontend.KindObject {
		c.report(n.Start, "cap.bad-type", "对象字面量的类型是 %s，不是静态对象", describeType(typ))
		return
	}
	if objectLiteralHasSpread(n) {
		c.checkObjectLiteralWithSpread(n, typ, "对象字面量", true)
		return
	}
	if reason := c.objectProblem(typ, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "对象字面量的%s", reason)
		return
	}
	seen := make(map[string]bool, len(n.Children))
	seenData := make(map[string]bool, len(n.Children))
	seenGet := make(map[string]bool)
	seenSet := make(map[string]bool)
	for i := range n.Children {
		field := &n.Children[i]
		switch field.Kind {
		case "PropertyAssignment", "ShorthandPropertyAssignment":
			if field.Name == "" || len(field.Children) != 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是 name: value 或简写属性形式")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象字段 %q 重复", field.Name)
				continue
			}
			seenData[field.Name] = true
			seen[field.Name] = true
			value := &field.Children[0]
			if prop := propertyNamed(typ, field.Name); prop != nil {
				c.checkSameShape(value, &prop.Type, "对象字段 "+field.Name)
			}
			c.valueNode(value, "对象字段 "+field.Name)
		case "MethodDeclaration":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象方法缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象字段 %q 重复", field.Name)
				continue
			}
			seenData[field.Name] = true
			seen[field.Name] = true
			saved := c.inObjectMethod
			c.inObjectMethod = true
			c.anonymousFunction(field)
			c.inObjectMethod = saved
		case "GetAccessor":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象 getter 缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenGet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象 getter %q 重复", field.Name)
				continue
			}
			seenGet[field.Name] = true
			seen[field.Name] = true
			saved := c.inObjectMethod
			c.inObjectMethod = true
			c.anonymousFunction(field)
			c.inObjectMethod = saved
		case "SetAccessor":
			if field.Name == "" || len(field.Children) < 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象 setter 缺少名称或函数体")
				continue
			}
			if seenData[field.Name] || seenSet[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象 setter %q 重复", field.Name)
				continue
			}
			seenSet[field.Name] = true
			seen[field.Name] = true
			saved := c.inObjectMethod
			c.inObjectMethod = true
			c.anonymousFunction(field)
			c.inObjectMethod = saved
		default:
			c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是属性、方法或访问器形式")
		}
	}
	for i := range typ.Properties {
		prop := &typ.Properties[i]
		if !prop.Optional && !seen[prop.Name] {
			c.report(n.Start, "cap.unsupported-syntax", "对象字面量缺少必填字段 %q", prop.Name)
		}
	}
}

// propertyNamed 按名字找对象属性；找不到返回 nil，由 TypeScript 或降低器
// 报告未知字段。
func propertyNamed(t *frontend.Type, name string) *frontend.Property {
	if t == nil {
		return nil
	}
	for i := range t.Properties {
		if t.Properties[i].Name == name {
			return &t.Properties[i]
		}
	}
	return nil
}

// objectField 检查对象属性读取。只接受静态形状里存在的必填属性；字符串
// length 由 stringLength 单独处理。
func (c *checker) objectField(n *frontend.Node) {
	if n.Name == "" || len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "属性访问 %q 缺少对象或名字", n.Name)
		return
	}
	base := &n.Children[0]
	if base.Type == nil {
		c.report(n.Start, "cap.bad-type", "属性访问的对象缺少类型摘要")
		return
	}
	baseType := c.facts.ResolveType(base.Type)
	if baseType.Kind == frontend.KindTypeParameter && baseType.Constraint != nil {
		baseType = c.facts.ResolveType(baseType.Constraint)
	}
	if baseType.Kind == frontend.KindIntersection {
		flat, err := c.facts.FlattenIntersection(baseType)
		if err != nil {
			c.report(base.Start, "cap.bad-type", "属性访问对象的交叉类型：%v", err)
			return
		}
		baseType = flat
	}
	if baseType.Kind == frontend.KindUnion {
		// 对象联合的公共属性访问（如判别联合的 node.kind）。
		if reason := c.unionProblem(baseType, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "属性访问联合对象的%s", reason)
			return
		}
		if n.Type == nil {
			c.report(n.Start, "cap.bad-type", "属性 %q 缺少类型摘要", n.Name)
			return
		}
		for i := range baseType.Members {
			m := c.facts.ResolveType(&baseType.Members[i])
			if m.Kind != frontend.KindObject {
				c.report(n.Start, "cap.unsupported-syntax", "属性访问 %q 的联合包含非对象成员 %s", n.Name, describeType(m))
				return
			}
			if propertyNamed(m, n.Name) == nil {
				c.report(n.Start, "cap.unknown-field", "联合成员 %s 没有公共属性 %q", describeType(m), n.Name)
				return
			}
		}
		nodeType := c.facts.ResolveType(n.Type)
		if reason := c.valueProblem(nodeType, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "公共属性 %q 的%s", n.Name, reason)
			return
		}
		c.node(base)
		return
	}
	if baseType.Kind == frontend.KindError {
		c.errorField(n, base)
		return
	}
	if baseType.Kind != frontend.KindObject {
		c.report(n.Start, "cap.unsupported-syntax", "属性访问 %q 不在本阶段子集内；只支持 string 的 length、Error 或对象字段", n.Name)
		return
	}
	if reason := c.objectProblem(baseType, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "属性访问对象的%s", reason)
		return
	}
	var prop *frontend.Property
	for i := range baseType.Properties {
		if baseType.Properties[i].Name == n.Name {
			prop = &baseType.Properties[i]
			break
		}
	}
	if prop == nil {
		c.report(n.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(baseType), n.Name)
		return
	}
	propType := c.facts.ResolveType(&prop.Type)
	if n.Type == nil {
		c.report(n.Start, "cap.bad-type", "属性 %q 的类型与静态布局不一致", n.Name)
		return
	}
	nodeType := c.facts.ResolveType(n.Type)
	if !c.facts.SameType(nodeType, propType) && !c.assignableTo(nodeType, propType) {
		c.report(n.Start, "cap.bad-type", "属性 %q 的类型与静态布局不一致", n.Name)
		return
	}
	c.node(base)
}

// optionalAccess 检查 obj?.field 与 s?.length。左侧必须是可空联合，结果必须
// 是 T | undefined；只支持对象必填字段和 string / 数组的 length。
func (c *checker) optionalAccess(n *frontend.Node) {
	if n.Name == "" || len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "可选属性访问缺少名字或对象")
		return
	}
	base := &n.Children[0]
	if base.Type == nil {
		c.report(n.Start, "cap.bad-type", "可选属性访问的对象缺少类型摘要")
		return
	}
	baseType := c.facts.ResolveType(base.Type)
	if storage := c.storageType(base); storage != nil {
		baseType = storage
	}
	payload, _, ok := nullableUnion(baseType)
	if !ok {
		c.report(n.Start, "cap.bad-type", "可选属性访问的左侧需要 T | null 或 T | undefined，实际为 %s", describeType(baseType))
		return
	}
	payload = c.facts.ResolveType(payload)
	if n.Type == nil {
		c.report(n.Start, "cap.bad-type", "可选属性访问缺少结果类型")
		return
	}
	resultType := c.facts.ResolveType(n.Type)
	resultPayload, nullish, ok := nullableUnion(resultType)
	if !ok || nullish != frontend.KindUndefined {
		c.report(n.Start, "cap.bad-type", "可选属性访问的结果需要 T | undefined，实际为 %s", describeType(resultType))
		return
	}
	resultPayload = c.facts.ResolveType(resultPayload)
	if n.Name == "length" {
		switch payload.Kind {
		case frontend.KindString, frontend.KindArray:
			if resultPayload.Kind != frontend.KindNumber {
				c.report(n.Start, "cap.bad-type", "可选 length 的结果需要 number | undefined")
				return
			}
			c.valueNode(base, "可选属性访问的对象")
			return
		}
	}
	if payload.Kind != frontend.KindObject {
		c.report(n.Start, "cap.unsupported-syntax", "可选属性访问 %q 只支持对象字段、string 或数组的 length", n.Name)
		return
	}
	if reason := c.objectProblem(payload, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "可选属性访问对象的%s", reason)
		return
	}
	var prop *frontend.Property
	for i := range payload.Properties {
		if payload.Properties[i].Name == n.Name {
			prop = &payload.Properties[i]
			break
		}
	}
	if prop == nil {
		c.report(n.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(payload), n.Name)
		return
	}
	if prop.Optional {
		propPayload, propNullish, ok := nullableUnion(c.facts.ResolveType(&prop.Type))
		if !ok || propNullish != frontend.KindUndefined {
			c.report(n.Start, "cap.bad-type", "可选属性 %q 的类型需要 T | undefined", n.Name)
			return
		}
		if !c.facts.SameType(c.facts.ResolveType(propPayload), resultPayload) {
			c.report(n.Start, "cap.bad-type", "可选属性 %q 的类型是 %s，可选访问结果需要 %s", n.Name, describeType(&prop.Type), describeType(resultPayload))
			return
		}
		c.valueNode(base, "可选属性访问的对象")
		return
	}
	if !c.facts.SameType(c.facts.ResolveType(&prop.Type), resultPayload) {
		c.report(n.Start, "cap.bad-type", "属性 %q 的类型是 %s，可选访问结果需要 %s", n.Name, describeType(&prop.Type), describeType(resultPayload))
		return
	}
	c.valueNode(base, "可选属性访问的对象")
}

// typeCheckState 跟踪类型递归校验中的活跃 TypeTable 引用栈与可终止阻断层数。
// 当环回边经过至少一个阻断边界（可选属性、可空联合、数组、List 或函数）时，
// 递归类型具备构造基例（可终止），予以放行；否则为无基例直接值环，予以拒绝。
type typeCheckState struct {
	activeRef      map[int]int
	visitedGuarded map[int]bool
	guardedDepth   int
	depth          int
}

func newTypeCheckState() *typeCheckState {
	return &typeCheckState{
		activeRef:      make(map[int]int),
		visitedGuarded: make(map[int]bool),
	}
}

// objectProblem 返回对象类型不能进入当前切片的原因；空串表示可以。
func (c *checker) objectProblem(t *frontend.Type, _ int) string {
	return c.checkObject(t, newTypeCheckState())
}

func (c *checker) checkObject(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindObject)
	}
	if st.depth > 256 {
		return "超过类型嵌套预算"
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindObject {
		return "不是 object 类型"
	}
	seen := make(map[string]bool, len(resolved.Properties))
	for i := range resolved.Properties {
		prop := &resolved.Properties[i]
		if prop.Name == "" {
			return "有属性缺少名字"
		}
		if seen[prop.Name] {
			return "有重复属性 " + prop.Name
		}
		seen[prop.Name] = true
		if prop.Optional {
			// 可选属性的存储是 T | undefined；布局仍是固定字段，缺失由
			// 降低器装箱 undefined。可选属性自身提供可终止阻断边界。
			// 若 prop.Type 是 KindRef（例如 TreeNode<T> | undefined 入表），
			// 必须先经过 activeRef 环检测，避免 ResolveType 绕过环栈。
			if prop.Type.Kind == frontend.KindRef {
				if enteredGuarded, active := st.activeRef[prop.Type.Ref]; active {
					if st.guardedDepth+1 > enteredGuarded {
						continue
					}
					return "可选属性 " + prop.Name + " 包含无终止基例的直接递归循环"
				}
				st.activeRef[prop.Type.Ref] = st.guardedDepth
			}
			propResolved := c.facts.ResolveType(&prop.Type)
			payload, nullish, ok := nullableUnion(propResolved)
			if !ok || nullish != frontend.KindUndefined {
				if prop.Type.Kind == frontend.KindRef {
					delete(st.activeRef, prop.Type.Ref)
				}
				return "可选属性 " + prop.Name + " 需要 T | undefined"
			}
			st.guardedDepth++
			st.depth++
			reason := c.checkValue(payload, st)
			st.depth--
			st.guardedDepth--
			if prop.Type.Kind == frontend.KindRef {
				delete(st.activeRef, prop.Type.Ref)
			}
			if reason != "" {
				return "可选属性 " + prop.Name + " 的" + reason
			}
			continue
		}
		st.depth++
		reason := c.checkValue(&prop.Type, st)
		st.depth--
		if reason != "" {
			return "属性 " + prop.Name + " 的" + reason
		}
	}
	return ""
}

func (c *checker) checkRef(t *frontend.Type, st *typeCheckState, expectKind frontend.Kind) string {
	if t.Ref <= 0 {
		return "引用了无效的类型表编号"
	}
	if enteredGuarded, active := st.activeRef[t.Ref]; active {
		if st.guardedDepth > enteredGuarded {
			return ""
		}
		return "包含无终止基例的直接递归循环"
	}
	if st.guardedDepth > 0 && st.visitedGuarded[t.Ref] {
		return ""
	}
	target, ok := c.facts.TypeByRef(t.Ref)
	if !ok {
		return "引用了不存在的类型表条目"
	}
	if expectKind != "" && c.facts.ResolveType(target).Kind != expectKind {
		return "不是 " + string(expectKind) + " 类型"
	}
	st.activeRef[t.Ref] = st.guardedDepth
	reason := c.checkValue(target, st)
	delete(st.activeRef, t.Ref)
	if reason == "" && st.guardedDepth > 0 {
		st.visitedGuarded[t.Ref] = true
	}
	return reason
}

// valueProblem 返回一个类型不能进入当前执行子集的原因；空串表示可以。
// 标量、静态对象、同质数组、List、元组、可空联合与函数递归检查，支持带基例的合法递归类型。
func (c *checker) valueProblem(t *frontend.Type, _ int) string {
	return c.checkValue(t, newTypeCheckState())
}

func (c *checker) checkValue(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, "")
	}
	if st.depth > 256 {
		return "超过类型嵌套预算"
	}
	resolved := c.facts.ResolveType(t)
	switch resolved.Kind {
	case frontend.KindNumber, frontend.KindBoolean, frontend.KindString:
		return ""
	case frontend.KindObject:
		return c.checkObject(resolved, st)
	case frontend.KindIntersection:
		flat, err := c.facts.FlattenIntersection(resolved)
		if err != nil {
			return err.Error()
		}
		return c.checkObject(flat, st)
	case frontend.KindArray:
		return c.checkArray(resolved, st)
	case frontend.KindList:
		return c.checkList(resolved, st)
	case frontend.KindMap:
		return c.checkMap(resolved, st)
	case frontend.KindSet:
		return c.checkSet(resolved, st)
	case frontend.KindStringBuilder, frontend.KindBytes, frontend.KindError:
		return ""
	case frontend.KindPromise:
		return c.checkPromise(resolved, st)
	case frontend.KindGenerator:
		return c.checkGenerator(resolved, st)
	case frontend.KindAsyncGenerator:
		return c.checkAsyncGenerator(resolved, st)
	case frontend.KindTuple:
		return c.checkTuple(resolved, st)
	case frontend.KindUnion:
		return c.checkUnion(resolved, st)
	case frontend.KindFunction:
		return c.checkFunction(resolved, st)
	case frontend.KindConstructor:
		return c.checkConstructor(resolved, st)
	case frontend.KindTypeParameter:
		if resolved.Name != "" && c.typeParams[resolved.Name] {
			return ""
		}
		return "是未绑定的类型参数"
	case frontend.KindAny:
		return "是 any 类型"
	case frontend.KindUnknown:
		return "是无界运行时 unknown 类型"
	}
	return "类型 " + string(resolved.Kind) + " 不在本阶段子集内"
}

// arrayProblem 检查同质数组。元素必须是能执行的值类型；数组本身在 bridge
// 里是 GC 可见的切片，元素中的指针保持可见，同时提供空数组基例。
func (c *checker) arrayProblem(t *frontend.Type, _ int) string {
	return c.checkArray(t, newTypeCheckState())
}

func (c *checker) checkArray(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindArray)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindArray {
		return "不是 array 类型"
	}
	if resolved.Element == nil {
		return "缺少元素类型"
	}
	st.guardedDepth++
	st.depth++
	reason := c.checkValue(resolved.Element, st)
	st.depth--
	st.guardedDepth--
	if reason != "" {
		return "元素" + reason
	}
	return ""
}

// listProblem 检查可变引用列表 List<T>。元素必须是能执行的值类型，且不能是
// any / unknown / never / void；List 自身提供空列表基例。
func (c *checker) listProblem(t *frontend.Type, _ int) string {
	return c.checkList(t, newTypeCheckState())
}

func (c *checker) checkList(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindList)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindList {
		return "不是 List 类型"
	}
	if resolved.Element == nil {
		return "缺少元素类型"
	}
	st.guardedDepth++
	st.depth++
	reason := c.checkValue(resolved.Element, st)
	st.depth--
	st.guardedDepth--
	if reason != "" {
		return "元素" + reason
	}
	return ""
}

// checkScalarKey 校验 Map 键与 Set 元素：必须是单一具体标量（string / number / boolean），
// 或泛型函数体内已绑定的类型参数（在单态化时再次检查）。多成员联合键（如 string | number）
// 与对象/数组键会被拒绝。
func (c *checker) checkScalarKey(t *frontend.Type) string {
	if t == nil {
		return "缺少键类型"
	}
	resolved := c.facts.ResolveType(t)
	switch resolved.Kind {
	case frontend.KindString, frontend.KindNumber, frontend.KindBoolean:
		return ""
	case frontend.KindTypeParameter:
		if resolved.Name != "" && c.typeParams[resolved.Name] {
			return ""
		}
		return "是未绑定的类型参数"
	}
	return "键类型必须是单一具体标量 string、number 或 boolean，实际为 " + describeType(resolved)
}

// mapProblem 检查有序哈希表 Map<K, V>。
func (c *checker) mapProblem(t *frontend.Type, _ int) string {
	return c.checkMap(t, newTypeCheckState())
}

func (c *checker) checkMap(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindMap)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindMap {
		return "不是 Map 类型"
	}
	if reason := c.checkScalarKey(resolved.Key); reason != "" {
		return reason
	}
	if resolved.Element == nil {
		return "缺少值类型"
	}
	st.guardedDepth++
	st.depth++
	reason := c.checkValue(resolved.Element, st)
	st.depth--
	st.guardedDepth--
	if reason != "" {
		return "值" + reason
	}
	return ""
}

// setProblem 检查有序哈希集合 Set<T>。
func (c *checker) setProblem(t *frontend.Type, _ int) string {
	return c.checkSet(t, newTypeCheckState())
}

func (c *checker) checkSet(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindSet)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindSet {
		return "不是 Set 类型"
	}
	if reason := c.checkScalarKey(resolved.Element); reason != "" {
		return reason
	}
	return ""
}

// tupleProblem 检查定长元组。每个位置都要有可执行的元素类型；空元组没有
// 布局，当前子集明确拒绝。
func (c *checker) tupleProblem(t *frontend.Type, _ int) string {
	return c.checkTuple(t, newTypeCheckState())
}

func (c *checker) checkTuple(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindTuple)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindTuple {
		return "不是 tuple 类型"
	}
	if len(resolved.Elements) == 0 {
		return "是空元组，没有可执行布局"
	}
	for i := range resolved.Elements {
		st.depth++
		reason := c.checkValue(&resolved.Elements[i], st)
		st.depth--
		if reason != "" {
			return fmt.Sprintf("第 %d 个元素%s", i+1, reason)
		}
	}
	return ""
}

// unionProblem 检查多成员联合与判别联合：至少两个成员，成员不能嵌套联合，
// 每个非空成员都必须是当前子集支持的值类型。
func (c *checker) unionProblem(t *frontend.Type, _ int) string {
	return c.checkUnion(t, newTypeCheckState())
}

func (c *checker) checkUnion(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindUnion)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindUnion || len(resolved.Members) < 2 {
		return "至少需要两个联合成员"
	}
	st.guardedDepth++
	defer func() { st.guardedDepth-- }()
	for i := range resolved.Members {
		m := c.facts.ResolveType(&resolved.Members[i])
		switch m.Kind {
		case frontend.KindNull, frontend.KindUndefined:
			continue
		case frontend.KindUnion:
			return "的成员仍是联合类型，本阶段只支持展平后的单层联合"
		}
		st.depth++
		reason := c.checkValue(&resolved.Members[i], st)
		st.depth--
		if reason != "" {
			return fmt.Sprintf("的第 %d 个成员%s", i+1, reason)
		}
	}
	return ""
}

// functionProblem 检查函数值类型：参数不能可选或为 void，返回值可以是 void，
// 其余参数和返回值必须是当前子集能表示的类型。函数边界阻断直接值环。
func (c *checker) functionProblem(t *frontend.Type, _ int) string {
	return c.checkFunction(t, newTypeCheckState())
}

func (c *checker) checkFunction(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindFunction)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindFunction {
		return "不是函数类型"
	}
	if resolved.Result == nil {
		return "缺少返回类型"
	}
	st.guardedDepth++
	defer func() { st.guardedDepth-- }()
	for i := range resolved.Params {
		if resolved.Params[i].Optional && !resolved.Params[i].HasDefault {
			return "有可选参数，函数值调用不支持省略实参"
		}
		st.depth++
		reason := c.checkValue(&resolved.Params[i].Type, st)
		st.depth--
		if reason != "" {
			return fmt.Sprintf("第 %d 个参数%s", i+1, reason)
		}
	}
	if resolved.Result.Kind != frontend.KindVoid {
		st.depth++
		reason := c.checkValue(resolved.Result, st)
		st.depth--
		if reason != "" {
			return "返回类型" + reason
		}
	}
	return ""
}

// anonymousFunction 检查箭头函数与匿名函数表达式。两者共享函数类型、参数
// 和捕获规则；区别只在函数表达式必须有块体，箭头函数还可以是表达式体。
// 闭包捕获和 void 结果留给后续切片。
func (c *checker) anonymousFunction(n *frontend.Node) {
	label := "箭头函数"
	if n.Kind == "FunctionExpression" {
		label = "函数表达式"
	}
	isGen := strings.Contains(n.Op, "*")
	if isGen && n.Kind != "FunctionExpression" {
		c.report(n.Start, "cap.unsupported-syntax", "生成器%s不在当前子集内", label)
		return
	}
	if n.Type == nil || n.Type.Kind != frontend.KindFunction {
		c.report(n.Start, "cap.bad-type", "%s缺少函数类型摘要", label)
		return
	}
	resolved := c.facts.ResolveType(n.Type)
	if reason := c.functionProblem(resolved, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "%s的%s", label, reason)
		return
	}
	if len(n.Children) < 1 {
		c.report(n.Start, "cap.unsupported-syntax", "%s有 %d 个子节点", label, len(n.Children))
		return
	}
	for i := 1; i < len(n.Children); i++ {
		if n.Children[i].Kind != "Parameter" {
			c.report(n.Start, "cap.unsupported-syntax", "%s有 %d 个子节点", label, len(n.Children))
			return
		}
	}
	body := &n.Children[0]
	if n.Kind == "FunctionExpression" && body.Kind != "Block" {
		c.report(n.Start, "cap.unsupported-syntax", "函数表达式必须有块体")
		return
	}
	params := make(map[string]bool, len(resolved.Params))
	for i := range resolved.Params {
		name := resolved.Params[i].Name
		if name == "" {
			name = fmt.Sprintf("p%d", i)
		}
		params[name] = true
	}
	c.arrowParams = append(c.arrowParams, params)
	defer func() { c.arrowParams = c.arrowParams[:len(c.arrowParams)-1] }()
	// 检查参数默认值表达式与参数解构模式。
	for i := 1; i < len(n.Children); i++ {
		pNode := &n.Children[i]
		var pType *frontend.Type
		if i-1 < len(resolved.Params) {
			pType = &resolved.Params[i-1].Type
		}
		for j := range pNode.Children {
			ch := &pNode.Children[j]
			if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" {
				c.bindingPattern(ch, pType, label+"参数 "+pNode.Name)
			} else if pType != nil {
				c.typedValue(ch, pType, label+"参数 "+pNode.Name+" 的默认值")
			}
		}
	}
	isAsync := strings.Contains(n.Op, "async")
	bodyResult := resolved.Result
	var genElem *frontend.Type
	if isGen {
		if isAsync {
			if resolved.Result == nil || c.facts.ResolveType(resolved.Result).Kind != frontend.KindAsyncGenerator {
				c.report(n.Start, "cap.bad-type", "异步生成器%s返回类型必须是 AsyncGenerator<T>", label)
				return
			}
		} else {
			if resolved.Result == nil || c.facts.ResolveType(resolved.Result).Kind != frontend.KindGenerator {
				c.report(n.Start, "cap.bad-type", "生成器%s返回类型必须是 Generator<T>", label)
				return
			}
		}
		genElem = c.generatorUnwrapElement(resolved.Result)
		bodyResult = &frontend.Type{Kind: frontend.KindVoid}
	} else if isAsync {
		bodyResult = c.asyncUnwrapResult(resolved.Result)
	}
	savedResult, savedInFunction, savedInAsync, savedInGen, savedGenElem, savedLoopDepth, savedSwitchDepth, savedLabels := c.resultType, c.inFunction, c.inAsync, c.inGenerator, c.genElemType, c.loopDepth, c.switchDepth, c.labels
	c.resultType = bodyResult
	c.inFunction = true
	c.inAsync = isAsync
	c.inGenerator = isGen
	c.genElemType = genElem
	c.loopDepth = 0
	c.switchDepth = 0
	c.labels = nil
	defer func() {
		c.resultType, c.inFunction, c.inAsync, c.inGenerator, c.genElemType, c.loopDepth, c.switchDepth, c.labels = savedResult, savedInFunction, savedInAsync, savedInGen, savedGenElem, savedLoopDepth, savedSwitchDepth, savedLabels
	}()
	if body.Kind == "Block" {
		c.node(body)
		return
	}
	if bodyResult != nil && bodyResult.Kind == frontend.KindVoid {
		c.node(body)
		return
	}
	if isAsync && body.Type != nil && c.facts.ResolveType(body.Type).Kind == frontend.KindPromise {
		c.valueNode(body, label+"返回值")
		return
	}
	c.typedValue(body, bodyResult, label+"返回值")
}

// anonymousCapture 报告匿名函数是否引用了外层局部值。顶层函数声明不是捕获：
// 它们没有闭包环境，函数值可以直接指向代码入口。
func (c *checker) anonymousCapture(n *frontend.Node, params map[string]bool) bool {
	captured := false
	var walk func(*frontend.Node)
	walk = func(x *frontend.Node) {
		if captured || x == nil {
			return
		}
		if x.Kind == "Identifier" {
			if x.Target == 0 {
				if !params[x.Name] && c.enclosingArrowParam(x.Name) {
					captured = true
					return
				}
			} else if decl, ok := c.facts.Declaration(x.Target); ok && decl.Kind != frontend.DeclFunction && decl.Kind != frontend.DeclConst {
				if decl.Start < n.Start || decl.Start >= n.Start+n.Length {
					captured = true
					return
				}
			}
		}
		for i := range x.Children {
			walk(&x.Children[i])
		}
	}
	for i := range n.Children {
		walk(&n.Children[i])
	}
	return captured
}

func (c *checker) enclosingArrowParam(name string) bool {
	for _, frame := range c.arrowParams {
		if frame[name] {
			return true
		}
	}
	return false
}

// arrayLiteral 检查同质数组和定长元组的字面量。数组允许任意个数，元组必须
// 与类型位置一一对应；展开、空槽和异质元素仍拒绝。
func (c *checker) arrayLiteral(n *frontend.Node) {
	if n.Type == nil {
		c.report(n.Start, "cap.bad-type", "数组字面量缺少类型摘要")
		return
	}
	typ := c.facts.ResolveType(n.Type)
	switch typ.Kind {
	case frontend.KindArray:
		if reason := c.arrayProblem(typ, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "数组字面量的%s", reason)
			return
		}
		for i := range n.Children {
			child := &n.Children[i]
			if child.Kind == "OmittedExpression" {
				c.report(child.Start, "cap.unsupported-syntax", "数组字面量不支持空槽")
				continue
			}
			if child.Kind == "SpreadElement" {
				c.checkArraySpreadElem(child, typ.Element, "数组展开元素")
				continue
			}
			c.checkSameShape(child, typ.Element, "数组元素")
			c.valueNode(child, "数组元素")
		}
	case frontend.KindTuple:
		if reason := c.tupleProblem(typ, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "元组字面量的%s", reason)
			return
		}
		c.checkTupleElemsWithSpread(n, typ.Elements)
	default:
		c.report(n.Start, "cap.bad-type", "数组字面量的类型是 %s，不是数组或元组", describeType(typ))
	}
}

// arrayLength 检查数组的 length。结果必须是 number。
func (c *checker) arrayLength(n *frontend.Node) {
	if n.Name != "length" || len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "属性访问 %q 不在本阶段子集内；只支持 string 或数组的 length", n.Name)
		return
	}
	base := &n.Children[0]
	if base.Type == nil {
		c.report(n.Start, "cap.bad-type", "数组 length 缺少对象类型")
		return
	}
	baseType := c.facts.ResolveType(base.Type)
	if baseType.Kind != frontend.KindArray {
		c.report(n.Start, "cap.bad-type", "length 只支持 string 或数组，实际为 %s", describeType(baseType))
		return
	}
	if reason := c.arrayProblem(baseType, 0); reason != "" {
		c.report(n.Start, "cap.bad-type", "数组 length 的%s", reason)
		return
	}
	if n.Type == nil || n.Type.Kind != frontend.KindNumber {
		c.report(n.Start, "cap.bad-type", "数组 length 的结果应为 number")
		return
	}
	c.node(base)
}

// indexAccess 检查数组和元组的索引。数组下标必须是 number，运行时做边界
// 检查；元组下标必须是编译期整数，越界在能力检查阶段拒绝。
func (c *checker) indexAccess(n *frontend.Node) {
	if len(n.Children) != 2 || n.Type == nil {
		c.report(n.Start, "cap.unsupported-syntax", "索引访问缺少对象、下标或结果类型")
		return
	}
	base, index := &n.Children[0], &n.Children[1]
	if decl, ok := c.resolveEnumRef(base); ok {
		c.report(n.Start, "cap.unsupported-syntax", "枚举 %q 不支持反向映射索引访问", decl.Name)
		return
	}
	if base.Type == nil {
		c.report(n.Start, "cap.bad-type", "索引访问的对象缺少类型摘要")
		return
	}
	baseType := c.facts.ResolveType(base.Type)
	switch baseType.Kind {
	case frontend.KindArray:
		if reason := c.arrayProblem(baseType, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "数组索引的%s", reason)
			return
		}
		c.numberOperand(index, "数组索引")
		if !c.facts.SameType(c.facts.ResolveType(n.Type), c.facts.ResolveType(baseType.Element)) {
			c.report(n.Start, "cap.bad-type", "数组索引结果是 %s，元素类型是 %s", describeType(n.Type), describeType(baseType.Element))
			return
		}
		c.node(base)
		c.node(index)
	case frontend.KindTuple:
		if reason := c.tupleProblem(baseType, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "元组索引的%s", reason)
			return
		}
		slot, ok := literalIndex(index)
		if !ok {
			c.report(index.Start, "cap.unsupported-syntax", "元组索引必须是非负整数数字字面量")
			return
		}
		if slot >= len(baseType.Elements) {
			c.report(index.Start, "cap.index-bounds", "元组索引 %d 越界；长度是 %d", slot, len(baseType.Elements))
			return
		}
		if !c.facts.SameType(c.facts.ResolveType(n.Type), c.facts.ResolveType(&baseType.Elements[slot])) {
			c.report(n.Start, "cap.bad-type", "元组索引结果是 %s，第 %d 个元素是 %s", describeType(n.Type), slot, describeType(&baseType.Elements[slot]))
			return
		}
		c.node(base)
	case frontend.KindString:
		c.numberOperand(index, "字符串索引")
		if c.facts.ResolveType(n.Type).Kind != frontend.KindString {
			c.report(n.Start, "cap.bad-type", "字符串索引结果应为 string，实际为 %s", describeType(n.Type))
			return
		}
		c.node(base)
	default:
		c.report(n.Start, "cap.unsupported-syntax", "索引访问只支持数组、元组和字符串")
	}
}

// optionalIndex 检查 xs?.[i]。左侧必须是可空联合，可执行成员是数组或字符串，结果必须
// 是 T | undefined；下标只在左侧非空时求值，但仍要接受能力检查。
func (c *checker) optionalIndex(n *frontend.Node) {
	if len(n.Children) != 2 || n.Type == nil {
		c.report(n.Start, "cap.unsupported-syntax", "可选元素访问缺少对象、下标或结果类型")
		return
	}
	base, index := &n.Children[0], &n.Children[1]
	if base.Type == nil {
		c.report(n.Start, "cap.bad-type", "可选元素访问的对象缺少类型摘要")
		return
	}
	baseType := c.facts.ResolveType(base.Type)
	if storage := c.storageType(base); storage != nil {
		baseType = storage
	}
	payload, _, ok := nullableUnion(baseType)
	if !ok {
		c.report(n.Start, "cap.bad-type", "可选元素访问的左侧需要 T[] | null/undefined 或 string | null/undefined，实际为 %s", describeType(baseType))
		return
	}
	payload = c.facts.ResolveType(payload)
	resultPayload, nullish, ok := nullableUnion(c.facts.ResolveType(n.Type))
	if !ok || nullish != frontend.KindUndefined {
		c.report(n.Start, "cap.bad-type", "可选元素访问的结果需要 T | undefined，实际为 %s", describeType(n.Type))
		return
	}
	switch payload.Kind {
	case frontend.KindArray:
		if reason := c.arrayProblem(payload, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "可选元素访问数组的%s", reason)
			return
		}
		if !c.facts.SameType(c.facts.ResolveType(resultPayload), c.facts.ResolveType(payload.Element)) {
			c.report(n.Start, "cap.bad-type", "可选元素访问结果是 %s，数组元素是 %s", describeType(resultPayload), describeType(payload.Element))
			return
		}
	case frontend.KindString:
		if c.facts.ResolveType(resultPayload).Kind != frontend.KindString {
			c.report(n.Start, "cap.bad-type", "可选字符串索引结果应为 string | undefined，实际为 %s", describeType(n.Type))
			return
		}
	default:
		c.report(n.Start, "cap.bad-type", "可选元素访问只支持数组或字符串，实际为 %s", describeType(payload))
		return
	}
	c.numberOperand(index, "可选元素访问的下标")
	c.valueNode(base, "可选元素访问的对象")
}

// literalIndex 取出元组索引要求的非负整数数字字面量。
func literalIndex(n *frontend.Node) (int, bool) {
	if n == nil || n.Kind != "NumericLiteral" || n.Bits == "" {
		return 0, false
	}
	text := strings.TrimPrefix(strings.TrimPrefix(n.Bits, "0x"), "0X")
	bits, err := strconv.ParseUint(text, 16, 64)
	if err != nil {
		return 0, false
	}
	v := math.Float64frombits(bits)
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 1<<31-1 {
		return 0, false
	}
	return int(v), true
}

// baseNode 返回属性访问的对象侧。
func baseNode(n *frontend.Node) *frontend.Node {
	if n == nil || len(n.Children) == 0 {
		return nil
	}
	return &n.Children[0]
}

// stringLength 只接受 string 上的 length 属性。其他属性访问、其他基类型
// 仍然按未实现语法拒绝。结果类型必须能交给 number 运算，否则说明事实摘要
// 与类型检查对不上。
func (c *checker) stringLength(n *frontend.Node) {
	if n.Name != "length" || len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "属性访问 %q 不在本阶段子集内；只支持 string 的 length", n.Name)
		return
	}
	base := &n.Children[0]
	if base.Type == nil || base.Type.Kind != frontend.KindString {
		c.report(n.Start, "cap.bad-type", "length 只支持 string，实际为 %s", describeType(base.Type))
		return
	}
	if n.Type == nil || n.Type.Kind != frontend.KindNumber {
		c.report(n.Start, "cap.bad-type", "string.length 的结果应为 number")
		return
	}
	c.node(base)
}

// isStringOperand 报告一个表达式的类型摘要是不是 string。缺摘要时不按
// string 处理，让后续的类型诊断给出原因。
func isStringOperand(n *frontend.Node) bool {
	return n != nil && n.Type != nil && n.Type.Kind == frontend.KindString
}

// isValueKind 报告一个事实类型是否属于当前阶段可执行的标量值。
func isValueKind(k frontend.Kind) bool {
	switch k {
	case frontend.KindNumber, frontend.KindBoolean, frontend.KindString:
		return true
	}
	return false
}

func (c *checker) report(offset int, code, format string, args ...any) {
	if c.err != nil {
		return
	}
	pos, err := c.snapshot.Position(offset)
	if err != nil {
		c.err = err
		return
	}
	c.findings = append(c.findings, diagnostic.New(diagnostic.Capability, code, format, args...).At(c.snapshot.Path(), pos.Line, pos.Column))
}

func isArithmetic(op string) bool {
	switch op {
	case "+", "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>":
		return true
	}
	return false
}

func isCompoundAssignment(op string) bool {
	switch op {
	case "+=", "-=", "*=", "/=", "%=", "**=", "&=", "|=", "^=", "<<=", ">>=", ">>>=", "&&=", "||=", "??=":
		return true
	}
	return false
}

func isSupportedCompoundAssignment(op string) bool {
	switch op {
	case "+=", "-=", "*=", "/=", "%=", "**=", "&=", "|=", "^=", "<<=", ">>=", ">>>=", "&&=", "||=", "??=":
		return true
	}
	return false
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

func isForUpdateCandidate(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind == "BinaryExpression" && (n.Op == "=" || isCompoundAssignment(n.Op)) {
		return true
	}
	return isIncDec(n)
}

// variableList 找到 VariableStatement 下的声明列表。骨架可能来自手写事实，
// 不假设层级一定完整。
func variableList(n *frontend.Node) *frontend.Node {
	if n.Kind != "VariableStatement" {
		return nil
	}
	for i := range n.Children {
		if n.Children[i].Kind == "VariableDeclarationList" {
			return &n.Children[i]
		}
	}
	return nil
}

// regexMethodCall 检查桥接至 @tynel/regex 的内置 RegExp 实例方法调用。
func (c *checker) regexMethodCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 {
		return false
	}
	base := &callee.Children[0]
	if base.Type == nil || !frontend.IsRegExpObjectType(c.facts.ResolveType(base.Type)) {
		return false
	}
	if callee.Name != "test" {
		c.report(n.Start, "cap.unsupported-syntax", "RegExp 当前只支持 .test(input) 与 .source（如需 find/replace/split 请使用 @tynel/regex），不支持 .%s", callee.Name)
		return true
	}
	if len(args) != 1 {
		c.report(n.Start, "cap.arg-count", "RegExp.test 需要 1 个 string 参数，收到 %d 个", len(args))
		return true
	}
	c.valueNode(base, "RegExp.test() 的接收者")
	c.typedValue(&args[0], &frontend.Type{Kind: frontend.KindString}, "RegExp.test() 的输入字符串")
	return true
}
