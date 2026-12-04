package sema

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

const maxTemplateExpansion = 128

// isTypeLevelExpr 报告该类型节点是否需要经由类型级求值器展开。
func isTypeLevelExpr(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case frontend.KindConditional,
		frontend.KindMapped,
		frontend.KindKeyOf,
		frontend.KindIndexedAccess,
		frontend.KindTemplateLiteral,
		frontend.KindIntersection,
		frontend.KindRest:
		return true
	case frontend.KindNamed:
		return len(t.TypeArgs) > 0
	}
	return false
}

// isNonPrimitiveKind 报告该类型类别是否满足 TypeScript 的 `object`（非原始类型）约束。
func isNonPrimitiveKind(k frontend.Kind) bool {
	switch k {
	case frontend.KindObject,
		frontend.KindArray,
		frontend.KindTuple,
		frontend.KindFunction,
		frontend.KindList,
		frontend.KindMap,
		frontend.KindSet,
		frontend.KindPromise,
		frontend.KindGenerator,
		frontend.KindAsyncGenerator,
		frontend.KindError,
		frontend.KindStringBuilder,
		frontend.KindBytes,
		frontend.KindNonPrimitive,
		frontend.KindIntersection:
		return true
	}
	return false
}

// evalGenericAlias 实例化用户定义的泛型类型别名（如 Unwrap<T>、DeepReadonly<T>、Getters<T>）。
func (e *Evaluator) evalGenericAlias(name string, args []frontend.Type, depth int) (*frontend.Type, bool, error) {
	if e.facts == nil || name == "" {
		return nil, false, nil
	}
	var target *frontend.Alias
	for i := range e.facts.Aliases {
		if e.facts.Aliases[i].Name == name && len(e.facts.Aliases[i].TypeParams) > 0 && e.facts.Aliases[i].Type != nil {
			target = &e.facts.Aliases[i]
			break
		}
	}
	if target == nil {
		return nil, false, nil
	}
	if depth > maxEvalDepth {
		return nil, true, &EvalBudgetError{
			Kind:   "depth",
			Limit:  maxEvalDepth,
			Detail: fmt.Sprintf("泛型类型别名 %q 递归展开超过最大深度 %d", name, maxEvalDepth),
		}
	}
	env := make(map[string]frontend.Type, len(target.TypeParams))
	evalArgs := make([]frontend.Type, 0, len(target.TypeParams))
	for i, param := range target.TypeParams {
		if i < len(args) {
			ev, err := e.evaluate(&args[i], depth+1)
			if err != nil {
				return nil, true, err
			}
			if ev != nil {
				env[param] = *ev
				evalArgs = append(evalArgs, *ev)
			} else {
				env[param] = args[i]
				evalArgs = append(evalArgs, args[i])
			}
		}
	}
	memoKey, hasKey := instantiationMemoKey("alias:"+name, evalArgs)
	if hasKey {
		if cached, hit := e.memoLookup(memoKey); hit {
			return cached.typ, true, cached.err
		}
		if e.inProgress[memoKey] {
			return nil, true, &EvalBudgetError{
				Kind:   "cycle",
				Detail: fmt.Sprintf("泛型类型别名 %q 存在循环实例化", name),
			}
		}
		if e.inProgress == nil {
			e.inProgress = make(map[string]bool, 16)
		}
		e.inProgress[memoKey] = true
		defer delete(e.inProgress, memoKey)
	}
	finish := func(res *frontend.Type, err error) (*frontend.Type, bool, error) {
		if hasKey {
			e.memoStore(memoKey, res, err)
		}
		return res, true, err
	}
	// 分布条件类型：当泛型别名体是 `T extends U ? X : Y` 且 T 为裸类型参数、实参为联合或 never 时，
	// 将 T 逐成员绑定后再对整个条件类型求值，确保 TrueType/FalseType 中的 T 也取当前成员类型。
	if target.Type.Kind == frontend.KindConditional && target.Type.CheckType != nil && target.Type.CheckType.Kind == frontend.KindTypeParameter {
		paramName := target.Type.CheckType.Name
		if bound, ok := env[paramName]; ok {
			if bound.Kind == frontend.KindNever {
				return finish(&frontend.Type{Kind: frontend.KindNever}, nil)
			}
			if members := splitUnionForDistribute(&bound); len(members) > 0 {
				results := make([]frontend.Type, 0, len(members))
				for i := range members {
					mEnv := cloneTypeMap(env)
					mEnv[paramName] = members[i]
					sub := substTypePartial(target.Type, mEnv)
					part, err := e.evaluate(sub, depth+1)
					if err != nil {
						return finish(nil, err)
					}
					if part != nil {
						results = append(results, *part)
					}
				}
				res, err := e.evalUnion(results, depth+1)
				return finish(res, err)
			}
		}
	}
	substituted := substTypePartial(target.Type, env)
	res, err := e.evaluate(substituted, depth+1)
	return finish(res, err)
}

