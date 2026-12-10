// Package sema 实现 Tynel 自有的独立语义层与类型系统引擎。
//
// 本包零依赖 bridge/tsgo 或任何 Go 编译器内部对象，仅消费 compiler/frontend.Facts、
// compiler/source.Snapshot 与 compiler/diagnostic，提供结构子类型判定、协归纳递归类型等价、
// 高级类型演算（交叉合并、keyof、索引访问、内置工具类型）、类型缩窄/差集代数以及模块级语义校验。
package sema

import (
	"fmt"
	"sort"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

const maxEvalDepth = 64

// Evaluator 在给定的 frontend.Facts 上下文中执行类型解析、求值、子类型判定与缩窄运算。
type Evaluator struct {
	facts       *frontend.Facts
	maxSteps    int
	steps       int
	lastSteps   int
	totalSteps  int
	evalNesting int
	memo        map[string]memoEntry
	memoHits    int
	memoMisses  int
	inProgress  map[string]bool
}

// NewEvaluator 创建绑定到指定 Facts 的类型求值器（facts 可为 nil，此时仅处理非递归无别名类型）。
func NewEvaluator(facts *frontend.Facts) *Evaluator {
	return &Evaluator{
		facts:    facts,
		maxSteps: defaultMaxEvalSteps,
	}
}

// Resolve 沿 KindRef 和 KindNamed 展开别名与类型表引用，带环保护。
func (e *Evaluator) Resolve(t *frontend.Type) *frontend.Type {
	if t == nil {
		return nil
	}
	if e.facts == nil {
		return t
	}
	return e.facts.ResolveType(t)
}

// Evaluate 对类型进行规范化求值：展开别名、求值内置工具类型与交叉类型合并、去重联合并吸收 never。
func (e *Evaluator) Evaluate(t *frontend.Type) (*frontend.Type, error) {
	return e.evaluate(t, 0)
}

func (e *Evaluator) evaluate(t *frontend.Type, depth int) (*frontend.Type, error) {
	if t == nil {
		return nil, nil
	}
	topLevel := e.evalNesting == 0
	if topLevel {
		e.steps = 0
	}
	e.evalNesting++
	defer func() {
		e.evalNesting--
		if topLevel {
			e.lastSteps = e.steps
		}
	}()
	if err := e.countStep(); err != nil {
		return nil, err
	}
	if depth > maxEvalDepth {
		return nil, &EvalBudgetError{
			Kind:   "depth",
			Limit:  maxEvalDepth,
			Detail: fmt.Sprintf("类型求值超过最大递归深度 %d", maxEvalDepth),
		}
	}
	if t.Kind == frontend.KindNamed && len(t.TypeArgs) > 0 {
		if utilKey, ok := instantiationMemoKey("util:"+t.Name, t.TypeArgs); ok {
			if cached, hit := e.memoLookup(utilKey); hit {
				return cached.typ, cached.err
			}
			if util, handled, err := e.evalBuiltinUtility(t.Name, t.TypeArgs, depth+1); handled || err != nil {
				e.memoStore(utilKey, util, err)
				return util, err
			}
			if util, handled, err := e.evalExtraBuiltinUtility(t.Name, t.TypeArgs, depth+1); handled || err != nil {
				e.memoStore(utilKey, util, err)
				return util, err
			}
		} else {
			if util, handled, err := e.evalBuiltinUtility(t.Name, t.TypeArgs, depth+1); handled || err != nil {
				return util, err
			}
			if util, handled, err := e.evalExtraBuiltinUtility(t.Name, t.TypeArgs, depth+1); handled || err != nil {
				return util, err
			}
		}
		if inst, ok, err := e.evalGenericAlias(t.Name, t.TypeArgs, depth+1); ok || err != nil {
			return inst, err
		}
	}
	r := e.Resolve(t)
	if r == nil {
		return nil, nil
	}
	switch r.Kind {
	case frontend.KindIntersection:
		return e.evalIntersection(r.Members, depth+1)
	case frontend.KindUnion:
		return e.evalUnion(r.Members, depth+1)
	case frontend.KindConditional:
		return e.evalConditional(r, depth+1)
	case frontend.KindMapped:
		return e.evalMapped(r, depth+1)
	case frontend.KindKeyOf:
		return e.KeyOf(r.Element)
	case frontend.KindIndexedAccess:
		return e.evalIndexAccess(r.Element, r.Key, depth+1)
	case frontend.KindTemplateLiteral:
		return e.evalTemplateLiteral(r, depth+1)
	case frontend.KindFunction, frontend.KindConstructor, frontend.KindArray, frontend.KindTuple,
		frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindList, frontend.KindMap, frontend.KindSet, frontend.KindObject:
		return e.evalCompositeChildren(r, depth+1)
	default:
		return r, nil
	}
}

func (e *Evaluator) evalBuiltinUtility(name string, args []frontend.Type, depth int) (*frontend.Type, bool, error) {
	switch name {
	case "Partial":
		if len(args) != 1 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth)
		if err != nil || base == nil || base.Kind != frontend.KindObject {
			return base, base != nil, err
		}
		out := *base
		out.Name = ""
		out.Properties = make([]frontend.Property, len(base.Properties))
		for i, p := range base.Properties {
			p.Optional = true
			out.Properties[i] = p
		}
		return &out, true, nil

	case "Required":
		if len(args) != 1 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth)
		if err != nil || base == nil || base.Kind != frontend.KindObject {
			return base, base != nil, err
		}
		out := *base
		out.Name = ""
		out.Properties = make([]frontend.Property, len(base.Properties))
		for i, p := range base.Properties {
			p.Optional = false
			p.Type = *e.Exclude(&p.Type, &frontend.Type{Kind: frontend.KindUndefined})
			out.Properties[i] = p
		}
		return &out, true, nil

	case "Readonly":
		if len(args) != 1 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth)
		if err != nil || base == nil || base.Kind != frontend.KindObject {
			return base, base != nil, err
		}
		out := *base
		out.Name = ""
		out.Properties = make([]frontend.Property, len(base.Properties))
		for i, p := range base.Properties {
			p.Readonly = true
			out.Properties[i] = p
		}
		return &out, true, nil

	case "Pick":
		if len(args) != 2 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth)
		if err != nil || base == nil || base.Kind != frontend.KindObject {
			return base, base != nil, err
		}
		keys, ok := e.extractLiteralKeys(&args[1], depth)
		if !ok {
			return nil, false, nil
		}
		keySet := make(map[string]bool, len(keys))
		for _, k := range keys {
			keySet[k] = true
		}
		var props []frontend.Property
		for _, p := range base.Properties {
			if keySet[p.Name] {
				props = append(props, p)
			}
		}
		return &frontend.Type{Kind: frontend.KindObject, Properties: props}, true, nil

	case "Omit":
		if len(args) != 2 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth)
		if err != nil || base == nil || base.Kind != frontend.KindObject {
			return base, base != nil, err
		}
		keys, ok := e.extractLiteralKeys(&args[1], depth)
		if !ok {
			return nil, false, nil
		}
		omitSet := make(map[string]bool, len(keys))
		for _, k := range keys {
			omitSet[k] = true
		}
		var props []frontend.Property
		for _, p := range base.Properties {
			if !omitSet[p.Name] {
				props = append(props, p)
			}
		}
		return &frontend.Type{Kind: frontend.KindObject, Properties: props}, true, nil

	case "Record":
		if len(args) != 2 {
			return nil, false, nil
		}
		keys, ok := e.extractLiteralKeys(&args[0], depth)
		if !ok {
			return nil, false, nil
		}
		valType, err := e.evaluate(&args[1], depth)
		if err != nil || valType == nil {
			return nil, false, err
		}
		sort.Strings(keys)
		props := make([]frontend.Property, 0, len(keys))
		seen := make(map[string]bool, len(keys))
		for _, k := range keys {
			if seen[k] {
				continue
			}
			seen[k] = true
			props = append(props, frontend.Property{Name: k, Type: *valType})
		}
		return &frontend.Type{Kind: frontend.KindObject, Properties: props}, true, nil
	}
	return nil, false, nil
}

