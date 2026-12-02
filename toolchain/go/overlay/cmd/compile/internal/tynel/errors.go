//go:build tynelgc

package tynel

import (
	"fmt"
	"sort"
)

// closureFrame 记录当前正在构造的 try/catch/finally 闭包及其对外层变量的捕获缓存，
// 避免对同一 (clo, outerVar) 重复调用 irNewClosureVar。
type closureFrame struct {
	fn       *irFunc
	used     map[string]bool
	captured map[*irName]*irName
}

// tryContext 记录当前活跃 try/catch/finally 子句用于将控制流跳出闭包的控制槽位。
// actLocal 取值：0=正常结束，1=return，2=break，3=continue。
type tryContext struct {
	actLocal    *irName
	targetLocal *irName
	retLocal    *irName
	inFinally   bool
	innerLoops  map[int]bool
}

// capture 把任意外层函数的局部变量或参数按闭包链逐层捕获到当前函数。
func (b *bodyBuilder) capture(v *irName, pos irPos) *irName {
	if v == nil || len(b.closures) == 0 {
		return v
	}
	owner := irNameCurfn(v)
	if owner == b.fn {
		return v
	}
	startIdx := -1
	if owner == b.rootFn {
		startIdx = 0
	} else {
		for i, fr := range b.closures {
			if fr.fn == owner {
				startIdx = i + 1
				break
			}
		}
	}
	if startIdx < 0 {
		return v
	}
	cur := v
	for i := startIdx; i < len(b.closures); i++ {
		fr := b.closures[i]
		if cv, ok := fr.captured[cur]; ok {
			cur = cv
			continue
		}
		cv := irNewClosureVar(pos, fr.fn, cur)
		fr.captured[cur] = cv
		cur = cv
	}
	return cur
}

func (b *bodyBuilder) emitReturn(s stmt, sc *localScope, spos irPos) (irNode, error) {
	if len(b.tryStack) == 0 {
		if s.Value == nil {
			retPos := spos
			if !validNIRPos(s.Pos) {
				retPos = b.endPos
			}
			if b.asyncFunc {
				return irNewReturn(retPos, []irNode{irNewNil(retPos, irTypeAny())}), nil
			}
			return irNewReturn(retPos, nil), nil
		}
		v, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewReturn(spos, []irNode{v}), nil
	}
	var v irNode
	if s.Value != nil {
		var err error
		v, err = b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
	}
	return b.emitReturnNode(v, spos), nil
}

// emitReturnNode 在当前作用域（顶层函数或任意嵌套 try 闭包）发出一次返回动作。
func (b *bodyBuilder) emitReturnNode(val irNode, spos irPos) irNode {
	if len(b.tryStack) == 0 {
		if val == nil {
			if b.asyncFunc {
				return irNewReturn(spos, []irNode{irNewNil(spos, irTypeAny())})
			}
			return irNewReturn(spos, nil)
		}
		return irNewReturn(spos, []irNode{val})
	}
	tc := b.tryStack[len(b.tryStack)-1]
	nodes := make([]irNode, 0, 3)
	if val != nil && tc.retLocal != nil {
		nodes = append(nodes, irNewAssign(spos, b.capture(tc.retLocal, spos), val))
	}
	nodes = append(nodes, irNewAssign(spos, b.capture(tc.actLocal, spos), irLitInt32(spos, 1)))
	if tc.inFinally {
		nodes = append(nodes, irNewReturn(spos, []irNode{irLitBool(spos, true)}))
	} else {
		nodes = append(nodes, irNewReturn(spos, nil))
	}
	return irNewBlock(spos, nodes)
}