func splitUnionForDistribute(t *frontend.Type) []frontend.Type {
	if t == nil {
		return nil
	}
	if t.Kind == frontend.KindUnion && len(t.Members) > 0 {
		return t.Members
	}
	if (t.Kind == frontend.KindString || t.Kind == frontend.KindNumber) && len(t.LiteralValues) > 0 {
		out := make([]frontend.Type, len(t.LiteralValues))
		for i, v := range t.LiteralValues {
			if t.Kind == frontend.KindString {
				out[i] = frontend.StringLiteral(v)
			} else {
				out[i] = frontend.NumberLiteral(v)
			}
		}
		return out
	}
	return nil
}

// containsTypeLevelExpr 检查复合类型内部是否嵌套未求值的类型级表达式。
func containsTypeLevelExpr(t *frontend.Type, depth int) bool {
	if t == nil || depth > maxEvalDepth {
		return false
	}
	if isTypeLevelExpr(t) {
		return true
	}
	if t.Kind == frontend.KindRef {
		return false
	}
	if containsTypeLevelExpr(t.Key, depth+1) || containsTypeLevelExpr(t.Element, depth+1) || containsTypeLevelExpr(t.Result, depth+1) {
		return true
	}
	for i := range t.Elements {
		if containsTypeLevelExpr(&t.Elements[i], depth+1) {
			return true
		}
	}
	for i := range t.Properties {
		if containsTypeLevelExpr(&t.Properties[i].Type, depth+1) {
			return true
		}
	}
	for i := range t.Params {
		if containsTypeLevelExpr(&t.Params[i].Type, depth+1) {
			return true
		}
	}
	return false
}

// evalCompositeChildren 对包含嵌套类型级表达式的复合类型（如 () => T[K]）递归求值其子类型。
func (e *Evaluator) evalCompositeChildren(r *frontend.Type, depth int) (*frontend.Type, error) {
	if r == nil || !containsTypeLevelExpr(r, 0) {
		return r, nil
	}
	out := *r
	var err error
	if r.Key != nil {
		if out.Key, err = e.evaluate(r.Key, depth+1); err != nil {
			return nil, err
		}
	}
	if r.Element != nil {
		if out.Element, err = e.evaluate(r.Element, depth+1); err != nil {
			return nil, err
		}
	}
	if r.Result != nil {
		if out.Result, err = e.evaluate(r.Result, depth+1); err != nil {
			return nil, err
		}
	}
	if len(r.Elements) > 0 {
		elems := make([]frontend.Type, 0, len(r.Elements))
		for i := range r.Elements {
			el := &r.Elements[i]
			if el.Kind == frontend.KindRest && el.Element != nil {
				ev, err := e.evaluate(el.Element, depth+1)
				if err != nil {
					return nil, err
				}
				if ev != nil && ev.Kind == frontend.KindTuple {
					elems = append(elems, ev.Elements...)
					continue
				}
				if ev != nil {
					elems = append(elems, frontend.Type{Kind: frontend.KindRest, Element: ev})
					continue
				}
			}
			ev, err := e.evaluate(el, depth+1)
			if err != nil {
				return nil, err
			}
			elems = append(elems, *ev)
		}
		out.Elements = elems
	}
	if len(r.Properties) > 0 {
		out.Properties = make([]frontend.Property, len(r.Properties))
		for i := range r.Properties {
			ev, err := e.evaluate(&r.Properties[i].Type, depth+1)
			if err != nil {
				return nil, err
			}
			out.Properties[i] = r.Properties[i]
			out.Properties[i].Type = *ev
		}
	}
	if len(r.Params) > 0 {
		out.Params = make([]frontend.Field, len(r.Params))
		for i := range r.Params {
			ev, err := e.evaluate(&r.Params[i].Type, depth+1)
			if err != nil {
				return nil, err
			}
			out.Params[i] = r.Params[i]
			out.Params[i].Type = *ev
		}
	}
	return &out, nil
}

