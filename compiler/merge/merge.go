// Package merge 把多个模块的事实合成一个降低单元。
//
// 每个模块的声明 ID 只在模块内唯一。合并时重新分配全局 ID，并把函数名加上
// 模块前缀，避免两个模块都叫 helper 时在 NIR 里互相覆盖。调用和引用同时
// 重映射，所以降低阶段看到的仍是一份自洽的事实，而不是靠字符串猜目标。
package merge

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// Unit 是一个模块的源码快照和事实。
type Unit struct {
	Snapshot *source.Snapshot
	Facts    *frontend.Facts
}

// Merged 是合并后的事实和模块体。
type Merged struct {
	Facts        *frontend.Facts
	EntryModule  string
	Order        []string
	Bodies       map[string]*frontend.Node
	Snapshots    map[string]*source.Snapshot
	FunctionName map[int]string // 全局声明 ID → NIR 函数名
}

// Build 合并 units。order 决定模块初始化顺序；为空时按 units 顺序。
func Build(units []Unit, order []string) (*Merged, error) {
	if len(units) == 0 {
		return nil, diagnostic.New(diagnostic.Internal, "merge.no-units", "合并缺少模块")
	}
	if len(order) == 0 {
		for _, unit := range units {
			order = append(order, unit.Facts.ModulePath)
		}
	}

	m := &Merged{
		EntryModule:  units[0].Facts.ModulePath,
		Order:        append([]string{}, order...),
		Bodies:       map[string]*frontend.Node{},
		Snapshots:    map[string]*source.Snapshot{},
		FunctionName: map[int]string{},
	}
	moduleIndex := map[string]int{}
	for i, unit := range units {
		if unit.Snapshot == nil || unit.Facts == nil {
			return nil, diagnostic.New(diagnostic.Internal, "merge.nil-unit", "第 %d 个模块缺少快照或事实", i)
		}
		if err := unit.Facts.Validate(); err != nil {
			return nil, err
		}
		path := unit.Facts.ModulePath
		if path == "" {
			return nil, diagnostic.New(diagnostic.Internal, "merge.no-path", "第 %d 个模块缺少 ModulePath", i)
		}
		if _, dup := moduleIndex[path]; dup {
			return nil, diagnostic.New(diagnostic.Source, "merge.duplicate-module", "模块 %s 出现了两次", path)
		}
		moduleIndex[path] = i
		m.Snapshots[path] = unit.Snapshot
		m.Bodies[path] = unit.Facts.Module
	}

	// 第一遍：给每个模块的每个声明分配全局 ID，并确定函数名（纯声明文件 .d.ts 不产出运行时声明）。
	ids := make(map[string]map[int]int, len(units))
	nextID := 0
	for i, unit := range units {
		path := unit.Facts.ModulePath
		ids[path] = map[int]int{}
		if strings.HasSuffix(path, ".d.ts") {
			continue
		}
		for _, decl := range unit.Facts.Declarations {
			nextID++
			ids[path][decl.ID] = nextID
			if decl.Kind == frontend.DeclFunction {
				m.FunctionName[nextID] = fmt.Sprintf("m%d$%s", i, decl.Name)
			}
		}
	}

	// 导出名到全局声明 ID（或标准库再导出），支持 export { ... } from 与 export * from 再导出链。
	type resolvedExport struct {
		id     int
		stdMod string
		stdExp string
	}
	rawExports := map[string]map[string]frontend.Export{}
	starExports := map[string][]frontend.Export{}
	for _, unit := range units {
		path := unit.Facts.ModulePath
		rawExports[path] = map[string]frontend.Export{}
		for _, exp := range unit.Facts.Exports {
			if exp.Name == "*" && exp.FromModule != "" {
				starExports[path] = append(starExports[path], exp)
				continue
			}
			rawExports[path][exp.Name] = exp
		}
	}
	exports := map[string]map[string]resolvedExport{}
	expanded := map[string]bool{}
	var expandModule func(modPath string, visiting map[string]bool) (map[string]resolvedExport, error)
	var resolveExport func(modPath, name string, visiting map[string]bool) (resolvedExport, bool, error)
	resolveExport = func(modPath, name string, visiting map[string]bool) (resolvedExport, bool, error) {
		key := modPath + "#" + name
		if visiting[key] {
			return resolvedExport{}, false, diagnostic.New(diagnostic.Source, "module.reexport-cycle", "模块 %s 的导出 %q 存在循环再导出", modPath, name)
		}
		visiting[key] = true
		defer delete(visiting, key)
		if _, _, ok := stdlib.LookupExport(modPath, name); ok {
			return resolvedExport{stdMod: modPath, stdExp: name}, true, nil
		}
		if exp, ok := rawExports[modPath][name]; ok {
			if exp.TypeOnly {
				return resolvedExport{}, false, nil
			}
			if exp.Namespace && exp.FromModule != "" && exp.FromName == "*" {
				return resolvedExport{}, false, nil
			}
			if exp.FromModule != "" {
				fromName := exp.FromName
				if fromName == "" {
					fromName = exp.Name
				}
				return resolveExport(exp.FromModule, fromName, visiting)
			}
			if id, ok := ids[modPath][exp.ID]; ok {
				return resolvedExport{id: id}, true, nil
			}
			return resolvedExport{}, false, nil
		}
		if len(starExports[modPath]) > 0 && name != "default" {
			modExps, err := expandModule(modPath, map[string]bool{})
			if err != nil {
				return resolvedExport{}, false, err
			}
			if res, ok := modExps[name]; ok {
				return res, true, nil
			}
		}
		return resolvedExport{}, false, nil
	}
	expandModule = func(modPath string, visiting map[string]bool) (map[string]resolvedExport, error) {
		if expanded[modPath] {
			return exports[modPath], nil
		}
		if visiting[modPath] {
			return nil, diagnostic.New(diagnostic.Source, "module.reexport-cycle", "模块 %s 存在循环 export * 再导出", modPath)
		}
		visiting[modPath] = true
		defer delete(visiting, modPath)
		if mod, ok := stdlib.Lookup(modPath); ok {
			out := map[string]resolvedExport{}
			for _, exp := range mod.Exports {
				if exp.TypeOnly {
					continue
				}
				out[exp.Name] = resolvedExport{stdMod: mod.Specifier, stdExp: exp.Name}
			}
			return out, nil
		}
		out := map[string]resolvedExport{}
		starSeen := map[string]resolvedExport{}
		for _, se := range starExports[modPath] {
			if se.TypeOnly {
				continue
			}
			sub, err := expandModule(se.FromModule, visiting)
			if err != nil {
				return nil, err
			}
			for name, res := range sub {
				if name == "default" {
					continue
				}
				if _, shadowed := rawExports[modPath][name]; shadowed {
					continue
				}
				if prev, exists := starSeen[name]; exists && prev != res {
					return nil, diagnostic.New(diagnostic.Source, "module.duplicate-export", "模块 %s 通过 export * 重复导出冲突符号 %q", modPath, name)
				}
				starSeen[name] = res
				out[name] = res
			}
		}
		for name, exp := range rawExports[modPath] {
			if exp.TypeOnly {
				continue
			}
			res, ok, err := resolveExport(modPath, name, map[string]bool{})
			if err != nil {
				return nil, err
			}
			if ok {
				out[name] = res
			}
		}
		exports[modPath] = out
		expanded[modPath] = true
		return out, nil
	}
	for _, unit := range units {
		path := unit.Facts.ModulePath
		if _, err := expandModule(path, map[string]bool{}); err != nil {
			return nil, err
		}
	}

	var resolveNamespaceTarget func(modPath, name string, visiting map[string]bool) (string, nsRef, bool)
	resolveNamespaceTarget = func(modPath, name string, visiting map[string]bool) (string, nsRef, bool) {
		key := modPath + "#" + name
		if visiting[key] {
			return "", nsRef{}, false
		}
		visiting[key] = true
		defer delete(visiting, key)
		if exp, ok := rawExports[modPath][name]; ok {
			if exp.TypeOnly {
				return "", nsRef{}, false
			}
			if exp.Namespace && exp.FromModule != "" && exp.FromName == "*" {
				return exp.FromModule, nsRef{}, true
			}
			if exp.Namespace && exp.FromModule == "" {
				return "", nsRef{module: modPath, name: exp.Name}, true
			}
			if exp.FromModule != "" {
				fromName := exp.FromName
				if fromName == "" {
					fromName = exp.Name
				}
				return resolveNamespaceTarget(exp.FromModule, fromName, visiting)
			}
			return "", nsRef{}, false
		}
		if name != "default" {
			for _, se := range starExports[modPath] {
				if se.TypeOnly {
					continue
				}
				if mod, tsNs, ok := resolveNamespaceTarget(se.FromModule, name, visiting); ok {
					return mod, tsNs, true
				}
			}
		}
		return "", nsRef{}, false
	}

	merged := &frontend.Facts{
		SchemaVersion: unitSchema(units),
		Session:       "merged",
		File:          units[0].Facts.File,
		ModulePath:    units[0].Facts.ModulePath,
	}
	type stdlibKey struct {
		module string
		name   string
	}
	stdlibDecls := map[stdlibKey]int{}
	var extraDecls []frontend.Declaration
	ensureStdlib := func(modName, exportName string) (int, bool) {
		key := stdlibKey{module: modName, name: exportName}
		if id, ok := stdlibDecls[key]; ok {
			return id, true
		}
		mod, exp, ok := stdlib.LookupExport(modName, exportName)
		if !ok {
			return 0, false
		}
		nextID++
		decl := frontend.Declaration{
			ID:     nextID,
			Module: mod.Specifier,
			Kind:   frontend.DeclStdlib,
			Name:   exp.Name,
			Start:  0,
			Length: 1,
		}
		if exp.Kind == stdlib.ExportConstant {
			decl.Type = &frontend.Type{Kind: exp.TypeKind}
		} else if exp.Kind == stdlib.ExportNative {
			binding, ok := natives.Lookup(exp.NativeID)
			if !ok {
				nextID--
				return 0, false
			}
			pat, err := binding.ResultPattern()
			if err != nil {
				nextID--
				return 0, false
			}
			decl.Result = patternToFrontendType(pat)
		}
		stdlibDecls[key] = decl.ID
		extraDecls = append(extraDecls, decl)
		return decl.ID, true
	}

	resolveMember := func(modPath, name string) (int, bool) {
		if res, ok := exports[modPath][name]; ok {
			if res.id != 0 {
				return res.id, true
			}
			if res.stdMod != "" {
				return ensureStdlib(res.stdMod, res.stdExp)
			}
		}
		if _, _, ok := stdlib.LookupExport(modPath, name); ok {
			return ensureStdlib(modPath, name)
		}
		return 0, false
	}

	typeTableOffset := 0
	for _, unit := range units {
		path := unit.Facts.ModulePath
		maxUnitRef := 0
		for _, entry := range unit.Facts.TypeTable {
			if entry.ID > maxUnitRef {
				maxUnitRef = entry.ID
			}
			merged.TypeTable = append(merged.TypeTable, frontend.TypeEntry{
				ID:   entry.ID + typeTableOffset,
				Type: frontend.RemapTypeRefs(entry.Type, typeTableOffset),
			})
		}
		if strings.HasSuffix(path, ".d.ts") {
			m.Bodies[path] = nil
			for _, alias := range unit.Facts.Aliases {
				copy := alias
				copy.Type = frontend.RemapTypePtrRefs(alias.Type, typeTableOffset)
				merged.Aliases = append(merged.Aliases, copy)
			}
			typeTableOffset += maxUnitRef
			continue
		}
		unitStdlib := map[stdlibKey]map[string]bool{}
		nsImports := map[string]string{}     // 本地命名空间名 → 目标模块路径
		namedNsImports := map[string]nsRef{} // 本地导入的 export namespace 名 → (目标模块, 导出命名空间名)
		namedImports := map[string]int{}     // 本地具名导入名 → 目标全局声明 ID
		for _, imp := range unit.Facts.Imports {
			if imp.TypeOnly {
				continue
			}
			if imp.Namespace {
				nsImports[imp.Local] = imp.Module
				continue
			}
			if nsMod, tsNs, ok := resolveNamespaceTarget(imp.Module, imp.Imported, map[string]bool{}); ok {
				if nsMod != "" {
					nsImports[imp.Local] = nsMod
				} else {
					namedNsImports[imp.Local] = tsNs
				}
				continue
			}
			if id, ok := resolveMember(imp.Module, imp.Imported); ok && id != 0 {
				namedImports[imp.Local] = id
			}
			if _, _, ok := stdlib.LookupExport(imp.Module, imp.Imported); ok {
				key := stdlibKey{module: imp.Module, name: imp.Imported}
				if unitStdlib[key] == nil {
					unitStdlib[key] = map[string]bool{}
				}
				unitStdlib[key][imp.Local] = true
			}
		}
		refTargets := map[int]int{}
		namedImportRefs := map[int]int{}
		for _, ref := range unit.Facts.References {
			if ref.TargetModule != "" && ref.TargetModule != path {
				if id, ok := namedImports[ref.Name]; ok && id != 0 {
					refTargets[ref.Start] = id
					namedImportRefs[ref.Start] = id
				} else if id, ok := resolveMember(ref.TargetModule, ref.TargetName); ok {
					refTargets[ref.Start] = id
				} else if locals := unitStdlib[stdlibKey{module: ref.TargetModule, name: ref.TargetName}]; locals[ref.Name] {
					if id, ok := ensureStdlib(ref.TargetModule, ref.TargetName); ok {
						refTargets[ref.Start] = id
					}
				}
			} else {
				refTargets[ref.Start] = remapID(ref.Target, ids[path])
			}
		}
		identCallSpans := map[nodeSpan]bool{}
		collectIdentCalls(unit.Facts.Module, identCallSpans)
		for _, decl := range unit.Facts.Declarations {
			collectIdentCalls(decl.Body, identCallSpans)
		}
		callTargets := map[nodeSpan]int{}
		for _, call := range unit.Facts.Calls {
			span := nodeSpan{start: call.Start, length: call.Length}
			if call.CalleeModule != "" && call.CalleeModule != path {
				if id, ok := resolveMember(call.CalleeModule, call.CalleeName); ok {
					callTargets[span] = id
				} else if identCallSpans[span] {
					if id, ok := namedImportRefs[call.Start]; ok && id != 0 {
						callTargets[span] = id
					}
				} else if len(unitStdlib[stdlibKey{module: call.CalleeModule, name: call.CalleeName}]) > 0 {
					if id, ok := ensureStdlib(call.CalleeModule, call.CalleeName); ok {
						callTargets[span] = id
					}
				}
			} else {
				callTargets[span] = remapID(call.Callee, ids[path])
			}
		}
		m.Bodies[path] = remapNode(unit.Facts.Module, ids[path], callTargets, refTargets, nsImports, namedNsImports, resolveMember, resolveNamespaceTarget, typeTableOffset)
		for _, decl := range unit.Facts.Declarations {
			copy := decl
			copy.ID = ids[path][decl.ID]
			copy.Owner = remapID(decl.Owner, ids[path])
			if decl.Kind == frontend.DeclClass {
				if decl.BaseClass != 0 {
					copy.BaseClass = remapID(decl.BaseClass, ids[path])
				} else if decl.BaseModule != "" && !strings.HasPrefix(decl.BaseModule, "bundled:") {
					if id, ok := resolveMember(decl.BaseModule, decl.BaseName); ok && id != 0 {
						copy.BaseClass = id
					} else if id, ok := namedImports[decl.BaseName]; ok && id != 0 {
						copy.BaseClass = id
					}
				}
			}
			copy.Module = path
			if copy.Kind == frontend.DeclFunction {
				copy.Name = m.FunctionName[copy.ID]
			}
			copy.Type = frontend.RemapTypePtrRefs(decl.Type, typeTableOffset)
			copy.Result = frontend.RemapTypePtrRefs(decl.Result, typeTableOffset)
			copy.Parameters = remapIDs(decl.Parameters, ids[path])
			copy.Body = remapNode(decl.Body, ids[path], callTargets, refTargets, nsImports, namedNsImports, resolveMember, resolveNamespaceTarget, typeTableOffset)
			copy.Pattern = remapNode(decl.Pattern, ids[path], callTargets, refTargets, nsImports, namedNsImports, resolveMember, resolveNamespaceTarget, typeTableOffset)
			if len(decl.EnumMembers) > 0 {
				members := make([]frontend.EnumMember, len(decl.EnumMembers))
				for mi, em := range decl.EnumMembers {
					members[mi] = em
					members[mi].Init = remapNode(em.Init, ids[path], callTargets, refTargets, nsImports, namedNsImports, resolveMember, resolveNamespaceTarget, typeTableOffset)
				}
				copy.EnumMembers = members
			}
			merged.Declarations = append(merged.Declarations, copy)
		}
		for _, ref := range unit.Facts.References {
			copy := ref
			copy.Target = remapID(ref.Target, ids[path])
			merged.References = append(merged.References, copy)
		}
		for _, call := range unit.Facts.Calls {
			copy := call
			copy.Result = frontend.RemapTypeRefs(call.Result, typeTableOffset)
			if len(call.Arguments) > 0 {
				copy.Arguments = make([]frontend.Type, len(call.Arguments))
				for i := range call.Arguments {
					copy.Arguments[i] = frontend.RemapTypeRefs(call.Arguments[i], typeTableOffset)
				}
			}
			if call.CalleeModule != "" && call.CalleeModule != path {
				span := nodeSpan{start: call.Start, length: call.Length}
				if id, ok := callTargets[span]; ok {
					copy.Callee = id
				} else if id, ok := resolveMember(call.CalleeModule, call.CalleeName); ok {
					copy.Callee = id
				}
			} else {
				copy.Callee = remapID(call.Callee, ids[path])
			}
			merged.Calls = append(merged.Calls, copy)
		}
		for _, expr := range unit.Facts.Expressions {
			copy := expr
			copy.Type = frontend.RemapTypeRefs(expr.Type, typeTableOffset)
			merged.Expressions = append(merged.Expressions, copy)
		}
		for _, alias := range unit.Facts.Aliases {
			copy := alias
			copy.Type = frontend.RemapTypePtrRefs(alias.Type, typeTableOffset)
			merged.Aliases = append(merged.Aliases, copy)
		}
		for _, exp := range unit.Facts.Exports {
			copy := exp
			copy.ID = remapID(exp.ID, ids[path])
			merged.Exports = append(merged.Exports, copy)
		}
		typeTableOffset += maxUnitRef
	}
	merged.Declarations = append(merged.Declarations, extraDecls...)
	m.Facts = merged
	return m, nil
}

