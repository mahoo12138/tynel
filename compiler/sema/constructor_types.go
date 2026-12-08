package sema

import "github.com/Mahoo12138/tynel/compiler/frontend"

// minRequiredParams 计算参数列表中必填参数的数量（不含 Optional、HasDefault 与 Rest）。
func minRequiredParams(params []frontend.Field) int {
	n := 0
	for _, p := range params {
		if !p.Optional && !p.HasDefault && !p.Rest {
			n++
		}
	}
	return n
}

func effectiveParamType(p *frontend.Field) *frontend.Type {
	if p == nil {
		return nil
	}
	if p.Optional || p.HasDefault {
		return &frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{p.Type, {Kind: frontend.KindUndefined}},
		}
	}
	return &p.Type
}

// paramsCompatible 校验源参数表能否安全赋值给目标参数表（供 KindFunction 与 KindConstructor 共用）：
//   - 必填参数基数守卫：minRequired(src) <= minRequired(dst)
//   - 逐位参数逆变：对目标每个参数位置 i，dstParam(i) <: srcParam(i)
func (e *Evaluator) paramsCompatible(srcParams, dstParams []frontend.Field, seen map[subPair]bool, seenRef map[refPair]bool, depth int) bool {
	if minRequiredParams(srcParams) > minRequiredParams(dstParams) {
		return false
	}
	n := len(srcParams)
	if len(dstParams) < n {
		n = len(dstParams)
	}
	for i := 0; i < n; i++ {
		sp := &srcParams[i]
		dp := &dstParams[i]
		if sp.Rest && dp.Rest {
			if !e.assignableTo(&dp.Type, &sp.Type, seen, seenRef, nil, depth+1) {
				return false
			}
			continue
		}
		dstT := effectiveParamType(dp)
		srcT := effectiveParamType(sp)
		if !e.assignableTo(dstT, srcT, seen, seenRef, nil, depth+1) {
			return false
		}
	}
	return true
}

// extractConstructSignatures 规范化取出 KindConstructor 或带 ConstructSignatures 的 KindObject 的构造签名集合。
func extractConstructSignatures(t *frontend.Type) []frontend.Signature {
	if t == nil {
		return nil
	}
	if len(t.ConstructSignatures) > 0 {
		return t.ConstructSignatures
	}
	if t.Kind == frontend.KindConstructor && t.Result != nil {
		return []frontend.Signature{{
			Params: t.Params,
			Result: t.Result,
		}}
	}
	return nil
}

// signatureAssignable 判断单个源构造签名 ss 能否满足目标构造签名 ds：
//   - abstract 方向性：具体构造器可赋值给抽象构造器，反之禁止
//   - 返回类型严格协变：ss.Result <: ds.Result（构造器不允许以 void 忽略返回值）
//   - 参数逆变与必填基数守卫：复用 paramsCompatible
func (e *Evaluator) signatureAssignable(ss, ds *frontend.Signature, seen map[subPair]bool, seenRef map[refPair]bool, dstSubst map[string]frontend.Type, depth int) bool {
	if ss == nil || ds == nil {
		return false
	}
	if ss.Abstract && !ds.Abstract {
		return false
	}
	if ds.Result == nil || ss.Result == nil {
		return false
	}
	if !e.assignableTo(ss.Result, ds.Result, seen, seenRef, dstSubst, depth+1) {
		return false
	}
	return e.paramsCompatible(ss.Params, ds.Params, seen, seenRef, depth)
}

