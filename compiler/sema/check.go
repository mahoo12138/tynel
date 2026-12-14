package sema

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

// Finding 是独立语义层产出的一条源码级诊断（与 diagnostic.Source 语义对应）。
type Finding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f Finding) Error() string {
	if f.File != "" && f.Line > 0 {
		return fmt.Sprintf("%s:%d:%d: 语义错误 %s: %s", f.File, f.Line, f.Column, f.Code, f.Message)
	}
	return fmt.Sprintf("语义错误 %s: %s", f.Code, f.Message)
}

// ToDiagnostic 转换为标准编译器源码诊断（退出码 1）。
func (f Finding) ToDiagnostic() *diagnostic.Diagnostic {
	d := diagnostic.New(diagnostic.Source, f.Code, "%s", f.Message)
	if f.File != "" && f.Line > 0 {
		d = d.At(f.File, f.Line, f.Column)
	}
	return d
}

// Check 对单个模块的 frontend.Facts 执行 Tynel 独立语义校验。
func Check(snap *source.Snapshot, facts *frontend.Facts) []Finding {
	if facts == nil {
		return nil
	}
	c := &checker{
		snap:              snap,
		facts:             facts,
		eval:              NewEvaluator(facts),
		effects:           AnalyzeEffects(facts),
		decls:             make(map[int]*frontend.Declaration, len(facts.Declarations)),
		classesByID:       make(map[int]*frontend.Declaration),
		classesByName:     make(map[string]*frontend.Declaration),
		classMembers:      make(map[int][]*frontend.Declaration),
		callNodes:         make(map[int]*frontend.Node),
		callCalleeByStart: make(map[int]int),
		moduleTypes:       make(map[int]*frontend.Type),
	}
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		c.decls[d.ID] = d
		switch d.Kind {
		case frontend.DeclClass:
			c.classesByID[d.ID] = d
			if d.Name != "" {
				c.classesByName[d.Name] = d
			}
			if d.Type != nil && d.Type.Name != "" && d.Type.Name != d.Name {
				c.classesByName[d.Type.Name] = d
			}
		case frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField, frontend.DeclStaticBlock:
			if d.Owner != 0 {
				c.classMembers[d.Owner] = append(c.classMembers[d.Owner], d)
			}
		}
		if d.Body != nil {
			c.indexCallNodes(d.Body)
		}
		for mi := range d.EnumMembers {
			if d.EnumMembers[mi].Init != nil {
				c.indexCallNodes(d.EnumMembers[mi].Init)
			}
		}
	}
	for i := range facts.Calls {
		call := &facts.Calls[i]
		if call.Start > 0 && call.Callee > 0 {
			c.callCalleeByStart[call.Start] = call.Callee
		}
	}
	if facts.Module != nil {
		c.indexCallNodes(facts.Module)
	}
	c.checkStdlibImports()
	c.checkAliases()
	c.checkClasses()
	c.propagateModuleReadonlyTypes()
	c.checkCalls()
	c.checkDeclarations()
	if facts.Module != nil {
		// 模块顶层允许 top-level await（与 capability/promises.go 保持一致）。
		c.checkNode(facts.Module, nil, true, nil)
	}
	return c.findings
}

type checker struct {
	snap              *source.Snapshot
	facts             *frontend.Facts
	eval              *Evaluator
	effects           map[int]EffectSet
	captureReads      []UnassignedRead
	outerAssigned     map[int]bool
	pendingClosure    []UnassignedRead
	decls             map[int]*frontend.Declaration
	classesByID       map[int]*frontend.Declaration
	classesByName     map[string]*frontend.Declaration
	classMembers      map[int][]*frontend.Declaration
	callNodes         map[int]*frontend.Node
	callCalleeByStart map[int]int
	moduleTypes       map[int]*frontend.Type
	arrowParams       []map[string]bool
	currentClass      int
	currentEnum       *frontend.Declaration
	inFunction        bool
	inConstructor     bool
	findings          []Finding
}

func (c *checker) inArrowParams(name string) bool {
	for i := len(c.arrowParams) - 1; i >= 0; i-- {
		if c.arrowParams[i][name] {
			return true
		}
	}
	return false
}

func (c *checker) inCurrentEnum(name string) bool {
	if c.currentEnum == nil {
		return false
	}
	for i := range c.currentEnum.EnumMembers {
		if c.currentEnum.EnumMembers[i].Name == name {
			return true
		}
	}
	return false
}

func (c *checker) findClassMethodByID(classID int, name string, static bool) int {
	visited := make(map[int]bool)
	curID := classID
	for curID != 0 && !visited[curID] {
		visited[curID] = true
		for _, m := range c.classMembers[curID] {
			if m.Kind == frontend.DeclMethod && m.Accessor == "" && m.Static == static && m.Name == name {
				return m.ID
			}
		}
		anc := c.classesByID[curID]
		if anc == nil {
			break
		}
		curID = anc.BaseClass
	}
	return 0
}

func (c *checker) resolveCallDeclID(n *frontend.Node, env map[int]*frontend.Type) int {
	if n == nil || len(n.Children) == 0 {
		return 0
	}
	callee := &n.Children[0]
	if callee.Target > 0 {
		return callee.Target
	}
	if n.Start > 0 {
		if id := c.callCalleeByStart[n.Start]; id > 0 {
			return id
		}
	}
	if callee.Kind == "PropertyAccessExpression" && callee.Name != "" && len(callee.Children) >= 1 {
		recv := &callee.Children[0]
		if recv.Target > 0 {
			if rd, ok := c.decls[recv.Target]; ok && rd.Kind == frontend.DeclClass {
				return c.findClassMethodByID(rd.ID, callee.Name, true)
			}
		}
		if rt := c.effectiveType(recv, env); rt != nil {
			if resolved := c.eval.Resolve(rt); resolved != nil && resolved.Name != "" {
				if cls := c.classesByName[resolved.Name]; cls != nil {
					return c.findClassMethodByID(cls.ID, callee.Name, false)
				}
			}
		}
	}
	return 0
}

func (c *checker) indexCallNodes(n *frontend.Node) {
	if n == nil {
		return
	}
	if (n.Kind == "CallExpression" || n.Kind == "TaggedTemplateExpression") && n.Start > 0 {
		if _, exists := c.callNodes[n.Start]; !exists {
			c.callNodes[n.Start] = n
		}
	}
	for i := range n.Children {
		c.indexCallNodes(&n.Children[i])
	}
}

func (c *checker) report(start int, code, format string, args ...any) {
	file := c.facts.File
	line, col := 0, 0
	if c.snap != nil {
		file = c.snap.Path()
		if pos, err := c.snap.Position(start); err == nil {
			line, col = pos.Line, pos.Column
		}
	}
	c.findings = append(c.findings, Finding{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

func evalErrorCode(err error) string {
	if IsEvalBudgetError(err) {
		return "sema.type-complexity"
	}
	return "sema.intersection-conflict"
}

func (c *checker) checkAliases() {
	for i := range c.facts.Aliases {
		al := &c.facts.Aliases[i]
		if al.Type == nil || len(al.TypeParams) > 0 {
			continue
		}
		if _, err := c.eval.Evaluate(al.Type); err != nil {
			c.report(al.Start, evalErrorCode(err), "类型 %q 求值失败：%v", al.Name, err)
		}
	}
}

// GenericCoverageNote 描述 Tynel 独立语义层当前对泛型调用的检查覆盖边界（Stage 17 S17.5 统一）：
//   - 已支持：参数数量检查、多轮上下文推导（高阶回调省略尾部参数、对象可选属性、可空联合拆包、
//     交叉约束模式、多点最佳公共类型 BCT 合并、KindRef 递归类型参数）、extends 约束校验、
//     形参与返回类型实例化检查。
//   - 受控诊断（不静默跳过）：含展开实参（spread）的泛型调用、含仅返回值出现且无上下文可推断的
//     类型参数调用，统一产出 `sema.unsupported-generic` 诊断而非静默放过。
const GenericCoverageNote = "supported: arity, multi-pass contextual callback/optional-prop/nullable/intersection/BCT/recursive inference, extends constraints, parameter & return instantiation; rejected with sema.unsupported-generic: spread args, uninferable return-only type params"

func (c *checker) checkClasses() {
	for id, cls := range c.classesByID {
		// 1. 继承环路检测
		visited := map[int]bool{id: true}
		curID := cls.BaseClass
		cycle := false
		for curID != 0 {
			if visited[curID] {
				c.report(cls.Start, "sema.inheritance-cycle", "类 %q 的继承链存在循环", cls.Name)
				cycle = true
				break
			}
			visited[curID] = true
			base := c.classesByID[curID]
			if base == nil {
				break
			}
			curID = base.BaseClass
		}
		if cycle {
			continue
		}

		// 2. 具体子类必须实现祖先类的全部 abstract 方法
		if !cls.Abstract && cls.BaseClass != 0 {
			implemented := make(map[string]bool)
			ancID := id
			ancVisited := make(map[int]bool)
			for ancID != 0 && !ancVisited[ancID] {
				ancVisited[ancID] = true
				for _, m := range c.classMembers[ancID] {
					if m.Kind == frontend.DeclMethod && !m.Static && !m.Abstract {
						implemented[m.Name] = true
					}
				}
				anc := c.classesByID[ancID]
				if anc == nil {
					break
				}
				ancID = anc.BaseClass
			}
			ancID = cls.BaseClass
			ancVisited = make(map[int]bool)
			for ancID != 0 && !ancVisited[ancID] {
				ancVisited[ancID] = true
				for _, m := range c.classMembers[ancID] {
					if m.Kind == frontend.DeclMethod && !m.Static && m.Abstract && !implemented[m.Name] {
						c.report(cls.Start, "sema.missing-abstract-impl", "具体类 %q 未实现抽象方法 %q", cls.Name, m.Name)
					}
				}
				anc := c.classesByID[ancID]
				if anc == nil {
					break
				}
				ancID = anc.BaseClass
			}
		}

		// 3. 覆写方法签名兼容性检查 & 派生类构造器 super(...) 检查
		if cls.BaseClass != 0 {
			for _, m := range c.classMembers[id] {
				switch m.Kind {
				case frontend.DeclMethod:
					if m.Static || m.Accessor != "" {
						continue
					}
					if baseMeth := c.findAncestorMethod(cls.BaseClass, m.Name); baseMeth != nil {
						c.checkMethodOverride(cls, m, baseMeth)
					}
				case frontend.DeclConstructor:
					if m.Body != nil {
						c.checkDerivedConstructorSuper(cls, m)
					}
				}
			}
		}
	}
}

func (c *checker) findAncestorMethod(startClassID int, name string) *frontend.Declaration {
	visited := make(map[int]bool)
	curID := startClassID
	for curID != 0 && !visited[curID] {
		visited[curID] = true
		for _, m := range c.classMembers[curID] {
			if m.Kind == frontend.DeclMethod && m.Accessor == "" && !m.Static && m.Name == name {
				return m
			}
		}
		cls := c.classesByID[curID]
		if cls == nil {
			break
		}
		curID = cls.BaseClass
	}
	return nil
}

func (c *checker) findConstructorChain(classID int) *frontend.Declaration {
	visited := make(map[int]bool)
	curID := classID
	for curID != 0 && !visited[curID] {
		visited[curID] = true
		for _, m := range c.classMembers[curID] {
			if m.Kind == frontend.DeclConstructor {
				return m
			}
		}
		cls := c.classesByID[curID]
		if cls == nil {
			break
		}
		curID = cls.BaseClass
	}
	return nil
}

func (c *checker) checkMethodOverride(cls, derived, base *frontend.Declaration) {
	if derived.Result != nil && base.Result != nil &&
		!c.facts.ContainsTypeParameter(derived.Result) && !c.facts.ContainsTypeParameter(base.Result) {
		if !c.eval.AssignableTo(derived.Result, base.Result) {
			c.report(derived.Start, "sema.override-mismatch", "类 %q 覆写方法 %q 的返回类型 %s 与基类返回类型 %s 不兼容",
				cls.Name, derived.Name, derived.Result.String(), base.Result.String())
		}
	}
	minDerived, _, _ := c.paramArity(derived)
	if minDerived > len(base.Parameters) {
		c.report(derived.Start, "sema.override-mismatch", "类 %q 覆写方法 %q 的必填参数数量多于基类方法", cls.Name, derived.Name)
		return
	}
	limit := len(derived.Parameters)
	if len(base.Parameters) < limit {
		limit = len(base.Parameters)
	}
	for i := 0; i < limit; i++ {
		dp := c.decls[derived.Parameters[i]]
		bp := c.decls[base.Parameters[i]]
		if dp == nil || bp == nil || dp.Type == nil || bp.Type == nil {
			continue
		}
		if c.facts.ContainsTypeParameter(dp.Type) || c.facts.ContainsTypeParameter(bp.Type) {
			continue
		}
		if !c.eval.AssignableTo(bp.Type, dp.Type) && !c.eval.AssignableTo(dp.Type, bp.Type) {
			c.report(derived.Start, "sema.override-mismatch", "类 %q 覆写方法 %q 第 %d 个参数类型 %s 与基类参数类型 %s 不兼容",
				cls.Name, derived.Name, i+1, dp.Type.String(), bp.Type.String())
		}
	}
}

func (c *checker) checkDerivedConstructorSuper(cls, ctor *frontend.Declaration) {
	superCall := findSuperCallNode(ctor.Body)
	if superCall == nil {
		c.report(ctor.Start, "sema.missing-super-call", "派生类 %q 的构造器必须调用 super(...)", cls.Name)
		return
	}
	baseCtor := c.findConstructorChain(cls.BaseClass)
	if baseCtor == nil {
		return
	}
	args := superCall.Children[1:]
	minArgs, maxArgs, hasRest := c.paramArity(baseCtor)
	if len(args) < minArgs || (!hasRest && len(args) > maxArgs) {
		c.report(superCall.Start, "sema.arg-count", "super(...) 期望 %d..%d 个实参，实际传入 %d 个", minArgs, maxArgs, len(args))
		return
	}
	for i := range args {
		expected := c.expectedParamType(baseCtor, i)
		if expected == nil || c.facts.ContainsTypeParameter(expected) {
			continue
		}
		got := args[i].Type
		if got != nil && !c.eval.AssignableTo(got, expected) {
			c.report(superCall.Start, "sema.type-mismatch", "super(...) 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
				i+1, got.String(), expected.String())
		}
	}
}

func findSuperCallNode(n *frontend.Node) *frontend.Node {
	if n == nil {
		return nil
	}
	if n.Kind == "CallExpression" && len(n.Children) >= 1 && n.Children[0].Kind == "SuperKeyword" {
		return n
	}
	for i := range n.Children {
		if found := findSuperCallNode(&n.Children[i]); found != nil {
			return found
		}
	}
	return nil
}

func (c *checker) methodReceiverSubst(call *frontend.Call, decl *frontend.Declaration) map[string]frontend.Type {
	if decl == nil || decl.Kind != frontend.DeclMethod || decl.Owner == 0 || decl.Static {
		return nil
	}
	ownerCls := c.classesByID[decl.Owner]
	if ownerCls == nil || ownerCls.Type == nil || !c.facts.ContainsTypeParameter(ownerCls.Type) {
		return nil
	}
	callNode := c.callNodes[call.Start]
	if callNode == nil || len(callNode.Children) < 1 {
		return nil
	}
	calleeNode := &callNode.Children[0]
	if calleeNode.Kind != "PropertyAccessExpression" || len(calleeNode.Children) < 1 {
		return nil
	}
	recvType := c.effectiveType(&calleeNode.Children[0], nil)
	if recvType == nil || c.facts.ContainsTypeParameter(recvType) {
		return nil
	}
	if recvType.Kind == frontend.KindObject && recvType.Name != "" && recvType.Name != ownerCls.Name {
		for _, subCls := range c.classesByID {
			if subCls.Name == recvType.Name {
				cur := subCls
				var curSubst map[string]frontend.Type
				if len(cur.TypeParams) > 0 && len(recvType.TypeArgs) == len(cur.TypeParams) {
					curSubst = make(map[string]frontend.Type, len(cur.TypeParams))
					for i, tp := range cur.TypeParams {
						curSubst[tp] = recvType.TypeArgs[i]
					}
				}
				visited := make(map[int]bool)
				for cur != nil && !visited[cur.ID] {
					visited[cur.ID] = true
					if cur.ID == ownerCls.ID {
						if len(curSubst) > 0 {
							return curSubst
						}
						break
					}
					if cur.BaseClass == 0 {
						break
					}
					parent := c.classesByID[cur.BaseClass]
					if parent == nil {
						break
					}
					var nextSubst map[string]frontend.Type
					if len(parent.TypeParams) > 0 && len(cur.BaseTypeArgs) == len(parent.TypeParams) {
						nextSubst = make(map[string]frontend.Type, len(parent.TypeParams))
						for i, tp := range parent.TypeParams {
							arg := cur.BaseTypeArgs[i]
							if arg.Kind == frontend.KindTypeParameter && len(curSubst) > 0 {
								if rep, ok := curSubst[arg.Name]; ok {
									arg = rep
								}
							}
							nextSubst[tp] = arg
						}
					}
					cur = parent
					curSubst = nextSubst
				}
				break
			}
		}
	}
	subst, ok := c.facts.InferTypeParams([]frontend.Type{*ownerCls.Type}, []frontend.Type{*recvType})
	if !ok || len(subst) == 0 {
		return nil
	}
	return subst
}

func (c *checker) checkCalls() {
	for i := range c.facts.Calls {
		call := &c.facts.Calls[i]
		if call.Callee == 0 {
			c.checkStdlibCall(call)
			continue
		}
		decl, ok := c.decls[call.Callee]
		if !ok {
			continue
		}
		if decl.Kind != frontend.DeclFunction && decl.Kind != frontend.DeclMethod {
			c.checkValueDeclCall(call, decl)
			continue
		}
		typeParams := c.facts.TypeParametersOf(decl)
		if call.HasSpread {
			if len(typeParams) > 0 {
				preSubst := c.methodReceiverSubst(call, decl)
				c.checkGenericSpreadCall(call, decl, typeParams, preSubst)
			}
			continue
		}
		minArgs, maxArgs, hasRest := c.paramArity(decl)
		gotArgs := len(call.Arguments)
		if gotArgs < minArgs || (!hasRest && gotArgs > maxArgs) {
			c.report(call.Start, "sema.arg-count", "调用 %q 期望 %d..%d 个实参，实际传入 %d 个", decl.Name, minArgs, maxArgs, gotArgs)
			continue
		}
		preSubst := c.methodReceiverSubst(call, decl)
		if len(typeParams) > 0 {
			if callNode := c.callNodes[call.Start]; callNode != nil && len(callNode.TypeArgs) > 0 {
				if preSubst == nil {
					preSubst = make(map[string]frontend.Type)
				}
				for i := 0; i < len(callNode.TypeArgs) && i < len(typeParams); i++ {
					if _, exists := preSubst[typeParams[i]]; !exists {
						preSubst[typeParams[i]] = callNode.TypeArgs[i]
					}
				}
			}
			c.checkGenericCallWithPreSubst(call, decl, typeParams, preSubst)
			continue
		}
		for idx, argType := range call.Arguments {
			expected := c.expectedParamType(decl, idx)
			if expected == nil {
				continue
			}
			if !c.eval.AssignableTo(&argType, expected) {
				c.report(call.Start, "sema.type-mismatch", "调用 %q 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
					decl.Name, idx+1, argType.String(), expected.String())
			}
		}
	}
}

func (c *checker) expectedParamType(decl *frontend.Declaration, idx int) *frontend.Type {
	paramDecl := c.paramAt(decl, idx)
	if paramDecl == nil || paramDecl.Type == nil {
		return nil
	}
	expected := paramDecl.Type
	if paramDecl.Rest {
		r := c.eval.Resolve(expected)
		if r != nil && r.Kind == frontend.KindArray && r.Element != nil {
			expected = r.Element
		}
	}
	if paramDecl.Optional || paramDecl.HasDefault {
		expected = &frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{*expected, {Kind: frontend.KindUndefined}},
		}
	}
	return expected
}

func substitutePartialType(t *frontend.Type, subst map[string]frontend.Type) *frontend.Type {
	if t == nil || len(subst) == 0 {
		return t
	}
	if t.Kind == frontend.KindTypeParameter {
		if bound, ok := subst[t.Name]; ok {
			cp := bound
			return &cp
		}
		return t
	}
	out := *t
	if t.Key != nil {
		out.Key = substitutePartialType(t.Key, subst)
	}
	if t.Element != nil {
		out.Element = substitutePartialType(t.Element, subst)
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]frontend.Type, len(t.Elements))
		for i := range t.Elements {
			out.Elements[i] = *substitutePartialType(&t.Elements[i], subst)
		}
	}
	if len(t.Members) > 0 {
		out.Members = make([]frontend.Type, len(t.Members))
		for i := range t.Members {
			out.Members[i] = *substitutePartialType(&t.Members[i], subst)
		}
	}
	if len(t.TypeArgs) > 0 {
		out.TypeArgs = make([]frontend.Type, len(t.TypeArgs))
		for i := range t.TypeArgs {
			out.TypeArgs[i] = *substitutePartialType(&t.TypeArgs[i], subst)
		}
	}
	if len(t.Properties) > 0 {
		out.Properties = make([]frontend.Property, len(t.Properties))
		for i := range t.Properties {
			out.Properties[i] = t.Properties[i]
			out.Properties[i].Type = *substitutePartialType(&t.Properties[i].Type, subst)
		}
	}
	if len(t.Params) > 0 {
		out.Params = make([]frontend.Field, len(t.Params))
		for i := range t.Params {
			out.Params[i] = t.Params[i]
			out.Params[i].Type = *substitutePartialType(&t.Params[i].Type, subst)
		}
	}
	if t.Result != nil {
		out.Result = substitutePartialType(t.Result, subst)
	}
	return &out
}