func (e *Evaluator) extractLiteralKeys(t *frontend.Type, depth int) ([]string, bool) {
	ev, err := e.evaluate(t, depth)
	if err != nil || ev == nil {
		return nil, false
	}
	switch ev.Kind {
	case frontend.KindNever:
		return nil, true
	case frontend.KindString:
		if ev.IsLiteral() {
			return []string{ev.Literal}, true
		}
		if len(ev.LiteralValues) > 0 {
			return append([]string(nil), ev.LiteralValues...), true
		}
		return nil, false
	case frontend.KindUnion:
		var out []string
		for i := range ev.Members {
			ks, ok := e.extractLiteralKeys(&ev.Members[i], depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, ks...)
		}
		return out, true
	default:
		return nil, false
	}
}

func (e *Evaluator) evalIntersection(members []frontend.Type, depth int) (*frontend.Type, error) {
	var nonUnknown []*frontend.Type
	for i := range members {
		m, err := e.evaluate(&members[i], depth)
		if err != nil {
			return nil, err
		}
		if m == nil {
			continue
		}
		if m.Kind == frontend.KindNever {
			return &frontend.Type{Kind: frontend.KindNever}, nil
		}
		if m.Kind == frontend.KindUnknown {
			// unknown 是交叉类型的单位元：unknown & T = T。
			continue
		}
		nonUnknown = append(nonUnknown, m)
	}
	if len(nonUnknown) == 0 {
		return &frontend.Type{Kind: frontend.KindUnknown}, nil
	}
	if len(nonUnknown) == 1 {
		cp := *nonUnknown[0]
		return &cp, nil
	}
	// 交叉类型对联合类型的分配律：(A | B) & C => (A & C) | (B & C)。
	for idx, m := range nonUnknown {
		if m.Kind != frontend.KindUnion {
			continue
		}
		var distributed []frontend.Type
		var firstErr error
		for _, um := range m.Members {
			branch := make([]frontend.Type, 0, len(nonUnknown))
			for j, other := range nonUnknown {
				if j == idx {
					branch = append(branch, um)
				} else {
					branch = append(branch, *other)
				}
			}
			res, err := e.evalIntersection(branch, depth+1)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if res != nil && res.Kind != frontend.KindNever {
				distributed = append(distributed, *res)
			}
		}
		if len(distributed) == 0 {
			if firstErr != nil {
				return nil, firstErr
			}
			return &frontend.Type{Kind: frontend.KindNever}, nil
		}
		return e.evalUnion(distributed, depth+1)
	}
	mergedProps := make(map[string]frontend.Property)
	var propOrder []string
	for _, m := range nonUnknown {
		if m.Kind != frontend.KindObject {
			return nil, fmt.Errorf("交叉类型成员 %s 不是对象类型，无法合并", m.String())
		}
		for _, p := range m.Properties {
			existing, exists := mergedProps[p.Name]
			if !exists {
				mergedProps[p.Name] = p
				propOrder = append(propOrder, p.Name)
				continue
			}
			mergedOpt := existing.Optional && p.Optional
			var mergedType frontend.Type
			switch {
			case e.AssignableTo(&p.Type, &existing.Type):
				mergedType = p.Type
			case e.AssignableTo(&existing.Type, &p.Type):
				mergedType = existing.Type
			default:
				return nil, fmt.Errorf("交叉类型属性 %q 类型冲突：%s 与 %s 不兼容", p.Name, existing.Type.String(), p.Type.String())
			}
			mergedProps[p.Name] = frontend.Property{
				Name:     p.Name,
				Optional: mergedOpt,
				Readonly: existing.Readonly && p.Readonly,
				Type:     mergedType,
			}
		}
	}

	props := make([]frontend.Property, 0, len(propOrder))
	for _, name := range propOrder {
		props = append(props, mergedProps[name])
	}
	return &frontend.Type{
		Kind:       frontend.KindObject,
		Properties: props,
	}, nil
}