// emitBranch 在当前作用域发出 break 或 continue；若目标循环位于当前 try 闭包之外，
// 则写入控制流槽位并退出闭包，由外层 try 调度块继续分发。
func (b *bodyBuilder) emitBranch(op string, target int, spos irPos) irNode {
	if len(b.tryStack) == 0 || b.tryStack[len(b.tryStack)-1].innerLoops[target] {
		var label *irSym
		if b.jumpTargets[target] {
			label = b.loopLabel(target)
		}
		if op == "continue" {
			return irNewContinue(spos, label)
		}
		return irNewBreak(spos, label)
	}
	tc := b.tryStack[len(b.tryStack)-1]
	actVal := 2
	if op == "continue" {
		actVal = 3
	}
	nodes := []irNode{
		irNewAssign(spos, b.capture(tc.actLocal, spos), irLitInt32(spos, actVal)),
		irNewAssign(spos, b.capture(tc.targetLocal, spos), irLitInt32(spos, target)),
	}
	if tc.inFinally {
		nodes = append(nodes, irNewReturn(spos, []irNode{irLitBool(spos, true)}))
	} else {
		nodes = append(nodes, irNewReturn(spos, nil))
	}
	return irNewBlock(spos, nodes)
}

// tryStmt 将 NIR OpTry 降级为对运行时助手 tynelErrorRunTry 的结构化调用：
// 为 body / catch / finally 构造 Go 闭包，通过外层控制槽位承载跨闭包 return / break / continue，
// 并在 RunTry 返回后按 ECMA-262 规则继续向包围函数或外层 try 分发控制流。
func (b *bodyBuilder) tryStmt(s stmt, sc *localScope, spos irPos) (irNode, error) {
	if !s.HasCatch && !s.HasFinally {
		return nil, errAtf(spos, "try 必须至少包含 catch 或 finally")
	}

	outerBreaks := make(map[int]bool)
	outerContinues := make(map[int]bool)
	collectOuterJumps(s.Body, map[int]bool{}, outerBreaks, outerContinues)
	if s.HasCatch {
		collectOuterJumps(s.Catch, map[int]bool{}, outerBreaks, outerContinues)
	}
	if s.HasFinally {
		collectOuterJumps(s.Finally, map[int]bool{}, outerBreaks, outerContinues)
	}

	actLocal := b.newLocal("_try_act", irTypeInt32(), spos)
	targetLocal := b.newLocal("_try_target", irTypeInt32(), spos)
	var retLocal *irName
	if b.resultType != nil {
		retLocal = b.newLocal("_try_ret", b.resultType, spos)
	}

	nodes := []irNode{
		irNewDecl(spos, actLocal),
		irNewAssign(spos, actLocal, irLitInt32(spos, 0)),
		irNewDecl(spos, targetLocal),
		irNewAssign(spos, targetLocal, irLitInt32(spos, 0)),
	}
	if retLocal != nil {
		nodes = append(nodes, irNewDecl(spos, retLocal), irNewAssign(spos, retLocal, nil))
	}

	// 1. body closure: func()
	bodyClo, err := b.buildTryVoidClosure(s.Body, sc, spos, actLocal, targetLocal, retLocal, "")
	if err != nil {
		return nil, err
	}

	// 2. catch closure: func(*tynelError)
	catchClo, err := b.buildTryCatchClosure(s, sc, spos, actLocal, targetLocal, retLocal)
	if err != nil {
		return nil, err
	}

	// 3. finally closure: func() bool
	finallyClo, err := b.buildTryFinallyClosure(s, sc, spos, actLocal, targetLocal, retLocal)
	if err != nil {
		return nil, err
	}

	nodes = append(nodes, irNewCall(spos, b.support.errorRunTry, []irNode{
		bodyClo,
		irLitBool(spos, s.HasCatch),
		catchClo,
		irLitBool(spos, s.HasFinally),
		finallyClo,
	}))

	// 4. 分发跨闭包控制流：act == 1 (return), act == 2 (break), act == 3 (continue)。
	var retExpr irNode
	if retLocal != nil {
		retExpr = b.capture(retLocal, spos)
	}
	nodes = append(nodes, irNewIf(
		spos,
		irNewBinary(spos, irOpEQ, actLocal, irLitInt32(spos, 1)),
		[]irNode{b.emitReturnNode(retExpr, spos)},
		nil,
	))

	if len(outerBreaks) > 0 {
		ids := sortedKeys(outerBreaks)
		dispatch := make([]irNode, 0, len(ids))
		for _, id := range ids {
			dispatch = append(dispatch, irNewIf(
				spos,
				irNewBinary(spos, irOpEQ, targetLocal, irLitInt32(spos, id)),
				[]irNode{b.emitBranch("break", id, spos)},
				nil,
			))
		}
		nodes = append(nodes, irNewIf(
			spos,
			irNewBinary(spos, irOpEQ, actLocal, irLitInt32(spos, 2)),
			dispatch,
			nil,
		))
	}

	if len(outerContinues) > 0 {
		ids := sortedKeys(outerContinues)
		dispatch := make([]irNode, 0, len(ids))
		for _, id := range ids {
			dispatch = append(dispatch, irNewIf(
				spos,
				irNewBinary(spos, irOpEQ, targetLocal, irLitInt32(spos, id)),
				[]irNode{b.emitBranch("continue", id, spos)},
				nil,
			))
		}
		nodes = append(nodes, irNewIf(
			spos,
			irNewBinary(spos, irOpEQ, actLocal, irLitInt32(spos, 3)),
			dispatch,
			nil,
		))
	}

	return irNewBlock(spos, nodes), nil
}