func (c *checker) checkGenericSpreadCall(call *frontend.Call, decl *frontend.Declaration, typeParams []string, preSubst map[string]frontend.Type) {
	node := c.callNodes[call.Start]
	if node == nil || len(node.Children) < 2 {
		c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 含展开实参但缺少调用语法树节点，无法独立验证", decl.Name)
		return
	}
	args := node.Children[1:]
	params := make([]frontend.Type, 0, len(decl.Parameters))
	for _, pid := range decl.Parameters {
		pd, ok := c.decls[pid]
		if !ok || pd.Type == nil {
			return
		}
		pt := substitutePartialType(pd.Type, preSubst)
		params = append(params, *pt)
	}
	actuals := make([]frontend.Type, 0, len(args))
	for i := range args {
		at := args[i].Type
		if args[i].Kind == "SpreadElement" && len(args[i].Children) == 1 {
			at = args[i].Children[0].Type
		}
		if at == nil {
			return
		}
		actuals = append(actuals, *at)
	}
	subst, ok := c.facts.InferGenericCallTypeParams(decl, params, args, actuals, &call.Result, node.TypeArgs...)
	if !ok {
		c.report(call.Start, "sema.type-mismatch", "泛型展开调用 %q 的实参类型无法与形参签名统一", decl.Name)
		return
	}
	for k, v := range preSubst {
		if _, exists := subst[k]; !exists {
			subst[k] = v
		}
	}
	constraints := c.collectTypeParamConstraints(decl)
	for _, tp := range typeParams {
		bound, ok := subst[tp]
		if !ok {
			c.report(call.Start, "sema.unsupported-generic", "泛型展开调用 %q 无法推断类型参数 %q", decl.Name, tp)
			return
		}
		if constraint, has := constraints[tp]; has && constraint != nil {
			if instC, err := frontend.SubstituteType(constraint, subst); err == nil {
				if ev, err := c.eval.Evaluate(instC); err == nil && ev != nil {
					instC = ev
				}
				if !c.eval.AssignableToWithSubst(&bound, instC, subst) {
					c.report(call.Start, "sema.generic-constraint", "类型实参 %s 不满足 %q 中类型参数 %q 的约束 %s", bound.String(), decl.Name, tp, instC.String())
				}
			}
		}
	}
}

func (c *checker) checkGenericCallWithPreSubst(call *frontend.Call, decl *frontend.Declaration, typeParams []string, preSubst map[string]frontend.Type) {
	paramTypes := make([]frontend.Type, len(call.Arguments))
	hasConcreteMismatch := false
	for idx, argType := range call.Arguments {
		expected := substitutePartialType(c.expectedParamType(decl, idx), preSubst)
		if expected == nil {
			c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 第 %d 个形参缺少类型摘要，无法独立验证", decl.Name, idx+1)
			return
		}
		if !c.facts.ContainsTypeParameter(expected) {
			if !c.eval.AssignableTo(&argType, expected) {
				c.report(call.Start, "sema.type-mismatch", "调用 %q 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
					decl.Name, idx+1, argType.String(), expected.String())
				hasConcreteMismatch = true
			}
		}
		paramTypes[idx] = *expected
	}
	if hasConcreteMismatch {
		return
	}

	constraints := c.collectTypeParamConstraints(decl)
	subst, ok := c.inferGenericSubst(paramTypes, call.Arguments, typeParams, constraints, preSubst, decl.Result, &call.Result)
	if !ok {
		c.report(call.Start, "sema.type-mismatch", "泛型调用 %q 的实参类型无法与形参签名统一", decl.Name)
		return
	}

	for _, tp := range typeParams {
		if _, bound := subst[tp]; !bound {
			c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 无法推断类型参数 %q，独立语义检查不能静默跳过", decl.Name, tp)
			return
		}
	}

	// 检查类型参数约束（extends）。
	for _, tp := range typeParams {
		constraint, hasConstraint := constraints[tp]
		if !hasConstraint || constraint == nil {
			continue
		}
		instConstraint, err := frontend.SubstituteType(constraint, subst)
		if err != nil {
			c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 约束实例化失败：%v", decl.Name, err)
			return
		}
		if ev, err := c.eval.Evaluate(instConstraint); err == nil && ev != nil {
			instConstraint = ev
		}
		bound := subst[tp]
		if !c.eval.AssignableToWithSubst(&bound, instConstraint, subst) {
			c.report(call.Start, "sema.generic-constraint", "类型实参 %s 不满足 %q 中类型参数 %q 的约束 %s",
				bound.String(), decl.Name, tp, instConstraint.String())
		}
	}

	// 用推断出的类型实参实例化每个形参并核对实参可赋值性。
	for idx, argType := range call.Arguments {
		expected := &paramTypes[idx]
		instExpected, err := frontend.SubstituteType(expected, subst)
		if err != nil {
			c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 形参实例化失败：%v", decl.Name, err)
			return
		}
		if ev, err := c.eval.Evaluate(instExpected); err == nil && ev != nil {
			instExpected = ev
		}
		if !c.eval.AssignableToWithSubst(&argType, instExpected, subst) {
			c.report(call.Start, "sema.type-mismatch", "泛型调用 %q 第 %d 个实参类型 %s 不能赋值给实例化形参类型 %s",
				decl.Name, idx+1, argType.String(), instExpected.String())
		}
	}

	// 实例化返回类型并核对调用结果摘要（若非 void/any）。
	if decl.Result != nil && decl.Result.Kind != frontend.KindVoid && call.Result.Kind != "" && call.Result.Kind != frontend.KindAny && call.Result.Kind != frontend.KindVoid {
		instResult, err := frontend.SubstituteType(decl.Result, subst)
		if err != nil {
			c.report(call.Start, "sema.unsupported-generic", "泛型调用 %q 返回类型实例化失败：%v", decl.Name, err)
			return
		}
		if ev, err := c.eval.Evaluate(instResult); err == nil && ev != nil {
			instResult = ev
		}
		if !c.eval.AssignableTo(instResult, &call.Result) && !c.eval.AssignableToWithSubst(&call.Result, instResult, subst) {
			c.report(call.Start, "sema.type-mismatch", "泛型调用 %q 实例化返回类型 %s 与调用结果类型 %s 不兼容",
				decl.Name, instResult.String(), call.Result.String())
		}
	}
}

func widenLiteralType(t frontend.Type) frontend.Type {
	if !t.IsLiteral() {
		return t
	}
	switch t.Kind {
	case frontend.KindString, frontend.KindNumber, frontend.KindBoolean:
		t.Literal = ""
		t.HasLiteral = false
	}
	return t
}

func (c *checker) constraintRequiresLiteral(constraint *frontend.Type) bool {
	if constraint == nil {
		return false
	}
	r := c.eval.Resolve(constraint)
	if r == nil {
		return false
	}
	if r.IsLiteral() || len(r.LiteralValues) > 0 {
		return true
	}
	if r.Kind == frontend.KindUnion {
		for i := range r.Members {
			if c.constraintRequiresLiteral(&r.Members[i]) {
				return true
			}
		}
	}
	return false
}

func (c *checker) collectTypeParamConstraints(decl *frontend.Declaration) map[string]*frontend.Type {
	out := make(map[string]*frontend.Type)
	seenRef := make(map[int]bool)
	var walk func(*frontend.Type)
	walk = func(t *frontend.Type) {
		if t == nil {
			return
		}
		if t.Kind == frontend.KindRef {
			if c.facts == nil || t.Ref <= 0 || seenRef[t.Ref] {
				return
			}
			seenRef[t.Ref] = true
			if entry, ok := c.facts.TypeByRef(t.Ref); ok {
				walk(entry)
			}
			return
		}
		if t.Kind == frontend.KindTypeParameter && t.Name != "" && t.Constraint != nil {
			if _, exists := out[t.Name]; !exists {
				out[t.Name] = t.Constraint
			}
		}
		walk(t.Key)
		walk(t.Element)
		for i := range t.Elements {
			walk(&t.Elements[i])
		}
		for i := range t.Members {
			walk(&t.Members[i])
		}
		for i := range t.TypeArgs {
			walk(&t.TypeArgs[i])
		}
		for i := range t.Properties {
			walk(&t.Properties[i].Type)
		}
		for i := range t.Params {
			walk(&t.Params[i].Type)
		}
		walk(t.Result)
	}
	for _, pid := range decl.Parameters {
		if p, ok := c.decls[pid]; ok {
			walk(p.Type)
		}
	}
	walk(decl.Result)
	return out
}

func (c *checker) paramArity(decl *frontend.Declaration) (minArgs, maxArgs int, hasRest bool) {
	for _, pid := range decl.Parameters {
		p, ok := c.decls[pid]
		if !ok {
			continue
		}
		if p.Rest {
			hasRest = true
			continue
		}
		maxArgs++
		if !p.Optional && !p.HasDefault {
			minArgs++
		}
	}
	return minArgs, maxArgs, hasRest
}

func (c *checker) paramAt(decl *frontend.Declaration, index int) *frontend.Declaration {
	for i, pid := range decl.Parameters {
		p, ok := c.decls[pid]
		if !ok {
			continue
		}
		if p.Rest {
			return p
		}
		if i == index {
			return p
		}
	}
	return nil
}

