package sema

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// checkStdlibImports 校验所有 @tynel/* 标准库导入的模块存在性、导出存在性以及纯类型导入误用。
func (c *checker) checkStdlibImports() {
	if c.facts == nil {
		return
	}
	typeOnlyLocals := make(map[string]frontend.Import)
	for _, imp := range c.facts.Imports {
		if imp.TypeOnly && imp.Local != "" {
			typeOnlyLocals[imp.Local] = imp
		}
		if !stdlib.IsSpecifier(imp.Module) {
			continue
		}
		mod, ok := stdlib.Lookup(imp.Module)
		if !ok {
			c.report(imp.Start, "sema.unknown-module", "未知的标准库模块 %q", imp.Module)
			continue
		}
		if imp.Namespace || imp.Imported == "" || imp.Imported == "*" {
			continue
		}
		exp, exists := mod.Export(imp.Imported)
		if !exists {
			c.report(imp.Start, "sema.unknown-export", "标准库模块 %q 不存在导出 %q", imp.Module, imp.Imported)
			continue
		}
		if exp.TypeOnly {
			typeOnlyLocals[imp.Local] = imp
		}
	}
	// 检查无命名绑定的依赖边（如未知标准库模块的副作用导入或语法缺失）。
	reportedMod := make(map[string]bool)
	for _, imp := range c.facts.Imports {
		if stdlib.IsSpecifier(imp.Module) {
			reportedMod[imp.Module] = true
		}
	}
	for _, dep := range c.facts.Dependencies {
		if !stdlib.IsSpecifier(dep.Module) || reportedMod[dep.Module] {
			continue
		}
		if _, ok := stdlib.Lookup(dep.Module); !ok {
			c.report(dep.Start, "sema.unknown-module", "未知的标准库模块 %q", dep.Module)
			reportedMod[dep.Module] = true
		}
	}
	if len(typeOnlyLocals) == 0 {
		return
	}
	for _, ref := range c.facts.References {
		if ref.Target != 0 {
			continue
		}
		if imp, ok := typeOnlyLocals[ref.Name]; ok && (ref.TargetModule == "" || ref.TargetModule == imp.Module) {
			c.report(ref.Start, "sema.type-only-value", "%q 仅作为类型导入或导出，不能在值位置使用", ref.Name)
		}
	}
}

// checkStdlibCall 校验对 @tynel/* 标准库原生函数的调用实参数量与参数类型。
func (c *checker) checkStdlibCall(call *frontend.Call) {
	if call == nil || !stdlib.IsSpecifier(call.CalleeModule) || call.CalleeName == "" {
		return
	}
	_, exp, ok := stdlib.LookupExport(call.CalleeModule, call.CalleeName)
	if !ok {
		c.report(call.Start, "sema.unknown-export", "标准库模块 %q 不存在导出 %q", call.CalleeModule, call.CalleeName)
		return
	}
	if exp.Kind != stdlib.ExportNative || exp.NativeID == "" {
		return
	}
	binding, ok := natives.Lookup(exp.NativeID)
	if !ok {
		return
	}
	callArgs := call.Arguments
	if call.HasSpread {
		callNode := c.callNodes[call.Start]
		if callNode == nil || len(callNode.Children) < 2 {
			c.report(call.Start, "sema.unsupported-spread", "标准库调用 %q 无法解析展开实参", call.CalleeName)
			return
		}
		flat := make([]frontend.Type, 0, len(callNode.Children)-1)
		for i := 1; i < len(callNode.Children); i++ {
			argNode := &callNode.Children[i]
			if argNode.Kind != "SpreadElement" {
				if argNode.Type != nil {
					flat = append(flat, *argNode.Type)
				} else {
					flat = append(flat, frontend.Type{Kind: frontend.KindAny})
				}
				continue
			}
			if len(argNode.Children) != 1 || argNode.Children[0].Type == nil {
				c.report(argNode.Start, "sema.unsupported-spread", "标准库调用 %q 的展开实参缺少类型摘要", call.CalleeName)
				return
			}
			resolved := c.eval.Resolve(argNode.Children[0].Type)
			if resolved == nil || resolved.Kind != frontend.KindTuple {
				c.report(argNode.Start, "sema.unsupported-spread", "标准库调用 %q 的固定参数位置只支持展开定长元组", call.CalleeName)
				return
			}
			flat = append(flat, resolved.Elements...)
		}
		callArgs = flat
	}
	wantCount := binding.ParamCount()
	if len(callArgs) != wantCount {
		c.report(call.Start, "sema.arg-count", "标准库调用 %q 期望 %d 个实参，实际传入 %d 个", call.CalleeName, wantCount, len(callArgs))
		return
	}
	if binding.ResultSpec == "" && len(binding.ParamSpecs) == 0 && len(binding.TypeParams) == 0 {
		for idx, wantID := range binding.Params {
			expected := nativeBuiltinToFrontend(wantID)
			if expected == nil {
				continue
			}
			got := &callArgs[idx]
			if !c.eval.AssignableTo(got, expected) {
				c.report(call.Start, "sema.type-mismatch", "标准库调用 %q 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
					call.CalleeName, idx+1, got.String(), expected.String())
			}
		}
		return
	}

	paramPats, err := binding.ParamPatterns()
	if err != nil {
		return
	}
	resPat, err := binding.ResultPattern()
	if err != nil {
		return
	}

	var subst map[string]frontend.Type
	if len(binding.TypeParams) > 0 {
		argPtrs := make([]*frontend.Type, len(callArgs))
		for i := range callArgs {
			argPtrs[i] = &callArgs[i]
		}
		var callRes *frontend.Type
		if call.Result.Kind != "" && call.Result.Kind != frontend.KindAny {
			callRes = &call.Result
		}
		inferred, ok := frontend.InferNativeTypeParams(c.facts, binding.TypeParams, paramPats, resPat, argPtrs, callRes)
		if !ok {
			c.report(call.Start, "sema.type-mismatch", "标准库泛型调用 %q 的实参类型与签名不匹配", call.CalleeName)
			return
		}
		subst = inferred
	}

	for idx, pat := range paramPats {
		got := &callArgs[idx]
		if !c.argMatchesNativePattern(got, pat, subst) {
			c.report(call.Start, "sema.type-mismatch", "标准库调用 %q 第 %d 个实参类型 %s 与期望参数类型不匹配",
				call.CalleeName, idx+1, got.String())
		}
	}
	if resPat.Kind == natives.PatternMap && call.Result.Kind == frontend.KindMap {
		if kType := c.eval.Resolve(call.Result.Key); kType != nil {
			switch kType.Kind {
			case frontend.KindString, frontend.KindNumber, frontend.KindBoolean, frontend.KindTypeParameter, frontend.KindAny:
			default:
				c.report(call.Start, "sema.generic-constraint", "Map 键类型 %s 不满足标量键约束（string | number | boolean）", kType.String())
			}
		}
	}
}

