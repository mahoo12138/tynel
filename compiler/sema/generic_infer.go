package sema

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// inferGenericSubst 在独立 SEMA 中执行多轮上下文泛型类型参数推导：
//  1. 第一轮从非函数实参收集候选类型（避免高阶回调参数尚未获知上下文类型）；
//  2. 第二轮将已推导的类型参数代回函数形参，支持省略尾部参数的回调（如 xs.map(x => x + 1)）；
//  3. 支持对象可选属性省略、可空联合拆包（T | null / T | undefined）与交叉约束模式；
//  4. 使用最佳公共类型（BCT）合并多点候选，对不兼容的独立候选（如 number vs string）严格报错而非静默拓宽为联合。
func (c *checker) inferGenericSubst(
	paramTypes []frontend.Type,
	argTypes []frontend.Type,
	typeParams []string,
	constraints map[string]*frontend.Type,
	preSubst map[string]frontend.Type,
	declResult *frontend.Type,
	callResult *frontend.Type,
) (map[string]frontend.Type, bool) {
	candidates := make(map[string][]frontend.Type, len(typeParams))
	for k, v := range preSubst {
		candidates[k] = append(candidates[k], v)
	}

	isFuncParam := func(t *frontend.Type) bool {
		r := c.eval.Resolve(t)
		return r != nil && r.Kind == frontend.KindFunction
	}

	// Pass 1: 先从非函数形参推导，确立高阶函数回调所需的输入类型参数。
	for i := range paramTypes {
		if i >= len(argTypes) || isFuncParam(&paramTypes[i]) {
			continue
		}
		if !c.collectCandidates(&paramTypes[i], &argTypes[i], candidates, make(map[subPair]bool), 0) {
			return nil, false
		}
	}

	// 尝试用 Pass 1 结果构筑临时替换表，用于上下文代回回调函数形参。
	partialSubst := make(map[string]frontend.Type, len(candidates))
	for k, list := range candidates {
		if resolved, ok := c.resolveCandidates(list, constraints[k], nil); ok {
			partialSubst[k] = resolved
		}
	}

	// Pass 2: 推导函数/回调形参（允许实参回调省略尾部未使用参数）。
	for i := range paramTypes {
		if i >= len(argTypes) || !isFuncParam(&paramTypes[i]) {
			continue
		}
		pType := substitutePartialType(&paramTypes[i], partialSubst)
		if !c.collectCandidates(pType, &argTypes[i], candidates, make(map[subPair]bool), 0) {
			return nil, false
		}
	}

	// 解析每个候选集为最终类型实参。
	subst := make(map[string]frontend.Type, len(typeParams))
	for k, list := range candidates {
		var resultHint *frontend.Type
		if declResult != nil && declResult.Kind == frontend.KindTypeParameter && declResult.Name == k &&
			callResult != nil && callResult.Kind != "" && callResult.Kind != frontend.KindAny {
			resultHint = callResult
		}
		resolved, ok := c.resolveCandidates(list, constraints[k], resultHint)
		if !ok {
			return nil, false
		}
		subst[k] = resolved
	}

	// Pass 3: 若仍有仅出现在返回类型中的类型参数，尝试从调用点已知返回类型补全。
	if declResult != nil && callResult != nil && callResult.Kind != "" && callResult.Kind != frontend.KindAny {
		hasUnbound := false
		for _, tp := range typeParams {
			if _, ok := subst[tp]; !ok {
				hasUnbound = true
				break
			}
		}
		if hasUnbound {
			partialRes := substitutePartialType(declResult, subst)
			extra := make(map[string][]frontend.Type)
			if c.collectCandidates(partialRes, callResult, extra, make(map[subPair]bool), 0) {
				for k, list := range extra {
					if _, exists := subst[k]; exists {
						continue
					}
					if resolved, ok := c.resolveCandidates(list, constraints[k], nil); ok {
						subst[k] = resolved
					}
				}
			}
		}
	}

	return subst, true
}