func (c *checker) propagateModuleReadonlyTypes() {
	for pass := 0; pass < 4; pass++ {
		changed := false
		for i := range c.facts.Declarations {
			d := &c.facts.Declarations[i]
			if (d.Kind == frontend.DeclConst || d.Kind == frontend.DeclModuleLet || d.Kind == frontend.DeclVar) && d.Body != nil {
				if _, exists := c.moduleTypes[d.ID]; exists {
					continue
				}
				if initType := c.effectiveType(d.Body, c.moduleTypes); initType != nil && c.hasReadonlyPart(initType) {
					c.moduleTypes[d.ID] = initType
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
}

func (c *checker) checkDeclarations() {
	for i := range c.facts.Declarations {
		d := &c.facts.Declarations[i]
		prevClass := c.currentClass
		if d.Owner != 0 {
			c.currentClass = d.Owner
		} else {
			c.currentClass = 0
		}
		if d.Type != nil && !c.facts.ContainsTypeParameter(d.Type) {
			if _, err := c.eval.Evaluate(d.Type); err != nil {
				c.report(d.Start, evalErrorCode(err), "声明 %q 的类型求值失败：%v", d.Name, err)
			}
		}
		if (d.Kind == frontend.DeclConst || d.Kind == frontend.DeclModuleLet || d.Kind == frontend.DeclVar || d.Kind == frontend.DeclField || d.Kind == frontend.DeclStaticField) && d.Body != nil {
			c.checkNode(d.Body, nil, false, nil)
			if d.Type != nil && !c.facts.ContainsTypeParameter(d.Type) {
				if initType := c.effectiveType(d.Body, nil); initType != nil {
					if !c.eval.AssignableTo(initType, d.Type) {
						c.report(d.Start, "sema.type-mismatch", "不能将类型 %s 赋值给 %q（类型 %s）",
							initType.String(), d.Name, d.Type.String())
					}
				}
			}
		}
		if (d.Kind == frontend.DeclFunction || d.Kind == frontend.DeclMethod) && d.TypePredicate != nil {
			c.checkTypePredicate(d)
		}
		if d.Kind == frontend.DeclConstructor && d.Body != nil {
			prevCtor := c.inConstructor
			c.inConstructor = true
			c.checkNode(d.Body, &frontend.Type{Kind: frontend.KindVoid}, false, nil)
			c.inConstructor = prevCtor
		}
		if d.Kind == frontend.DeclStaticBlock && d.Body != nil {
			c.checkNode(d.Body, &frontend.Type{Kind: frontend.KindVoid}, false, nil)
		}
		if (d.Kind == frontend.DeclFunction || d.Kind == frontend.DeclMethod) && d.Body != nil {
			expectedRet := d.Result
			if d.Generator {
				expectedRet = &frontend.Type{Kind: frontend.KindVoid}
			} else if d.Async && expectedRet != nil {
				r := c.eval.Resolve(expectedRet)
				if r != nil && r.Kind == frontend.KindPromise {
					expectedRet = r.Element
				}
			}
			prevFn := c.inFunction
			c.inFunction = true
			c.checkNode(d.Body, expectedRet, d.Async, nil)
			c.inFunction = prevFn
			if expectedRet != nil && expectedRet.Kind != frontend.KindVoid && expectedRet.Kind != frontend.KindNever {
				if !c.definitelyTerminates(d.Body) {
					c.report(d.Start, "sema.missing-return", "函数 %q 声明返回 %s，但存在未返回路径", d.Name, expectedRet.String())
				}
			}
		}
		c.currentClass = prevClass
	}
}

func (c *checker) checkTypePredicate(d *frontend.Declaration) {
	tp := d.TypePredicate
	if tp == nil {
		return
	}
	switch tp.Kind {
	case "identifier":
		if d.Result != nil && c.eval.Resolve(d.Result).Kind != frontend.KindBoolean {
			c.report(d.Start, "sema.type-mismatch", "类型守卫 %q 的返回类型应为 boolean", d.Name)
		}
		if tp.ParameterIndex >= 0 && tp.ParameterIndex < len(d.Parameters) && tp.Type != nil {
			if paramDecl, ok := c.decls[d.Parameters[tp.ParameterIndex]]; ok && paramDecl.Type != nil {
				if !c.eval.AssignableTo(tp.Type, paramDecl.Type) {
					c.report(d.Start, "sema.invalid-type-predicate", "类型守卫 %q 的谓词目标类型 %s 必须可赋值给参数 %q 的类型 %s",
						d.Name, tp.Type.String(), paramDecl.Name, paramDecl.Type.String())
				}
			}
		}
	case "asserts-identifier":
		if d.Result != nil {
			rk := c.eval.Resolve(d.Result).Kind
			if rk != frontend.KindVoid && rk != frontend.KindNever {
				c.report(d.Start, "sema.type-mismatch", "断言函数 %q 的返回类型应为 void", d.Name)
			}
		}
		if tp.ParameterIndex >= 0 && tp.ParameterIndex < len(d.Parameters) && tp.Type != nil {
			if paramDecl, ok := c.decls[d.Parameters[tp.ParameterIndex]]; ok && paramDecl.Type != nil {
				if !c.eval.AssignableTo(tp.Type, paramDecl.Type) {
					c.report(d.Start, "sema.invalid-type-predicate", "断言函数 %q 的谓词目标类型 %s 必须可赋值给参数 %q 的类型 %s",
						d.Name, tp.Type.String(), paramDecl.Name, paramDecl.Type.String())
				}
			}
		}
	case "this":
		if d.Result != nil && c.eval.Resolve(d.Result).Kind != frontend.KindBoolean {
			c.report(d.Start, "sema.type-mismatch", "接收者类型守卫 %q 的返回类型应为 boolean", d.Name)
		}
	case "asserts-this":
		if d.Result != nil {
			rk := c.eval.Resolve(d.Result).Kind
			if rk != frontend.KindVoid && rk != frontend.KindNever {
				c.report(d.Start, "sema.type-mismatch", "接收者断言方法 %q 的返回类型应为 void", d.Name)
			}
		}
	}
}

func cloneNarrowEnv(env map[int]*frontend.Type) map[int]*frontend.Type {
	if len(env) == 0 {
		return make(map[int]*frontend.Type)
	}
	out := make(map[int]*frontend.Type, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}

func (c *checker) declaredTypeOf(id int) *frontend.Type {
	if d, ok := c.decls[id]; ok {
		return d.Type
	}
	return nil
}

// invalidateFlow 将变量的当前流敏感类型重置为声明类型，避免过期缩窄继续生效。
func (c *checker) invalidateFlow(env map[int]*frontend.Type, id int) {
	if env == nil || id <= 0 {
		return
	}
	if declType := c.declaredTypeOf(id); declType != nil {
		env[id] = declType
	} else {
		delete(env, id)
	}
}

func (c *checker) copyEnvInto(dst, src map[int]*frontend.Type) {
	if dst == nil {
		return
	}
	for k := range dst {
		delete(dst, k)
	}
	for k, v := range src {
		dst[k] = v
	}
}

func (c *checker) mergeFlowEnv(a, b map[int]*frontend.Type) map[int]*frontend.Type {
	out := make(map[int]*frontend.Type)
	keys := make(map[int]bool, len(a)+len(b))
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	for id := range keys {
		ta := a[id]
		if ta == nil {
			ta = c.declaredTypeOf(id)
		}
		tb := b[id]
		if tb == nil {
			tb = c.declaredTypeOf(id)
		}
		if ta == nil || tb == nil {
			if decl := c.declaredTypeOf(id); decl != nil {
				out[id] = decl
			}
			continue
		}
		if c.eval.sameExact(ta, tb) {
			out[id] = ta
			continue
		}
		merged, err := c.eval.evalUnion([]frontend.Type{*ta, *tb}, 0)
		if err != nil || merged == nil {
			if decl := c.declaredTypeOf(id); decl != nil {
				out[id] = decl
			}
			continue
		}
		out[id] = merged
	}
	return out
}

func rootIdentifierTarget(n *frontend.Node) int {
	for n != nil {
		switch n.Kind {
		case "Identifier":
			return n.Target
		case "PropertyAccessExpression", "ElementAccessExpression", "ParenthesizedExpression", "NonNullExpression":
			if len(n.Children) == 0 {
				return 0
			}
			n = &n.Children[0]
		default:
			return 0
		}
	}
	return 0
}

func collectAssignedTargets(n *frontend.Node, out map[int]bool) {
	if n == nil {
		return
	}
	switch n.Kind {
	case "BinaryExpression":
		if isAssignOperator(n.Op) && len(n.Children) >= 1 {
			if id := rootIdentifierTarget(&n.Children[0]); id > 0 {
				out[id] = true
			}
		}
	case "PrefixUnaryExpression", "PostfixUnaryExpression":
		if (n.Op == "++" || n.Op == "--") && len(n.Children) >= 1 {
			if id := rootIdentifierTarget(&n.Children[0]); id > 0 {
				out[id] = true
			}
		}
	}
	for i := range n.Children {
		collectAssignedTargets(&n.Children[i], out)
	}
}

func (c *checker) hasMultipleObjectBranches(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	r := c.eval.Resolve(t)
	if r == nil || r.Kind != frontend.KindUnion {
		return false
	}
	objCount := 0
	for i := range r.Members {
		m := c.eval.Resolve(&r.Members[i])
		if m != nil && (m.Kind == frontend.KindObject || m.Kind == frontend.KindArray || m.Kind == frontend.KindList || m.Kind == frontend.KindMap || m.Kind == frontend.KindSet) {
			objCount++
			if objCount >= 2 {
				return true
			}
		}
	}
	return false
}

func (c *checker) effectiveType(n *frontend.Node, env map[int]*frontend.Type) *frontend.Type {
	if n == nil {
		return nil
	}
	if (n.Kind == "SatisfiesExpression" || n.Kind == "ParenthesizedExpression") && len(n.Children) == 1 {
		if inner := c.effectiveType(&n.Children[0], env); inner != nil {
			return inner
		}
	}
	if n.Kind == "ObjectLiteralExpression" && len(n.Children) > 0 {
		if synth := c.effectiveObjectLiteralType(n, env); synth != nil {
			return synth
		}
	}
	if n.Kind == "PropertyAccessExpression" && len(n.Children) == 1 && n.Name != "" {
		if baseType := c.effectiveType(&n.Children[0], env); baseType != nil && c.hasReadonlyPart(baseType) {
			if base, err := c.eval.Evaluate(baseType); err == nil && base != nil && base.Kind == frontend.KindObject {
				for i := range base.Properties {
					if base.Properties[i].Name == n.Name {
						return &base.Properties[i].Type
					}
				}
			}
		}
	}
	if n.Kind == "ElementAccessExpression" && len(n.Children) >= 1 {
		if baseType := c.effectiveType(&n.Children[0], env); baseType != nil && c.hasReadonlyPart(baseType) {
			if base, err := c.eval.Evaluate(baseType); err == nil && base != nil && base.Kind == frontend.KindArray && base.Element != nil {
				return base.Element
			}
		}
	}
	if n.Kind == "Identifier" && n.Target > 0 {
		if t, ok := env[n.Target]; ok && t != nil {
			return t
		}
		if t, ok := c.moduleTypes[n.Target]; ok && t != nil {
			return t
		}
		if d, ok := c.decls[n.Target]; ok {
			if d.Kind == frontend.DeclClass && n.Type != nil {
				return n.Type
			}
			if d.Type != nil {
				return d.Type
			}
		}
		if n.Type != nil {
			return n.Type
		}
	}
	return n.Type
}

func (c *checker) extractNarrowings(cond *frontend.Node, env map[int]*frontend.Type) (thenEnv, elseEnv map[int]*frontend.Type) {
	thenEnv = cloneNarrowEnv(env)
	elseEnv = cloneNarrowEnv(env)
	if cond == nil {
		return thenEnv, elseEnv
	}
	switch cond.Kind {
	case "PrefixUnaryExpression":
		if cond.Op == "!" && len(cond.Children) == 1 {
			t, e := c.extractNarrowings(&cond.Children[0], env)
			return e, t
		}
	case "BinaryExpression":
		if len(cond.Children) != 2 {
			return thenEnv, elseEnv
		}
		lhs, rhs := &cond.Children[0], &cond.Children[1]
		switch cond.Op {
		case "&&":
			aThen, _ := c.extractNarrowings(lhs, env)
			bThen, _ := c.extractNarrowings(rhs, aThen)
			return bThen, elseEnv
		case "||":
			_, aElse := c.extractNarrowings(lhs, env)
			_, bElse := c.extractNarrowings(rhs, aElse)
			return thenEnv, bElse
		case "in":
			if targetID, matched, excluded, ok := c.matchInCheck(lhs, rhs, env); ok {
				thenEnv[targetID] = matched
				elseEnv[targetID] = excluded
				return thenEnv, elseEnv
			}
		case "instanceof":
			if targetID, targetType, ok := c.matchInstanceofCheck(lhs, rhs, env); ok {
				cur := c.currentDeclType(targetID, env)
				thenEnv[targetID] = c.eval.Narrow(cur, targetType)
				elseEnv[targetID] = c.eval.Exclude(cur, targetType)
				return thenEnv, elseEnv
			}
		case "===", "!==":
			neg := cond.Op == "!=="
			if targetID, targetType, ok := c.matchTypeofCheck(lhs, rhs); ok {
				cur := c.currentDeclType(targetID, env)
				if neg {
					thenEnv[targetID] = c.eval.Exclude(cur, targetType)
					elseEnv[targetID] = c.eval.Narrow(cur, targetType)
				} else {
					thenEnv[targetID] = c.eval.Narrow(cur, targetType)
					elseEnv[targetID] = c.eval.Exclude(cur, targetType)
				}
				return thenEnv, elseEnv
			}
			if targetID, nullType, ok := c.matchNullishCheck(lhs, rhs); ok {
				cur := c.currentDeclType(targetID, env)
				if neg {
					thenEnv[targetID] = c.eval.Exclude(cur, nullType)
					elseEnv[targetID] = c.eval.Narrow(cur, nullType)
				} else {
					thenEnv[targetID] = c.eval.Narrow(cur, nullType)
					elseEnv[targetID] = c.eval.Exclude(cur, nullType)
				}
				return thenEnv, elseEnv
			}
			if targetID, matched, excluded, ok := c.matchDiscriminantCheck(lhs, rhs, env); ok {
				if neg {
					thenEnv[targetID] = excluded
					elseEnv[targetID] = matched
				} else {
					thenEnv[targetID] = matched
					elseEnv[targetID] = excluded
				}
				return thenEnv, elseEnv
			}
		}
	case "CallExpression", "TaggedTemplateExpression":
		if len(cond.Children) >= 1 {
			var callee *frontend.Declaration
			calleeNode := &cond.Children[0]
			if calleeNode.Target > 0 {
				callee = c.decls[calleeNode.Target]
			} else if calleeNode.Kind == "PropertyAccessExpression" && calleeNode.Name != "" {
				if id := c.resolveCallDeclID(cond, env); id > 0 {
					callee = c.decls[id]
				}
				if callee == nil || callee.TypePredicate == nil {
					for i := range c.facts.Declarations {
						d := &c.facts.Declarations[i]
						if d.Kind == frontend.DeclMethod && d.Name == calleeNode.Name && d.TypePredicate != nil {
							callee = d
							break
						}
					}
				}
			}
			if callee != nil && callee.TypePredicate != nil {
				tp := callee.TypePredicate
				switch tp.Kind {
				case "identifier":
					if tp.Type != nil {
						argIdx := 1 + tp.ParameterIndex
						if argIdx < len(cond.Children) {
							arg := &cond.Children[argIdx]
							if arg.Kind == "Identifier" && arg.Target > 0 {
								cur := c.currentDeclType(arg.Target, env)
								thenEnv[arg.Target] = c.eval.Narrow(cur, tp.Type)
								elseEnv[arg.Target] = c.eval.Exclude(cur, tp.Type)
							}
						}
					}
				case "this":
					if tp.Type != nil && calleeNode.Kind == "PropertyAccessExpression" && len(calleeNode.Children) == 1 {
						recv := &calleeNode.Children[0]
						if recv.Kind == "Identifier" && recv.Target > 0 {
							cur := c.currentDeclType(recv.Target, env)
							thenEnv[recv.Target] = c.eval.Narrow(cur, tp.Type)
							elseEnv[recv.Target] = c.eval.Exclude(cur, tp.Type)
						}
					}
				}
			}
		}
	}
	return thenEnv, elseEnv
}

func (c *checker) currentDeclType(id int, env map[int]*frontend.Type) *frontend.Type {
	if t, ok := env[id]; ok && t != nil {
		return t
	}
	if d, ok := c.decls[id]; ok {
		return d.Type
	}
	return nil
}

func (c *checker) matchTypeofCheck(lhs, rhs *frontend.Node) (int, *frontend.Type, bool) {
	check := func(a, b *frontend.Node) (int, *frontend.Type, bool) {
		if a.Kind != "TypeOfExpression" || len(a.Children) != 1 {
			return 0, nil, false
		}
		idNode := &a.Children[0]
		if idNode.Kind != "Identifier" || idNode.Target <= 0 {
			return 0, nil, false
		}
		if b.Kind != "StringLiteral" && b.Kind != "NoSubstitutionTemplateLiteral" {
			return 0, nil, false
		}
		switch b.Name {
		case "string":
			return idNode.Target, &frontend.Type{Kind: frontend.KindString}, true
		case "number":
			return idNode.Target, &frontend.Type{Kind: frontend.KindNumber}, true
		case "boolean":
			return idNode.Target, &frontend.Type{Kind: frontend.KindBoolean}, true
		case "undefined":
			return idNode.Target, &frontend.Type{Kind: frontend.KindUndefined}, true
		}
		return 0, nil, false
	}
	if id, t, ok := check(lhs, rhs); ok {
		return id, t, true
	}
	return check(rhs, lhs)
}

func (c *checker) matchNullishCheck(lhs, rhs *frontend.Node) (int, *frontend.Type, bool) {
	check := func(a, b *frontend.Node) (int, *frontend.Type, bool) {
		if a.Kind != "Identifier" || a.Target <= 0 {
			return 0, nil, false
		}
		switch b.Kind {
		case "NullKeyword":
			return a.Target, &frontend.Type{Kind: frontend.KindNull}, true
		case "UndefinedKeyword":
			return a.Target, &frontend.Type{Kind: frontend.KindUndefined}, true
		case "Identifier":
			if b.Name == "undefined" && b.Target == 0 {
				return a.Target, &frontend.Type{Kind: frontend.KindUndefined}, true
			}
		}
		return 0, nil, false
	}
	if id, t, ok := check(lhs, rhs); ok {
		return id, t, true
	}
	return check(rhs, lhs)
}

func (c *checker) matchInstanceofCheck(lhs, rhs *frontend.Node, env map[int]*frontend.Type) (int, *frontend.Type, bool) {
	if lhs == nil || rhs == nil || lhs.Kind != "Identifier" || lhs.Target <= 0 {
		return 0, nil, false
	}
	if rhs.Target > 0 {
		if cls, ok := c.classesByID[rhs.Target]; ok && cls.Type != nil {
			return lhs.Target, cls.Type, true
		}
	}
	if rhs.Kind == "Identifier" {
		switch rhs.Name {
		case "Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError":
			return lhs.Target, &frontend.Type{Kind: frontend.KindError}, true
		}
	}
	if rhsType := c.effectiveType(rhs, env); rhsType != nil {
		if resolved := c.eval.Resolve(rhsType); resolved != nil {
			sigs := extractConstructSignatures(resolved)
			if len(sigs) > 0 {
				var results []frontend.Type
				for i := range sigs {
					if sigs[i].Result != nil {
						results = append(results, *sigs[i].Result)
					}
				}
				if len(results) == 1 {
					return lhs.Target, &results[0], true
				}
				if len(results) > 1 {
					return lhs.Target, &frontend.Type{Kind: frontend.KindUnion, Members: results}, true
				}
			}
		}
	}
	return 0, nil, false
}

func (c *checker) matchInCheck(lhs, rhs *frontend.Node, env map[int]*frontend.Type) (int, *frontend.Type, *frontend.Type, bool) {
	if lhs == nil || rhs == nil {
		return 0, nil, nil, false
	}
	if lhs.Kind != "StringLiteral" && lhs.Kind != "NoSubstitutionTemplateLiteral" {
		return 0, nil, nil, false
	}
	propName := lhs.Name
	if propName == "" || rhs.Kind != "Identifier" || rhs.Target <= 0 {
		return 0, nil, nil, false
	}
	cur := c.eval.Resolve(c.currentDeclType(rhs.Target, env))
	if cur == nil || cur.Kind != frontend.KindUnion {
		return 0, nil, nil, false
	}
	var matched, excluded []frontend.Type
	for i := range cur.Members {
		m := c.eval.Resolve(&cur.Members[i])
		if m == nil || m.Kind != frontend.KindObject {
			excluded = append(excluded, cur.Members[i])
			continue
		}
		hasProp := false
		isOptional := false
		for _, p := range m.Properties {
			if p.Name == propName {
				hasProp = true
				isOptional = p.Optional
				break
			}
		}
		if hasProp {
			matched = append(matched, cur.Members[i])
			if isOptional {
				excluded = append(excluded, cur.Members[i])
			}
		} else {
			excluded = append(excluded, cur.Members[i])
		}
	}
	if len(matched) == 0 {
		return 0, nil, nil, false
	}
	collapse := func(ms []frontend.Type) *frontend.Type {
		if len(ms) == 0 {
			return &frontend.Type{Kind: frontend.KindNever}
		}
		if len(ms) == 1 {
			cp := ms[0]
			return &cp
		}
		return &frontend.Type{Kind: frontend.KindUnion, Members: ms}
	}
	return rhs.Target, collapse(matched), collapse(excluded), true
}

func (c *checker) matchDiscriminantCheck(lhs, rhs *frontend.Node, env map[int]*frontend.Type) (int, *frontend.Type, *frontend.Type, bool) {
	check := func(a, b *frontend.Node) (int, *frontend.Type, *frontend.Type, bool) {
		if a.Kind != "PropertyAccessExpression" || a.Name == "" || len(a.Children) != 1 {
			return 0, nil, nil, false
		}
		obj := &a.Children[0]
		if obj.Kind != "Identifier" || obj.Target <= 0 {
			return 0, nil, nil, false
		}
		if b.Kind != "StringLiteral" && b.Kind != "NoSubstitutionTemplateLiteral" {
			return 0, nil, nil, false
		}
		cur := c.eval.Resolve(c.currentDeclType(obj.Target, env))
		if cur == nil || cur.Kind != frontend.KindUnion {
			return 0, nil, nil, false
		}
		var matched, excluded []frontend.Type
		for i := range cur.Members {
			m := c.eval.Resolve(&cur.Members[i])
			if m == nil || m.Kind != frontend.KindObject {
				excluded = append(excluded, cur.Members[i])
				continue
			}
			hit := false
			for _, p := range m.Properties {
				if p.Name == a.Name && p.Type.IsLiteral() && p.Type.Literal == b.Name {
					hit = true
					break
				}
			}
			if hit {
				matched = append(matched, cur.Members[i])
			} else {
				excluded = append(excluded, cur.Members[i])
			}
		}
		if len(matched) == 0 {
			return 0, nil, nil, false
		}
		collapse := func(ms []frontend.Type) *frontend.Type {
			if len(ms) == 0 {
				return &frontend.Type{Kind: frontend.KindNever}
			}
			if len(ms) == 1 {
				cp := ms[0]
				return &cp
			}
			return &frontend.Type{Kind: frontend.KindUnion, Members: ms}
		}
		return obj.Target, collapse(matched), collapse(excluded), true
	}
	if id, m, e, ok := check(lhs, rhs); ok {
		return id, m, e, true
	}
	return check(rhs, lhs)
}

func (c *checker) checkNode(n *frontend.Node, expectedRet *frontend.Type, isAsync bool, state *FlowState) {
	if n == nil {
		return
	}
	if state == nil {
		state = newFlowState()
	}
	env := state.Types
	switch n.Kind {
	case "LabeledStatement":
		if len(n.Children) >= 2 {
			inner := &n.Children[1]
			innerState := state.Clone()
			c.checkNode(inner, expectedRet, isAsync, innerState)
			if !innerState.Reachable && !c.definitelyTerminates(inner) {
				mut := make(map[int]bool)
				collectAssignedTargets(inner, mut)
				for id := range mut {
					c.invalidateFlow(state.Types, id)
				}
				state.Reachable = true
			} else {
				state.CopyFrom(innerState)
			}
		}
		return
	case "BreakStatement", "ContinueStatement":
		state.Reachable = false
		return
	case "ThrowStatement":
		for i := range n.Children {
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
		}
		state.Reachable = false
		return
	case "Identifier":
		if n.Target == 0 && n.Name != "" && !isKnownGlobalIdentifier(n.Name) && !c.isImportedLocal(n.Name) && !c.inArrowParams(n.Name) && !c.inCurrentEnum(n.Name) {
			c.report(n.Start, "sema.unresolved-identifier", "未解析的标识符 %q", n.Name)
		} else if n.Target > 0 {
			if assigned, tracked := state.Assigned[n.Target]; tracked && !assigned {
				if c.captureReads != nil && c.outerAssigned[n.Target] {
					c.captureReads = append(c.captureReads, UnassignedRead{Target: n.Target, Name: n.Name, Start: n.Start})
				} else {
					c.report(n.Start, "sema.definite-assignment", "变量 %q 在必然赋值前被读取", n.Name)
				}
			}
		}
		return
	case "VariableDeclarationList":
		if n.Op == "await-using" && !isAsync {
			c.report(n.Start, "sema.invalid-await", "await using 只能在 async 函数或异步生成器内部使用")
		}
		for i := range n.Children {
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
		}
		return
	case "VariableDeclaration":
		c.pendingClosure = nil
		for i := range n.Children {
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
		}
		initReads := c.pendingClosure
		c.pendingClosure = nil
		if n.Decl > 0 {
			if len(n.Children) == 0 {
				if targetDecl, ok := c.decls[n.Decl]; ok && (targetDecl.Kind == frontend.DeclLet || (targetDecl.Kind == frontend.DeclLocal && targetDecl.Mutable)) {
					state.Assigned[n.Decl] = false
				}
				delete(state.ClosureReads, n.Decl)
			} else if len(n.Children) == 1 {
				state.Assigned[n.Decl] = true
				if len(initReads) > 0 {
					state.ClosureReads[n.Decl] = initReads
				} else if n.Children[0].Kind == "Identifier" && n.Children[0].Target > 0 && len(state.ClosureReads[n.Children[0].Target]) > 0 {
					state.ClosureReads[n.Decl] = state.ClosureReads[n.Children[0].Target]
				} else {
					delete(state.ClosureReads, n.Decl)
				}
				initType := c.effectiveType(&n.Children[0], env)
				if initType != nil && c.hasReadonlyPart(initType) {
					env[n.Decl] = initType
				}
				if targetDecl, ok := c.decls[n.Decl]; ok && targetDecl.Type != nil {
					if initType != nil {
						if !c.eval.AssignableTo(initType, targetDecl.Type) {
							c.report(n.Start, "sema.type-mismatch", "不能将类型 %s 赋值给 %q（类型 %s）",
								initType.String(), targetDecl.Name, targetDecl.Type.String())
						}
					}
				}
			}
		}
		return
	case "Block":
		curState := state.Clone()
		// 预标记同块内所有 const/let 声明进入块首 TDZ（未赋值状态），并预收集同块提升函数的捕获依赖。
		c.premarkBlockTDZAndHoisted(n.Children, curState)
		for i := range n.Children {
			stmt := &n.Children[i]
			if !curState.Reachable {
				// 不可达代码仍需做静态类型与诊断检查，但绝不能改写主控制流的缩窄、赋值或可达性状态。
				deadState := curState.Clone()
				c.checkNode(stmt, expectedRet, isAsync, deadState)
				continue
			}
			c.checkNode(stmt, expectedRet, isAsync, curState)
			if c.definitelyTerminates(stmt) {
				curState.Reachable = false
			}
		}
		// 将块内对外部变量的流与赋值更新回传到外层状态（用于 if/loop/try 分支合并）。
		state.CopyFrom(curState)
		return
	case "IfStatement":
		if len(n.Children) >= 2 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			thenEnv, elseEnv := c.extractNarrowings(&n.Children[0], env)
			thenState := state.Clone()
			thenState.Types = thenEnv
			elseState := state.Clone()
			elseState.Types = elseEnv
			c.checkNode(&n.Children[1], expectedRet, isAsync, thenState)
			thenTerm := !thenState.Reachable || c.definitelyTerminates(&n.Children[1])
			elseTerm := false
			if len(n.Children) >= 3 {
				c.checkNode(&n.Children[2], expectedRet, isAsync, elseState)
				elseTerm = !elseState.Reachable || c.definitelyTerminates(&n.Children[2])
			}
			switch {
			case thenTerm && elseTerm:
				state.Reachable = false
			case thenTerm && !elseTerm:
				state.CopyFrom(elseState)
			case !thenTerm && elseTerm:
				state.CopyFrom(thenState)
			case !thenTerm && !elseTerm:
				c.copyEnvInto(env, c.mergeFlowEnv(thenState.Types, elseState.Types))
				state.Assigned = mergeAssigned(thenState.Assigned, elseState.Assigned)
				state.ClosureReads = mergeClosureReads(thenState.ClosureReads, elseState.ClosureReads)
				state.Reachable = true
			}
			return
		}
	case "TryStatement":
		if len(n.Children) >= 1 {
			tryBlock := &n.Children[0]
			var catchClause *frontend.Node
			var catchBlock *frontend.Node
			var finallyBlock *frontend.Node
			for i := 1; i < len(n.Children); i++ {
				ch := &n.Children[i]
				switch ch.Kind {
				case "CatchClause":
					catchClause = ch
					for j := range ch.Children {
						if ch.Children[j].Kind == "Block" {
							catchBlock = &ch.Children[j]
						}
					}
				case "Block":
					finallyBlock = ch
				}
			}

			preState := state.Clone()
			tryMutated := make(map[int]bool)
			collectAssignedTargets(tryBlock, tryMutated)

			tryState := preState.Clone()
			c.checkNode(tryBlock, expectedRet, isAsync, tryState)
			tryTerm := !tryState.Reachable || c.definitelyTerminates(tryBlock)

			var afterTryCatch *FlowState
			catchMutated := make(map[int]bool)
			if catchClause != nil {
				// 异常可能在 try 块任意语句抛出：catch 入口继承 preState（未赋值变量仍保持未赋值），
				// 并保守失效 try 块内可能已被改写变量的旧缩窄。
				catchState := preState.Clone()
				for id := range tryMutated {
					c.invalidateFlow(catchState.Types, id)
				}
				for j := range catchClause.Children {
					if catchClause.Children[j].Kind == "VariableDeclaration" && catchClause.Children[j].Decl > 0 {
						catchState.Assigned[catchClause.Children[j].Decl] = true
					}
				}
				if catchBlock != nil {
					collectAssignedTargets(catchBlock, catchMutated)
					c.checkNode(catchBlock, expectedRet, isAsync, catchState)
				}
				catchTerm := catchBlock != nil && (!catchState.Reachable || c.definitelyTerminates(catchBlock))
				switch {
				case tryTerm && catchTerm:
					afterTryCatch = preState.Clone()
					afterTryCatch.Reachable = false
				case tryTerm && !catchTerm:
					afterTryCatch = catchState
				case !tryTerm && catchTerm:
					afterTryCatch = tryState
				default:
					afterTryCatch = preState.Clone()
					afterTryCatch.Types = c.mergeFlowEnv(tryState.Types, catchState.Types)
					afterTryCatch.Assigned = mergeAssigned(tryState.Assigned, catchState.Assigned)
					afterTryCatch.ClosureReads = mergeClosureReads(tryState.ClosureReads, catchState.ClosureReads)
					afterTryCatch.Reachable = true
				}
			} else {
				afterTryCatch = tryState.Clone()
				if tryTerm {
					afterTryCatch.Reachable = false
				}
			}

			if finallyBlock != nil {
				// finally 无论 try/catch 是否抛错或提前返回都会执行：检查 finally 时保守基于 preState
				// 且失效 try/catch 内可能改写的变量缩窄，不假定 try/catch 中途一定完成了赋值。
				finallyState := preState.Clone()
				finallyState.Reachable = true
				for id := range tryMutated {
					c.invalidateFlow(finallyState.Types, id)
				}
				for id := range catchMutated {
					c.invalidateFlow(finallyState.Types, id)
				}
				c.checkNode(finallyBlock, expectedRet, isAsync, finallyState)
				finallyTerm := !finallyState.Reachable || c.definitelyTerminates(finallyBlock)
				if finallyTerm {
					state.CopyFrom(finallyState)
					state.Reachable = false
					return
				}
				finallyMutated := make(map[int]bool)
				collectAssignedTargets(finallyBlock, finallyMutated)
				merged := afterTryCatch.Clone()
				for id := range finallyMutated {
					if t, ok := finallyState.Types[id]; ok && t != nil {
						merged.Types[id] = t
					} else {
						c.invalidateFlow(merged.Types, id)
					}
				}
				for id, assigned := range finallyState.Assigned {
					if assigned {
						merged.Assigned[id] = true
					}
				}
				for id := range finallyMutated {
					if reads, ok := finallyState.ClosureReads[id]; ok {
						merged.ClosureReads[id] = reads
					} else {
						delete(merged.ClosureReads, id)
					}
				}
				merged.Reachable = afterTryCatch.Reachable && finallyState.Reachable
				state.CopyFrom(merged)
				return
			}

			state.CopyFrom(afterTryCatch)
			return
		}
	case "EnumDeclaration":
		if d, ok := c.decls[n.Decl]; ok && d.Kind == frontend.DeclEnum {
			prevEnum := c.currentEnum
			c.currentEnum = d
			for i := range d.EnumMembers {
				if d.EnumMembers[i].Init != nil {
					c.checkNode(d.EnumMembers[i].Init, nil, false, state)
				}
			}
			c.currentEnum = prevEnum
		}
		return
	case "SwitchStatement":
		if len(n.Children) >= 2 {
			disc := &n.Children[0]
			c.checkNode(disc, expectedRet, isAsync, state)
			groups := collectSwitchGroups(n)
			hasDefault := false
			var exitStates []*FlowState
			for gi := range groups {
				g := &groups[gi]
				if g.isDefault {
					hasDefault = true
				}
				for _, expr := range g.exprs {
					c.checkNode(expr, expectedRet, isAsync, state)
				}
				caseState := state.Clone()
				caseState.Types = c.narrowSwitchGroup(disc, g, state.Types)
				caseBroke := false
				caseTerminated := false
				for si := range g.stmts {
					stmt := &g.stmts[si]
					if !caseState.Reachable {
						deadState := caseState.Clone()
						c.checkNode(stmt, expectedRet, isAsync, deadState)
						continue
					}
					if stmt.Kind == "BreakStatement" {
						exitStates = append(exitStates, caseState.Clone())
						caseBroke = true
						caseState.Reachable = false
						continue
					}
					c.checkNode(stmt, expectedRet, isAsync, caseState)
					if c.definitelyTerminates(stmt) {
						caseTerminated = true
						caseState.Reachable = false
					}
				}
				if !caseBroke && !caseTerminated && caseState.Reachable {
					exitStates = append(exitStates, caseState.Clone())
				} else if !caseBroke && caseTerminated && containsSwitchBreak(g.stmts) {
					fallback := state.Clone()
					mut := make(map[int]bool)
					for si := range g.stmts {
						collectAssignedTargets(&g.stmts[si], mut)
					}
					for id := range mut {
						c.invalidateFlow(fallback.Types, id)
					}
					exitStates = append(exitStates, fallback)
				}
			}
			exhaustive := hasDefault || c.isExhaustiveSwitch(disc, groups)
			if !exhaustive {
				exitStates = append(exitStates, state.Clone())
			}
			if len(exitStates) == 0 {
				state.Reachable = false
			} else {
				merged := exitStates[0].Clone()
				for i := 1; i < len(exitStates); i++ {
					merged.Types = c.mergeFlowEnv(merged.Types, exitStates[i].Types)
					merged.Assigned = mergeAssigned(merged.Assigned, exitStates[i].Assigned)
					merged.ClosureReads = mergeClosureReads(merged.ClosureReads, exitStates[i].ClosureReads)
				}
				merged.Reachable = true
				state.CopyFrom(merged)
			}
			return
		}
	case "WhileStatement", "DoStatement", "ForStatement", "ForOfStatement", "ForInStatement":
		if n.Kind == "ForOfStatement" && n.Op == "await" && !isAsync {
			c.report(n.Start, "sema.invalid-await", "for await...of 只能在 async 函数或异步生成器内部使用")
		}
		// 循环体可能执行多次并改写变量；在进入条件/循环体前必须先失效循环内被写入变量的旧缩窄。
		mutated := make(map[int]bool)
		collectAssignedTargets(n, mutated)
		for id := range mutated {
			c.invalidateFlow(env, id)
		}
		loopState := state.Clone()
		if (n.Kind == "ForOfStatement" || n.Kind == "ForInStatement") && len(n.Children) >= 1 {
			// for (const x of xs) / for (const k in obj) 的迭代变量由循环本身初始化。
			markForOfDeclsAssigned(&n.Children[0], loopState.Assigned)
		}
		if n.Kind == "WhileStatement" && len(n.Children) >= 2 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, loopState)
			bodyState := loopState.Clone()
			bodyState.Types, _ = c.extractNarrowings(&n.Children[0], loopState.Types)
			c.checkNode(&n.Children[1], expectedRet, isAsync, bodyState)
			state.ClosureReads = mergeClosureReads(state.ClosureReads, bodyState.ClosureReads)
		} else if n.Kind == "DoStatement" && len(n.Children) >= 2 {
			// do { body } while (cond) 至少执行一次 body：若 body 内无提前 break 且必然赋值，则外层必然已赋值。
			bodyState := loopState.Clone()
			c.checkNode(&n.Children[0], expectedRet, isAsync, bodyState)
			c.checkNode(&n.Children[1], expectedRet, isAsync, bodyState)
			if !containsSwitchBreak([]frontend.Node{n.Children[0]}) {
				for id, assigned := range bodyState.Assigned {
					if assigned {
						state.Assigned[id] = true
					}
				}
				state.ClosureReads = bodyState.Clone().ClosureReads
			} else {
				state.ClosureReads = mergeClosureReads(state.ClosureReads, bodyState.ClosureReads)
			}
		} else if n.Kind == "ForStatement" {
			if fInit, fCond, fUpdate, fBody, ok := frontend.ParseForParts(n); ok {
				if fInit != nil {
					c.checkNode(fInit, expectedRet, isAsync, loopState)
				}
				bodyState := loopState.Clone()
				if fCond != nil {
					c.checkNode(fCond, expectedRet, isAsync, loopState)
					bodyState = loopState.Clone()
					bodyState.Types, _ = c.extractNarrowings(fCond, loopState.Types)
				}
				if fBody != nil {
					c.checkNode(fBody, expectedRet, isAsync, bodyState)
				}
				if fUpdate != nil {
					c.checkNode(fUpdate, expectedRet, isAsync, bodyState)
				}
				state.ClosureReads = mergeClosureReads(loopState.ClosureReads, bodyState.ClosureReads)
			} else {
				for i := range n.Children {
					c.checkNode(&n.Children[i], expectedRet, isAsync, loopState)
				}
				state.ClosureReads = mergeClosureReads(state.ClosureReads, loopState.ClosureReads)
			}
		} else {
			for i := range n.Children {
				if (n.Kind == "ForOfStatement" || n.Kind == "ForInStatement") && i == 0 {
					continue
				}
				c.checkNode(&n.Children[i], expectedRet, isAsync, loopState)
			}
			state.ClosureReads = mergeClosureReads(state.ClosureReads, loopState.ClosureReads)
		}
		// 循环结束后保守失效循环内可能被改写的变量缩窄。
		for id := range mutated {
			c.invalidateFlow(env, id)
		}
		return
	case "ParenthesizedExpression":
		if len(n.Children) == 1 {
			c.pendingClosure = nil
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			c.pendingClosure = c.exprClosureReads(&n.Children[0], state, c.pendingClosure)
			return
		}
	case "ConditionalExpression":
		if len(n.Children) == 3 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			thenEnv, elseEnv := c.extractNarrowings(&n.Children[0], env)
			thenState := state.Clone()
			thenState.Types = thenEnv
			elseState := state.Clone()
			elseState.Types = elseEnv
			c.pendingClosure = nil
			c.checkNode(&n.Children[1], expectedRet, isAsync, thenState)
			thenReads := c.exprClosureReads(&n.Children[1], thenState, c.pendingClosure)
			c.pendingClosure = nil
			c.checkNode(&n.Children[2], expectedRet, isAsync, elseState)
			elseReads := c.exprClosureReads(&n.Children[2], elseState, c.pendingClosure)
			c.pendingClosure = appendUniqueReads(append([]UnassignedRead(nil), thenReads...), elseReads)
			return
		}
	case "BinaryExpression":
		if n.Op == "&&" && len(n.Children) == 2 {
			c.pendingClosure = nil
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			lhsReads := c.exprClosureReads(&n.Children[0], state, c.pendingClosure)
			thenState := state.Clone()
			thenState.Types, _ = c.extractNarrowings(&n.Children[0], env)
			c.pendingClosure = nil
			c.checkNode(&n.Children[1], expectedRet, isAsync, thenState)
			rhsReads := c.exprClosureReads(&n.Children[1], thenState, c.pendingClosure)
			c.pendingClosure = appendUniqueReads(append([]UnassignedRead(nil), lhsReads...), rhsReads)
			return
		}
		if (n.Op == "||" || n.Op == "??") && len(n.Children) == 2 {
			c.pendingClosure = nil
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			lhsReads := c.exprClosureReads(&n.Children[0], state, c.pendingClosure)
			elseState := state.Clone()
			if n.Op == "||" {
				_, elseState.Types = c.extractNarrowings(&n.Children[0], env)
			}
			c.pendingClosure = nil
			c.checkNode(&n.Children[1], expectedRet, isAsync, elseState)
			rhsReads := c.exprClosureReads(&n.Children[1], elseState, c.pendingClosure)
			c.pendingClosure = appendUniqueReads(append([]UnassignedRead(nil), lhsReads...), rhsReads)
			return
		}
		if isAssignOperator(n.Op) && len(n.Children) >= 2 {
			lhs := &n.Children[0]
			rhs := &n.Children[1]
			isLogicalAssign := n.Op == "||=" || n.Op == "&&=" || n.Op == "??="
			if isLogicalAssign {
				// 短路逻辑复合赋值：先读取左值，右值仅在满足短路条件时求值。
				c.checkNode(lhs, expectedRet, isAsync, state)
				rhsState := state.Clone()
				c.checkNode(rhs, expectedRet, isAsync, rhsState)
				targetType := c.effectiveType(lhs, env)
				if lhs.Kind == "Identifier" && lhs.Target > 0 {
					if targetDecl, ok := c.decls[lhs.Target]; ok && targetDecl.Type != nil {
						targetType = targetDecl.Type
					}
				}
				rhsType := c.effectiveType(rhs, rhsState.Types)
				if targetType != nil && rhsType != nil && !c.isSkippableOperand(targetType) && !c.isSkippableOperand(rhsType) {
					if !c.eval.AssignableTo(rhsType, targetType) {
						c.report(n.Start, "sema.type-mismatch", "不能将类型 %s 通过 %q 赋值给类型 %s",
							rhsType.String(), n.Op, targetType.String())
					}
				}
			} else {
				// 先在当前环境下检查右值；对于直接赋值 `x = expr`，左值本身是写入点而非读取点。
				c.pendingClosure = nil
				c.checkNode(rhs, expectedRet, isAsync, state)
				rhsClosureReads := c.pendingClosure
				c.pendingClosure = nil
				if !(n.Op == "=" && lhs.Kind == "Identifier" && lhs.Target > 0) {
					c.checkNode(lhs, expectedRet, isAsync, state)
				}
				if n.Op != "=" {
					c.checkBinaryOperandTypes(n.Start, n.Op, c.effectiveType(lhs, env), c.effectiveType(rhs, env))
				}
				if lhs.Kind == "Identifier" && lhs.Target > 0 && n.Op == "=" {
					if len(rhsClosureReads) > 0 {
						state.ClosureReads[lhs.Target] = rhsClosureReads
					} else if rhs.Kind == "Identifier" && rhs.Target > 0 && len(state.ClosureReads[rhs.Target]) > 0 {
						state.ClosureReads[lhs.Target] = state.ClosureReads[rhs.Target]
					} else {
						delete(state.ClosureReads, lhs.Target)
					}
				} else if len(rhsClosureReads) > 0 {
					c.verifyClosureReads(rhsClosureReads, state)
				}
			}
			if lhs.Kind == "Identifier" && lhs.Target > 0 {
				if targetDecl, ok := c.decls[lhs.Target]; ok {
					if targetDecl.Kind == frontend.DeclConst || (targetDecl.Kind == frontend.DeclLocal && !targetDecl.Mutable) {
						c.report(n.Start, "sema.immutable-assign", "不能对不可变常量 %q 赋值", targetDecl.Name)
					} else if n.Op == "=" {
						state.Assigned[lhs.Target] = true
						rhsType := c.effectiveType(rhs, env)
						if targetDecl.Type != nil && rhsType != nil && !c.eval.AssignableTo(rhsType, targetDecl.Type) {
							c.report(n.Start, "sema.type-mismatch", "不能将类型 %s 赋值给 %q（类型 %s）",
								rhsType.String(), targetDecl.Name, targetDecl.Type.String())
							c.invalidateFlow(env, lhs.Target)
						} else if rhsType != nil {
							if targetDecl.Type != nil {
								c.checkReadonlyDrop(n.Start, rhsType, targetDecl.Type)
							}
							// 直接赋值且右值类型合法：将流敏感类型更新为右值类型，同时不改写 targetDecl.Type（声明类型）。
							env[lhs.Target] = rhsType
						} else {
							c.invalidateFlow(env, lhs.Target)
						}
					} else {
						// 复合赋值保守回退到声明类型。
						c.invalidateFlow(env, lhs.Target)
					}
				}
			} else if lhs.Kind == "PropertyAccessExpression" {
				c.checkPropertyWritable(n.Start, lhs, env)
				if rootID := rootIdentifierTarget(lhs); rootID > 0 {
					// 属性路径写入（如 pet.kind = "cat"）：保守失效根对象的既有缩窄。
					c.invalidateFlow(env, rootID)
				}
			} else if lhs.Kind == "ElementAccessExpression" {
				c.checkElementWritable(n.Start, lhs, env)
				if rootID := rootIdentifierTarget(lhs); rootID > 0 {
					c.invalidateFlow(env, rootID)
				}
			} else if rootID := rootIdentifierTarget(lhs); rootID > 0 {
				// 索引路径写入（如 arr[0] = x）：保守失效根对象的既有缩窄。
				c.invalidateFlow(env, rootID)
			}
			return
		}
		if len(n.Children) == 2 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			c.checkNode(&n.Children[1], expectedRet, isAsync, state)
			c.checkBinaryOperandTypes(n.Start, n.Op, c.effectiveType(&n.Children[0], env), c.effectiveType(&n.Children[1], env))
			return
		}
	case "PrefixUnaryExpression", "PostfixUnaryExpression":
		if (n.Op == "++" || n.Op == "--") && len(n.Children) >= 1 {
			target := &n.Children[0]
			c.checkNode(target, expectedRet, isAsync, state)
			if t := c.effectiveType(target, env); t != nil {
				c.checkNumericOperand(n.Start, n.Op, t)
			}
			if target.Kind == "Identifier" && target.Target > 0 {
				if targetDecl, ok := c.decls[target.Target]; ok {
					if targetDecl.Kind == frontend.DeclConst || (targetDecl.Kind == frontend.DeclLocal && !targetDecl.Mutable) {
						c.report(n.Start, "sema.immutable-assign", "不能对不可变常量 %q 执行 %s", targetDecl.Name, n.Op)
					}
				}
				c.invalidateFlow(env, target.Target)
			} else {
				if target.Kind == "PropertyAccessExpression" {
					c.checkPropertyWritable(n.Start, target, env)
				} else if target.Kind == "ElementAccessExpression" {
					c.checkElementWritable(n.Start, target, env)
				}
				if rootID := rootIdentifierTarget(target); rootID > 0 {
					c.invalidateFlow(env, rootID)
				}
			}
			return
		}
		if n.Kind == "PrefixUnaryExpression" && (n.Op == "-" || n.Op == "+" || n.Op == "~") && len(n.Children) >= 1 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			if t := c.effectiveType(&n.Children[0], env); t != nil {
				c.checkNumericOperand(n.Start, n.Op, t)
			}
			return
		}
	case "SatisfiesExpression":
		if len(n.Children) == 1 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			if n.TargetType != nil {
				target, err := c.eval.Evaluate(n.TargetType)
				if err != nil {
					c.report(n.Start, evalErrorCode(err), "satisfies 目标类型求值失败：%v", err)
				} else if target != nil {
					if exprType := c.effectiveType(&n.Children[0], env); exprType != nil {
						if !c.eval.AssignableTo(exprType, target) {
							c.report(n.Start, "sema.type-mismatch", "表达式类型 %s 不满足 satisfies 目标类型 %s", exprType.String(), target.String())
						}
					}
				}
			}
		}
		return
	case "AwaitExpression":
		if !isAsync {
			c.report(n.Start, "sema.invalid-await", "await 表达式只能在 async 函数内部使用")
		}
	case "ElementAccessExpression":
		if len(n.Children) >= 2 {
			c.checkNode(&n.Children[0], expectedRet, isAsync, state)
			c.checkNode(&n.Children[1], expectedRet, isAsync, state)
			c.checkElementAccess(n.Start, c.effectiveType(&n.Children[0], env), c.effectiveType(&n.Children[1], env))
			return
		}
	case "DebuggerStatement":
		return
	case "MetaProperty":
		if n.Name == "new.target" || n.Op == "new.target" {
			if !c.inConstructor && !c.inFunction {
				c.report(n.Start, "sema.invalid-new-target", "new.target 只能在类构造器或函数体内使用")
			}
		}
		return
	case "NewExpression":
		for i := range n.Children {
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
		}
		if len(n.Children) >= 1 {
			if n.Children[0].Target > 0 {
				if cls, ok := c.classesByID[n.Children[0].Target]; ok {
					c.checkNewClassExpression(n, cls, env)
					return
				}
			}
			c.checkDynamicNewExpression(n, env)
		}
		return
	case "CallExpression", "TaggedTemplateExpression":
		for i := range n.Children {
			c.pendingClosure = nil
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
			if len(c.pendingClosure) > 0 {
				reads := c.pendingClosure
				c.pendingClosure = nil
				c.verifyClosureReads(reads, state)
			}
			if n.Children[i].Kind == "Identifier" && n.Children[i].Target > 0 {
				c.verifyClosureReads(state.ClosureReads[n.Children[i].Target], state)
			}
		}
		if len(n.Children) >= 2 && n.Kind == "CallExpression" {
			var calleeType *frontend.Type
			if ct := c.effectiveType(&n.Children[0], env); ct != nil {
				calleeType = c.eval.Resolve(ct)
			}
			if (calleeType == nil || calleeType.Kind != frontend.KindFunction) && n.Children[0].Target > 0 {
				if d, ok := c.decls[n.Children[0].Target]; ok && d.Type != nil {
					calleeType = c.eval.Resolve(d.Type)
				}
			}
			if calleeType != nil && calleeType.Kind == frontend.KindFunction {
				for i := 1; i < len(n.Children) && i-1 < len(calleeType.Params); i++ {
					arg := &n.Children[i]
					argType := c.effectiveType(arg, env)
					c.checkReadonlyDrop(arg.Start, argType, &calleeType.Params[i-1].Type)
				}
			}
		}
		if len(n.Children) >= 1 && n.Children[0].Kind != "SuperKeyword" {
			if n.Children[0].Target > 0 {
				if cls, ok := c.classesByID[n.Children[0].Target]; ok {
					c.report(n.Start, "sema.not-callable", "类 %q 不能作为普通函数直接调用，必须使用 new", cls.Name)
				}
			} else if ct := c.effectiveType(&n.Children[0], env); ct != nil {
				c.checkExprCallable(n.Start, ct)
			}
		}
		// 结合静态效果分析（覆盖普通函数与类方法调用）：仅当被调函数/方法为类型守卫或静态纯函数时保留缩窄；
		// 否则保守失效可变对象实参与方法接收者对象的既有缩窄。
		preserveNarrowing := false
		var assertsDecl *frontend.Declaration
		if calleeID := c.resolveCallDeclID(n, env); calleeID > 0 {
			if callee, ok := c.decls[calleeID]; ok && callee.TypePredicate != nil {
				preserveNarrowing = true
				if callee.TypePredicate.Kind == "asserts-identifier" || callee.TypePredicate.Kind == "asserts-this" {
					assertsDecl = callee
				}
			} else if eff, ok := c.effects[calleeID]; ok && eff.IsPure() {
				preserveNarrowing = true
			}
		}
		if !preserveNarrowing {
			if len(n.Children) >= 1 && n.Children[0].Kind == "PropertyAccessExpression" && len(n.Children[0].Children) >= 1 {
				if recvID := rootIdentifierTarget(&n.Children[0].Children[0]); recvID > 0 {
					if c.hasMultipleObjectBranches(c.declaredTypeOf(recvID)) {
						c.invalidateFlow(env, recvID)
					}
				}
			}
			for i := 1; i < len(n.Children); i++ {
				arg := &n.Children[i]
				if arg.Kind == "Identifier" && arg.Target > 0 {
					if c.hasMultipleObjectBranches(c.declaredTypeOf(arg.Target)) {
						c.invalidateFlow(env, arg.Target)
					}
				}
			}
		}
		if assertsDecl != nil && assertsDecl.TypePredicate != nil {
			tp := assertsDecl.TypePredicate
			switch tp.Kind {
			case "asserts-identifier":
				argIdx := 1 + tp.ParameterIndex
				if argIdx < len(n.Children) {
					arg := &n.Children[argIdx]
					if tp.Type != nil {
						if arg.Kind == "Identifier" && arg.Target > 0 {
							cur := c.currentDeclType(arg.Target, env)
							env[arg.Target] = c.eval.Narrow(cur, tp.Type)
						}
					} else {
						thenEnv, _ := c.extractNarrowings(arg, env)
						c.copyEnvInto(env, thenEnv)
					}
				}
			case "asserts-this":
				if tp.Type != nil && len(n.Children) >= 1 && n.Children[0].Kind == "PropertyAccessExpression" && len(n.Children[0].Children) == 1 {
					recv := &n.Children[0].Children[0]
					if recv.Kind == "Identifier" && recv.Target > 0 {
						cur := c.currentDeclType(recv.Target, env)
						env[recv.Target] = c.eval.Narrow(cur, tp.Type)
					}
				}
			}
		}
		return
	case "ReturnStatement":
		for i := range n.Children {
			c.pendingClosure = nil
			c.checkNode(&n.Children[i], expectedRet, isAsync, state)
			if len(c.pendingClosure) > 0 {
				reads := c.pendingClosure
				c.pendingClosure = nil
				c.verifyClosureReads(reads, state)
			}
			if n.Children[i].Kind == "Identifier" && n.Children[i].Target > 0 {
				c.verifyClosureReads(state.ClosureReads[n.Children[i].Target], state)
			}
		}
		if expectedRet != nil {
			if len(n.Children) == 0 {
				if expectedRet.Kind != frontend.KindVoid && expectedRet.Kind != frontend.KindUndefined {
					c.report(n.Start, "sema.type-mismatch", "函数期望返回 %s，但 return 缺少返回值", expectedRet.String())
				}
			} else if got := c.effectiveType(&n.Children[0], env); got != nil {
				if expectedRet.Kind == frontend.KindVoid {
					if got.Kind != frontend.KindVoid && got.Kind != frontend.KindUndefined {
						c.report(n.Start, "sema.type-mismatch", "void 函数不能返回类型 %s 的值", got.String())
					}
				} else if !c.eval.AssignableTo(got, expectedRet) {
					c.report(n.Start, "sema.type-mismatch", "返回值类型 %s 不能赋值给声明返回类型 %s", got.String(), expectedRet.String())
				} else {
					c.checkReadonlyDrop(n.Start, got, expectedRet)
				}
			}
		}
		state.Reachable = false
		return
	case "PropertyAccessExpression":
		if n.Target > 0 {
			return
		}
		if len(n.Children) >= 1 && n.Name != "" {
			c.checkPrivateAccess(n.Start, n.Name)
			if n.Children[0].Kind == "Identifier" && n.Children[0].Target > 0 {
				if cls, ok := c.classesByID[n.Children[0].Target]; ok {
					if !c.hasClassStaticMember(cls.ID, n.Name) {
						c.report(n.Start, "sema.unknown-property", "类 %q 上不存在静态成员 %q", cls.Name, n.Name)
					}
					return
				}
			}
			if baseType := c.effectiveType(&n.Children[0], env); baseType != nil {
				base, err := c.eval.Evaluate(baseType)
				if err == nil && base != nil {
					if frontend.IsRegExpObjectType(base) && (n.Name == "source" || n.Name == "test") {
						return
					}
					if n.Op == "?." {
						base = c.eval.Exclude(base, &frontend.Type{Kind: frontend.KindNull})
						base = c.eval.Exclude(base, &frontend.Type{Kind: frontend.KindUndefined})
						if base != nil && base.Kind != frontend.KindNever {
							c.checkPropertyExists(n.Start, base, n.Name, n.Type)
						}
					} else {
						c.checkPropertyExists(n.Start, base, n.Name, n.Type)
					}
				}
			}
		}
	case "ArrowFunction", "FunctionExpression", "FunctionDeclaration", "MethodDeclaration", "GetAccessor", "SetAccessor":
		if n.Kind == "FunctionDeclaration" && n.Decl > 0 {
			state.Assigned[n.Decl] = true
		}
		var innerRet *frontend.Type
		params := make(map[string]bool)
		innerAsync := strings.Contains(n.Op, "async")
		innerGen := strings.Contains(n.Op, "*")
		if n.Type != nil {
			r := c.eval.Resolve(n.Type)
			if r != nil && r.Kind == frontend.KindFunction {
				innerRet = r.Result
				if innerGen {
					innerRet = &frontend.Type{Kind: frontend.KindVoid}
				} else if innerAsync && innerRet != nil {
					if pr := c.eval.Resolve(innerRet); pr != nil && pr.Kind == frontend.KindPromise {
						innerRet = pr.Element
					}
				}
				for _, p := range r.Params {
					if p.Name != "" {
						params[p.Name] = true
					}
				}
			}
		}
		c.arrowParams = append(c.arrowParams, params)
		// 闭包捕获的可变外层变量可能在闭包执行前被重新赋值，保守失效可变变量的既有缩窄。
		closureState := state.Clone()
		for id := range closureState.Types {
			if d, ok := c.decls[id]; ok {
				if d.Mutable || d.Kind == frontend.DeclParameter {
					c.invalidateFlow(closureState.Types, id)
				}
			}
		}
		prevFn := c.inFunction
		prevCap := c.captureReads
		prevOuter := c.outerAssigned
		prevPending := c.pendingClosure
		c.inFunction = true
		c.captureReads = []UnassignedRead{}
		outerSnap := make(map[int]bool, len(state.Assigned))
		for id := range state.Assigned {
			outerSnap[id] = true
		}
		c.outerAssigned = outerSnap
		c.pendingClosure = nil
		for i := range n.Children {
			c.checkNode(&n.Children[i], innerRet, innerAsync, closureState)
		}
		reads := c.captureReads
		c.captureReads = prevCap
		c.outerAssigned = prevOuter
		c.inFunction = prevFn
		c.arrowParams = c.arrowParams[:len(c.arrowParams)-1]
		if n.Kind == "FunctionDeclaration" && n.Decl > 0 {
			if len(reads) > 0 {
				state.ClosureReads[n.Decl] = reads
			} else {
				delete(state.ClosureReads, n.Decl)
			}
			c.pendingClosure = prevPending
		} else if prevCap != nil {
			for _, r := range reads {
				if prevOuter[r.Target] {
					c.captureReads = append(c.captureReads, r)
				}
			}
			c.pendingClosure = prevPending
		} else {
			c.pendingClosure = reads
		}
		return
	}

	for i := range n.Children {
		c.checkNode(&n.Children[i], expectedRet, isAsync, state)
	}
}