// evalExtraBuiltinUtility 求值字符串内置变换工具类型（Uppercase/Lowercase/Capitalize/Uncapitalize）
// 以及条件/推导标准工具类型（Exclude/Extract/NonNullable/ReturnType/Parameters/Awaited）。
func (e *Evaluator) evalExtraBuiltinUtility(name string, args []frontend.Type, depth int) (*frontend.Type, bool, error) {
	switch name {
	case "Uppercase", "Lowercase", "Capitalize", "Uncapitalize":
		if len(args) != 1 {
			return nil, false, nil
		}
		res, err := e.evalStringIntrinsic(name, &args[0], depth+1)
		return res, true, err

	case "Exclude":
		if len(args) != 2 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth+1)
		if err != nil {
			return nil, true, err
		}
		excl, err := e.evaluate(&args[1], depth+1)
		if err != nil {
			return nil, true, err
		}
		return e.Exclude(base, excl), true, nil

	case "Extract":
		if len(args) != 2 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth+1)
		if err != nil {
			return nil, true, err
		}
		target, err := e.evaluate(&args[1], depth+1)
		if err != nil {
			return nil, true, err
		}
		return e.Narrow(base, target), true, nil

	case "NonNullable":
		if len(args) != 1 {
			return nil, false, nil
		}
		base, err := e.evaluate(&args[0], depth+1)
		if err != nil {
			return nil, true, err
		}
		noNull := e.Exclude(base, &frontend.Type{Kind: frontend.KindNull})
		return e.Exclude(noNull, &frontend.Type{Kind: frontend.KindUndefined}), true, nil

	case "ReturnType":
		if len(args) != 1 {
			return nil, false, nil
		}
		fn, err := e.evaluate(&args[0], depth+1)
		if err != nil {
			return nil, true, err
		}
		if fn == nil || fn.Kind != frontend.KindFunction || fn.Result == nil {
			return &frontend.Type{Kind: frontend.KindNever}, true, nil
		}
		res, err := e.evaluate(fn.Result, depth+1)
		return res, true, err

	case "Parameters":
		if len(args) != 1 {
			return nil, false, nil
		}
		fn, err := e.evaluate(&args[0], depth+1)
		if err != nil {
			return nil, true, err
		}
		if fn == nil || fn.Kind != frontend.KindFunction {
			return &frontend.Type{Kind: frontend.KindNever}, true, nil
		}
		elems := make([]frontend.Type, len(fn.Params))
		for i, p := range fn.Params {
			elems[i] = p.Type
		}
		return &frontend.Type{Kind: frontend.KindTuple, Elements: elems}, true, nil

	case "Awaited":
		if len(args) != 1 {
			return nil, false, nil
		}
		res, err := e.evalAwaited(&args[0], depth+1)
		return res, true, err
	}
	return nil, false, nil
}

func (e *Evaluator) evalAwaited(t *frontend.Type, depth int) (*frontend.Type, error) {
	if depth > maxEvalDepth {
		return nil, &EvalBudgetError{
			Kind:   "depth",
			Limit:  maxEvalDepth,
			Detail: fmt.Sprintf("Awaited 类型展开超过最大递归深度 %d", maxEvalDepth),
		}
	}
	ev, err := e.evaluate(t, depth+1)
	if err != nil || ev == nil {
		return ev, err
	}
	switch ev.Kind {
	case frontend.KindUnion:
		members := make([]frontend.Type, 0, len(ev.Members))
		for i := range ev.Members {
			part, err := e.evalAwaited(&ev.Members[i], depth+1)
			if err != nil {
				return nil, err
			}
			if part != nil {
				members = append(members, *part)
			}
		}
		return e.evalUnion(members, depth+1)
	case frontend.KindPromise:
		if ev.Element == nil {
			return &frontend.Type{Kind: frontend.KindVoid}, nil
		}
		return e.evalAwaited(ev.Element, depth+1)
	default:
		return ev, nil
	}
}

func (e *Evaluator) evalStringIntrinsic(op string, arg *frontend.Type, depth int) (*frontend.Type, error) {
	ev, err := e.evaluate(arg, depth+1)
	if err != nil || ev == nil {
		return ev, err
	}
	if ev.Kind == frontend.KindNever {
		return &frontend.Type{Kind: frontend.KindNever}, nil
	}
	if ev.Kind == frontend.KindUnion {
		members := make([]frontend.Type, 0, len(ev.Members))
		for i := range ev.Members {
			part, err := e.evalStringIntrinsic(op, &ev.Members[i], depth+1)
			if err != nil {
				return nil, err
			}
			if part != nil {
				members = append(members, *part)
			}
		}
		return e.evalUnion(members, depth+1)
	}
	if ev.Kind == frontend.KindString {
		if ev.IsLiteral() {
			lit := frontend.StringLiteral(applyStringIntrinsic(op, ev.Literal))
			return &lit, nil
		}
		if len(ev.LiteralValues) > 0 {
			members := make([]frontend.Type, 0, len(ev.LiteralValues))
			for _, v := range ev.LiteralValues {
				members = append(members, frontend.StringLiteral(applyStringIntrinsic(op, v)))
			}
			return e.evalUnion(members, depth+1)
		}
		return &frontend.Type{Kind: frontend.KindString}, nil
	}
	return ev, nil
}

func applyStringIntrinsic(op, s string) string {
	switch op {
	case "Uppercase":
		return strings.ToUpper(s)
	case "Lowercase":
		return strings.ToLower(s)
	case "Capitalize":
		if s == "" {
			return ""
		}
		r, size := utf8.DecodeRuneInString(s)
		return string(unicode.ToUpper(r)) + s[size:]
	case "Uncapitalize":
		if s == "" {
			return ""
		}
		r, size := utf8.DecodeRuneInString(s)
		return string(unicode.ToLower(r)) + s[size:]
	default:
		return s
	}
}