func (b *bodyBuilder) buildTryVoidClosure(body []stmt, sc *localScope, spos irPos, actLocal, targetLocal, retLocal *irName, _ string) (irNode, error) {
	sig := irNewSignature(nil, nil)
	clo := irNewClosureFunc(spos, sig, b.fn, b.target)

	prevFn, prevUsed := b.fn, b.used
	frame := &closureFrame{
		fn:       clo,
		used:     make(map[string]bool),
		captured: make(map[*irName]*irName),
	}
	tc := &tryContext{
		actLocal:    actLocal,
		targetLocal: targetLocal,
		retLocal:    retLocal,
		inFinally:   false,
		innerLoops:  make(map[int]bool),
	}
	b.fn = clo
	b.used = frame.used
	b.closures = append(b.closures, frame)
	b.tryStack = append(b.tryStack, tc)

	stmts, err := b.stmts(body, sc.child())

	b.tryStack = b.tryStack[:len(b.tryStack)-1]
	b.closures = b.closures[:len(b.closures)-1]
	b.fn = prevFn
	b.used = prevUsed
	if err != nil {
		return nil, err
	}
	if len(stmts) == 0 {
		stmts = append(stmts, irNewReturn(spos, nil))
	}
	clo.Body = stmts
	return irTypecheckClosure(clo), nil
}

func (b *bodyBuilder) buildTryCatchClosure(s stmt, sc *localScope, spos irPos, actLocal, targetLocal, retLocal *irName) (irNode, error) {
	paramSym := irNewLocalSym("_try_err")
	if s.HasCatch && s.CatchName != "" {
		paramSym = irNewLocalSym(s.CatchName)
	}
	sig := irNewSignature([]*irField{irNewField(spos, paramSym, b.support.errorPtrType)}, nil)
	clo := irNewClosureFunc(spos, sig, b.fn, b.target)
	if !s.HasCatch {
		clo.Body = []irNode{irNewReturn(spos, nil)}
		return irTypecheckClosure(clo), nil
	}

	prevFn, prevUsed := b.fn, b.used
	frame := &closureFrame{
		fn:       clo,
		used:     make(map[string]bool),
		captured: make(map[*irName]*irName),
	}
	catchScope := sc.child()
	if s.CatchName != "" {
		if len(clo.Dcl) < 1 {
			return nil, errAtf(spos, "catch 闭包缺少异常参数声明")
		}
		frame.used[s.CatchName] = true
		catchScope.define(s.CatchName, clo.Dcl[0])
	}
	tc := &tryContext{
		actLocal:    actLocal,
		targetLocal: targetLocal,
		retLocal:    retLocal,
		inFinally:   false,
		innerLoops:  make(map[int]bool),
	}
	b.fn = clo
	b.used = frame.used
	b.closures = append(b.closures, frame)
	b.tryStack = append(b.tryStack, tc)

	stmts, err := b.stmts(s.Catch, catchScope)

	b.tryStack = b.tryStack[:len(b.tryStack)-1]
	b.closures = b.closures[:len(b.closures)-1]
	b.fn = prevFn
	b.used = prevUsed
	if err != nil {
		return nil, err
	}
	if len(stmts) == 0 {
		stmts = append(stmts, irNewReturn(spos, nil))
	}
	clo.Body = stmts
	return irTypecheckClosure(clo), nil
}