func patternToFrontendType(pat natives.TypePattern) *frontend.Type {
	switch pat.Kind {
	case natives.PatternBuiltin:
		return &frontend.Type{Kind: nativeKind(pat.Builtin)}
	case natives.PatternTypeParam:
		return &frontend.Type{Kind: frontend.KindTypeParameter, Name: pat.Name}
	case natives.PatternArray:
		return &frontend.Type{Kind: frontend.KindArray, Element: patternToFrontendType(*pat.Element)}
	case natives.PatternList:
		return &frontend.Type{Kind: frontend.KindList, Element: patternToFrontendType(*pat.Element)}
	case natives.PatternSet:
		return &frontend.Type{Kind: frontend.KindSet, Element: patternToFrontendType(*pat.Element)}
	case natives.PatternStringBuilder:
		return &frontend.Type{Kind: frontend.KindStringBuilder}
	case natives.PatternBytes:
		return &frontend.Type{Kind: frontend.KindBytes}
	case natives.PatternJsonValue:
		return &frontend.Type{Kind: frontend.KindNamed, Name: "JsonValue"}
	case natives.PatternError:
		return &frontend.Type{Kind: frontend.KindError}
	case natives.PatternPromise:
		return &frontend.Type{Kind: frontend.KindPromise, Element: patternToFrontendType(*pat.Element)}
	case natives.PatternMap:
		return &frontend.Type{Kind: frontend.KindMap, Key: patternToFrontendType(*pat.Key), Element: patternToFrontendType(*pat.Element)}
	case natives.PatternOptional:
		return &frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{*patternToFrontendType(*pat.Element), {Kind: frontend.KindUndefined}}}
	case natives.PatternFunc:
		params := make([]frontend.Field, len(pat.Params))
		for i, pp := range pat.Params {
			params[i] = frontend.Field{Type: *patternToFrontendType(pp)}
		}
		return &frontend.Type{Kind: frontend.KindFunction, Params: params, Result: patternToFrontendType(*pat.Result)}
	case natives.PatternObject:
		props := make([]frontend.Property, 0, len(pat.Fields))
		for _, pf := range pat.Fields {
			props = append(props, frontend.Property{
				Name: pf.Name,
				Type: *patternToFrontendType(pf.Type),
			})
		}
		return &frontend.Type{Kind: frontend.KindObject, Properties: props}
	}
	return &frontend.Type{Kind: frontend.KindOther}
}