func (c *checker) hasClassMethod(className, methodName string) bool {
	if className == "" || methodName == "" {
		return false
	}
	for id, cls := range c.classesByID {
		if cls.Name != className && (cls.Type == nil || cls.Type.Name != className) {
			continue
		}
		visited := make(map[int]bool)
		curID := id
		for curID != 0 && !visited[curID] {
			visited[curID] = true
			for _, m := range c.classMembers[curID] {
				if m.Kind == frontend.DeclMethod && m.Accessor == "" && !m.Static && m.Name == methodName {
					return true
				}
			}
			cur := c.classesByID[curID]
			if cur == nil {
				break
			}
			curID = cur.BaseClass
		}
	}
	return false
}

func (c *checker) checkPropertyExists(start int, base *frontend.Type, propName string, propType *frontend.Type) {
	switch base.Kind {
	case frontend.KindUnknown:
		c.report(start, "sema.unknown-property", "类型为 unknown 的值必须先经类型缩窄，不能直接访问属性 %q", propName)
	case frontend.KindNull, frontend.KindUndefined, frontend.KindVoid:
		c.report(start, "sema.unknown-property", "不能在 %s 上访问属性 %q", base.String(), propName)
	case frontend.KindBoolean:
		if propName != "toString" && propName != "valueOf" {
			c.report(start, "sema.unknown-property", "类型 %s 上不存在属性 %q", base.String(), propName)
		}
	case frontend.KindNumber:
		if propName != "toFixed" && propName != "toString" && propName != "valueOf" {
			c.report(start, "sema.unknown-property", "类型 %s 上不存在属性 %q", base.String(), propName)
		}
	case frontend.KindGenerator, frontend.KindAsyncGenerator:
		if propName != "next" {
			c.report(start, "sema.unknown-property", "类型 %s 上不支持属性或方法 %q", base.String(), propName)
		}
	case frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindStringBuilder, frontend.KindBytes:
		c.report(start, "sema.unknown-property", "标准库句柄类型 %s 不支持属性或方法访问 %q", base.String(), propName)
	case frontend.KindObject:
		if len(base.Properties) == 0 || base.Name == "Math" {
			return
		}
		for i := range base.Properties {
			if base.Properties[i].Name == propName {
				return
			}
		}
		if c.hasClassMethod(base.Name, propName) {
			return
		}
		if base.Name != "" && c.classesByName[base.Name] == nil && propType != nil {
			if resolvedProp := c.eval.Resolve(propType); resolvedProp != nil && resolvedProp.Kind == frontend.KindFunction {
				return
			}
		}
		c.report(start, "sema.unknown-property", "类型 %s 上不存在属性 %q", base.String(), propName)
	case frontend.KindUnion:
		for i := range base.Members {
			m := c.eval.Resolve(&base.Members[i])
			if m == nil {
				continue
			}
			switch m.Kind {
			case frontend.KindNull, frontend.KindUndefined:
				c.report(start, "sema.unknown-property", "类型 %s 可能为 %s，无法访问属性 %q", base.String(), m.String(), propName)
				return
			case frontend.KindObject:
				if len(m.Properties) == 0 {
					continue
				}
				found := false
				for j := range m.Properties {
					if m.Properties[j].Name == propName {
						found = true
						break
					}
				}
				if !found {
					c.report(start, "sema.unknown-property", "类型 %s 上不存在属性 %q", base.String(), propName)
					return
				}
			}
		}
	}
}