// assignableConstructSignatureLists 判断源构造签名集能否满足目标构造签名集（支持多构造重载）：
// 对目标的每一个构造签名 ds，源中都必须存在至少一个构造签名 ss 满足 ss <: ds。
func (e *Evaluator) assignableConstructSignatureLists(srcSigs, dstSigs []frontend.Signature, seen map[subPair]bool, seenRef map[refPair]bool, dstSubst map[string]frontend.Type, depth int) bool {
	if len(dstSigs) == 0 {
		return true
	}
	if len(srcSigs) == 0 {
		return false
	}
	for i := range dstSigs {
		matched := false
		for j := range srcSigs {
			if e.signatureAssignable(&srcSigs[j], &dstSigs[i], seen, seenRef, dstSubst, depth) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// assignableConstructorTypes 检查构造器类型（含带静态属性与 ConstructSignatures 的接口）之间的赋值兼容性。
func (e *Evaluator) assignableConstructorTypes(us, ud *frontend.Type, seen map[subPair]bool, seenRef map[refPair]bool, dstSubst map[string]frontend.Type, depth int) bool {
	srcSigs := extractConstructSignatures(us)
	dstSigs := extractConstructSignatures(ud)
	if !e.assignableConstructSignatureLists(srcSigs, dstSigs, seen, seenRef, dstSubst, depth) {
		return false
	}
	// 若目标携带静态属性或静态方法约束，按对象结构子类型检查静态成员协变兼容性。
	if len(ud.Properties) > 0 {
		srcProps := make(map[string]frontend.Property, len(us.Properties))
		for _, p := range us.Properties {
			srcProps[p.Name] = p
		}
		for _, dp := range ud.Properties {
			sp, ok := srcProps[dp.Name]
			if !ok {
				if dp.Optional {
					continue
				}
				return false
			}
			if !dp.Optional && sp.Optional {
				return false
			}
			if !e.assignableTo(&sp.Type, &dp.Type, seen, seenRef, dstSubst, depth+1) {
				return false
			}
		}
	}
	if len(ud.Methods) > 0 {
		srcMethods := make(map[string]frontend.Property, len(us.Methods)+len(us.Properties))
		for _, m := range us.Methods {
			srcMethods[m.Name] = m
		}
		for _, p := range us.Properties {
			if _, exists := srcMethods[p.Name]; !exists {
				srcMethods[p.Name] = p
			}
		}
		for _, dm := range ud.Methods {
			sm, ok := srcMethods[dm.Name]
			if !ok {
				if dm.Optional {
					continue
				}
				return false
			}
			if !e.assignableTo(&sm.Type, &dm.Type, seen, seenRef, dstSubst, depth+1) {
				return false
			}
		}
	}
	return true
}

// checkDynamicNewExpression 校验动态构造器表达式（变量、参数、工厂返回值或构造接口）的 new 调用。
func (c *checker) checkDynamicNewExpression(n *frontend.Node, env map[int]*frontend.Type) {
	if n == nil || len(n.Children) == 0 {
		return
	}
	callee := &n.Children[0]
	if callee.Target == 0 && callee.Kind == "Identifier" && isKnownGlobalIdentifier(callee.Name) {
		return
	}
	calleeType := c.effectiveType(callee, env)
	if c.isSkippableOperand(calleeType) {
		return
	}
	r := c.eval.Resolve(calleeType)
	if r == nil || c.isSkippableOperand(r) {
		return
	}
	sigs := extractConstructSignatures(r)
	if len(sigs) == 0 {
		c.report(n.Start, "sema.not-constructable", "类型 %s 不可作为构造器使用（不能通过 new 调用）", r.String())
		return
	}
	var concrete []frontend.Signature
	for _, sig := range sigs {
		if !sig.Abstract {
			concrete = append(concrete, sig)
		}
	}
	if len(concrete) == 0 {
		c.report(n.Start, "sema.abstract-instantiation", "不能实例化抽象构造器类型 %s", r.String())
		return
	}
	args := n.Children[1:]
	for i := range concrete {
		if c.matchConstructSignature(&concrete[i], args, env) {
			return
		}
	}
	sig := &concrete[0]
	minArgs, maxArgs, hasRest := signatureArity(sig.Params)
	if len(args) < minArgs || (!hasRest && len(args) > maxArgs) {
		c.report(n.Start, "sema.arg-count", "动态构造器调用期望 %d..%d 个实参，实际传入 %d 个", minArgs, maxArgs, len(args))
		return
	}
	for i := range args {
		expected := signatureParamType(c.eval, sig.Params, i)
		if expected == nil || c.facts.ContainsTypeParameter(expected) {
			continue
		}
		got := c.effectiveType(&args[i], env)
		if got != nil && !c.eval.AssignableTo(got, expected) {
			c.report(n.Start, "sema.type-mismatch", "动态构造器第 %d 个实参类型 %s 不能赋值给形参类型 %s",
				i+1, got.String(), expected.String())
		}
	}
}

func signatureArity(params []frontend.Field) (minArgs, maxArgs int, hasRest bool) {
	for _, p := range params {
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

func signatureParamType(eval *Evaluator, params []frontend.Field, idx int) *frontend.Type {
	var p *frontend.Field
	for i := range params {
		if params[i].Rest {
			p = &params[i]
			break
		}
		if i == idx {
			p = &params[i]
			break
		}
	}
	if p == nil {
		return nil
	}
	expected := &p.Type
	if p.Rest {
		if r := eval.Resolve(expected); r != nil && r.Kind == frontend.KindArray && r.Element != nil {
			expected = r.Element
		}
	}
	if p.Optional || p.HasDefault {
		expected = &frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{*expected, {Kind: frontend.KindUndefined}},
		}
	}
	return expected
}

func (c *checker) matchConstructSignature(sig *frontend.Signature, args []frontend.Node, env map[int]*frontend.Type) bool {
	minArgs, maxArgs, hasRest := signatureArity(sig.Params)
	if len(args) < minArgs || (!hasRest && len(args) > maxArgs) {
		return false
	}
	for i := range args {
		expected := signatureParamType(c.eval, sig.Params, i)
		if expected == nil || c.facts.ContainsTypeParameter(expected) {
			continue
		}
		got := c.effectiveType(&args[i], env)
		if got != nil && !c.eval.AssignableTo(got, expected) {
			return false
		}
	}
	return true
}