func (e *Evaluator) evalUnion(members []frontend.Type, depth int) (*frontend.Type, error) {
	flat := make([]frontend.Type, 0, len(members))
	for i := range members {
		m, err := e.evaluate(&members[i], depth)
		if err != nil {
			return nil, err
		}
		if m == nil || m.Kind == frontend.KindNever {
			continue
		}
		if m.Kind == frontend.KindUnknown {
			// unknown 是联合类型的吸收元：unknown | T = unknown。
			return &frontend.Type{Kind: frontend.KindUnknown}, nil
		}
		if m.Kind == frontend.KindUnion {
			flat = append(flat, m.Members...)
		} else {
			flat = append(flat, *m)
		}
	}
	dedup := make([]frontend.Type, 0, len(flat))
	for i := range flat {
		dup := false
		for j := range dedup {
			if e.sameExact(&flat[i], &dedup[j]) {
				dup = true
				break
			}
		}
		if !dup {
			dedup = append(dedup, flat[i])
		}
	}
	if len(dedup) == 0 {
		return &frontend.Type{Kind: frontend.KindNever}, nil
	}
	if len(dedup) == 1 {
		cp := dedup[0]
		return &cp, nil
	}
	return &frontend.Type{Kind: frontend.KindUnion, Members: dedup}, nil
}