func (c *checker) premarkBlockTDZAndHoisted(stmts []frontend.Node, state *FlowState) {
	if state == nil {
		return
	}
	// 1. 同块内所有 const / let 声明在执行到各自声明语句前处于未初始化（TDZ）状态。
	for i := range stmts {
		st := &stmts[i]
		if st.Kind != "VariableStatement" {
			continue
		}
		for j := range st.Children {
			list := &st.Children[j]
			if list.Kind != "VariableDeclarationList" {
				continue
			}
			for k := range list.Children {
				dn := &list.Children[k]
				if dn.Kind == "VariableDeclaration" && dn.Decl > 0 {
					if d, ok := c.decls[dn.Decl]; ok && (d.Kind == frontend.DeclLocal || d.Kind == frontend.DeclLet || d.Kind == frontend.DeclConst) {
						state.Assigned[dn.Decl] = false
					}
				}
			}
		}
	}
	// 2. 基于函数体控制流预收集同块提升 FunctionDeclaration「必须由调用者先初始化」的外部变量。
	type hoistedCallSite struct {
		callee   int
		assigned map[int]bool
	}
	type fnEntry struct {
		id    int
		node  *frontend.Node
		calls []hoistedCallSite
	}
	var fns []fnEntry
	fnIDs := make(map[int]bool)
	for i := range stmts {
		st := &stmts[i]
		if st.Kind == "FunctionDeclaration" && st.Decl > 0 {
			fns = append(fns, fnEntry{id: st.Decl, node: st})
			fnIDs[st.Decl] = true
		}
	}
	if len(fns) == 0 {
		return
	}
	trackedUnassigned := make(map[int]bool)
	for id, assigned := range state.Assigned {
		if !assigned {
			trackedUnassigned[id] = true
		}
	}
	cloneBoolMap := func(m map[int]bool) map[int]bool {
		out := make(map[int]bool, len(m))
		for k, v := range m {
			if v {
				out[k] = true
			}
		}
		return out
	}
	intersectBoolMap := func(a, b map[int]bool) map[int]bool {
		out := make(map[int]bool)
		for k, va := range a {
			if va && b[k] {
				out[k] = true
			}
		}
		return out
	}
	for idx := range fns {
		var direct []UnassignedRead
		var calls []hoistedCallSite
		selfID := fns[idx].id
		var walkExpr func(x *frontend.Node, assigned map[int]bool)
		var walkStmt func(x *frontend.Node, assigned map[int]bool) bool
		walkExpr = func(x *frontend.Node, assigned map[int]bool) {
			if x == nil {
				return
			}
			switch x.Kind {
			case "ArrowFunction", "FunctionExpression", "FunctionDeclaration":
				// 嵌套闭包内部赋值不会让外层函数必然赋值，但读取仍沿用外层当前已赋值集合。
				sub := cloneBoolMap(assigned)
				for i := range x.Children {
					walkStmt(&x.Children[i], sub)
				}
				return
			case "BinaryExpression":
				if x.Op == "=" && len(x.Children) == 2 {
					walkExpr(&x.Children[1], assigned)
					if x.Children[0].Kind == "Identifier" && x.Children[0].Target > 0 {
						assigned[x.Children[0].Target] = true
						return
					}
					walkExpr(&x.Children[0], assigned)
					return
				}
				if (x.Op == "&&" || x.Op == "||" || x.Op == "??") && len(x.Children) == 2 {
					walkExpr(&x.Children[0], assigned)
					rhsA := cloneBoolMap(assigned)
					walkExpr(&x.Children[1], rhsA)
					return
				}
			case "ConditionalExpression":
				if len(x.Children) == 3 {
					walkExpr(&x.Children[0], assigned)
					thenA := cloneBoolMap(assigned)
					walkExpr(&x.Children[1], thenA)
					elseA := cloneBoolMap(assigned)
					walkExpr(&x.Children[2], elseA)
					merged := intersectBoolMap(thenA, elseA)
					for k := range assigned {
						delete(assigned, k)
					}
					for k, v := range merged {
						assigned[k] = v
					}
					return
				}
			case "Identifier":
				if x.Target > 0 {
					if fnIDs[x.Target] && x.Target != selfID {
						calls = append(calls, hoistedCallSite{callee: x.Target, assigned: cloneBoolMap(assigned)})
					}
					if trackedUnassigned[x.Target] && !assigned[x.Target] {
						direct = appendUniqueReads(direct, []UnassignedRead{{Target: x.Target, Name: x.Name, Start: x.Start}})
					}
				}
				return
			}
			for i := range x.Children {
				walkExpr(&x.Children[i], assigned)
			}
		}
		walkStmt = func(x *frontend.Node, assigned map[int]bool) bool {
			if x == nil {
				return false
			}
			switch x.Kind {
			case "Block":
				for i := range x.Children {
					if walkStmt(&x.Children[i], assigned) {
						return true
					}
				}
				return false
			case "IfStatement":
				if len(x.Children) >= 2 {
					walkExpr(&x.Children[0], assigned)
					thenA := cloneBoolMap(assigned)
					thenTerm := walkStmt(&x.Children[1], thenA)
					elseA := cloneBoolMap(assigned)
					elseTerm := false
					if len(x.Children) >= 3 {
						elseTerm = walkStmt(&x.Children[2], elseA)
					}
					if thenTerm && elseTerm {
						return true
					}
					var next map[int]bool
					switch {
					case thenTerm:
						next = elseA
					case elseTerm:
						next = thenA
					default:
						next = intersectBoolMap(thenA, elseA)
					}
					for k := range assigned {
						delete(assigned, k)
					}
					for k, v := range next {
						assigned[k] = v
					}
					return false
				}
			case "WhileStatement":
				if len(x.Children) >= 2 {
					walkExpr(&x.Children[0], assigned)
					bodyA := cloneBoolMap(assigned)
					walkStmt(&x.Children[1], bodyA)
					return false
				}
			case "DoStatement":
				if len(x.Children) >= 2 {
					bodyA := cloneBoolMap(assigned)
					term := walkStmt(&x.Children[0], bodyA)
					walkExpr(&x.Children[1], bodyA)
					if !containsSwitchBreak([]frontend.Node{x.Children[0]}) {
						for k, v := range bodyA {
							if v {
								assigned[k] = true
							}
						}
					}
					return term
				}
			case "ForStatement":
				if fInit, fCond, fUpdate, fBody, ok := frontend.ParseForParts(x); ok {
					if fInit != nil {
						walkStmt(fInit, assigned)
					}
					if fCond != nil {
						walkExpr(fCond, assigned)
					}
					bodyA := cloneBoolMap(assigned)
					if fBody != nil {
						walkStmt(fBody, bodyA)
					}
					if fUpdate != nil {
						walkExpr(fUpdate, bodyA)
					}
					return false
				}
			case "ForOfStatement", "ForInStatement":
				bodyA := cloneBoolMap(assigned)
				for i := range x.Children {
					walkStmt(&x.Children[i], bodyA)
				}
				return false
			case "TryStatement":
				if len(x.Children) >= 1 {
					tryA := cloneBoolMap(assigned)
					walkStmt(&x.Children[0], tryA)
					for i := 1; i < len(x.Children); i++ {
						ch := &x.Children[i]
						if ch.Kind == "CatchClause" {
							catchA := cloneBoolMap(assigned)
							walkStmt(ch, catchA)
						} else {
							walkStmt(ch, assigned)
						}
					}
					return false
				}
			case "SwitchStatement":
				if len(x.Children) >= 1 {
					walkExpr(&x.Children[0], assigned)
					for i := 1; i < len(x.Children); i++ {
						caseA := cloneBoolMap(assigned)
						walkStmt(&x.Children[i], caseA)
					}
					return false
				}
			case "ReturnStatement", "ThrowStatement":
				for i := range x.Children {
					walkExpr(&x.Children[i], assigned)
				}
				return true
			default:
				walkExpr(x, assigned)
				return false
			}
			return false
		}
		assigned := make(map[int]bool)
		for i := range fns[idx].node.Children {
			walkStmt(&fns[idx].node.Children[i], assigned)
		}
		fns[idx].calls = calls
		if len(direct) > 0 {
			state.ClosureReads[fns[idx].id] = direct
		}
	}
	// 传递闭合：若提升函数 A 调用提升函数 B，仅继承在调用点尚未被 A 必然赋值的外部变量需求。
	changed := true
	for changed {
		changed = false
		for _, f := range fns {
			for _, cs := range f.calls {
				for _, r := range state.ClosureReads[cs.callee] {
					if cs.assigned[r.Target] {
						continue
					}
					before := len(state.ClosureReads[f.id])
					state.ClosureReads[f.id] = appendUniqueReads(state.ClosureReads[f.id], []UnassignedRead{r})
					if len(state.ClosureReads[f.id]) > before {
						changed = true
					}
				}
			}
		}
	}
}

