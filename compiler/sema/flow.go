package sema

import (
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// EffectSet 表示函数或语句块在 Tynel 静态效果分析下的效果集合。
type EffectSet uint32

const (
	EffectNone   EffectSet = 0
	EffectMutate EffectSet = 1 << iota // 修改参数/对象属性/数组元素或外部可变状态
	EffectThrow                        // 可能抛出异常（throw 或调用可能抛错的函数）
	EffectAsync                        // 包含异步挂起（async / await）
	EffectIO                           // 外部 I/O（console、@tynel/fs、@tynel/net、@tynel/io、@tynel/process）
)

// Has 判断当前效果集合是否包含指定效果掩码。
func (e EffectSet) Has(flag EffectSet) bool {
	return e&flag == flag
}

// IsPure 判断函数是否无状态修改且无外部 I/O。
func (e EffectSet) IsPure() bool {
	return e&(EffectMutate|EffectIO) == 0
}

func (e EffectSet) String() string {
	if e == EffectNone {
		return "pure"
	}
	var parts []string
	if e.Has(EffectMutate) {
		parts = append(parts, "mutate")
	}
	if e.Has(EffectThrow) {
		parts = append(parts, "throw")
	}
	if e.Has(EffectAsync) {
		parts = append(parts, "async")
	}
	if e.Has(EffectIO) {
		parts = append(parts, "io")
	}
	return strings.Join(parts, "|")
}

// UnassignedRead 记录闭包体内捕获到的尚未必然赋值外层变量读取点。
type UnassignedRead struct {
	Target int
	Name   string
	Start  int
}

// FlowState 封装单个控制流点上的流敏感类型、确定性赋值状态、闭包捕获需求与可达性。
// DeclaredType 永远保存在 checker.decls 中不可变，FlowState 仅追踪动态收窄与赋值事实。
type FlowState struct {
	Types        map[int]*frontend.Type
	Assigned     map[int]bool             // 追踪尚未必然赋值的局部/块级变量：false=尚未赋值，true=已赋值
	ClosureReads map[int][]UnassignedRead // 变量/函数 declID -> 当前绑定的函数值依赖的未赋值外层变量读取
	Reachable    bool
}

func newFlowState() *FlowState {
	return &FlowState{
		Types:        make(map[int]*frontend.Type),
		Assigned:     make(map[int]bool),
		ClosureReads: make(map[int][]UnassignedRead),
		Reachable:    true,
	}
}

func (fs *FlowState) Clone() *FlowState {
	if fs == nil {
		return newFlowState()
	}
	out := &FlowState{
		Types:        make(map[int]*frontend.Type, len(fs.Types)),
		Assigned:     make(map[int]bool, len(fs.Assigned)),
		ClosureReads: make(map[int][]UnassignedRead, len(fs.ClosureReads)),
		Reachable:    fs.Reachable,
	}
	for k, v := range fs.Types {
		out.Types[k] = v
	}
	for k, v := range fs.Assigned {
		out.Assigned[k] = v
	}
	for k, v := range fs.ClosureReads {
		if len(v) > 0 {
			cp := make([]UnassignedRead, len(v))
			copy(cp, v)
			out.ClosureReads[k] = cp
		}
	}
	return out
}

func (fs *FlowState) CopyFrom(src *FlowState) {
	if fs == nil || src == nil {
		return
	}
	for k := range fs.Types {
		delete(fs.Types, k)
	}
	for k, v := range src.Types {
		fs.Types[k] = v
	}
	for k := range fs.Assigned {
		delete(fs.Assigned, k)
	}
	for k, v := range src.Assigned {
		fs.Assigned[k] = v
	}
	for k := range fs.ClosureReads {
		delete(fs.ClosureReads, k)
	}
	for k, v := range src.ClosureReads {
		if len(v) > 0 {
			cp := make([]UnassignedRead, len(v))
			copy(cp, v)
			fs.ClosureReads[k] = cp
		}
	}
	fs.Reachable = src.Reachable
}

// mergeAssigned 合并两条控制流路径的确定性赋值集合：仅当两条路径都必然赋值时结果才为 true。
func mergeAssigned(a, b map[int]bool) map[int]bool {
	out := make(map[int]bool, len(a)+len(b))
	keys := make(map[int]bool, len(a)+len(b))
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	for id := range keys {
		va, oka := a[id]
		vb, okb := b[id]
		if oka && okb {
			out[id] = va && vb
		} else if oka {
			out[id] = va
		} else {
			out[id] = vb
		}
	}
	return out
}

// mergeClosureReads 合并两条控制流路径上函数变量可能持有的闭包捕获需求（保守并集）。
func mergeClosureReads(a, b map[int][]UnassignedRead) map[int][]UnassignedRead {
	out := make(map[int][]UnassignedRead, len(a)+len(b))
	addAll := func(m map[int][]UnassignedRead) {
		for id, reads := range m {
			for _, r := range reads {
				dup := false
				for _, ex := range out[id] {
					if ex.Target == r.Target && ex.Start == r.Start {
						dup = true
						break
					}
				}
				if !dup {
					out[id] = append(out[id], r)
				}
			}
		}
	}
	addAll(a)
	addAll(b)
	return out
}

// AnalyzeEffects 对模块内所有函数、方法与构造器执行过程内与模块内调用图不动点效果分析
// （覆盖普通函数调用、类实例/静态方法调用、虚方法子类覆写传播、构造器调用与未知动态调用的保守处理）。
func AnalyzeEffects(facts *frontend.Facts) map[int]EffectSet {
	out := make(map[int]EffectSet)
	if facts == nil {
		return out
	}
	decls := make(map[int]*frontend.Declaration, len(facts.Declarations))
	classesByName := make(map[string]*frontend.Declaration)
	classesByID := make(map[int]*frontend.Declaration)
	classMembers := make(map[int][]*frontend.Declaration)
	classCtors := make(map[int]int)
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		decls[d.ID] = d
		switch d.Kind {
		case frontend.DeclClass:
			classesByID[d.ID] = d
			if d.Name != "" {
				classesByName[d.Name] = d
			}
		case frontend.DeclConstructor:
			if d.Owner != 0 {
				classMembers[d.Owner] = append(classMembers[d.Owner], d)
				classCtors[d.Owner] = d.ID
			}
		case frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField, frontend.DeclStaticBlock:
			if d.Owner != 0 {
				classMembers[d.Owner] = append(classMembers[d.Owner], d)
			}
		}
	}

	// 建立类继承下的虚方法覆写表：调用基类方法时，保守并入所有子类同名覆写方法的效果。
	methodOverrides := make(map[int][]int)
	for _, d := range decls {
		if d.Kind != frontend.DeclMethod || d.Static || d.Owner == 0 {
			continue
		}
		cls := classesByID[d.Owner]
		if cls == nil || cls.BaseClass == 0 {
			continue
		}
		visited := make(map[int]bool)
		curID := cls.BaseClass
		for curID != 0 && !visited[curID] {
			visited[curID] = true
			for _, m := range classMembers[curID] {
				if m.Kind == frontend.DeclMethod && m.Accessor == d.Accessor && !m.Static && m.Name == d.Name {
					methodOverrides[m.ID] = append(methodOverrides[m.ID], d.ID)
				}
			}
			anc := classesByID[curID]
			if anc == nil {
				break
			}
			curID = anc.BaseClass
		}
	}

	// 从 facts.Calls 按调用起始位置索引已解析目标与标准库模块，补足方法调用的绑定信息。
	callCalleeByStart := make(map[int]int)
	callStdlibByStart := make(map[int]string)
	for i := range facts.Calls {
		call := &facts.Calls[i]
		if call.Start <= 0 {
			continue
		}
		if call.Callee > 0 {
			callCalleeByStart[call.Start] = call.Callee
		} else if call.CalleeModule != "" {
			callStdlibByStart[call.Start] = call.CalleeModule
		}
	}

	findClassMethod := func(classID int, name string, static bool) int {
		visited := make(map[int]bool)
		curID := classID
		for curID != 0 && !visited[curID] {
			visited[curID] = true
			for _, m := range classMembers[curID] {
				if m.Kind == frontend.DeclMethod && m.Accessor == "" && m.Static == static && m.Name == name {
					return m.ID
				}
			}
			anc := classesByID[curID]
			if anc == nil {
				break
			}
			curID = anc.BaseClass
		}
		return 0
	}

	resolveCallTarget := func(ownerClassID int, callNode *frontend.Node) int {
		if callNode == nil || len(callNode.Children) == 0 {
			return 0
		}
		callee := &callNode.Children[0]
		if callee.Target > 0 {
			return callee.Target
		}
		if callNode.Start > 0 {
			if id := callCalleeByStart[callNode.Start]; id > 0 {
				return id
			}
		}
		if callee.Kind == "PropertyAccessExpression" && callee.Name != "" && len(callee.Children) >= 1 {
			recv := &callee.Children[0]
			if recv.Kind == "ThisKeyword" && ownerClassID != 0 {
				return findClassMethod(ownerClassID, callee.Name, false)
			}
			if recv.Kind == "SuperKeyword" && ownerClassID != 0 {
				if cls := classesByID[ownerClassID]; cls != nil && cls.BaseClass != 0 {
					return findClassMethod(cls.BaseClass, callee.Name, false)
				}
			}
			if recv.Target > 0 {
				if rd, ok := decls[recv.Target]; ok {
					if rd.Kind == frontend.DeclClass {
						return findClassMethod(rd.ID, callee.Name, true)
					}
					if rd.Type != nil && rd.Type.Name != "" {
						if cls := classesByName[rd.Type.Name]; cls != nil {
							return findClassMethod(cls.ID, callee.Name, false)
						}
					}
				}
			}
			if recv.Type != nil && recv.Type.Name != "" {
				if cls := classesByName[recv.Type.Name]; cls != nil {
					return findClassMethod(cls.ID, callee.Name, false)
				}
			}
		}
		return 0
	}

	edges := make(map[int][]int)
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		if d.Kind != frontend.DeclFunction && d.Kind != frontend.DeclMethod && d.Kind != frontend.DeclConstructor {
			continue
		}
		var eff EffectSet
		if d.Async {
			eff |= EffectAsync
		}
		if d.Body == nil {
			// 无函数体（外部声明或桩函数）保守视为可能修改状态。
			eff |= EffectMutate
			out[d.ID] = eff
			continue
		}
		localVars := make(map[int]bool)
		collectLocalDecls(d.Body, localVars)
		var walk func(*frontend.Node)
		walk = func(n *frontend.Node) {
			if n == nil {
				return
			}
			switch n.Kind {
			case "ThrowStatement":
				eff |= EffectThrow
			case "AwaitExpression":
				eff |= EffectAsync
			case "BinaryExpression":
				if isAssignOperator(n.Op) && len(n.Children) >= 1 {
					lhs := &n.Children[0]
					if lhs.Kind == "PropertyAccessExpression" || lhs.Kind == "ElementAccessExpression" {
						eff |= EffectMutate
					} else if lhs.Kind == "Identifier" && lhs.Target > 0 && !localVars[lhs.Target] {
						eff |= EffectMutate
					}
				}
			case "PrefixUnaryExpression", "PostfixUnaryExpression":
				if (n.Op == "++" || n.Op == "--") && len(n.Children) >= 1 {
					target := &n.Children[0]
					if target.Kind == "PropertyAccessExpression" || target.Kind == "ElementAccessExpression" {
						eff |= EffectMutate
					} else if target.Kind == "Identifier" && target.Target > 0 && !localVars[target.Target] {
						eff |= EffectMutate
					}
				}
			case "NewExpression":
				if len(n.Children) >= 1 && n.Children[0].Target > 0 {
					if ctorID := classCtors[n.Children[0].Target]; ctorID > 0 {
						edges[d.ID] = append(edges[d.ID], ctorID)
					}
				}
			case "CallExpression", "TaggedTemplateExpression":
				if len(n.Children) >= 1 {
					callee := &n.Children[0]
					if callee.Kind == "PropertyAccessExpression" && len(callee.Children) >= 1 && callee.Children[0].Name == "console" {
						eff |= EffectIO
					} else if targetID := resolveCallTarget(d.Owner, n); targetID > 0 {
						edges[d.ID] = append(edges[d.ID], targetID)
						if overrides := methodOverrides[targetID]; len(overrides) > 0 {
							edges[d.ID] = append(edges[d.ID], overrides...)
						}
					} else if mod, isStdlib := callStdlibByStart[n.Start]; isStdlib {
						if isIOStdlibModule(mod) {
							eff |= EffectIO
						}
					} else {
						// 无法解析到具体声明的动态方法调用或闭包间接调用，保守视为可能产生状态修改。
						eff |= EffectMutate
					}
				}
			}
			for j := range n.Children {
				walk(&n.Children[j])
			}
		}
		walk(d.Body)
		out[d.ID] = eff
	}

	// 纳入 facts.Calls 中的标准库 I/O 调用效果（按函数体内的 CallExpression 起始位置归属）。
	ioCallStarts := make(map[int]bool)
	for i := range facts.Calls {
		call := &facts.Calls[i]
		if call.Callee == 0 && isIOStdlibModule(call.CalleeModule) && call.Start > 0 {
			ioCallStarts[call.Start] = true
		}
	}
	if len(ioCallStarts) > 0 {
		for id, d := range decls {
			if d.Body != nil && containsCallStart(d.Body, ioCallStarts) {
				out[id] |= EffectIO
			}
		}
	}

	// 调用图不动点传播（处理互递归、多跳函数/方法调用与虚方法覆写）。
	changed := true
	for changed {
		changed = false
		for caller, callees := range edges {
			cur := out[caller]
			for _, callee := range callees {
				if ce, ok := out[callee]; ok {
					next := cur | ce
					if next != cur {
						cur = next
						out[caller] = cur
						changed = true
					}
				}
			}
		}
	}
	return out
}