func (e *Evaluator) sameExact(a, b *frontend.Type) bool {
	return e.sameExactSeen(a, b, make(map[subPair]bool), make(map[refPair]bool), 0)
}

func (e *Evaluator) sameExactSeen(a, b *frontend.Type, seen map[subPair]bool, seenRef map[refPair]bool, depth int) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a == b {
		return true
	}
	if depth > maxEvalDepth*2 {
		return false
	}
	if a.Kind == frontend.KindRef && b.Kind == frontend.KindRef && a.Ref > 0 && b.Ref > 0 {
		if a.Ref == b.Ref {
			return true
		}
		rp := refPair{a: a.Ref, b: b.Ref}
		if seenRef[rp] {
			return true
		}
		seenRef[rp] = true
	}
	ua := e.Resolve(a)
	ub := e.Resolve(b)
	if ua == nil || ub == nil {
		return ua == ub
	}
	if ua == ub {
		return true
	}
	if ua.Kind != ub.Kind || ua.IsLiteral() != ub.IsLiteral() || ua.Literal != ub.Literal || ua.Name != ub.Name {
		return false
	}
	if len(ua.LiteralValues) != len(ub.LiteralValues) {
		return false
	}
	for i := range ua.LiteralValues {
		if ua.LiteralValues[i] != ub.LiteralValues[i] {
			return false
		}
	}
	pair := subPair{a: ua, b: ub}
	if seen[pair] {
		return true
	}
	seen[pair] = true

	if !e.sameExactSeen(ua.Key, ub.Key, seen, seenRef, depth+1) {
		return false
	}
	if !e.sameExactSeen(ua.Element, ub.Element, seen, seenRef, depth+1) {
		return false
	}
	if !e.sameExactSeen(ua.Result, ub.Result, seen, seenRef, depth+1) {
		return false
	}
	if len(ua.Elements) != len(ub.Elements) {
		return false
	}
	for i := range ua.Elements {
		if !e.sameExactSeen(&ua.Elements[i], &ub.Elements[i], seen, seenRef, depth+1) {
			return false
		}
	}
	if len(ua.Members) != len(ub.Members) {
		return false
	}
	for i := range ua.Members {
		if !e.sameExactSeen(&ua.Members[i], &ub.Members[i], seen, seenRef, depth+1) {
			return false
		}
	}
	if len(ua.Properties) != len(ub.Properties) {
		return false
	}
	for i := range ua.Properties {
		pa, pb := ua.Properties[i], ub.Properties[i]
		if pa.Name != pb.Name || pa.Optional != pb.Optional || pa.Readonly != pb.Readonly {
			return false
		}
		if !e.sameExactSeen(&pa.Type, &pb.Type, seen, seenRef, depth+1) {
			return false
		}
	}
	if len(ua.Params) != len(ub.Params) {
		return false
	}
	for i := range ua.Params {
		pa, pb := ua.Params[i], ub.Params[i]
		if pa.Optional != pb.Optional || pa.HasDefault != pb.HasDefault || pa.Rest != pb.Rest {
			return false
		}
		if !e.sameExactSeen(&pa.Type, &pb.Type, seen, seenRef, depth+1) {
			return false
		}
	}
	return true
}