func appendUniqueReads(dst, src []UnassignedRead) []UnassignedRead {
	for _, r := range src {
		dup := false
		for _, ex := range dst {
			if ex.Target == r.Target && ex.Start == r.Start {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, r)
		}
	}
	return dst
}

func (c *checker) exprClosureReads(n *frontend.Node, state *FlowState, pending []UnassignedRead) []UnassignedRead {
	if len(pending) > 0 {
		return pending
	}
	if n != nil && n.Kind == "Identifier" && n.Target > 0 && state != nil {
		return state.ClosureReads[n.Target]
	}
	return nil
}

func (c *checker) effectiveObjectLiteralType(n *frontend.Node, env map[int]*frontend.Type) *frontend.Type {
	type propSlot struct {
		name string
		typ  frontend.Type
	}
	var order []string
	slots := make(map[string]propSlot)
	setProp := func(name string, t *frontend.Type) {
		if name == "" || t == nil {
			return
		}
		if _, exists := slots[name]; !exists {
			order = append(order, name)
		}
		slots[name] = propSlot{name: name, typ: *t}
	}
	for i := range n.Children {
		ch := &n.Children[i]
		switch ch.Kind {
		case "SpreadAssignment":
			if len(ch.Children) != 1 {
				continue
			}
			srcType := c.effectiveType(&ch.Children[0], env)
			if srcType == nil {
				continue
			}
			srcObj, err := c.eval.Evaluate(srcType)
			if err != nil || srcObj == nil || srcObj.Kind != frontend.KindObject {
				continue
			}
			for j := range srcObj.Properties {
				sp := &srcObj.Properties[j]
				// 浅展开可使外层属性可写，但共享子对象的只读约束必须完整保留。
				setProp(sp.Name, &sp.Type)
			}
		case "PropertyAssignment":
			if len(ch.Children) == 1 {
				setProp(ch.Name, c.effectiveType(&ch.Children[0], env))
			}
		case "ShorthandPropertyAssignment":
			var vt *frontend.Type
			if len(ch.Children) == 1 {
				vt = c.effectiveType(&ch.Children[0], env)
			} else if ch.Target > 0 {
				if t, ok := env[ch.Target]; ok && t != nil {
					vt = t
				} else if t, ok := c.moduleTypes[ch.Target]; ok && t != nil {
					vt = t
				} else if d, ok := c.decls[ch.Target]; ok && d.Type != nil {
					vt = d.Type
				}
			}
			if vt == nil {
				vt = ch.Type
			}
			setProp(ch.Name, vt)
		}
	}
	hasNestedReadonly := false
	for _, name := range order {
		s := slots[name]
		if c.hasReadonlyPart(&s.typ) {
			hasNestedReadonly = true
			break
		}
	}
	if !hasNestedReadonly {
		return nil
	}
	props := make([]frontend.Property, 0, len(order))
	for _, name := range order {
		s := slots[name]
		props = append(props, frontend.Property{
			Name:     name,
			Type:     s.typ,
			Readonly: false,
		})
	}
	return &frontend.Type{Kind: frontend.KindObject, Properties: props}
}

