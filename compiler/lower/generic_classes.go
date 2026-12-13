package lower

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

const (
	maxGenericInstantiationDepth = 16
	maxGenericInstances          = 256
)

// resolveGenericClassSubst 从类实例类型（TypeArgs）或构造实参推断泛型类的类型实参映射。
func (l *lowerer) resolveGenericClassSubst(cls *frontend.Declaration, instType *frontend.Type, ctor *frontend.Declaration, args []frontend.Node, offset int) (map[string]frontend.Type, []int, error) {
	subst := make(map[string]frontend.Type, len(cls.TypeParams))
	if instType != nil {
		cur, err := l.substituteCurrent(instType)
		if err == nil && cur != nil {
			r := l.facts.ResolveType(cur)
			if len(r.TypeArgs) == len(cls.TypeParams) {
				for i, tp := range cls.TypeParams {
					subst[tp] = r.TypeArgs[i]
				}
			}
		}
	}
	if len(subst) < len(cls.TypeParams) && ctor != nil && len(args) == len(ctor.Parameters) {
		params := make([]frontend.Type, 0, len(ctor.Parameters))
		actuals := make([]frontend.Type, 0, len(args))
		for i, pid := range ctor.Parameters {
			p, ok := l.facts.Declaration(pid)
			if !ok || p.Type == nil || args[i].Type == nil {
				break
			}
			act, err := l.substituteCurrent(args[i].Type)
			if err != nil {
				return nil, nil, l.fail(args[i].Start, "lower.bad-type", "泛型类 %q 实参：%v", cls.Name, err)
			}
			params = append(params, *p.Type)
			actuals = append(actuals, *act)
		}
		if len(params) == len(ctor.Parameters) {
			if inferred, ok := l.facts.InferTypeParams(params, actuals); ok {
				for k, v := range inferred {
					if _, exists := subst[k]; !exists {
						subst[k] = v
					}
				}
			}
		}
	}
	typeIDs := make([]int, 0, len(cls.TypeParams))
	for _, tp := range cls.TypeParams {
		val, ok := subst[tp]
		if !ok {
			return nil, nil, l.fail(offset, "lower.bad-type", "泛型类 %q 的类型参数 %q 无法推断", cls.Name, tp)
		}
		id, err := l.types.id(&val)
		if err != nil {
			return nil, nil, l.fail(offset, "lower.bad-type", "泛型类 %q 的类型实参 %q：%v", cls.Name, tp, err)
		}
		typeIDs = append(typeIDs, id)
	}
	return subst, typeIDs, nil
}