// KeyOf 求值 `keyof T`：对对象类型返回全部属性名的字符串字面量联合，空对象返回 never。
func (e *Evaluator) KeyOf(t *frontend.Type) (*frontend.Type, error) {
	ev, err := e.Evaluate(t)
	if err != nil || ev == nil {
		return nil, err
	}
	if ev.Kind != frontend.KindObject {
		return nil, fmt.Errorf("keyof 仅支持对象类型，实际为 %s", ev.String())
	}
	if len(ev.Properties) == 0 {
		return &frontend.Type{Kind: frontend.KindNever}, nil
	}
	if len(ev.Properties) == 1 {
		lit := frontend.StringLiteral(ev.Properties[0].Name)
		return &lit, nil
	}
	members := make([]frontend.Type, len(ev.Properties))
	for i, p := range ev.Properties {
		members[i] = frontend.StringLiteral(p.Name)
	}
	return e.evalUnion(members, 0)
}

// IndexAccess 求值索引访问类型 `T[K]`（支持对象属性字面量键、键联合、数组及元组数字索引）。
func (e *Evaluator) IndexAccess(objType, keyType *frontend.Type) (*frontend.Type, error) {
	return e.evalIndexAccess(objType, keyType, 0)
}

type subPair struct {
	a *frontend.Type
	b *frontend.Type
}

type refPair struct {
	a int
	b int
}

// AssignableTo 以协归纳方式判定 src 是否可赋值给 dst（结构子类型）。
func (e *Evaluator) AssignableTo(src, dst *frontend.Type) bool {
	return e.assignableTo(src, dst, make(map[subPair]bool), make(map[refPair]bool), nil, 0)
}

// AssignableToWithSubst 在给定 dst 类型参数替换表下以协归纳方式判定 src 是否可赋值给 dst。
// 用于处理 frontend.SubstituteType 保留 KindRef 后的泛型递归接口（如 TreeNode<T>）。
func (e *Evaluator) AssignableToWithSubst(src, dst *frontend.Type, dstSubst map[string]frontend.Type) bool {
	return e.assignableTo(src, dst, make(map[subPair]bool), make(map[refPair]bool), dstSubst, 0)
}