// evalConditional 求值条件类型 `CheckType extends ExtendsType ? TrueType : FalseType`。
// 支持联合分布求值、infer 模式匹配与递归条件类型。
func (e *Evaluator) evalConditional(t *frontend.Type, depth int) (*frontend.Type, error) {
	if depth > maxEvalDepth {
		return nil, &EvalBudgetError{
			Kind:   "depth",
			Limit:  maxEvalDepth,
			Detail: fmt.Sprintf("条件类型求值超过最大递归深度 %d", maxEvalDepth),
		}
	}
	check, err := e.evaluate(t.CheckType, depth+1)
	if err != nil || check == nil {
		return check, err
	}
	if check.Kind == frontend.KindNever {
		return &frontend.Type{Kind: frontend.KindNever}, nil
	}
	// 联合分布：当被检查类型是联合或坍缩的字面量联合时，逐成员分布求值。
	if check.Kind == frontend.KindUnion {
		results := make([]frontend.Type, 0, len(check.Members))
		for i := range check.Members {
			part, err := e.evalSingleConditional(&check.Members[i], t.ExtendsType, t.TrueType, t.FalseType, depth+1)
			if err != nil {
				return nil, err
			}
			if part != nil {
				results = append(results, *part)
			}
		}
		return e.evalUnion(results, depth+1)
	}
	if (check.Kind == frontend.KindString || check.Kind == frontend.KindNumber) && len(check.LiteralValues) > 0 {
		results := make([]frontend.Type, 0, len(check.LiteralValues))
		for _, v := range check.LiteralValues {
			var lit frontend.Type
			if check.Kind == frontend.KindString {
				lit = frontend.StringLiteral(v)
			} else {
				lit = frontend.NumberLiteral(v)
			}
			part, err := e.evalSingleConditional(&lit, t.ExtendsType, t.TrueType, t.FalseType, depth+1)
			if err != nil {
				return nil, err
			}
			if part != nil {
				results = append(results, *part)
			}
		}
		return e.evalUnion(results, depth+1)
	}
	return e.evalSingleConditional(check, t.ExtendsType, t.TrueType, t.FalseType, depth+1)
}

func (e *Evaluator) evalSingleConditional(check, extendsType, trueType, falseType *frontend.Type, depth int) (*frontend.Type, error) {
	if containsInfer(extendsType) {
		inferred := make(map[string]frontend.Type)
		if e.matchInfer(check, extendsType, inferred, depth+1) {
			boundTrue := substTypePartial(trueType, inferred)
			return e.evaluate(boundTrue, depth+1)
		}
		return e.evaluate(falseType, depth+1)
	}
	ext, err := e.evaluate(extendsType, depth+1)
	if err != nil {
		return nil, err
	}
	if e.AssignableTo(check, ext) {
		return e.evaluate(trueType, depth+1)
	}
	return e.evaluate(falseType, depth+1)
}

func containsInfer(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == frontend.KindInfer {
		return true
	}
	if containsInfer(t.Key) || containsInfer(t.Element) || containsInfer(t.Result) ||
		containsInfer(t.Constraint) || containsInfer(t.CheckType) || containsInfer(t.ExtendsType) ||
		containsInfer(t.TrueType) || containsInfer(t.FalseType) || containsInfer(t.NameType) {
		return true
	}
	for i := range t.Elements {
		if containsInfer(&t.Elements[i]) {
			return true
		}
	}
	for i := range t.Members {
		if containsInfer(&t.Members[i]) {
			return true
		}
	}
	for i := range t.TypeArgs {
		if containsInfer(&t.TypeArgs[i]) {
			return true
		}
	}
	for i := range t.Properties {
		if containsInfer(&t.Properties[i].Type) {
			return true
		}
	}
	for i := range t.Params {
		if containsInfer(&t.Params[i].Type) {
			return true
		}
	}
	for i := range t.TemplateTypes {
		if containsInfer(&t.TemplateTypes[i]) {
			return true
		}
	}
	return false
}