// resolveGenericMethodSubst 合并泛型类类型实参与泛型方法类型实参（支持从参数与返回上下文推导）。
func (l *lowerer) resolveGenericMethodSubst(cls, meth *frontend.Declaration, baseType *frontend.Type, args []frontend.Node, callRes *frontend.Type, offset int) (map[string]frontend.Type, []int, error) {
	subst := make(map[string]frontend.Type)
	var allParams []string
	if cls != nil && len(cls.TypeParams) > 0 {
		allParams = append(allParams, cls.TypeParams...)
		if baseType != nil {
			r := l.facts.ResolveType(baseType)
			if len(r.TypeArgs) == len(cls.TypeParams) {
				for i, tp := range cls.TypeParams {
					subst[tp] = r.TypeArgs[i]
				}
			}
		}
	}
	if len(meth.TypeParams) > 0 {
		for _, tp := range meth.TypeParams {
			dup := false
			for _, existing := range allParams {
				if existing == tp {
					dup = true
					break
				}
			}
			if !dup {
				allParams = append(allParams, tp)
			}
		}
		paramSubst := make(map[string]frontend.Type, len(subst))
		for k, v := range subst {
			paramSubst[k] = v
		}
		for _, tp := range meth.TypeParams {
			delete(paramSubst, tp)
		}
		params := make([]frontend.Type, 0, len(meth.Parameters))
		okParams := true
		for _, pid := range meth.Parameters {
			p, ok := l.facts.Declaration(pid)
			if !ok || p.Type == nil {
				okParams = false
				break
			}
			pt := substitutePartialLower(p.Type, paramSubst)
			params = append(params, *pt)
		}
		actuals := make([]frontend.Type, 0, len(args))
		okArgs := okParams
		if okArgs {
			for i := range args {
				atRaw := args[i].Type
				if args[i].Kind == "SpreadElement" && len(args[i].Children) == 1 {
					atRaw = args[i].Children[0].Type
				}
				if atRaw == nil {
					okArgs = false
					break
				}
				at, err := l.substituteCurrent(atRaw)
				if err != nil {
					return nil, nil, l.fail(args[i].Start, "lower.bad-type", "泛型方法 %s.%s 实参：%v", cls.Name, meth.Name, err)
				}
				actuals = append(actuals, *at)
			}
		}
		if okArgs {
			var resActual *frontend.Type
			if callRes != nil {
				if r, err := l.substituteCurrent(callRes); err == nil {
					resActual = r
				}
			}
			if inferred, ok := l.facts.InferGenericCallTypeParams(meth, params, args, actuals, resActual); ok {
				for k, v := range inferred {
					subst[k] = v
				}
			}
		}
		// 若方法类型参数仅出现在返回类型中（如 map<U>(fn: (x: T) => U): Box<U> 或上下文推导），从返回类型补全。
		if callRes != nil && meth.Result != nil {
			resActual, err := l.substituteCurrent(callRes)
			if err == nil && resActual != nil {
				if inferred, ok := l.facts.InferTypeParams([]frontend.Type{*meth.Result}, []frontend.Type{*resActual}); ok {
					for k, v := range inferred {
						if _, exists := subst[k]; !exists {
							subst[k] = v
						}
					}
				}
			}
		}
	}
	typeIDs := make([]int, 0, len(allParams))
	for _, tp := range allParams {
		val, ok := subst[tp]
		if !ok {
			return nil, nil, l.fail(offset, "lower.bad-type", "泛型方法 %s.%s 的类型参数 %q 无法推断", cls.Name, meth.Name, tp)
		}
		id, err := l.types.id(&val)
		if err != nil {
			return nil, nil, l.fail(offset, "lower.bad-type", "泛型方法 %s.%s 的类型实参 %q：%v", cls.Name, meth.Name, tp, err)
		}
		typeIDs = append(typeIDs, id)
	}
	return subst, typeIDs, nil
}

// instantiateClassCtor 按具体类型实参单态化泛型类构造器并缓存。
func (l *lowerer) instantiateClassCtor(cls *frontend.Declaration, subst map[string]frontend.Type, typeIDs []int, offset int) (*genericInstance, error) {
	key := fmt.Sprintf("cls-ctor:%d", cls.ID)
	for _, id := range typeIDs {
		key += fmt.Sprintf(":%d", id)
	}
	if inst, ok := l.genericInstances[key]; ok {
		return inst, nil
	}
	if l.genericDepth >= maxGenericInstantiationDepth {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "泛型类 %q 递归单态化深度超过上限 %d", cls.Name, maxGenericInstantiationDepth)
	}
	if len(l.genericInstances) >= maxGenericInstances {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "单态化泛型实例总数超过上限 %d（触发点：类 %q）", maxGenericInstances, cls.Name)
	}
	name := l.instanceName(l.classCtorName(cls), typeIDs)
	inst := &genericInstance{name: name}
	l.genericInstances[key] = inst

	savedSubst := l.types.subst
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedSnapshot, savedModule, savedInit := l.snapshot, l.currentModule, l.inInit
	savedArrows, savedArrowLocals, savedArrowBindings := l.arrowParams, l.arrowParamLocals, l.arrowParamBindings
	l.genericDepth++
	defer func() {
		l.genericDepth--
		l.types.subst = savedSubst
		l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels = savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels
		l.snapshot, l.currentModule, l.inInit = savedSnapshot, savedModule, savedInit
		l.arrowParams, l.arrowParamLocals, l.arrowParamBindings = savedArrows, savedArrowLocals, savedArrowBindings
	}()

	l.types.subst = subst
	l.inInit = false
	l.arrowParams = nil
	l.arrowParamLocals = nil
	l.arrowParamBindings = nil

	fn, err := l.lowerStandaloneConstructorNamed(cls, name)
	if err != nil {
		return nil, err
	}
	inst.fn = fn
	l.lifted = append(l.lifted, *fn)
	return inst, nil
}

