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

// FlowState 封装单个控制流点上的流敏感类型、确定性赋值状态与可达性。
// DeclaredType 永远保存在 checker.decls 中不可变，FlowState 仅追踪动态收窄与赋值事实。
type FlowState struct {
	Types     map[int]*frontend.Type
	Assigned  map[int]bool // 仅追踪无初始值声明的局部变量：false=尚未必然赋值，true=已必然赋值
	Reachable bool
}

func newFlowState() *FlowState {
	return &FlowState{
		Types:     make(map[int]*frontend.Type),
		Assigned:  make(map[int]bool),
		Reachable: true,
	}
}

func (fs *FlowState) Clone() *FlowState {
	if fs == nil {
		return newFlowState()
	}
	out := &FlowState{
		Types:     make(map[int]*frontend.Type, len(fs.Types)),
		Assigned:  make(map[int]bool, len(fs.Assigned)),
		Reachable: fs.Reachable,
	}
	for k, v := range fs.Types {
		out.Types[k] = v
	}
	for k, v := range fs.Assigned {
		out.Assigned[k] = v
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

// AnalyzeEffects 对模块内所有函数与方法执行过程内与模块内调用图不动点效果分析。
func AnalyzeEffects(facts *frontend.Facts) map[int]EffectSet {
	out := make(map[int]EffectSet)
	if facts == nil {
		return out
	}
	decls := make(map[int]*frontend.Declaration, len(facts.Declarations))
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		decls[d.ID] = d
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
			case "CallExpression":
				if len(n.Children) >= 1 {
					callee := &n.Children[0]
					if callee.Kind == "PropertyAccessExpression" && len(callee.Children) >= 1 && callee.Children[0].Name == "console" {
						eff |= EffectIO
					} else if callee.Kind == "Identifier" && callee.Target > 0 {
						edges[d.ID] = append(edges[d.ID], callee.Target)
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

	// 调用图不动点传播（处理互递归与多跳调用）。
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
	if n.Kind == "VariableDeclaration" && n.Decl > 0 {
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
	if n.Kind == "VariableDeclaration" && n.Decl > 0 {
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
	if n.Kind == "CallExpression" && starts[n.Start] {
		return true
	}
	for i := range n.Children {
		if containsCallStart(&n.Children[i], starts) {
			return true
		}
	}
	return false
}