// matchInfer 在条件类型 extends 子句中对 actual 进行结构模式匹配并绑定 infer 变量。
func (e *Evaluator) matchInfer(actual, pattern *frontend.Type, inferred map[string]frontend.Type, depth int) bool {
	if actual == nil || pattern == nil || depth > maxEvalDepth {
		return false
	}
	ua, err := e.evaluate(actual, depth+1)
	if err != nil || ua == nil {
		ua = e.Resolve(actual)
	}
	if ua == nil {
		return false
	}
	if pattern.Kind == frontend.KindInfer {
		if pattern.Constraint != nil {
			constraint, err := e.evaluate(pattern.Constraint, depth+1)
			if err != nil || constraint == nil || !e.AssignableTo(ua, constraint) {
				return false
			}
		}
		if existing, ok := inferred[pattern.Name]; ok {
			if e.sameExact(&existing, ua) {
				return true
			}
			// 多处同名 infer 协变合并为联合类型。
			merged, err := e.evalUnion([]frontend.Type{existing, *ua}, depth+1)
			if err != nil || merged == nil {
				return false
			}
			inferred[pattern.Name] = *merged
			return true
		}
		inferred[pattern.Name] = *ua
		return true
	}
	if !containsInfer(pattern) {
		ep, err := e.evaluate(pattern, depth+1)
		if err != nil || ep == nil {
			return false
		}
		return e.AssignableTo(ua, ep)
	}
	switch pattern.Kind {
	case frontend.KindPromise, frontend.KindGenerator, frontend.KindAsyncGenerator, frontend.KindArray, frontend.KindList, frontend.KindSet:
		if ua.Kind != pattern.Kind || ua.Element == nil || pattern.Element == nil {
			return false
		}
		return e.matchInfer(ua.Element, pattern.Element, inferred, depth+1)
	case frontend.KindMap:
		if ua.Kind != frontend.KindMap || ua.Key == nil || ua.Element == nil || pattern.Key == nil || pattern.Element == nil {
			return false
		}
		return e.matchInfer(ua.Key, pattern.Key, inferred, depth+1) &&
			e.matchInfer(ua.Element, pattern.Element, inferred, depth+1)
	case frontend.KindTuple:
		if ua.Kind != frontend.KindTuple || len(ua.Elements) != len(pattern.Elements) {
			return false
		}
		for i := range pattern.Elements {
			if !e.matchInfer(&ua.Elements[i], &pattern.Elements[i], inferred, depth+1) {
				return false
			}
		}
		return true
	case frontend.KindFunction:
		if ua.Kind != frontend.KindFunction {
			return false
		}
		if len(pattern.Params) == 1 && pattern.Params[0].Rest {
			tupleElems := make([]frontend.Type, len(ua.Params))
			for i, p := range ua.Params {
				tupleElems[i] = p.Type
			}
			tupleType := frontend.Type{Kind: frontend.KindTuple, Elements: tupleElems}
			if !e.matchInfer(&tupleType, &pattern.Params[0].Type, inferred, depth+1) {
				return false
			}
		} else {
			if len(pattern.Params) > len(ua.Params) {
				return false
			}
			for i := range pattern.Params {
				if !e.matchInfer(&ua.Params[i].Type, &pattern.Params[i].Type, inferred, depth+1) {
					return false
				}
			}
		}
		if pattern.Result != nil {
			if ua.Result == nil {
				return false
			}
			return e.matchInfer(ua.Result, pattern.Result, inferred, depth+1)
		}
		return true
	case frontend.KindObject:
		if ua.Kind != frontend.KindObject {
			return false
		}
		propMap := make(map[string]frontend.Property, len(ua.Properties))
		for _, p := range ua.Properties {
			propMap[p.Name] = p
		}
		for _, pp := range pattern.Properties {
			ap, ok := propMap[pp.Name]
			if !ok {
				if pp.Optional {
					continue
				}
				return false
			}
			if !e.matchInfer(&ap.Type, &pp.Type, inferred, depth+1) {
				return false
			}
		}
		return true
	case frontend.KindTemplateLiteral:
		return e.matchTemplateLiteralInfer(ua, pattern, inferred, depth+1)
	case frontend.KindUnion:
		for i := range pattern.Members {
			snap := cloneTypeMap(inferred)
			if e.matchInfer(ua, &pattern.Members[i], snap, depth+1) {
				for k, v := range snap {
					inferred[k] = v
				}
				return true
			}
		}
		return false
	case frontend.KindNamed:
		if pattern.Name == "Promise" && len(pattern.TypeArgs) == 1 {
			if ua.Kind != frontend.KindPromise || ua.Element == nil {
				return false
			}
			return e.matchInfer(ua.Element, &pattern.TypeArgs[0], inferred, depth+1)
		}
		if pattern.Name == "Array" && len(pattern.TypeArgs) == 1 {
			if ua.Kind != frontend.KindArray || ua.Element == nil {
				return false
			}
			return e.matchInfer(ua.Element, &pattern.TypeArgs[0], inferred, depth+1)
		}
	}
	return false
}

// matchTemplateLiteralInfer 将字符串字面量与模板字面量模式（如 `get${infer Prop}`）匹配并推导 infer 变量。
func (e *Evaluator) matchTemplateLiteralInfer(actual, pattern *frontend.Type, inferred map[string]frontend.Type, depth int) bool {
	if actual == nil || actual.Kind != frontend.KindString || !actual.IsLiteral() {
		return false
	}
	texts := pattern.TemplateTexts
	types := pattern.TemplateTypes
	if len(texts) != len(types)+1 {
		return false
	}
	s := actual.Literal
	if !strings.HasPrefix(s, texts[0]) {
		return false
	}
	rest := s[len(texts[0]):]
	for i := 0; i < len(types); i++ {
		nextText := texts[i+1]
		isLast := i == len(types)-1
		var captured string
		if isLast {
			if !strings.HasSuffix(rest, nextText) {
				return false
			}
			captured = rest[:len(rest)-len(nextText)]
			rest = ""
		} else if nextText != "" {
			idx := strings.Index(rest, nextText)
			if idx < 0 {
				return false
			}
			captured = rest[:idx]
			rest = rest[idx+len(nextText):]
		} else {
			// 相邻两个占位符之间无静态分隔符时，按 TypeScript 规则取首字符。
			if len(rest) == 0 {
				captured = ""
			} else {
				_, size := utf8.DecodeRuneInString(rest)
				captured = rest[:size]
				rest = rest[size:]
			}
		}
		capLit := frontend.StringLiteral(captured)
		if !e.matchInfer(&capLit, &types[i], inferred, depth+1) {
			return false
		}
	}
	return rest == ""
}