// instantiateClassMethod 按具体类型实参单态化泛型类方法或泛型方法并缓存。
func (l *lowerer) instantiateClassMethod(cls, meth *frontend.Declaration, subst map[string]frontend.Type, typeIDs []int, offset int) (*genericInstance, error) {
	key := fmt.Sprintf("cls-meth:%d:%d", cls.ID, meth.ID)
	for _, id := range typeIDs {
		key += fmt.Sprintf(":%d", id)
	}
	if inst, ok := l.genericInstances[key]; ok {
		return inst, nil
	}
	if l.genericDepth >= maxGenericInstantiationDepth {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "泛型方法 %s.%s 递归单态化深度超过上限 %d", cls.Name, meth.Name, maxGenericInstantiationDepth)
	}
	if len(l.genericInstances) >= maxGenericInstances {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "单态化泛型实例总数超过上限 %d（触发点：方法 %s.%s）", maxGenericInstances, cls.Name, meth.Name)
	}
	name := l.instanceName(l.classMethodName(cls, meth), typeIDs)
	inst := &genericInstance{name: name}
	l.genericInstances[key] = inst

	savedSubst := l.types.subst
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedSnapshot, savedModule, savedInit := l.snapshot, l.currentModule, l.inInit
	savedArrows, savedArrowLocals, savedArrowBindings := l.arrowParams, l.arrowParamLocals, l.arrowParamBindings
	l.genericDepth++
	defer func() {
		l.genericDepth--
		l.types.subst = savedSubst
		l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels = savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels
		l.snapshot, l.currentModule, l.inInit = savedSnapshot, savedModule, savedInit
		l.arrowParams, l.arrowParamLocals, l.arrowParamBindings = savedArrows, savedArrowLocals, savedArrowBindings
	}()

	l.types.subst = subst
	l.inInit = false
	l.arrowParams = nil
	l.arrowParamLocals = nil
	l.arrowParamBindings = nil

	fn, err := l.lowerClassMethodNamed(cls, meth, name)
	if err != nil {
		return nil, err
	}
	inst.fn = fn
	l.lifted = append(l.lifted, *fn)
	return inst, nil
}

// substitutePartialLower 仅替换 subst 中已绑定的类型参数，未绑定参数保持原样以供 InferTypeParams 推断。
func substitutePartialLower(t *frontend.Type, subst map[string]frontend.Type) *frontend.Type {
	if t == nil || len(subst) == 0 {
		return t
	}
	if t.Kind == frontend.KindTypeParameter {
		if bound, ok := subst[t.Name]; ok {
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
	if t.Key != nil {
		out.Key = substitutePartialLower(t.Key, subst)
	}
	if t.Element != nil {
		out.Element = substitutePartialLower(t.Element, subst)
	}
	if t.Result != nil {
		out.Result = substitutePartialLower(t.Result, subst)
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]frontend.Type, len(t.Elements))
		for i := range t.Elements {
			out.Elements[i] = *substitutePartialLower(&t.Elements[i], subst)
		}
	}
	if len(t.Members) > 0 {
		out.Members = make([]frontend.Type, len(t.Members))
		for i := range t.Members {
			out.Members[i] = *substitutePartialLower(&t.Members[i], subst)
		}
	}
	if len(t.TypeArgs) > 0 {
		out.TypeArgs = make([]frontend.Type, len(t.TypeArgs))
		for i := range t.TypeArgs {
			out.TypeArgs[i] = *substitutePartialLower(&t.TypeArgs[i], subst)
		}
	}
	if len(t.Properties) > 0 {
		out.Properties = make([]frontend.Property, len(t.Properties))
		for i := range t.Properties {
			out.Properties[i] = t.Properties[i]
			out.Properties[i].Type = *substitutePartialLower(&t.Properties[i].Type, subst)
		}
	}
	if len(t.Params) > 0 {
		out.Params = make([]frontend.Field, len(t.Params))
		for i := range t.Params {
			out.Params[i] = t.Params[i]
			out.Params[i].Type = *substitutePartialLower(&t.Params[i].Type, subst)
		}
	}
	return &out
}