func (c *checker) verifyClosureReads(reads []UnassignedRead, state *FlowState) {
	if len(reads) == 0 || state == nil {
		return
	}
	for _, r := range reads {
		if assigned, tracked := state.Assigned[r.Target]; tracked && !assigned {
			if c.captureReads != nil && c.outerAssigned[r.Target] {
				c.captureReads = append(c.captureReads, r)
			} else {
				c.report(r.Start, "sema.definite-assignment", "变量 %q 在必然赋值前被读取", r.Name)
			}
		}
	}
}

func (c *checker) hasReadonlyPart(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	u := c.eval.Resolve(t)
	if u == nil {
		return false
	}
	switch u.Kind {
	case frontend.KindArray, frontend.KindTuple:
		if u.ReadonlyMod == "readonly" {
			return true
		}
		if u.Element != nil && c.hasReadonlyPart(u.Element) {
			return true
		}
		for i := range u.Elements {
			if c.hasReadonlyPart(&u.Elements[i]) {
				return true
			}
		}
	case frontend.KindObject:
		for i := range u.Properties {
			if u.Properties[i].Readonly || c.hasReadonlyPart(&u.Properties[i].Type) {
				return true
			}
		}
	case frontend.KindUnion:
		for i := range u.Members {
			if c.hasReadonlyPart(&u.Members[i]) {
				return true
			}
		}
	}
	return false
}

func (c *checker) checkReadonlyDrop(start int, src, dst *frontend.Type) {
	if msg, dropped := c.findReadonlyDrop(src, dst); dropped {
		c.report(start, "sema.readonly-assign", "%s", msg)
	}
}

func (c *checker) findReadonlyDrop(src, dst *frontend.Type) (string, bool) {
	if src == nil || dst == nil || !c.hasReadonlyPart(src) {
		return "", false
	}
	uSrc, err1 := c.eval.Evaluate(src)
	uDst, err2 := c.eval.Evaluate(dst)
	if err1 != nil || err2 != nil || uSrc == nil || uDst == nil {
		return "", false
	}
	if uSrc.Kind == frontend.KindUnion {
		for i := range uSrc.Members {
			if msg, dropped := c.findReadonlyDrop(&uSrc.Members[i], uDst); dropped {
				return msg, true
			}
		}
		return "", false
	}
	if uDst.Kind == frontend.KindUnion {
		matchedAny := false
		firstMsg := ""
		for i := range uDst.Members {
			m := &uDst.Members[i]
			if !c.eval.AssignableTo(uSrc, m) {
				continue
			}
			matchedAny = true
			msg, dropped := c.findReadonlyDrop(uSrc, m)
			if !dropped {
				return "", false
			}
			if firstMsg == "" {
				firstMsg = msg
			}
		}
		if matchedAny && firstMsg != "" {
			return firstMsg, true
		}
		return "", false
	}
	switch uSrc.Kind {
	case frontend.KindObject:
		if uDst.Kind != frontend.KindObject {
			return "", false
		}
		srcProps := make(map[string]*frontend.Property, len(uSrc.Properties))
		for i := range uSrc.Properties {
			srcProps[uSrc.Properties[i].Name] = &uSrc.Properties[i]
		}
		for i := range uDst.Properties {
			dp := &uDst.Properties[i]
			sp := srcProps[dp.Name]
			if sp == nil {
				continue
			}
			if sp.Readonly && !dp.Readonly {
				return fmt.Sprintf("不能将包含只读属性 %q 的值传递给可变目标类型", dp.Name), true
			}
			if msg, dropped := c.findReadonlyDrop(&sp.Type, &dp.Type); dropped {
				return msg, true
			}
		}
	case frontend.KindArray:
		if uDst.Kind == frontend.KindArray {
			if uSrc.ReadonlyMod == "readonly" && uDst.ReadonlyMod != "readonly" {
				return "不能将只读数组传递给可变数组目标类型", true
			}
			return c.findReadonlyDrop(uSrc.Element, uDst.Element)
		}
	case frontend.KindTuple:
		if uDst.Kind == frontend.KindTuple {
			if uSrc.ReadonlyMod == "readonly" && uDst.ReadonlyMod != "readonly" {
				return "不能将只读元组传递给可变元组目标类型", true
			}
			for i := 0; i < len(uSrc.Elements) && i < len(uDst.Elements); i++ {
				if msg, dropped := c.findReadonlyDrop(&uSrc.Elements[i], &uDst.Elements[i]); dropped {
					return msg, true
				}
			}
		} else if uDst.Kind == frontend.KindArray {
			if uSrc.ReadonlyMod == "readonly" && uDst.ReadonlyMod != "readonly" {
				return "不能将只读元组传递给可变数组目标类型", true
			}
			for i := range uSrc.Elements {
				if msg, dropped := c.findReadonlyDrop(&uSrc.Elements[i], uDst.Element); dropped {
					return msg, true
				}
			}
		}
	}
	return "", false
}

func (c *checker) checkElementWritable(start int, elemAccess *frontend.Node, env map[int]*frontend.Type) {
	if elemAccess == nil || len(elemAccess.Children) < 1 {
		return
	}
	if c.isJSONImportNode(&elemAccess.Children[0]) {
		c.report(start, "sema.readonly-assign", "不能对只读 JSON 导入模块的元素赋值")
		return
	}
	baseType := c.effectiveType(&elemAccess.Children[0], env)
	if baseType == nil {
		return
	}
	base, err := c.eval.Evaluate(baseType)
	if err != nil || base == nil {
		return
	}
	if (base.Kind == frontend.KindArray || base.Kind == frontend.KindTuple) && base.ReadonlyMod == "readonly" {
		c.report(start, "sema.readonly-assign", "不能对只读数组或元组元素赋值")
	}
}