// evalMapped 求值映射类型 `{ [K in Constraint as NameType]: Element }`（含 readonly / ? 修饰符与 Key Remapping）。
func (e *Evaluator) evalMapped(t *frontend.Type, depth int) (*frontend.Type, error) {
	if depth > maxEvalDepth {
		return nil, &EvalBudgetError{
			Kind:   "depth",
			Limit:  maxEvalDepth,
			Detail: fmt.Sprintf("映射类型求值超过最大递归深度 %d", maxEvalDepth),
		}
	}
	// 识别同态映射 `[K in keyof Source]`，以便在未显式指定修饰符时保留原属性的 optional / readonly。
	var sourceProps map[string]frontend.Property
	if t.Constraint != nil && t.Constraint.Kind == frontend.KindKeyOf && t.Constraint.Element != nil {
		if srcObj, err := e.evaluate(t.Constraint.Element, depth+1); err == nil && srcObj != nil && srcObj.Kind == frontend.KindObject {
			sourceProps = make(map[string]frontend.Property, len(srcObj.Properties))
			for _, p := range srcObj.Properties {
				sourceProps[p.Name] = p
			}
		}
	}

	keys, ok := e.extractLiteralKeys(t.Constraint, depth+1)
	if !ok {
		return nil, fmt.Errorf("映射类型键约束 %s 无法展开为有限字面量键集合", t.Constraint.String())
	}

	props := make([]frontend.Property, 0, len(keys))
	seen := make(map[string]int, len(keys))

	for _, origKey := range keys {
		env := map[string]frontend.Type{
			t.TypeParam: frontend.StringLiteral(origKey),
		}
		targetKeys := []string{origKey}
		if t.NameType != nil {
			remappedExpr := substTypePartial(t.NameType, env)
			remapped, err := e.evaluate(remappedExpr, depth+1)
			if err != nil {
				return nil, err
			}
			if remapped == nil || remapped.Kind == frontend.KindNever {
				// Key Remapping 求值为 never 时过滤掉该属性。
				continue
			}
			rk, ok := e.extractLiteralKeys(remapped, depth+1)
			if !ok {
				return nil, fmt.Errorf("映射类型 Key Remapping %s 未求值为字符串字面量键", remapped.String())
			}
			targetKeys = rk
		}

		valExpr := substTypePartial(t.Element, env)
		valType, err := e.evaluate(valExpr, depth+1)
		if err != nil {
			return nil, err
		}
		if valType == nil {
			valType = &frontend.Type{Kind: frontend.KindNever}
		}

		readonly := false
		optional := false
		if orig, ok := sourceProps[origKey]; ok {
			readonly = orig.Readonly
			optional = orig.Optional
		}
		switch t.ReadonlyMod {
		case "+":
			readonly = true
		case "-":
			readonly = false
		}
		switch t.OptionalMod {
		case "+":
			optional = true
		case "-":
			optional = false
			valType = e.Exclude(valType, &frontend.Type{Kind: frontend.KindUndefined})
		}

		for _, tk := range targetKeys {
			prop := frontend.Property{
				Name:     tk,
				Optional: optional,
				Readonly: readonly,
				Type:     *valType,
			}
			if idx, dup := seen[tk]; dup {
				props[idx] = prop
			} else {
				seen[tk] = len(props)
				props = append(props, prop)
			}
		}
	}

	return &frontend.Type{
		Kind:       frontend.KindObject,
		Properties: props,
	}, nil
}

// evalTemplateLiteral 求值模板字面量类型 `` `${T1}_${T2}` ``，支持字面量拼接与联合笛卡尔积展开。
func (e *Evaluator) evalTemplateLiteral(t *frontend.Type, depth int) (*frontend.Type, error) {
	if len(t.TemplateTexts) != len(t.TemplateTypes)+1 {
		return nil, fmt.Errorf("模板字面量类型文本段与插值数量不匹配")
	}
	if len(t.TemplateTypes) == 0 {
		lit := frontend.StringLiteral(t.TemplateTexts[0])
		return &lit, nil
	}

	slotValues := make([][]string, len(t.TemplateTypes))
	for i := range t.TemplateTypes {
		ev, err := e.evaluate(&t.TemplateTypes[i], depth+1)
		if err != nil {
			return nil, err
		}
		if ev == nil || ev.Kind == frontend.KindNever {
			return &frontend.Type{Kind: frontend.KindNever}, nil
		}
		vals, finite := e.expandTemplateSlot(ev, depth+1)
		if !finite {
			// 包含通用 string/number 等无限域插值，退化为 string 类型。
			return &frontend.Type{Kind: frontend.KindString}, nil
		}
		if len(vals) == 0 {
			return &frontend.Type{Kind: frontend.KindNever}, nil
		}
		slotValues[i] = vals
	}

	combos := []string{t.TemplateTexts[0]}
	for i, vals := range slotValues {
		suffix := t.TemplateTexts[i+1]
		if len(combos)*len(vals) > maxTemplateExpansion {
			return &frontend.Type{Kind: frontend.KindString}, nil
		}
		next := make([]string, 0, len(combos)*len(vals))
		for _, prefix := range combos {
			for _, v := range vals {
				next = append(next, prefix+v+suffix)
			}
		}
		combos = next
	}

	if len(combos) == 1 {
		lit := frontend.StringLiteral(combos[0])
		return &lit, nil
	}
	members := make([]frontend.Type, len(combos))
	for i, s := range combos {
		members[i] = frontend.StringLiteral(s)
	}
	return e.evalUnion(members, depth+1)
}