func (c *checker) collectCandidates(
	param, actual *frontend.Type,
	candidates map[string][]frontend.Type,
	seen map[subPair]bool,
	depth int,
) bool {
	if param == nil || actual == nil {
		return param == actual
	}
	if depth > maxEvalDepth*2 {
		return false
	}
	up := c.eval.Resolve(param)
	ua := c.eval.Resolve(actual)
	if up == nil || ua == nil {
		return up == ua
	}
	if up.Kind == frontend.KindTypeParameter {
		if up.Name == "" {
			return false
		}
		candidates[up.Name] = append(candidates[up.Name], *actual)
		return true
	}
	pair := subPair{a: up, b: ua}
	if seen[pair] {
		return true
	}
	seen[pair] = true

	// 交叉类型模式（如 T & { id: number }）：对每个成员分别收集候选。
	if up.Kind == frontend.KindIntersection {
		if !c.facts.ContainsTypeParameter(up) {
			if ev, err := c.eval.Evaluate(up); err == nil && ev != nil {
				return c.eval.AssignableTo(ua, ev)
			}
		}
		for i := range up.Members {
			if !c.collectCandidates(&up.Members[i], actual, candidates, seen, depth+1) {
				return false
			}
		}
		return true
	}

	// 可空联合模式（如 T | undefined、T | null、Box<T> | null）：
	// 当实参为非空具体值时，剥离空值成员并对有效载荷推导。
	if up.Kind == frontend.KindUnion {
		if ua.Kind == frontend.KindNull || ua.Kind == frontend.KindUndefined {
			// 允许 null/undefined 匹配可空联合中的空分支，不产生无效候选。
			for i := range up.Members {
				if c.eval.Resolve(&up.Members[i]).Kind == ua.Kind {
					return true
				}
			}
			return false
		}
		if pPayload, pNull, pOK := splitNullableUnionLocal(c.eval, up); pOK {
			if ua.Kind == frontend.KindUnion {
				if aPayload, aNull, aOK := splitNullableUnionLocal(c.eval, ua); aOK && pNull == aNull {
					return c.collectCandidates(pPayload, aPayload, candidates, seen, depth+1)
				}
				// 实参本身是更宽的非空联合（如 string | number 传给 T | undefined）
				return c.collectCandidates(pPayload, actual, candidates, seen, depth+1)
			}
			return c.collectCandidates(pPayload, actual, candidates, seen, depth+1)
		}
		return c.eval.AssignableTo(ua, up)
	}

	if up.Kind != ua.Kind {
		return false
	}

	switch up.Kind {
	case frontend.KindArray, frontend.KindList, frontend.KindSet, frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator:
		return c.collectCandidates(up.Element, ua.Element, candidates, seen, depth+1)
	case frontend.KindMap:
		return c.collectCandidates(up.Key, ua.Key, candidates, seen, depth+1) &&
			c.collectCandidates(up.Element, ua.Element, candidates, seen, depth+1)
	case frontend.KindTuple:
		if len(up.Elements) != len(ua.Elements) {
			return false
		}
		for i := range up.Elements {
			if !c.collectCandidates(&up.Elements[i], &ua.Elements[i], candidates, seen, depth+1) {
				return false
			}
		}
		return true
	case frontend.KindObject:
		actualProps := make(map[string]frontend.Property, len(ua.Properties))
		for _, p := range ua.Properties {
			actualProps[p.Name] = p
		}
		for i := range up.Properties {
			prop := &up.Properties[i]
			other, ok := actualProps[prop.Name]
			if !ok {
				if prop.Optional {
					continue
				}
				return false
			}
			if !c.collectCandidates(&prop.Type, &other.Type, candidates, seen, depth+1) {
				return false
			}
		}
		return true
	case frontend.KindFunction, frontend.KindConstructor:
		// TypeScript 回调与构造签名允许实参省略尾部未使用的参数（如 xs.map(x => x + 1) 忽略 index 参数），
		// 但实参函数的必填参数个数不能超过形参函数提供的参数个数。
		minActualParams := 0
		for _, p := range ua.Params {
			if !p.Optional && !p.HasDefault && !p.Rest {
				minActualParams++
			}
		}
		if minActualParams > len(up.Params) {
			return false
		}
		n := len(ua.Params)
		if len(up.Params) < n {
			n = len(up.Params)
		}
		for i := 0; i < n; i++ {
			if !c.collectCandidates(&up.Params[i].Type, &ua.Params[i].Type, candidates, seen, depth+1) {
				return false
			}
		}
		if up.Result != nil && up.Result.Kind != frontend.KindVoid {
			if ua.Result == nil {
				return false
			}
			return c.collectCandidates(up.Result, ua.Result, candidates, seen, depth+1)
		}
		return true
	default:
		return c.eval.AssignableTo(ua, up)
	}
}

func splitNullableUnionLocal(eval *Evaluator, t *frontend.Type) (*frontend.Type, frontend.Kind, bool) {
	if t == nil || t.Kind != frontend.KindUnion || len(t.Members) != 2 {
		return nil, "", false
	}
	var payload *frontend.Type
	var nullish frontend.Kind
	for i := range t.Members {
		m := eval.Resolve(&t.Members[i])
		if m == nil {
			return nil, "", false
		}
		switch m.Kind {
		case frontend.KindNull, frontend.KindUndefined:
			if nullish != "" {
				return nil, "", false
			}
			nullish = m.Kind
		default:
			if payload != nil {
				return nil, "", false
			}
			payload = &t.Members[i]
		}
	}
	if payload == nil || nullish == "" {
		return nil, "", false
	}
	return payload, nullish, true
}

// resolveCandidates 从多点推导候选集中计算最佳公共类型（BCT）。
func (c *checker) resolveCandidates(
	raw []frontend.Type,
	constraint *frontend.Type,
	resultHint *frontend.Type,
) (frontend.Type, bool) {
	if len(raw) == 0 {
		return frontend.Type{}, false
	}
	preserveLiteral := c.constraintRequiresLiteral(constraint)
	dedup := make([]frontend.Type, 0, len(raw))
	for _, cand := range raw {
		if !preserveLiteral {
			cand = widenLiteralType(cand)
		}
		dup := false
		for i := range dedup {
			if c.eval.sameExact(&dedup[i], &cand) {
				dup = true
				break
			}
		}
		if !dup {
			dedup = append(dedup, cand)
		}
	}
	if len(dedup) == 1 {
		return dedup[0], true
	}

	// 1. 寻找最佳公共超类型：若存在某个候选类型是其余全部候选的超类型，则选用该超类型。
	//    例如 { x: number; y: string } 与 { x: number } -> { x: number }；
	//    number 与 number | null -> number | null。
	for i := range dedup {
		isSuper := true
		for j := range dedup {
			if i == j {
				continue
			}
			if !c.eval.AssignableTo(&dedup[j], &dedup[i]) {
				isSuper = false
				break
			}
		}
		if isSuper {
			return dedup[i], true
		}
	}

	// 2. 若调用点返回类型已显式提供目标联合（如显式类型实参 pair<number | string>(1, "a")），
	//    且全部候选均可赋值给该返回提示，则采纳返回提示作为统一类型。
	if resultHint != nil {
		rh := c.eval.Resolve(resultHint)
		if rh != nil && rh.Kind == frontend.KindUnion {
			allFit := true
			for i := range dedup {
				if !c.eval.AssignableTo(&dedup[i], rh) {
					allFit = false
					break
				}
			}
			if allFit {
				return *rh, true
			}
		}
	}

	return frontend.Type{}, false
}