func (c *checker) isJSONImportNode(n *frontend.Node) bool {
	cur := n
	for cur != nil {
		switch cur.Kind {
		case "PropertyAccessExpression", "ElementAccessExpression", "ParenthesizedExpression":
			if len(cur.Children) == 0 {
				return false
			}
			cur = &cur.Children[0]
		case "Identifier":
			// 若存在绑定 ID，仅当该绑定声明本身来自 .json 模块时才判定为 JSON 导入；绝不按同名误判局部遮蔽变量。
			if cur.Target > 0 {
				if d, ok := c.decls[cur.Target]; ok && strings.HasSuffix(strings.ToLower(d.Module), ".json") {
					return true
				}
				return false
			}
			if cur.Name != "" && !c.inArrowParams(cur.Name) && c.facts != nil {
				for i := range c.facts.Imports {
					imp := &c.facts.Imports[i]
					if imp.Local == cur.Name && strings.HasSuffix(strings.ToLower(imp.Module), ".json") {
						return true
					}
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

func (c *checker) checkPropertyWritable(start int, propAccess *frontend.Node, env map[int]*frontend.Type) {
	if propAccess == nil || len(propAccess.Children) < 1 || propAccess.Name == "" {
		return
	}
	if c.inConstructor && propAccess.Children[0].Kind == "ThisKeyword" {
		return
	}
	if c.isJSONImportNode(&propAccess.Children[0]) {
		c.report(start, "sema.readonly-assign", "不能对只读属性 %q 赋值", propAccess.Name)
		return
	}
	baseType := c.effectiveType(&propAccess.Children[0], env)
	if baseType == nil {
		return
	}
	base, err := c.eval.Evaluate(baseType)
	if err != nil || base == nil {
		return
	}
	checkObj := func(obj *frontend.Type) bool {
		if obj == nil || obj.Kind != frontend.KindObject {
			return false
		}
		for i := range obj.Properties {
			if obj.Properties[i].Name == propAccess.Name && obj.Properties[i].Readonly {
				c.report(start, "sema.readonly-assign", "不能对只读属性 %q 赋值", propAccess.Name)
				return true
			}
		}
		return false
	}
	switch base.Kind {
	case frontend.KindObject:
		checkObj(base)
	case frontend.KindUnion:
		for i := range base.Members {
			if checkObj(c.eval.Resolve(&base.Members[i])) {
				return
			}
		}
	}
}

func isAssignOperator(op string) bool {
	switch op {
	case "=", "+=", "-=", "*=", "/=", "%=", "**=", "&=", "|=", "^=", "<<=", ">>=", ">>>=", "&&=", "||=", "??=":
		return true
	}
	return false
}

type switchBranchGroup struct {
	exprs     []*frontend.Node
	stmts     []frontend.Node
	isDefault bool
}

func collectSwitchGroups(sw *frontend.Node) []switchBranchGroup {
	if sw == nil || len(sw.Children) < 2 {
		return nil
	}
	var clauses []frontend.Node
	if sw.Children[1].Kind == "CaseBlock" {
		clauses = sw.Children[1].Children
	} else {
		clauses = sw.Children[1:]
	}
	var groups []switchBranchGroup
	var pendingExprs []*frontend.Node
	pendingDefault := false
	for i := range clauses {
		cl := &clauses[i]
		var stmts []frontend.Node
		switch cl.Kind {
		case "CaseClause":
			if len(cl.Children) == 0 {
				continue
			}
			pendingExprs = append(pendingExprs, &cl.Children[0])
			stmts = cl.Children[1:]
		case "DefaultClause":
			pendingDefault = true
			stmts = cl.Children
		default:
			continue
		}
		if len(stmts) > 0 || i == len(clauses)-1 {
			groups = append(groups, switchBranchGroup{
				exprs:     pendingExprs,
				stmts:     stmts,
				isDefault: pendingDefault,
			})
			pendingExprs = nil
			pendingDefault = false
		}
	}
	return groups
}

func switchCaseLiteral(e *frontend.Node) (string, bool) {
	if e == nil {
		return "", false
	}
	switch e.Kind {
	case "TrueKeyword":
		return "true", true
	case "FalseKeyword":
		return "false", true
	case "StringLiteral", "NoSubstitutionTemplateLiteral":
		return e.Name, true
	case "NumericLiteral":
		if e.Type != nil && e.Type.IsLiteral() {
			return e.Type.Literal, true
		}
		if e.Name != "" {
			return e.Name, true
		}
	}
	if e.Type != nil && e.Type.IsLiteral() {
		return e.Type.Literal, true
	}
	return "", false
}

func (c *checker) narrowSwitchGroup(disc *frontend.Node, g *switchBranchGroup, env map[int]*frontend.Type) map[int]*frontend.Type {
	out := cloneNarrowEnv(env)
	if disc == nil || g == nil || g.isDefault || len(g.exprs) == 0 {
		return out
	}
	// 1. 判别联合字段 switch (e.kind)
	if disc.Kind == "PropertyAccessExpression" && disc.Name != "" && len(disc.Children) == 1 {
		obj := &disc.Children[0]
		if obj.Kind == "Identifier" && obj.Target > 0 {
			cur := c.eval.Resolve(c.currentDeclType(obj.Target, env))
			if cur != nil && cur.Kind == frontend.KindUnion {
				lits := make(map[string]bool, len(g.exprs))
				for _, e := range g.exprs {
					if v, ok := switchCaseLiteral(e); ok {
						lits[v] = true
					}
				}
				var matched []frontend.Type
				for i := range cur.Members {
					m := c.eval.Resolve(&cur.Members[i])
					if m == nil || m.Kind != frontend.KindObject {
						continue
					}
					for _, p := range m.Properties {
						if p.Name == disc.Name && p.Type.IsLiteral() && lits[p.Type.Literal] {
							matched = append(matched, cur.Members[i])
							break
						}
					}
				}
				if len(matched) == 1 {
					cp := matched[0]
					out[obj.Target] = &cp
				} else if len(matched) > 1 {
					out[obj.Target] = &frontend.Type{Kind: frontend.KindUnion, Members: matched}
				}
			}
		}
		return out
	}
	// 2. typeof 判别 switch (typeof v)
	if disc.Kind == "TypeOfExpression" && len(disc.Children) == 1 {
		idNode := &disc.Children[0]
		if idNode.Kind == "Identifier" && idNode.Target > 0 {
			cur := c.currentDeclType(idNode.Target, env)
			var targets []frontend.Type
			for _, e := range g.exprs {
				if v, ok := switchCaseLiteral(e); ok {
					switch v {
					case "string":
						targets = append(targets, frontend.Type{Kind: frontend.KindString})
					case "number":
						targets = append(targets, frontend.Type{Kind: frontend.KindNumber})
					case "boolean":
						targets = append(targets, frontend.Type{Kind: frontend.KindBoolean})
					case "undefined":
						targets = append(targets, frontend.Type{Kind: frontend.KindUndefined})
					}
				}
			}
			if len(targets) == 1 {
				out[idNode.Target] = c.eval.Narrow(cur, &targets[0])
			} else if len(targets) > 1 {
				out[idNode.Target] = c.eval.Narrow(cur, &frontend.Type{Kind: frontend.KindUnion, Members: targets})
			}
		}
	}
	return out
}

func (c *checker) isExhaustiveSwitch(disc *frontend.Node, groups []switchBranchGroup) bool {
	if disc == nil {
		return false
	}
	seen := make(map[string]bool)
	for i := range groups {
		for _, e := range groups[i].exprs {
			if lit, ok := switchCaseLiteral(e); ok {
				seen[lit] = true
			}
		}
	}
	if len(seen) == 0 {
		return false
	}
	// 1. switch (typeof v)
	if disc.Kind == "TypeOfExpression" && len(disc.Children) == 1 {
		opType := c.eval.Resolve(c.effectiveType(&disc.Children[0], nil))
		if opType == nil {
			return false
		}
		checkTag := func(t *frontend.Type) bool {
			r := c.eval.Resolve(t)
			if r == nil {
				return false
			}
			switch r.Kind {
			case frontend.KindString:
				return seen["string"]
			case frontend.KindNumber:
				return seen["number"]
			case frontend.KindBoolean:
				return seen["boolean"]
			case frontend.KindUndefined:
				return seen["undefined"]
			case frontend.KindFunction:
				return seen["function"]
			case frontend.KindObject, frontend.KindArray, frontend.KindNull:
				return seen["object"]
			default:
				return false
			}
		}
		if opType.Kind == frontend.KindUnion {
			for i := range opType.Members {
				if !checkTag(&opType.Members[i]) {
					return false
				}
			}
			return len(opType.Members) > 0
		}
		return checkTag(opType)
	}
	// 2. 判别联合字段 switch (e.kind)
	if disc.Kind == "PropertyAccessExpression" && disc.Name != "" && len(disc.Children) == 1 {
		baseType := c.eval.Resolve(c.effectiveType(&disc.Children[0], nil))
		if baseType != nil && baseType.Kind == frontend.KindUnion && len(baseType.Members) > 0 {
			allCovered := true
			for i := range baseType.Members {
				m := c.eval.Resolve(&baseType.Members[i])
				if m == nil || m.Kind != frontend.KindObject {
					allCovered = false
					break
				}
				hit := false
				for _, p := range m.Properties {
					if p.Name == disc.Name && p.Type.IsLiteral() && seen[p.Type.Literal] {
						hit = true
						break
					}
				}
				if !hit {
					allCovered = false
					break
				}
			}
			if allCovered {
				return true
			}
		}
	}
	// 3. 判别表达式本身为 boolean 或全字面量联合（如 Color = "red"|"green"|"blue", Bit = 0|1）
	discType := c.eval.Resolve(c.effectiveType(disc, nil))
	if discType == nil {
		return false
	}
	if discType.Kind == frontend.KindBoolean {
		if discType.IsLiteral() {
			return seen[discType.Literal]
		}
		return seen["true"] && seen["false"]
	}
	if discType.IsLiteral() {
		return seen[discType.Literal]
	}
	if len(discType.LiteralValues) > 0 {
		for _, v := range discType.LiteralValues {
			if !seen[v] {
				return false
			}
		}
		return true
	}
	if discType.Kind == frontend.KindUnion && len(discType.Members) > 0 {
		for i := range discType.Members {
			m := c.eval.Resolve(&discType.Members[i])
			if m == nil {
				return false
			}
			if m.Kind == frontend.KindBoolean && !m.IsLiteral() {
				if !seen["true"] || !seen["false"] {
					return false
				}
				continue
			}
			if !m.IsLiteral() || !seen[m.Literal] {
				return false
			}
		}
		return true
	}
	return false
}

// definitelyTerminates 判断语句或代码块是否在所有控制流路径上必然 return 或 throw。
func (c *checker) definitelyTerminates(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case "ReturnStatement", "ThrowStatement":
		return true
	case "Block":
		for i := range n.Children {
			if c.definitelyTerminates(&n.Children[i]) {
				return true
			}
		}
		return false
	case "DoStatement":
		// do { body } while (cond) 至少执行一次，若循环体必然终止则整体必然终止。
		if len(n.Children) >= 1 {
			return c.definitelyTerminates(&n.Children[0])
		}
		return false
	case "IfStatement":
		if len(n.Children) < 3 {
			return false
		}
		return c.definitelyTerminates(&n.Children[1]) && c.definitelyTerminates(&n.Children[2])
	case "TryStatement":
		if len(n.Children) == 0 {
			return false
		}
		tryTerm := c.definitelyTerminates(&n.Children[0])
		hasCatch := false
		catchTerm := false
		finallyTerm := false
		for i := 1; i < len(n.Children); i++ {
			ch := &n.Children[i]
			switch ch.Kind {
			case "CatchClause":
				hasCatch = true
				for j := range ch.Children {
					if ch.Children[j].Kind == "Block" {
						catchTerm = c.definitelyTerminates(&ch.Children[j])
					}
				}
			case "Block":
				finallyTerm = c.definitelyTerminates(ch)
			}
		}
		if finallyTerm {
			return true
		}
		if hasCatch {
			return tryTerm && catchTerm
		}
		return tryTerm
	case "SwitchStatement":
		groups := collectSwitchGroups(n)
		if len(groups) == 0 {
			return false
		}
		hasDefault := false
		for i := range groups {
			if groups[i].isDefault {
				hasDefault = true
			}
			groupTerm := false
			for j := range groups[i].stmts {
				if c.definitelyTerminates(&groups[i].stmts[j]) {
					groupTerm = true
					break
				}
			}
			if !groupTerm {
				return false
			}
		}
		if hasDefault {
			return true
		}
		if len(n.Children) >= 1 {
			return c.isExhaustiveSwitch(&n.Children[0], groups)
		}
		return false
	}
	return false
}

func (c *checker) checkNewClassExpression(n *frontend.Node, cls *frontend.Declaration, env map[int]*frontend.Type) {
	if cls.Abstract {
		c.report(n.Start, "sema.abstract-instantiation", "不能实例化抽象类 %q", cls.Name)
		return
	}
	var classSubst map[string]frontend.Type
	if cls.Type != nil && n.Type != nil && c.facts.ContainsTypeParameter(cls.Type) && !c.facts.ContainsTypeParameter(n.Type) {
		if subst, ok := c.facts.InferTypeParams([]frontend.Type{*cls.Type}, []frontend.Type{*n.Type}); ok && len(subst) > 0 {
			classSubst = subst
			constraints := make(map[string]*frontend.Type)
			seenRef := make(map[int]bool)
			var walkConstraint func(*frontend.Type)
			walkConstraint = func(t *frontend.Type) {
				if t == nil {
					return
				}
				if t.Kind == frontend.KindRef {
					if c.facts == nil || t.Ref <= 0 || seenRef[t.Ref] {
						return
					}
					seenRef[t.Ref] = true
					if entry, ok := c.facts.TypeByRef(t.Ref); ok {
						walkConstraint(entry)
					}
					return
				}
				if t.Kind == frontend.KindTypeParameter && t.Name != "" && t.Constraint != nil {
					if _, exists := constraints[t.Name]; !exists {
						constraints[t.Name] = t.Constraint
					}
				}
				walkConstraint(t.Key)
				walkConstraint(t.Element)
				for i := range t.Elements {
					walkConstraint(&t.Elements[i])
				}
				for i := range t.Members {
					walkConstraint(&t.Members[i])
				}
				for i := range t.TypeArgs {
					walkConstraint(&t.TypeArgs[i])
				}
				for i := range t.Properties {
					walkConstraint(&t.Properties[i].Type)
				}
				for i := range t.Params {
					walkConstraint(&t.Params[i].Type)
				}
				walkConstraint(t.Result)
			}
			walkConstraint(cls.Type)
			for tp, constraint := range constraints {
				bound, ok := classSubst[tp]
				if !ok || constraint == nil {
					continue
				}
				instConstraint := substitutePartialType(constraint, classSubst)
				if !c.facts.ContainsTypeParameter(instConstraint) && !c.eval.AssignableTo(&bound, instConstraint) {
					c.report(n.Start, "sema.generic-constraint", "类型实参 %s 不满足类 %q 中类型参数 %q 的约束 %s",
						bound.String(), cls.Name, tp, instConstraint.String())
				}
			}
		}
	}
	ctor := c.findConstructorChain(cls.ID)
	if ctor == nil {
		return
	}
	args := n.Children[1:]
	minArgs, maxArgs, hasRest := c.paramArity(ctor)
	if len(args) < minArgs || (!hasRest && len(args) > maxArgs) {
		c.report(n.Start, "sema.arg-count", "new %s(...) 期望 %d..%d 个实参，实际传入 %d 个", cls.Name, minArgs, maxArgs, len(args))
		return
	}
	for i := range args {
		expected := substitutePartialType(c.expectedParamType(ctor, i), classSubst)
		if expected == nil || c.facts.ContainsTypeParameter(expected) {
			continue
		}
		got := c.effectiveType(&args[i], env)
		if got != nil && !c.eval.AssignableTo(got, expected) {
			c.report(n.Start, "sema.type-mismatch", "new %s(...) 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
				cls.Name, i+1, got.String(), expected.String())
		}
	}
}