func (e *Evaluator) expandTemplateSlot(t *frontend.Type, depth int) ([]string, bool) {
	if t == nil || depth > maxEvalDepth {
		return nil, false
	}
	switch t.Kind {
	case frontend.KindNever:
		return nil, true
	case frontend.KindString:
		if t.IsLiteral() {
			return []string{t.Literal}, true
		}
		if len(t.LiteralValues) > 0 {
			return append([]string(nil), t.LiteralValues...), true
		}
		return nil, false
	case frontend.KindNumber:
		if t.IsLiteral() {
			return []string{t.Literal}, true
		}
		if len(t.LiteralValues) > 0 {
			return append([]string(nil), t.LiteralValues...), true
		}
		return nil, false
	case frontend.KindBoolean:
		if t.IsLiteral() {
			return []string{t.Literal}, true
		}
		return []string{"true", "false"}, true
	case frontend.KindNull:
		return []string{"null"}, true
	case frontend.KindUndefined:
		return []string{"undefined"}, true
	case frontend.KindUnion:
		var out []string
		for i := range t.Members {
			vals, finite := e.expandTemplateSlot(&t.Members[i], depth+1)
			if !finite {
				return nil, false
			}
			out = append(out, vals...)
			if len(out) > maxTemplateExpansion {
				return nil, false
			}
		}
		return out, true
	default:
		return nil, false
	}
}

// evalIndexAccess 求值索引访问类型 T[K]，支持对象、数组、元组及字面量键联合。
func (e *Evaluator) evalIndexAccess(objType, keyType *frontend.Type, depth int) (*frontend.Type, error) {
	obj, err := e.evaluate(objType, depth+1)
	if err != nil || obj == nil {
		return nil, err
	}
	key, err := e.evaluate(keyType, depth+1)
	if err != nil || key == nil {
		return nil, err
	}
	if key.Kind == frontend.KindNever {
		return &frontend.Type{Kind: frontend.KindNever}, nil
	}
	if key.Kind == frontend.KindUnion {
		members := make([]frontend.Type, 0, len(key.Members))
		for i := range key.Members {
			part, err := e.evalIndexAccess(obj, &key.Members[i], depth+1)
			if err != nil {
				return nil, err
			}
			members = append(members, *part)
		}
		return e.evalUnion(members, depth+1)
	}
	if key.Kind == frontend.KindString && len(key.LiteralValues) > 0 {
		members := make([]frontend.Type, 0, len(key.LiteralValues))
		for _, k := range key.LiteralValues {
			lit := frontend.StringLiteral(k)
			part, err := e.evalIndexAccess(obj, &lit, depth+1)
			if err != nil {
				return nil, err
			}
			members = append(members, *part)
		}
		return e.evalUnion(members, depth+1)
	}
	switch obj.Kind {
	case frontend.KindObject:
		if key.Kind != frontend.KindString || !key.IsLiteral() {
			return nil, fmt.Errorf("对象索引访问键必须是字符串字面量，实际为 %s", key.String())
		}
		for i := range obj.Properties {
			if obj.Properties[i].Name == key.Literal {
				p := obj.Properties[i]
				if p.Optional {
					return e.evalUnion([]frontend.Type{p.Type, {Kind: frontend.KindUndefined}}, depth+1)
				}
				cp := p.Type
				return &cp, nil
			}
		}
		return nil, fmt.Errorf("类型 %s 上不存在属性 %q", obj.String(), key.Literal)
	case frontend.KindArray:
		if key.Kind != frontend.KindNumber {
			return nil, fmt.Errorf("数组索引访问键必须是 number，实际为 %s", key.String())
		}
		if obj.Element == nil {
			return &frontend.Type{Kind: frontend.KindNever}, nil
		}
		cp := *obj.Element
		return &cp, nil
	case frontend.KindTuple:
		if key.Kind != frontend.KindNumber {
			return nil, fmt.Errorf("元组索引访问键必须是 number，实际为 %s", key.String())
		}
		if key.IsLiteral() {
			idx, err := strconv.Atoi(key.Literal)
			if err != nil || idx < 0 || idx >= len(obj.Elements) {
				return nil, fmt.Errorf("元组索引 %q 越界（长度 %d）", key.Literal, len(obj.Elements))
			}
			cp := obj.Elements[idx]
			return &cp, nil
		}
		return e.evalUnion(obj.Elements, depth+1)
	default:
		return nil, fmt.Errorf("不支持对类型 %s 进行索引访问", obj.String())
	}
}