func nativeKind(typeID int) frontend.Kind {
	switch typeID {
	case natives.TypeNumber:
		return frontend.KindNumber
	case natives.TypeBool:
		return frontend.KindBoolean
	case natives.TypeVoid:
		return frontend.KindVoid
	case natives.TypeString:
		return frontend.KindString
	}
	return frontend.KindOther
}

func unitSchema(units []Unit) int {
	for _, unit := range units {
		return unit.Facts.SchemaVersion
	}
	return 1
}

func remapID(id int, ids map[int]int) int {
	if id == 0 {
		return 0
	}
	if mapped, ok := ids[id]; ok {
		return mapped
	}
	return 0
}

func remapIDs(in []int, ids map[int]int) []int {
	out := make([]int, len(in))
	for i, id := range in {
		out[i] = remapID(id, ids)
	}
	return out
}

type nsRef struct {
	module string
	name   string
}

type nodeSpan struct {
	start  int
	length int
}

func propertyAccessChain(n *frontend.Node) (root string, parts []string, ok bool) {
	cur := n
	for cur != nil && cur.Kind == "PropertyAccessExpression" && cur.Op != "?." && len(cur.Children) == 1 && cur.Name != "" {
		parts = append(parts, cur.Name)
		cur = &cur.Children[0]
	}
	if cur == nil || cur.Kind != "Identifier" || cur.Target != 0 || len(parts) == 0 {
		return "", nil, false
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return cur.Name, parts, true
}

func remapNode(n *frontend.Node, ids map[int]int, callTargets map[nodeSpan]int, refTargets map[int]int, nsImports map[string]string, namedNsImports map[string]nsRef, resolveMember func(string, string) (int, bool), resolveNamespaceTarget func(string, string, map[string]bool) (string, nsRef, bool), typeOffset int) *frontend.Node {
	if n == nil {
		return nil
	}
	out := *n
	out.Decl = remapID(n.Decl, ids)
	out.Target = remapID(n.Target, ids)
	out.Type = frontend.RemapTypePtrRefs(n.Type, typeOffset)
	if n.Kind == "Identifier" {
		if target, ok := refTargets[n.Start]; ok && target != 0 {
			out.Target = target
		}
	}
	out.Children = make([]frontend.Node, len(n.Children))
	for i := range n.Children {
		child := remapNode(&n.Children[i], ids, callTargets, refTargets, nsImports, namedNsImports, resolveMember, resolveNamespaceTarget, typeOffset)
		if child != nil {
			out.Children[i] = *child
		}
	}
	if n.Kind == "PropertyAccessExpression" && out.Target == 0 {
		if root, parts, ok := propertyAccessChain(&out); ok {
			if targetMod, ok := nsImports[root]; ok {
				curMod := targetMod
				for k := 0; k < len(parts)-1; k++ {
					nextMod, tsNs, found := resolveNamespaceTarget(curMod, parts[k], map[string]bool{})
					if !found {
						curMod = ""
						break
					}
					if nextMod != "" {
						curMod = nextMod
						continue
					}
					if target, ok := resolveMember(tsNs.module, "$ns$"+tsNs.name+"$"+strings.Join(parts[k+1:], "$")); ok && target != 0 {
						out.Target = target
					}
					curMod = ""
					break
				}
				if out.Target == 0 && curMod != "" {
					if target, ok := resolveMember(curMod, parts[len(parts)-1]); ok && target != 0 {
						out.Target = target
					}
				}
				if out.Target == 0 && len(parts) > 1 {
					if target, ok := resolveMember(targetMod, "$ns$"+strings.Join(parts, "$")); ok && target != 0 {
						out.Target = target
					}
				}
			}
			if out.Target == 0 {
				if ns, ok := namedNsImports[root]; ok {
					if target, ok := resolveMember(ns.module, "$ns$"+ns.name+"$"+strings.Join(parts, "$")); ok && target != 0 {
						out.Target = target
					}
				}
			}
		}
	}
	if (n.Kind == "CallExpression" || n.Kind == "TaggedTemplateExpression") && len(out.Children) > 0 && out.Children[0].Kind == "Identifier" {
		if target, ok := callTargets[nodeSpan{start: n.Start, length: n.Length}]; ok && target != 0 {
			out.Children[0].Target = target
		}
	}
	return &out
}

func collectIdentCalls(n *frontend.Node, out map[nodeSpan]bool) {
	if n == nil {
		return
	}
	if (n.Kind == "CallExpression" || n.Kind == "TaggedTemplateExpression") && len(n.Children) > 0 && n.Children[0].Kind == "Identifier" {
		out[nodeSpan{start: n.Start, length: n.Length}] = true
	}
	for i := range n.Children {
		collectIdentCalls(&n.Children[i], out)
	}
}