func (c *checker) argMatchesNativePattern(got *frontend.Type, pat natives.TypePattern, subst map[string]frontend.Type) bool {
	if got == nil {
		return true
	}
	rg := c.eval.Resolve(got)
	if rg == nil || rg.Kind == frontend.KindAny {
		return true
	}
	if pat.Kind == natives.PatternJsonValue {
		if rg.Kind == frontend.KindUnion && len(rg.Members) == 6 {
			return true
		}
		if rg.Kind == frontend.KindObject {
			for _, p := range rg.Properties {
				if p.Name == "kind" && p.Type.IsLiteral() {
					switch p.Type.Literal {
					case "null", "boolean", "number", "string", "array", "object":
						return true
					}
				}
			}
		}
		return false
	}
	if pat.Kind == natives.PatternMap && pat.Key != nil && pat.Element != nil {
		if rg.Kind != frontend.KindMap {
			return false
		}
		if kType := c.eval.Resolve(rg.Key); kType != nil {
			switch kType.Kind {
			case frontend.KindString, frontend.KindNumber, frontend.KindBoolean:
			default:
				return false
			}
		}
	}
	expected, err := frontend.InstantiateNativePattern(pat, subst)
	if err != nil {
		return true
	}
	return c.eval.AssignableTo(got, expected)
}

func nativeBuiltinToFrontend(id int) *frontend.Type {
	switch id {
	case natives.TypeNumber:
		return &frontend.Type{Kind: frontend.KindNumber}
	case natives.TypeBool:
		return &frontend.Type{Kind: frontend.KindBoolean}
	case natives.TypeString:
		return &frontend.Type{Kind: frontend.KindString}
	case natives.TypeVoid:
		return &frontend.Type{Kind: frontend.KindVoid}
	}
	return nil
}

// isKnownGlobalIdentifier 报告标识符是否为标准语言/运行时内置全局名（其中受限全局如 Math 交由能力检查处理）。
func isKnownGlobalIdentifier(name string) bool {
	switch name {
	case "console", "Math", "Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError",
		"Promise", "Number", "String", "Boolean", "Array", "Object", "JSON",
		"Infinity", "NaN", "undefined", "globalThis", "Symbol", "BigInt",
		"Map", "Set", "RegExp", "Date", "Function", "parseInt", "parseFloat", "isNaN", "isFinite":
		return true
	}
	return false
}

func (c *checker) isImportedLocal(name string) bool {
	if c.facts == nil {
		return false
	}
	for _, imp := range c.facts.Imports {
		if imp.Local == name {
			return true
		}
	}
	return false
}