func (e *Evaluator) assignableTo(src, dst *frontend.Type, seen map[subPair]bool, seenRef map[refPair]bool, dstSubst map[string]frontend.Type, depth int) bool {
	if src == nil || dst == nil {
		return src == dst
	}
	if depth > maxEvalDepth*2 {
		return false
	}
	if src.Kind == frontend.KindRef && dst.Kind == frontend.KindRef && src.Ref > 0 && dst.Ref > 0 {
		if len(dstSubst) == 0 && src.Ref == dst.Ref {
			return true
		}
		rp := refPair{a: src.Ref, b: dst.Ref}
		if seenRef[rp] {
			return true
		}
		seenRef[rp] = true
	}
	us := e.Resolve(src)
	if isTypeLevelExpr(us) {
		if ev, err := e.evaluate(us, 0); err == nil && ev != nil {
			us = ev
		}
	}
	ud := e.Resolve(dst)
	if isTypeLevelExpr(ud) {
		if ev, err := e.evaluate(ud, 0); err == nil && ev != nil {
			ud = ev
		}
	}
	if us == nil || ud == nil {
		return us == ud
	}
	if us.Kind == frontend.KindAny || ud.Kind == frontend.KindAny {
		return true
	}
	if ud.Kind == frontend.KindUnknown {
		return true
	}
	if us.Kind == frontend.KindUnknown {
		return false
	}
	if us == ud && len(dstSubst) == 0 {
		return true
	}
	if ud.Kind == frontend.KindTypeParameter && len(dstSubst) > 0 {
		if bound, ok := dstSubst[ud.Name]; ok {
			return e.assignableTo(us, &bound, seen, seenRef, nil, depth+1)
		}
	}
	if us.Kind == frontend.KindNever {
		return true
	}
	if ud.Kind == frontend.KindNonPrimitive {
		return isNonPrimitiveKind(us.Kind)
	}
	pair := subPair{a: us, b: ud}
	if seen[pair] {
		return true
	}
	if us.Kind == frontend.KindUnion {
		seen[pair] = true
		for i := range us.Members {
			if !e.assignableTo(&us.Members[i], ud, seen, seenRef, dstSubst, depth+1) {
				delete(seen, pair)
				return false
			}
		}
		return true
	}
	if ud.Kind == frontend.KindUnion {
		seen[pair] = true
		for i := range ud.Members {
			if e.assignableTo(us, &ud.Members[i], seen, seenRef, dstSubst, depth+1) {
				return true
			}
		}
		delete(seen, pair)
		return false
	}
	// 构造器类型（KindConstructor）与带 ConstructSignatures 的结构化接口（KindObject）可按构造签名互操作，
	// 但两者均与普通函数类型（KindFunction）严格互斥。
	if us.Kind != ud.Kind {
		if (us.Kind == frontend.KindConstructor && ud.Kind == frontend.KindObject && len(ud.ConstructSignatures) > 0) ||
			(us.Kind == frontend.KindObject && len(us.ConstructSignatures) > 0 && ud.Kind == frontend.KindConstructor) {
			seen[pair] = true
			return e.assignableConstructorTypes(us, ud, seen, seenRef, dstSubst, depth)
		}
		return false
	}

	switch us.Kind {
	case frontend.KindObject, frontend.KindArray, frontend.KindList, frontend.KindMap,
		frontend.KindSet, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindTuple, frontend.KindFunction, frontend.KindConstructor:
		seen[pair] = true
	}

	switch us.Kind {
	case frontend.KindString, frontend.KindNumber, frontend.KindBoolean:
		if ud.IsLiteral() {
			return us.IsLiteral() && us.Literal == ud.Literal
		}
		if len(ud.LiteralValues) > 0 {
			allowed := make(map[string]bool, len(ud.LiteralValues))
			for _, v := range ud.LiteralValues {
				allowed[v] = true
			}
			if us.IsLiteral() {
				return allowed[us.Literal]
			}
			if len(us.LiteralValues) > 0 {
				for _, v := range us.LiteralValues {
					if !allowed[v] {
						return false
					}
				}
				return true
			}
			return false
		}
		return true
	case frontend.KindVoid, frontend.KindNull, frontend.KindUndefined, frontend.KindError,
		frontend.KindBytes, frontend.KindStringBuilder, frontend.KindBigInt, frontend.KindSymbol:
		return true
	case frontend.KindTypeParameter, frontend.KindNamed:
		return us.Name == ud.Name
	case frontend.KindArray, frontend.KindList, frontend.KindSet, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator:
		return e.assignableTo(us.Element, ud.Element, seen, seenRef, dstSubst, depth+1)
	case frontend.KindMap:
		return e.assignableTo(us.Key, ud.Key, seen, seenRef, dstSubst, depth+1) &&
			e.assignableTo(ud.Key, us.Key, seen, seenRef, nil, depth+1) &&
			e.assignableTo(us.Element, ud.Element, seen, seenRef, dstSubst, depth+1)
	case frontend.KindTuple:
		if len(us.Elements) > len(ud.Elements) {
			return false
		}
		for i := range us.Elements {
			if !e.assignableTo(&us.Elements[i], &ud.Elements[i], seen, seenRef, dstSubst, depth+1) {
				return false
			}
		}
		undef := &frontend.Type{Kind: frontend.KindUndefined}
		for i := len(us.Elements); i < len(ud.Elements); i++ {
			if !e.assignableTo(undef, &ud.Elements[i], seen, seenRef, dstSubst, depth+1) {
				return false
			}
		}
		return true
	case frontend.KindObject:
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
			if dp.Optional {
				dstWithUndef := frontend.Type{
					Kind:    frontend.KindUnion,
					Members: []frontend.Type{dp.Type, {Kind: frontend.KindUndefined}},
				}
				if !e.assignableTo(&sp.Type, &dstWithUndef, seen, seenRef, dstSubst, depth+1) {
					return false
				}
			} else if !e.assignableTo(&sp.Type, &dp.Type, seen, seenRef, dstSubst, depth+1) {
				return false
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
		if len(ud.ConstructSignatures) > 0 {
			if !e.assignableConstructSignatureLists(us.ConstructSignatures, ud.ConstructSignatures, seen, seenRef, dstSubst, depth) {
				return false
			}
		}
		return true
	case frontend.KindFunction:
		if ud.Result != nil && ud.Result.Kind != frontend.KindVoid {
			if !e.assignableTo(us.Result, ud.Result, seen, seenRef, dstSubst, depth+1) {
				return false
			}
		}
		return e.paramsCompatible(us.Params, ud.Params, seen, seenRef, depth)
	case frontend.KindConstructor:
		return e.assignableConstructorTypes(us, ud, seen, seenRef, dstSubst, depth)
	case frontend.KindIntersection:
		return e.sameExact(us, ud)
	default:
		return false
	}
}

// Narrow 将 base 类型按类型守卫目标 target 缩窄（用于 if (isTarget(x)) 的 then 分支）。
// 健全性不变式：缩窄结果绝不能扩大不可能的值域，也不能把子类型反向拓宽为父类型。
func (e *Evaluator) Narrow(base, target *frontend.Type) *frontend.Type {
	if base == nil {
		return target
	}
	if target == nil {
		return base
	}
	ub := e.Resolve(base)
	ut := e.Resolve(target)
	if ub == nil {
		return ut
	}
	if ut == nil {
		return ub
	}
	if ub.Kind == frontend.KindNever || ut.Kind == frontend.KindNever {
		return &frontend.Type{Kind: frontend.KindNever}
	}
	if ub.Kind == frontend.KindAny || ub.Kind == frontend.KindUnknown {
		return ut
	}
	if ut.Kind == frontend.KindAny || ut.Kind == frontend.KindUnknown {
		return ub
	}
	if ub.Kind == frontend.KindUnion {
		var kept []frontend.Type
		for i := range ub.Members {
			m := &ub.Members[i]
			if e.AssignableTo(m, ut) {
				kept = append(kept, *m)
			} else if e.AssignableTo(ut, m) {
				kept = append(kept, *ut)
			}
		}
		if len(kept) == 0 {
			return &frontend.Type{Kind: frontend.KindNever}
		}
		if res, err := e.evalUnion(kept, 0); err == nil && res != nil {
			return res
		}
		if len(kept) == 1 {
			cp := kept[0]
			return &cp
		}
		return &frontend.Type{Kind: frontend.KindUnion, Members: kept}
	}
	// 非联合类型：若 ub 已经窄于或等于 ut，保持 ub（绝不拓宽）；若 ut 窄于 ub，缩窄为 ut；否则交集为空，返回 never。
	if e.AssignableTo(ub, ut) {
		return ub
	}
	if e.AssignableTo(ut, ub) {
		return ut
	}
	return &frontend.Type{Kind: frontend.KindNever}
}

// Exclude 计算联合差集 `base \ excluded`（用于 if (isTarget(x)) 的 else 分支缩窄）。
func (e *Evaluator) Exclude(base, excluded *frontend.Type) *frontend.Type {
	if base == nil {
		return &frontend.Type{Kind: frontend.KindNever}
	}
	if excluded == nil {
		return base
	}
	ub := e.Resolve(base)
	ue := e.Resolve(excluded)
	if ue.Kind == frontend.KindUnknown {
		return &frontend.Type{Kind: frontend.KindNever}
	}
	if ub.Kind != frontend.KindUnion {
		if e.AssignableTo(ub, ue) {
			return &frontend.Type{Kind: frontend.KindNever}
		}
		return ub
	}
	var kept []frontend.Type
	for i := range ub.Members {
		if !e.AssignableTo(&ub.Members[i], ue) {
			kept = append(kept, ub.Members[i])
		}
	}
	if len(kept) == 0 {
		return &frontend.Type{Kind: frontend.KindNever}
	}
	if len(kept) == 1 {
		cp := kept[0]
		return &cp
	}
	return &frontend.Type{Kind: frontend.KindUnion, Members: kept}
}
