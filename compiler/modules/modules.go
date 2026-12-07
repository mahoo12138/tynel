// Package modules 把每个文件的导入、导出事实合成模块符号表。
//
// 每个文件的事实仍只描述自己；跨模块身份由「模块绝对路径 + 模块内声明 ID」
// 组成，不用字符串拼接猜目标。符号表负责三件事：确认导出存在、把导入别名
// 指到真实声明、拒绝伪造的模块引用。
package modules

import (
	"fmt"
	"sort"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// Ref 是一个跨模块声明引用。
type Ref struct {
	Module string
	ID     int
	Name   string
}

// Table 是一组模块的符号表。Entry 是入口模块路径。
type Table struct {
	Entry   string
	Modules map[string]*frontend.Facts
	Exports map[string]map[string]frontend.Export
	Imports map[string]map[string]Ref
}

// Build 用入口和依赖事实建立符号表。模块路径必须唯一；导出重名、缺导出、
// 导入指向不存在的模块都直接失败。
func Build(entry *frontend.Facts, deps []*frontend.Facts) (*Table, error) {
	if entry == nil {
		return nil, diagnostic.New(diagnostic.Internal, "modules.no-entry", "缺少入口模块事实")
	}
	t := &Table{
		Entry:   entry.ModulePath,
		Modules: map[string]*frontend.Facts{},
		Exports: map[string]map[string]frontend.Export{},
		Imports: map[string]map[string]Ref{},
	}
	all := append([]*frontend.Facts{entry}, deps...)
	for _, facts := range all {
		if facts == nil {
			return nil, diagnostic.New(diagnostic.Internal, "modules.nil", "模块事实为空")
		}
		if facts.ModulePath == "" {
			return nil, diagnostic.New(diagnostic.Internal, "modules.no-path", "模块事实缺少 ModulePath")
		}
		if _, exists := t.Modules[facts.ModulePath]; exists {
			return nil, diagnostic.New(diagnostic.Source, "module.duplicate-module", "模块 %s 出现了两次", facts.ModulePath)
		}
		t.Modules[facts.ModulePath] = facts
	}

	starExports := map[string][]frontend.Export{}
	for path, facts := range t.Modules {
		exports := map[string]frontend.Export{}
		for _, exp := range facts.Exports {
			if exp.Name == "*" && exp.FromModule != "" {
				starExports[path] = append(starExports[path], exp)
				continue
			}
			if _, exists := exports[exp.Name]; exists {
				return nil, diagnostic.New(diagnostic.Source, "module.duplicate-export", "模块 %s 重复导出 %q", path, exp.Name)
			}
			exports[exp.Name] = exp
		}
		t.Exports[path] = exports
	}

	// 展开 export * from：遵循 ESM 规则跳过 default、允许显式导出遮蔽通配导出、
	// 允许菱形指向同一目标、拒绝指向不同目标的同名冲突。
	var expandAll func(modPath string, visiting map[string]bool) (map[string]Ref, error)
	expandedCache := map[string]map[string]Ref{}
	expandAll = func(modPath string, visiting map[string]bool) (map[string]Ref, error) {
		if cached, ok := expandedCache[modPath]; ok {
			return cached, nil
		}
		if visiting[modPath] {
			return nil, diagnostic.New(diagnostic.Source, "module.reexport-cycle", "模块 %s 存在循环 export * 再导出", modPath)
		}
		visiting[modPath] = true
		defer delete(visiting, modPath)

		if mod, ok := stdlib.Lookup(modPath); ok {
			out := map[string]Ref{}
			for _, exp := range mod.Exports {
				if exp.TypeOnly {
					continue
				}
				out[exp.Name] = Ref{Module: mod.Specifier, ID: 0, Name: exp.Name}
			}
			expandedCache[modPath] = out
			return out, nil
		}
		if _, ok := t.Modules[modPath]; !ok {
			return nil, diagnostic.New(diagnostic.Source, "module.missing-module", "模块 %s 不存在", modPath)
		}
		out := map[string]Ref{}
		explicit := t.Exports[modPath]
		// 先展开星号再导出并检测不同星号来源之间的冲突。
		starResolved := map[string]Ref{}
		starFrom := map[string]frontend.Export{}
		for _, se := range starExports[modPath] {
			if se.TypeOnly {
				continue
			}
			sub, err := expandAll(se.FromModule, visiting)
			if err != nil {
				return nil, err
			}
			for name, ref := range sub {
				if name == "default" {
					continue
				}
				if _, shadowed := explicit[name]; shadowed {
					continue
				}
				if prev, exists := starResolved[name]; exists && prev != ref {
					return nil, diagnostic.New(diagnostic.Source, "module.duplicate-export", "模块 %s 通过 export * 重复导出冲突符号 %q", modPath, name)
				}
				starResolved[name] = ref
				starFrom[name] = frontend.Export{
					Name:       name,
					FromModule: se.FromModule,
					FromName:   name,
					Start:      se.Start,
					Length:     se.Length,
				}
			}
		}
		for name, exp := range starFrom {
			explicit[name] = exp
			out[name] = starResolved[name]
		}
		// 显式导出覆盖星号导出。
		for name, exp := range explicit {
			if _, fromStar := starFrom[name]; fromStar || exp.TypeOnly {
				continue
			}
			if exp.Namespace && exp.FromModule != "" && exp.FromName == "*" {
				ref, err := t.resolveExport(modPath, name, map[string]bool{})
				if err != nil {
					return nil, err
				}
				out[name] = ref
				continue
			}
			if exp.FromModule != "" {
				fromName := exp.FromName
				if fromName == "" {
					fromName = exp.Name
				}
				ref, err := t.resolveExport(exp.FromModule, fromName, map[string]bool{})
				if err != nil {
					return nil, err
				}
				out[name] = ref
			} else {
				out[name] = Ref{Module: modPath, ID: exp.ID, Name: exp.Name}
			}
		}
		expandedCache[modPath] = out
		return out, nil
	}
	paths := make([]string, 0, len(t.Modules))
	for path := range t.Modules {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if len(starExports[path]) == 0 {
			continue
		}
		if _, err := expandAll(path, map[string]bool{}); err != nil {
			return nil, err
		}
	}

	// 校验所有再导出链（含循环检测与缺失目标）。
	for path, exports := range t.Exports {
		for name, exp := range exports {
			if exp.FromModule == "" || exp.TypeOnly {
				continue
			}
			if _, err := t.resolveExport(path, name, map[string]bool{}); err != nil {
				return nil, err
			}
		}
	}

	for path, facts := range t.Modules {
		bindings := map[string]Ref{}
		for _, imp := range facts.Imports {
			if imp.TypeOnly {
				continue
			}
			if mod, ok := stdlib.Lookup(imp.Module); ok {
				if imp.Namespace {
					bindings[imp.Local] = Ref{Module: mod.Specifier, ID: 0, Name: "*"}
					continue
				}
				exp, found := mod.Export(imp.Imported)
				if !found {
					return nil, diagnostic.New(diagnostic.Source, "module.missing-export", "标准库模块 %s 没有导出 %q（被 %s 导入）", imp.Module, imp.Imported, path)
				}
				if exp.TypeOnly {
					return nil, diagnostic.New(diagnostic.Source, "module.type-import", "标准库模块 %s 的值导入 %q 指向类型导出", imp.Module, imp.Imported)
				}
				bindings[imp.Local] = Ref{Module: mod.Specifier, ID: 0, Name: exp.Name}
				continue
			}
			target, ok := t.Modules[imp.Module]
			if !ok {
				return nil, diagnostic.New(diagnostic.Source, "module.missing-module", "模块 %s 导入了不存在的模块 %s", path, imp.Module)
			}
			if imp.Namespace {
				bindings[imp.Local] = Ref{Module: target.ModulePath, ID: 0, Name: "*"}
				continue
			}
			ref, err := t.resolveExport(imp.Module, imp.Imported, map[string]bool{})
			if err != nil {
				if d, ok := err.(*diagnostic.Diagnostic); ok && d.Code == "module.missing-export" {
					return nil, diagnostic.New(diagnostic.Source, "module.missing-export", "模块 %s 没有导出 %q（被 %s 导入）", imp.Module, imp.Imported, path)
				}
				return nil, err
			}
			bindings[imp.Local] = ref
		}
		t.Imports[path] = bindings
	}

	return t, nil
}

// resolveExport 沿 export { ... } from 再导出链解析最终导出声明，并检测循环再导出。
func (t *Table) resolveExport(modPath, name string, visiting map[string]bool) (Ref, error) {
	key := modPath + "#" + name
	if visiting[key] {
		return Ref{}, diagnostic.New(diagnostic.Source, "module.reexport-cycle", "模块 %s 的导出 %q 存在循环再导出", modPath, name)
	}
	visiting[key] = true
	defer delete(visiting, key)

	if mod, ok := stdlib.Lookup(modPath); ok {
		exp, found := mod.Export(name)
		if !found {
			return Ref{}, diagnostic.New(diagnostic.Source, "module.missing-export", "标准库模块 %s 没有导出 %q", modPath, name)
		}
		if exp.TypeOnly {
			return Ref{}, diagnostic.New(diagnostic.Source, "module.type-import", "标准库模块 %s 的值导出 %q 指向类型导出", modPath, name)
		}
		return Ref{Module: mod.Specifier, ID: 0, Name: exp.Name}, nil
	}
	target, ok := t.Modules[modPath]
	if !ok {
		return Ref{}, diagnostic.New(diagnostic.Source, "module.missing-module", "模块 %s 不存在", modPath)
	}
	exp, ok := t.Exports[modPath][name]
	if !ok {
		return Ref{}, diagnostic.New(diagnostic.Source, "module.missing-export", "模块 %s 没有导出 %q", modPath, name)
	}
	if exp.TypeOnly {
		return Ref{}, diagnostic.New(diagnostic.Source, "module.type-import", "模块 %s 的值导入 %q 指向类型导出", modPath, name)
	}
	if exp.Namespace {
		if exp.FromModule != "" && exp.FromName == "*" {
			if mod, ok := stdlib.Lookup(exp.FromModule); ok {
				return Ref{Module: mod.Specifier, ID: 0, Name: "*"}, nil
			}
			if _, ok := t.Modules[exp.FromModule]; !ok {
				return Ref{}, diagnostic.New(diagnostic.Source, "module.missing-module", "模块 %s 不存在", exp.FromModule)
			}
			return Ref{Module: exp.FromModule, ID: 0, Name: "*"}, nil
		}
		return Ref{Module: target.ModulePath, ID: 0, Name: exp.Name}, nil
	}
	if exp.FromModule != "" {
		fromName := exp.FromName
		if fromName == "" {
			fromName = exp.Name
		}
		return t.resolveExport(exp.FromModule, fromName, visiting)
	}
	return Ref{Module: target.ModulePath, ID: exp.ID, Name: exp.Name}, nil
}

// Resolve 返回入口模块里某个本地名字绑定的跨模块目标。
func (t *Table) Resolve(local string) (Ref, bool) {
	bindings, ok := t.Imports[t.Entry]
	if !ok {
		return Ref{}, false
	}
	ref, ok := bindings[local]
	return ref, ok
}

// ResolveCall 把一次调用的 CalleeName 解析到入口模块的导入绑定。
func (t *Table) ResolveCall(call frontend.Call) (Ref, bool) {
	if call.CalleeModule == "" || call.CalleeModule == t.Entry {
		return Ref{}, false
	}
	ref, ok := t.Resolve(call.CalleeName)
	if !ok || ref.Module != call.CalleeModule {
		return Ref{}, false
	}
	return ref, true
}

// ModuleReport 是一个模块的稳定报告。
type ModuleReport struct {
	Path    string            `json:"path"`
	Exports []string          `json:"exports"`
	Imports map[string]string `json:"imports"`
}

// Report 返回入口和全部模块的符号表，不含源码字节。
func (t *Table) Report() Report {
	report := Report{Entry: t.Entry}
	paths := make([]string, 0, len(t.Modules))
	for path := range t.Modules {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		item := ModuleReport{Path: path, Imports: map[string]string{}}
		for name := range t.Exports[path] {
			item.Exports = append(item.Exports, name)
		}
		sort.Strings(item.Exports)
		for local, ref := range t.Imports[path] {
			item.Imports[local] = ref.Module + "#" + ref.Name
		}
		report.Modules = append(report.Modules, item)
	}
	return report
}

// Report 是模块符号表的 JSON 形状。
type Report struct {
	Entry   string         `json:"entry"`
	Modules []ModuleReport `json:"modules"`
}

// Summary 返回稳定的模块列表，便于报告和测试。// Summary 返回稳定的模块列表，便于报告和测试。
func (t *Table) Summary() []string {
	paths := make([]string, 0, len(t.Modules))
	for path := range t.Modules {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		out = append(out, fmt.Sprintf("%s: %d exports, %d imports", path, len(t.Exports[path]), len(t.Imports[path])))
	}
	return out
}