func collectLocalDecls(n *frontend.Node, out map[int]bool) {
	if n == nil {
		return
	}
	if (n.Kind == "VariableDeclaration" || n.Kind == "BindingElement") && n.Decl > 0 {
		out[n.Decl] = true
	}
	for i := range n.Children {
		collectLocalDecls(&n.Children[i], out)
	}
}

func markForOfDeclsAssigned(n *frontend.Node, assigned map[int]bool) {
	if n == nil {
		return
	}
	if (n.Kind == "VariableDeclaration" || n.Kind == "BindingElement") && n.Decl > 0 {
		assigned[n.Decl] = true
	}
	for i := range n.Children {
		markForOfDeclsAssigned(&n.Children[i], assigned)
	}
}

func isIOStdlibModule(mod string) bool {
	switch mod {
	case "@tynel/fs", "@tynel/net", "@tynel/io", "@tynel/process":
		return true
	}
	return false
}

func containsCallStart(n *frontend.Node, starts map[int]bool) bool {
	if n == nil {
		return false
	}
	if (n.Kind == "CallExpression" || n.Kind == "TaggedTemplateExpression") && starts[n.Start] {
		return true
	}
	for i := range n.Children {
		if containsCallStart(&n.Children[i], starts) {
			return true
		}
	}
	return false
}

// containsSwitchBreak 判断语句序列内是否包含作用于当前 switch 的 break（跳过嵌套循环与嵌套 switch）。
func containsSwitchBreak(stmts []frontend.Node) bool {
	var walk func(*frontend.Node) bool
	walk = func(n *frontend.Node) bool {
		if n == nil {
			return false
		}
		switch n.Kind {
		case "BreakStatement":
			return true
		case "WhileStatement", "DoStatement", "ForStatement", "ForOfStatement", "SwitchStatement", "ArrowFunction", "FunctionExpression":
			return false
		}
		for i := range n.Children {
			if walk(&n.Children[i]) {
				return true
			}
		}
		return false
	}
	for i := range stmts {
		if walk(&stmts[i]) {
			return true
		}
	}
	return false
}