func (b *bodyBuilder) buildTryFinallyClosure(s stmt, sc *localScope, spos irPos, actLocal, targetLocal, retLocal *irName) (irNode, error) {
	sig := irNewSignature(nil, []*irField{irNewField(spos, nil, irTypeBool())})
	clo := irNewClosureFunc(spos, sig, b.fn, b.target)
	if !s.HasFinally {
		clo.Body = []irNode{irNewReturn(spos, []irNode{irLitBool(spos, false)})}
		return irTypecheckClosure(clo), nil
	}

	prevFn, prevUsed := b.fn, b.used
	frame := &closureFrame{
		fn:       clo,
		used:     make(map[string]bool),
		captured: make(map[*irName]*irName),
	}
	tc := &tryContext{
		actLocal:    actLocal,
		targetLocal: targetLocal,
		retLocal:    retLocal,
		inFinally:   true,
		innerLoops:  make(map[int]bool),
	}
	b.fn = clo
	b.used = frame.used
	b.closures = append(b.closures, frame)
	b.tryStack = append(b.tryStack, tc)

	stmts, err := b.stmts(s.Finally, sc.child())

	b.tryStack = b.tryStack[:len(b.tryStack)-1]
	b.closures = b.closures[:len(b.closures)-1]
	b.fn = prevFn
	b.used = prevUsed
	if err != nil {
		return nil, err
	}
	// 末尾追加 return false 作为正常结束路径（即使前一条为 throw 或 if，Go 编译器也接受并确保 SSA 完备）。
	stmts = append(stmts, irNewReturn(spos, []irNode{irLitBool(spos, false)}))
	clo.Body = stmts
	return irTypecheckClosure(clo), nil
}

// collectOuterJumps 收集语句块内指向块外循环的 break / continue 目标 ID。
func collectOuterJumps(stmts []stmt, localLoops, breaks, continues map[int]bool) {
	for _, s := range stmts {
		switch s.Op {
		case "break":
			if !localLoops[s.Target] {
				breaks[s.Target] = true
			}
		case "continue":
			if !localLoops[s.Target] {
				continues[s.Target] = true
			}
		case "if":
			collectOuterJumps(s.Then, localLoops, breaks, continues)
			collectOuterJumps(s.Else, localLoops, breaks, continues)
		case "while":
			collectOuterJumps(s.CondPre, localLoops, breaks, continues)
			next := make(map[int]bool, len(localLoops)+1)
			for k, v := range localLoops {
				next[k] = v
			}
			next[s.ID] = true
			collectOuterJumps(s.Body, next, breaks, continues)
		case "try":
			collectOuterJumps(s.Body, localLoops, breaks, continues)
			if s.HasCatch {
				collectOuterJumps(s.Catch, localLoops, breaks, continues)
			}
			if s.HasFinally {
				collectOuterJumps(s.Finally, localLoops, breaks, continues)
			}
		}
	}
}

func sortedKeys(m map[int]bool) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func (b *bodyBuilder) errorFieldExpr(base irNode, field string, epos irPos) (irNode, error) {
	switch field {
	case "name":
		return irNewCall(epos, b.support.errorName, []irNode{base}), nil
	case "message":
		return irNewCall(epos, b.support.errorMessage, []irNode{base}), nil
	case "stack":
		return irNewCall(epos, b.support.errorStack, []irNode{base}), nil
	default:
		return nil, fmt.Errorf("Error 不支持字段 %q", field)
	}
}
