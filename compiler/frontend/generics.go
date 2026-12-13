package frontend

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

// TypeParametersOf 返回一个声明签名里出现的类型参数名，按参数表再返回值的
// 首次出现顺序去重。泛型函数没有单独的类型参数表时，这是 NIR 单态化需要的
// 最小信息；约束不参与运行时布局。
func (f *Facts) TypeParametersOf(d *Declaration) []string {
	if d == nil {
		return nil
	}
	seen := make(map[string]bool)
	seenRef := make(map[int]bool)
	var names []string
	var collect func(*Type)
	collect = func(t *Type) {
		if t == nil {
			return
		}
		if t.Kind == KindRef {
			if f == nil || t.Ref <= 0 || seenRef[t.Ref] {
				return
			}
			seenRef[t.Ref] = true
			if entry, ok := f.TypeByRef(t.Ref); ok {
				collect(entry)
			}
			return
		}
		if t.Kind == KindTypeParameter {
			if t.Name != "" && !seen[t.Name] {
				seen[t.Name] = true
				names = append(names, t.Name)
			}
			return
		}
		collect(t.Key)
		collect(t.Element)
		for i := range t.Elements {
			collect(&t.Elements[i])
		}
		for i := range t.Members {
			collect(&t.Members[i])
		}
		for i := range t.TypeArgs {
			collect(&t.TypeArgs[i])
		}
		for i := range t.Properties {
			collect(&t.Properties[i].Type)
		}
		for i := range t.Methods {
			collect(&t.Methods[i].Type)
		}
		for i := range t.Params {
			collect(&t.Params[i].Type)
		}
		collect(t.Result)
		for i := range t.ConstructSignatures {
			for j := range t.ConstructSignatures[i].Params {
				collect(&t.ConstructSignatures[i].Params[j].Type)
			}
			collect(t.ConstructSignatures[i].Result)
		}
		for i := range t.CallSignatures {
			for j := range t.CallSignatures[i].Params {
				collect(&t.CallSignatures[i].Params[j].Type)
			}
			collect(t.CallSignatures[i].Result)
		}
		collect(t.Constraint)
		collect(t.CheckType)
		collect(t.ExtendsType)
		collect(t.TrueType)
		collect(t.FalseType)
		collect(t.NameType)
		for i := range t.TemplateTypes {
			collect(&t.TemplateTypes[i])
		}
	}
	for _, name := range d.TypeParams {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, id := range d.Parameters {
		if param, ok := f.Declaration(id); ok {
			collect(param.Type)
		}
	}
	collect(d.Result)
	return names
}

// TypeParametersInType 返回单个类型摘要里出现的所有类型参数名（含 TypeTable 递归引用）。
func (f *Facts) TypeParametersInType(t *Type) []string {
	if t == nil {
		return nil
	}
	seen := make(map[string]bool)
	seenRef := make(map[int]bool)
	var names []string
	var collect func(*Type)
	collect = func(cur *Type) {
		if cur == nil {
			return
		}
		if cur.Kind == KindRef {
			if f == nil || cur.Ref <= 0 || seenRef[cur.Ref] {
				return
			}
			seenRef[cur.Ref] = true
			if entry, ok := f.TypeByRef(cur.Ref); ok {
				collect(entry)
			}
			return
		}
		if cur.Kind == KindTypeParameter {
			if cur.Name != "" && !seen[cur.Name] {
				seen[cur.Name] = true
				names = append(names, cur.Name)
			}
			return
		}
		collect(cur.Key)
		collect(cur.Element)
		for i := range cur.Elements {
			collect(&cur.Elements[i])
		}
		for i := range cur.Members {
			collect(&cur.Members[i])
		}
		for i := range cur.TypeArgs {
			collect(&cur.TypeArgs[i])
		}
		for i := range cur.Properties {
			collect(&cur.Properties[i].Type)
		}
		for i := range cur.Methods {
			collect(&cur.Methods[i].Type)
		}
		for i := range cur.Params {
			collect(&cur.Params[i].Type)
		}
		collect(cur.Result)
		for i := range cur.ConstructSignatures {
			for j := range cur.ConstructSignatures[i].Params {
				collect(&cur.ConstructSignatures[i].Params[j].Type)
			}
			collect(cur.ConstructSignatures[i].Result)
		}
		for i := range cur.CallSignatures {
			for j := range cur.CallSignatures[i].Params {
				collect(&cur.CallSignatures[i].Params[j].Type)
			}
			collect(cur.CallSignatures[i].Result)
		}
		collect(cur.Constraint)
		collect(cur.CheckType)
		collect(cur.ExtendsType)
		collect(cur.TrueType)
		collect(cur.FalseType)
		collect(cur.NameType)
		for i := range cur.TemplateTypes {
			collect(&cur.TemplateTypes[i])
		}
	}
	collect(t)
	return names
}

// InferTypeParams 从实参类型推断类型参数（无 TypeTable 上下文版本）。
func InferTypeParams(params, args []Type) (map[string]Type, bool) {
	return (*Facts)(nil).InferTypeParams(params, args)
}

// InferTypeParams 在 Facts.TypeTable 上下文中从实参类型推断类型参数。
// 支持顶层、数组/List 元素、元组位置、对象属性、函数类型、两成员可空联合以及
// 递归泛型接口（如 TreeNode<T>）。
func (f *Facts) InferTypeParams(params, args []Type) (map[string]Type, bool) {
	if len(params) != len(args) {
		return nil, false
	}
	subst := make(map[string]Type)
	seen := make(map[samePair]bool)
	for i := range params {
		if !f.unifyType(&params[i], &args[i], subst, seen, 0) {
			return nil, false
		}
	}
	return subst, true
}

// InferGenericCallTypeParams 从支持可选、默认、剩余参数、显式类型实参（callNode.TypeArgs）
// 与展开实参（SpreadElement）的泛型调用推断类型参数；若仍未覆盖全部类型参数，再尝试从调用结果类型回推。
func (f *Facts) InferGenericCallTypeParams(decl *Declaration, params []Type, args []Node, actuals []Type, callResult *Type, explicitTypeArgs ...Type) (map[string]Type, bool) {
	if decl == nil || len(params) != len(decl.Parameters) || len(args) != len(actuals) {
		return nil, false
	}
	subst := make(map[string]Type)
	tpNames := f.TypeParametersOf(decl)
	for i := 0; i < len(explicitTypeArgs) && i < len(tpNames); i++ {
		subst[tpNames[i]] = explicitTypeArgs[i]
	}
	paramDecls := make([]*Declaration, len(decl.Parameters))
	restIdx := -1
	var restElem *Type
	for i, pid := range decl.Parameters {
		pd, ok := f.Declaration(pid)
		if !ok {
			return nil, false
		}
		paramDecls[i] = pd
		if pd.Rest {
			restIdx = i
			if rp := f.ResolveType(&params[i]); rp != nil && rp.Kind == KindArray && rp.Element != nil {
				restElem = rp.Element
			}
		}
	}

	unwrapParamForArg := func(pIdx int, actual *Type) (Type, bool) {
		pd := paramDecls[pIdx]
		pt := params[pIdx]
		actualRes := f.ResolveType(actual)
		if (pd.Optional || pd.HasDefault) && actualRes != nil && actualRes.Kind == KindUndefined {
			return Type{}, false
		}
		if pd.Optional && !pd.HasDefault {
			if pPayload, nullish, ok := splitNullableUnion(f.ResolveType(&pt)); ok && nullish == KindUndefined {
				if actualRes != nil && actualRes.Kind != KindUnion {
					return *pPayload, true
				}
			}
		}
		return pt, true
	}

	type pair struct {
		param  Type
		actual Type
	}
	var pairs []pair
	pIdx := 0
	for i := range args {
		if args[i].Kind == "SpreadElement" {
			sType := f.ResolveType(&actuals[i])
			if sType == nil {
				return nil, false
			}
			switch sType.Kind {
			case KindTuple:
				for _, el := range sType.Elements {
					if restIdx >= 0 && pIdx >= restIdx {
						if restElem != nil {
							pairs = append(pairs, pair{param: *restElem, actual: el})
						}
					} else if pIdx < len(params) {
						if pt, ok := unwrapParamForArg(pIdx, &el); ok {
							pairs = append(pairs, pair{param: pt, actual: el})
						}
					}
					pIdx++
				}
			case KindArray:
				if sType.Element == nil {
					return nil, false
				}
				if restIdx >= 0 && pIdx >= restIdx {
					if restElem != nil {
						pairs = append(pairs, pair{param: *restElem, actual: *sType.Element})
					}
				} else if restIdx >= 0 {
					for k := pIdx; k < restIdx; k++ {
						if pt, ok := unwrapParamForArg(k, sType.Element); ok {
							pairs = append(pairs, pair{param: pt, actual: *sType.Element})
						}
					}
					if restElem != nil {
						pairs = append(pairs, pair{param: *restElem, actual: *sType.Element})
					}
					pIdx = restIdx
				} else {
					for k := pIdx; k < len(params); k++ {
						if pt, ok := unwrapParamForArg(k, sType.Element); ok {
							pairs = append(pairs, pair{param: pt, actual: *sType.Element})
						}
					}
					pIdx = len(params)
				}
			default:
				return nil, false
			}
			continue
		}
		if restIdx >= 0 && pIdx >= restIdx {
			if restElem != nil {
				pairs = append(pairs, pair{param: *restElem, actual: actuals[i]})
			}
		} else if pIdx < len(params) {
			if pt, ok := unwrapParamForArg(pIdx, &actuals[i]); ok {
				pairs = append(pairs, pair{param: pt, actual: actuals[i]})
			}
		}
		pIdx++
	}

	seen := make(map[samePair]bool)
	for i := range pairs {
		if !f.unifyType(&pairs[i].param, &pairs[i].actual, subst, seen, 0) {
			return nil, false
		}
	}
	if decl.Result != nil && callResult != nil {
		needResult := false
		for _, tp := range tpNames {
			if _, ok := subst[tp]; !ok {
				needResult = true
				break
			}
		}
		if needResult {
			resSeen := make(map[samePair]bool)
			_ = f.unifyType(decl.Result, callResult, subst, resSeen, 0)
		}
	}
	return subst, true
}

func (f *Facts) unifyType(param, actual *Type, subst map[string]Type, seen map[samePair]bool, depth int) bool {
	if param == nil || actual == nil {
		return param == actual
	}
	if depth > maxTypeDepth*2 {
		return false
	}
	up, _, _ := f.unwrapForSame(param, nil)
	ua, _, _ := f.unwrapForSame(actual, nil)
	if up == nil || ua == nil {
		return up == ua
	}
	if up.Kind == KindTypeParameter {
		if up.Name == "" {
			return false
		}
		if bound, ok := subst[up.Name]; ok {
			return f.SameType(&bound, actual)
		}
		subst[up.Name] = *actual
		return true
	}
	key := samePair{ptrA: up, ptrB: ua}
	if seen[key] {
		return true
	}
	seen[key] = true
	if up.Kind == KindUnion && ua.Kind != KindUnion && ua.Kind != KindNull && ua.Kind != KindUndefined {
		if pPayload, _, pOK := splitNullableUnion(up); pOK && f.ResolveType(pPayload).Kind != KindTypeParameter {
			return f.unifyType(pPayload, actual, subst, seen, depth+1)
		}
		return false
	}
	if up.Kind != ua.Kind {
		return false
	}
	switch up.Kind {
	case KindArray, KindList, KindSet, KindPromise, KindGenerator, KindAsyncGenerator:
		return f.unifyType(up.Element, ua.Element, subst, seen, depth+1)
	case KindMap:
		return f.unifyType(up.Key, ua.Key, subst, seen, depth+1) &&
			f.unifyType(up.Element, ua.Element, subst, seen, depth+1)
	case KindTuple:
		if len(up.Elements) != len(ua.Elements) {
			return false
		}
		for i := range up.Elements {
			if !f.unifyType(&up.Elements[i], &ua.Elements[i], subst, seen, depth+1) {
				return false
			}
		}
		return true
	case KindObject:
		for i := range up.Properties {
			prop := &up.Properties[i]
			other, ok := propertyOf(ua, prop.Name)
			if !ok {
				return false
			}
			if !f.unifyType(&prop.Type, &other.Type, subst, seen, depth+1) {
				return false
			}
		}
		return true
	case KindFunction:
		if len(up.Params) != len(ua.Params) {
			return false
		}
		for i := range up.Params {
			if !f.unifyType(&up.Params[i].Type, &ua.Params[i].Type, subst, seen, depth+1) {
				return false
			}
		}
		return f.unifyType(up.Result, ua.Result, subst, seen, depth+1)
	case KindConstructor:
		if len(up.ConstructSignatures) > 0 || len(ua.ConstructSignatures) > 0 {
			if len(up.ConstructSignatures) != len(ua.ConstructSignatures) {
				return false
			}
			for i := range up.ConstructSignatures {
				sp := &up.ConstructSignatures[i]
				sa := &ua.ConstructSignatures[i]
				if len(sp.Params) != len(sa.Params) {
					return false
				}
				for j := range sp.Params {
					if !f.unifyType(&sp.Params[j].Type, &sa.Params[j].Type, subst, seen, depth+1) {
						return false
					}
				}
				if !f.unifyType(sp.Result, sa.Result, subst, seen, depth+1) {
					return false
				}
			}
			return true
		}
		if len(up.Params) != len(ua.Params) {
			return false
		}
		for i := range up.Params {
			if !f.unifyType(&up.Params[i].Type, &ua.Params[i].Type, subst, seen, depth+1) {
				return false
			}
		}
		return f.unifyType(up.Result, ua.Result, subst, seen, depth+1)
	case KindUnion:
		pPayload, pNull, pOK := splitNullableUnion(up)
		aPayload, aNull, aOK := splitNullableUnion(ua)
		if pOK && aOK && pNull == aNull {
			return f.unifyType(pPayload, aPayload, subst, seen, depth+1)
		}
		return false
	case KindIntersection:
		return false
	}
	return f.SameType(param, actual)
}

func splitNullableUnion(t *Type) (*Type, Kind, bool) {
	if t == nil || t.Kind != KindUnion || len(t.Members) != 2 {
		return nil, "", false
	}
	var payload *Type
	var nullish Kind
	for i := range t.Members {
		m := &t.Members[i]
		switch m.Kind {
		case KindNull, KindUndefined:
			if nullish != "" {
				return nil, "", false
			}
			nullish = m.Kind
		default:
			if payload != nil {
				return nil, "", false
			}
			payload = m
		}
	}
	if payload == nil || nullish == "" {
		return nil, "", false
	}
	return payload, nullish, true
}

// SubstituteType 把类型参数替换成推断出的具体类型。遇到没有对应实参的类型
// 参数会返回错误，而不是留下一个 NIR 无法表示的类型。
// KindRef 保持引用原样，由支持 TypeTable 的比较器与降低器在解引用时动态应用 subst。
func SubstituteType(t *Type, subst map[string]Type) (*Type, error) {
	return substituteType(t, subst, 0)
}

func substituteType(t *Type, subst map[string]Type, depth int) (*Type, error) {
	if t == nil {
		return nil, nil
	}
	if depth > maxTypeDepth {
		return nil, fmt.Errorf("类型替换超过 %d 层", maxTypeDepth)
	}
	if t.Kind == KindTypeParameter {
		bound, ok := subst[t.Name]
		if !ok {
			return nil, fmt.Errorf("类型参数 %q 没有类型实参", t.Name)
		}
		value := bound
		return &value, nil
	}
	if t.Kind == KindRef {
		out := *t
		return &out, nil
	}
	out := *t
	var err error
	if t.Key != nil {
		if out.Key, err = substituteType(t.Key, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.Element != nil {
		if out.Element, err = substituteType(t.Element, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]Type, len(t.Elements))
		for i := range t.Elements {
			value, err := substituteType(&t.Elements[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.Elements[i] = *value
		}
	}
	if len(t.Members) > 0 {
		out.Members = make([]Type, len(t.Members))
		for i := range t.Members {
			value, err := substituteType(&t.Members[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.Members[i] = *value
		}
	}
	if len(t.TypeArgs) > 0 {
		out.TypeArgs = make([]Type, len(t.TypeArgs))
		for i := range t.TypeArgs {
			value, err := substituteType(&t.TypeArgs[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.TypeArgs[i] = *value
		}
	}
	if len(t.Properties) > 0 {
		out.Properties = make([]Property, len(t.Properties))
		for i := range t.Properties {
			value, err := substituteType(&t.Properties[i].Type, subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.Properties[i] = t.Properties[i]
			out.Properties[i].Type = *value
		}
	}
	if len(t.Methods) > 0 {
		out.Methods = make([]Property, len(t.Methods))
		for i := range t.Methods {
			value, err := substituteType(&t.Methods[i].Type, subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.Methods[i] = t.Methods[i]
			out.Methods[i].Type = *value
		}
	}
	if len(t.Params) > 0 {
		out.Params = make([]Field, len(t.Params))
		for i := range t.Params {
			value, err := substituteType(&t.Params[i].Type, subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.Params[i] = t.Params[i]
			out.Params[i].Type = *value
		}
	}
	if t.Result != nil {
		if out.Result, err = substituteType(t.Result, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if len(t.ConstructSignatures) > 0 {
		out.ConstructSignatures = make([]Signature, len(t.ConstructSignatures))
		for i := range t.ConstructSignatures {
			sig, err := substituteSignature(&t.ConstructSignatures[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.ConstructSignatures[i] = sig
		}
	}
	if len(t.CallSignatures) > 0 {
		out.CallSignatures = make([]Signature, len(t.CallSignatures))
		for i := range t.CallSignatures {
			sig, err := substituteSignature(&t.CallSignatures[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.CallSignatures[i] = sig
		}
	}
	if t.Constraint != nil {
		if out.Constraint, err = substituteType(t.Constraint, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.CheckType != nil {
		if out.CheckType, err = substituteType(t.CheckType, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.ExtendsType != nil {
		if out.ExtendsType, err = substituteType(t.ExtendsType, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.TrueType != nil {
		if out.TrueType, err = substituteType(t.TrueType, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.FalseType != nil {
		if out.FalseType, err = substituteType(t.FalseType, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if t.NameType != nil {
		if out.NameType, err = substituteType(t.NameType, subst, depth+1); err != nil {
			return nil, err
		}
	}
	if len(t.TemplateTypes) > 0 {
		out.TemplateTypes = make([]Type, len(t.TemplateTypes))
		for i := range t.TemplateTypes {
			value, err := substituteType(&t.TemplateTypes[i], subst, depth+1)
			if err != nil {
				return nil, err
			}
			out.TemplateTypes[i] = *value
		}
	}
	return &out, nil
}

func substituteSignature(sig *Signature, subst map[string]Type, depth int) (Signature, error) {
	out := *sig
	effSubst := subst
	if len(sig.TypeParams) > 0 && len(subst) > 0 {
		filtered := make(map[string]Type, len(subst))
		shadow := make(map[string]bool, len(sig.TypeParams))
		for _, tp := range sig.TypeParams {
			shadow[tp] = true
		}
		for k, v := range subst {
			if !shadow[k] {
				filtered[k] = v
			}
		}
		effSubst = filtered
	}
	if len(sig.Params) > 0 {
		out.Params = make([]Field, len(sig.Params))
		for i := range sig.Params {
			v, err := substituteType(&sig.Params[i].Type, effSubst, depth+1)
			if err != nil {
				return Signature{}, err
			}
			out.Params[i] = sig.Params[i]
			out.Params[i].Type = *v
		}
	}
	if sig.Result != nil {
		v, err := substituteType(sig.Result, effSubst, depth+1)
		if err != nil {
			return Signature{}, err
		}
		out.Result = v
	}
	return out, nil
}

// ContainsTypeParameter 报告一个类型摘要是否含未实例化的类型参数（无 TypeTable 上下文版本）。
func ContainsTypeParameter(t *Type) bool {
	return (*Facts)(nil).ContainsTypeParameter(t)
}

// ContainsTypeParameter 在 Facts.TypeTable 上下文中报告一个类型摘要是否含未实例化的类型参数。
func (f *Facts) ContainsTypeParameter(t *Type) bool {
	return f.containsTypeParameter(t, make(map[int]bool))
}

func (f *Facts) containsTypeParameter(t *Type, seenRef map[int]bool) bool {
	if t == nil {
		return false
	}
	if t.Kind == KindRef {
		if f == nil || t.Ref <= 0 || seenRef[t.Ref] {
			return false
		}
		seenRef[t.Ref] = true
		if entry, ok := f.TypeByRef(t.Ref); ok {
			return f.containsTypeParameter(entry, seenRef)
		}
		return false
	}
	if t.Kind == KindTypeParameter {
		return true
	}
	if f.containsTypeParameter(t.Key, seenRef) {
		return true
	}
	if f.containsTypeParameter(t.Element, seenRef) {
		return true
	}
	for i := range t.Elements {
		if f.containsTypeParameter(&t.Elements[i], seenRef) {
			return true
		}
	}
	for i := range t.Members {
		if f.containsTypeParameter(&t.Members[i], seenRef) {
			return true
		}
	}
	for i := range t.TypeArgs {
		if f.containsTypeParameter(&t.TypeArgs[i], seenRef) {
			return true
		}
	}
	for i := range t.Properties {
		if f.containsTypeParameter(&t.Properties[i].Type, seenRef) {
			return true
		}
	}
	for i := range t.Methods {
		if f.containsTypeParameter(&t.Methods[i].Type, seenRef) {
			return true
		}
	}
	for i := range t.Params {
		if f.containsTypeParameter(&t.Params[i].Type, seenRef) {
			return true
		}
	}
	for i := range t.ConstructSignatures {
		for j := range t.ConstructSignatures[i].Params {
			if f.containsTypeParameter(&t.ConstructSignatures[i].Params[j].Type, seenRef) {
				return true
			}
		}
		if f.containsTypeParameter(t.ConstructSignatures[i].Result, seenRef) {
			return true
		}
	}
	for i := range t.CallSignatures {
		for j := range t.CallSignatures[i].Params {
			if f.containsTypeParameter(&t.CallSignatures[i].Params[j].Type, seenRef) {
				return true
			}
		}
		if f.containsTypeParameter(t.CallSignatures[i].Result, seenRef) {
			return true
		}
	}
	if f.containsTypeParameter(t.Result, seenRef) ||
		f.containsTypeParameter(t.Constraint, seenRef) ||
		f.containsTypeParameter(t.CheckType, seenRef) ||
		f.containsTypeParameter(t.ExtendsType, seenRef) ||
		f.containsTypeParameter(t.TrueType, seenRef) ||
		f.containsTypeParameter(t.FalseType, seenRef) ||
		f.containsTypeParameter(t.NameType, seenRef) {
		return true
	}
	for i := range t.TemplateTypes {
		if f.containsTypeParameter(&t.TemplateTypes[i], seenRef) {
			return true
		}
	}
	return false
}

// InferNativeTypeParams 根据原生绑定声明的模式（paramPats、resultPat）与调用点
// 实参/返回类型推断多态类型实参，优先消费返回与容器参数模式（如 list<T>、array<T>），
// 以兼容省略可选字段的字面量及联合成员装箱；各实参兼容与形状由调用方继续核对。
func InferNativeTypeParams(facts *Facts, typeParams []string, paramPats []natives.TypePattern, resultPat natives.TypePattern, argTypes []*Type, callResult *Type) (map[string]Type, bool) {
	subst := make(map[string]Type, len(typeParams))
	bind := func(pat natives.TypePattern, actual *Type) bool {
		return bindNativePattern(facts, pat, actual, subst, 0)
	}
	deferResult := resultPat.Kind == natives.PatternTypeParam || resultPat.Kind == natives.PatternOptional
	if callResult != nil && !deferResult {
		if !bind(resultPat, callResult) {
			return nil, false
		}
	}
	for i, pat := range paramPats {
		if pat.Kind == natives.PatternTypeParam || i >= len(argTypes) {
			continue
		}
		if !bind(pat, argTypes[i]) {
			return nil, false
		}
	}
	if callResult != nil && deferResult {
		if !bind(resultPat, callResult) {
			return nil, false
		}
	}
	for i, pat := range paramPats {
		if pat.Kind != natives.PatternTypeParam || i >= len(argTypes) {
			continue
		}
		if !bind(pat, argTypes[i]) {
			return nil, false
		}
	}
	for _, name := range typeParams {
		if _, ok := subst[name]; !ok {
			return nil, false
		}
	}
	return subst, true
}

func bindNativePattern(facts *Facts, pat natives.TypePattern, actual *Type, subst map[string]Type, depth int) bool {
	if depth > maxTypeDepth || actual == nil {
		return false
	}
	raw := actual
	actual = facts.ResolveType(actual)
	switch pat.Kind {
	case natives.PatternBuiltin:
		return actual.Kind == nativePatternKind(pat.Builtin)
	case natives.PatternTypeParam:
		if _, exists := subst[pat.Name]; !exists {
			// 保留原始 KindRef（若为递归类型），便于后续类型表查表与单态化。
			if raw.Kind == KindRef {
				subst[pat.Name] = *raw
			} else {
				subst[pat.Name] = *actual
			}
		}
		return true
	case natives.PatternArray:
		return actual.Kind == KindArray && pat.Element != nil && bindNativePattern(facts, *pat.Element, actual.Element, subst, depth+1)
	case natives.PatternList:
		return actual.Kind == KindList && pat.Element != nil && bindNativePattern(facts, *pat.Element, actual.Element, subst, depth+1)
	case natives.PatternMap:
		return actual.Kind == KindMap && pat.Key != nil && pat.Element != nil &&
			bindNativePattern(facts, *pat.Key, actual.Key, subst, depth+1) &&
			bindNativePattern(facts, *pat.Element, actual.Element, subst, depth+1)
	case natives.PatternSet:
		return actual.Kind == KindSet && pat.Element != nil && bindNativePattern(facts, *pat.Element, actual.Element, subst, depth+1)
	case natives.PatternStringBuilder:
		return actual.Kind == KindStringBuilder
	case natives.PatternBytes:
		return actual.Kind == KindBytes
	case natives.PatternJsonValue:
		return actual.Kind == KindUnion && len(actual.Members) == 6
	case natives.PatternError:
		return actual.Kind == KindError
	case natives.PatternPromise:
		return actual.Kind == KindPromise && pat.Element != nil && bindNativePattern(facts, *pat.Element, actual.Element, subst, depth+1)
	case natives.PatternOptional:
		if pat.Element == nil || actual.Kind != KindUnion {
			return false
		}
		hasUndef := false
		var others []Type
		for i := range actual.Members {
			m := facts.ResolveType(&actual.Members[i])
			if m.Kind == KindUndefined {
				hasUndef = true
				continue
			}
			others = append(others, actual.Members[i])
		}
		if !hasUndef || len(others) == 0 {
			return false
		}
		if len(others) == 1 {
			return bindNativePattern(facts, *pat.Element, &others[0], subst, depth+1)
		}
		return bindNativePattern(facts, *pat.Element, &Type{Kind: KindUnion, Members: others}, subst, depth+1)
	case natives.PatternFunc:
		if actual.Kind != KindFunction || len(actual.Params) != len(pat.Params) || pat.Result == nil || actual.Result == nil {
			return false
		}
		for i := range pat.Params {
			if !bindNativePattern(facts, pat.Params[i], &actual.Params[i].Type, subst, depth+1) {
				return false
			}
		}
		return bindNativePattern(facts, *pat.Result, actual.Result, subst, depth+1)
	case natives.PatternObject:
		if actual.Kind != KindObject || len(actual.Properties) != len(pat.Fields) {
			return false
		}
		for _, pf := range pat.Fields {
			found := false
			for i := range actual.Properties {
				if actual.Properties[i].Name == pf.Name && !actual.Properties[i].Optional {
					if !bindNativePattern(facts, pf.Type, &actual.Properties[i].Type, subst, depth+1) {
						return false
					}
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	return false
}

// InstantiateNativePattern 按类型实参映射将原生类型模式展开为具体 frontend.Type。
func InstantiateNativePattern(pat natives.TypePattern, subst map[string]Type) (*Type, error) {
	switch pat.Kind {
	case natives.PatternBuiltin:
		return &Type{Kind: nativePatternKind(pat.Builtin)}, nil
	case natives.PatternTypeParam:
		bound, ok := subst[pat.Name]
		if !ok {
			return nil, fmt.Errorf("原生类型参数 %q 没有类型实参", pat.Name)
		}
		copy := bound
		return &copy, nil
	case natives.PatternArray:
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindArray, Element: elem}, nil
	case natives.PatternList:
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindList, Element: elem}, nil
	case natives.PatternMap:
		key, err := InstantiateNativePattern(*pat.Key, subst)
		if err != nil {
			return nil, err
		}
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindMap, Key: key, Element: elem}, nil
	case natives.PatternSet:
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindSet, Element: elem}, nil
	case natives.PatternStringBuilder:
		return &Type{Kind: KindStringBuilder}, nil
	case natives.PatternBytes:
		return &Type{Kind: KindBytes}, nil
	case natives.PatternJsonValue:
		return nil, fmt.Errorf("jsonValue 模式需在调用上下文解析")
	case natives.PatternError:
		return &Type{Kind: KindError}, nil
	case natives.PatternPromise:
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindPromise, Element: elem}, nil
	case natives.PatternOptional:
		elem, err := InstantiateNativePattern(*pat.Element, subst)
		if err != nil {
			return nil, err
		}
		if elem.Kind == KindUnion {
			for i := range elem.Members {
				if elem.Members[i].Kind == KindUndefined {
					return elem, nil
				}
			}
			members := make([]Type, len(elem.Members)+1)
			copy(members, elem.Members)
			members[len(elem.Members)] = Type{Kind: KindUndefined}
			return &Type{Kind: KindUnion, Members: members}, nil
		}
		return &Type{Kind: KindUnion, Members: []Type{*elem, {Kind: KindUndefined}}}, nil
	case natives.PatternFunc:
		params := make([]Field, len(pat.Params))
		for i, pp := range pat.Params {
			pt, err := InstantiateNativePattern(pp, subst)
			if err != nil {
				return nil, err
			}
			params[i] = Field{Name: fmt.Sprintf("p%d", i), Type: *pt}
		}
		res, err := InstantiateNativePattern(*pat.Result, subst)
		if err != nil {
			return nil, err
		}
		return &Type{Kind: KindFunction, Params: params, Result: res}, nil
	case natives.PatternObject:
		props := make([]Property, 0, len(pat.Fields))
		for _, pf := range pat.Fields {
			ft, err := InstantiateNativePattern(pf.Type, subst)
			if err != nil {
				return nil, err
			}
			props = append(props, Property{Name: pf.Name, Type: *ft})
		}
		return &Type{Kind: KindObject, Properties: props}, nil
	}
	return nil, fmt.Errorf("未知的原生类型模式 %q", pat.Kind)
}

func nativePatternKind(id int) Kind {
	switch id {
	case natives.TypeNumber:
		return KindNumber
	case natives.TypeBool:
		return KindBoolean
	case natives.TypeVoid:
		return KindVoid
	case natives.TypeString:
		return KindString
	}
	return KindOther
}