// substTypePartial 对类型表达式执行词法作用域感知的局部类型参数替换：
// 未绑定的类型参数保持原样；MappedType.TypeParam 遮蔽内层 NameType 与 Element 中的同名参数；
// ConditionalType 的 ExtendsType 中声明的 infer 变量遮蔽 TrueType 中的同名参数。
func substTypePartial(t *frontend.Type, env map[string]frontend.Type) *frontend.Type {
	if t == nil || len(env) == 0 {
		return t
	}
	if t.Kind == frontend.KindTypeParameter {
		if bound, ok := env[t.Name]; ok {
			cp := bound
			return &cp
		}
		cp := *t
		return &cp
	}
	if t.Kind == frontend.KindRef {
		cp := *t
		return &cp
	}
	out := *t
	if t.Kind == frontend.KindMapped {
		out.Constraint = substTypePartial(t.Constraint, env)
		innerEnv := envWithout(env, t.TypeParam)
		out.NameType = substTypePartial(t.NameType, innerEnv)
		out.Element = substTypePartial(t.Element, innerEnv)
		return &out
	}
	if t.Kind == frontend.KindConditional {
		out.CheckType = substTypePartial(t.CheckType, env)
		out.ExtendsType = substTypePartial(t.ExtendsType, env)
		inferNames := collectInferNames(t.ExtendsType)
		trueEnv := env
		if len(inferNames) > 0 {
			trueEnv = envWithoutNames(env, inferNames)
		}
		out.TrueType = substTypePartial(t.TrueType, trueEnv)
		out.FalseType = substTypePartial(t.FalseType, env)
		return &out
	}
	if t.Constraint != nil {
		out.Constraint = substTypePartial(t.Constraint, env)
	}
	if t.Key != nil {
		out.Key = substTypePartial(t.Key, env)
	}
	if t.Element != nil {
		out.Element = substTypePartial(t.Element, env)
	}
	if t.Result != nil {
		out.Result = substTypePartial(t.Result, env)
	}
	if t.NameType != nil {
		out.NameType = substTypePartial(t.NameType, env)
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]frontend.Type, len(t.Elements))
		for i := range t.Elements {
			out.Elements[i] = *substTypePartial(&t.Elements[i], env)
		}
	}
	if len(t.Members) > 0 {
		out.Members = make([]frontend.Type, len(t.Members))
		for i := range t.Members {
			out.Members[i] = *substTypePartial(&t.Members[i], env)
		}
	}
	if len(t.TypeArgs) > 0 {
		out.TypeArgs = make([]frontend.Type, len(t.TypeArgs))
		for i := range t.TypeArgs {
			out.TypeArgs[i] = *substTypePartial(&t.TypeArgs[i], env)
		}
	}
	if len(t.Properties) > 0 {
		out.Properties = make([]frontend.Property, len(t.Properties))
		for i := range t.Properties {
			out.Properties[i] = t.Properties[i]
			out.Properties[i].Type = *substTypePartial(&t.Properties[i].Type, env)
		}
	}
	if len(t.Params) > 0 {
		out.Params = make([]frontend.Field, len(t.Params))
		for i := range t.Params {
			out.Params[i] = t.Params[i]
			out.Params[i].Type = *substTypePartial(&t.Params[i].Type, env)
		}
	}
	if len(t.TemplateTypes) > 0 {
		out.TemplateTypes = make([]frontend.Type, len(t.TemplateTypes))
		for i := range t.TemplateTypes {
			out.TemplateTypes[i] = *substTypePartial(&t.TemplateTypes[i], env)
		}
	}
	return &out
}

func envWithout(env map[string]frontend.Type, name string) map[string]frontend.Type {
	if _, ok := env[name]; !ok {
		return env
	}
	cp := make(map[string]frontend.Type, len(env)-1)
	for k, v := range env {
		if k != name {
			cp[k] = v
		}
	}
	return cp
}

func envWithoutNames(env map[string]frontend.Type, names map[string]bool) map[string]frontend.Type {
	cp := make(map[string]frontend.Type, len(env))
	for k, v := range env {
		if !names[k] {
			cp[k] = v
		}
	}
	return cp
}

func cloneTypeMap(m map[string]frontend.Type) map[string]frontend.Type {
	cp := make(map[string]frontend.Type, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

func collectInferNames(t *frontend.Type) map[string]bool {
	var out map[string]bool
	var walk func(*frontend.Type)
	walk = func(cur *frontend.Type) {
		if cur == nil {
			return
		}
		if cur.Kind == frontend.KindInfer && cur.Name != "" {
			if out == nil {
				out = make(map[string]bool)
			}
			out[cur.Name] = true
		}
		walk(cur.Key)
		walk(cur.Element)
		walk(cur.Result)
		walk(cur.Constraint)
		walk(cur.CheckType)
		walk(cur.ExtendsType)
		walk(cur.TrueType)
		walk(cur.FalseType)
		walk(cur.NameType)
		for i := range cur.Elements {
			walk(&cur.Elements[i])
		}
		for i := range cur.Members {
			walk(&cur.Members[i])
		}
		for i := range cur.TypeArgs {
			walk(&cur.TypeArgs[i])
		}
		for i := range cur.Properties {
			walk(&cur.Properties[i].Type)
		}
		for i := range cur.Params {
			walk(&cur.Params[i].Type)
		}
		for i := range cur.TemplateTypes {
			walk(&cur.TemplateTypes[i])
		}
	}
	walk(t)
	return out
}
