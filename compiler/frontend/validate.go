package frontend

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// 语法骨架的预算。树来自前端，但深度和节点数由我们兜底：一段异常深的输入
// 不应该让校验或降低阶段爆栈。
const (
	maxBodyDepth = 100
	maxBodyNodes = 20_000
)

// Validate 检查事实的内部一致性。
//
// 它回答的是「这份数据自己讲得通吗」：ID 有没有重复、引用指向的声明在不在、
// 调用的实参个数与类型是否与被调函数的形参一致、返回类型摘要是否与声明一致。
// 它不重新做类型检查，也不把类型字符串解析成类别——类型在事实里已经是枚举。
func (f *Facts) Validate() error {
	if f.SchemaVersion != 1 {
		return diagnostic.New(diagnostic.Internal, "facts.schema", "事实的 schemaVersion 是 %d，本版本只认识 1", f.SchemaVersion)
	}
	if f.Session == "" {
		return diagnostic.New(diagnostic.Internal, "facts.no-session", "事实缺少会话标识")
	}
	if f.File == "" {
		return diagnostic.New(diagnostic.Internal, "facts.no-file", "事实缺少文件路径")
	}

	typeTableIDs := make(map[int]bool, len(f.TypeTable))
	for i := range f.TypeTable {
		entry := &f.TypeTable[i]
		if entry.ID <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "类型表第 %d 项的 ID 是 %d，必须为正数", i, entry.ID)
		}
		if typeTableIDs[entry.ID] {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "类型表 ID %d 出现了两次", entry.ID)
		}
		typeTableIDs[entry.ID] = true
	}
	for i := range f.TypeTable {
		entry := &f.TypeTable[i]
		nodes := 0
		if err := f.validateType(&entry.Type, fmt.Sprintf("typeTable[%d]", entry.ID), 0, &nodes, typeTableIDs); err != nil {
			return err
		}
	}

	byID := make(map[int]*Declaration, len(f.Declarations))
	for i := range f.Declarations {
		d := &f.Declarations[i]
		if d.ID <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-id", "声明 %q 的 ID 是 %d，必须为正数", d.Name, d.ID)
		}
		if _, ok := byID[d.ID]; ok {
			return diagnostic.New(diagnostic.Internal, "facts.duplicate-id", "声明 ID %d 出现了两次", d.ID)
		}
		if !d.Kind.valid() {
			return diagnostic.New(diagnostic.Internal, "facts.bad-decl-kind", "声明 %q 的种类 %q 不认识", d.Name, d.Kind)
		}
		if d.Name == "" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-name", "声明 ID %d 没有名字", d.ID)
		}
		if d.Start < 0 || d.Length <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-position", "声明 %q 的位置 %d+%d 不合法", d.Name, d.Start, d.Length)
		}
		switch d.Kind {
		case DeclFunction, DeclConstructor, DeclMethod:
			if err := f.requireType(d.Kind.String()+" "+d.Name, d.Result, d.Type, typeTableIDs); err != nil {
				return err
			}
		case DeclClass:
			if err := f.requireType("类 "+d.Name, d.Type, d.Result, typeTableIDs); err != nil {
				return err
			}
			if len(d.Parameters) > 0 {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "类 %q 不应带参数列表", d.Name)
			}
		case DeclEnum:
			if len(d.Parameters) > 0 {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "枚举 %q 不应带参数列表", d.Name)
			}
			for _, m := range d.EnumMembers {
				if m.Name == "" || m.Start < 0 || m.Length <= 0 {
					return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "枚举 %q 的成员缺少名字或位置不合法", d.Name)
				}
				if m.Kind != KindNumber && m.Kind != KindString {
					return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "枚举 %q 的成员 %q 类型 %q 不合法", d.Name, m.Name, m.Kind)
				}
				if m.Kind == KindNumber && m.Init == nil && (len(m.Bits) != 18 || !strings.HasPrefix(m.Bits, "0x")) {
					return diagnostic.New(diagnostic.Internal, "facts.bad-bits", "枚举 %q 的成员 %q 缺少合法位模式", d.Name, m.Name)
				}
			}
		case DeclStdlib:
			if d.Module == "" {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "标准库声明 %q 缺少 Module", d.Name)
			}
			if (d.Type == nil && d.Result == nil) || (d.Type != nil && d.Result != nil) {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "标准库声明 %q 必须恰好携带 Type 或 Result 之一", d.Name)
			}
			if d.Type != nil {
				nodes := 0
				if err := f.validateType(d.Type, "标准库 "+d.Name, 0, &nodes, typeTableIDs); err != nil {
					return err
				}
			}
			if d.Result != nil {
				nodes := 0
				if err := f.validateType(d.Result, "标准库 "+d.Name, 0, &nodes, typeTableIDs); err != nil {
					return err
				}
			}
		case DeclParameter, DeclConst, DeclLocal, DeclLet, DeclModuleLet, DeclVar, DeclField, DeclStaticField:
			if err := f.requireType(d.Kind.String()+" "+d.Name, d.Type, d.Result, typeTableIDs); err != nil {
				return err
			}
			if len(d.Parameters) > 0 {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "%s %q 不应带参数列表", d.Kind, d.Name)
			}
		case DeclStaticBlock:
			if d.Type != nil || d.Result != nil {
				return diagnostic.New(diagnostic.Internal, "facts.bad-type", "静态代码块 %q 不应带类型摘要", d.Name)
			}
			if len(d.Parameters) > 0 {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "静态代码块 %q 不应带参数列表", d.Name)
			}
		}
		if d.Kind != DeclField && d.Kind != DeclStaticField {
			mutable := d.Kind == DeclLet || d.Kind == DeclModuleLet || d.Kind == DeclVar
			if d.Mutable != mutable {
				return diagnostic.New(diagnostic.Internal, "facts.bad-mutable", "声明 %q 的 mutable 为 %t，与种类 %s 不符", d.Name, d.Mutable, d.Kind)
			}
		}
		if d.Kind != DeclParameter && (d.Optional || d.HasDefault || d.Rest || d.Pattern != nil || d.ParamProperty) {
			return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "声明 %q 不是参数，却带了参数语义", d.Name)
		}
		if d.TypePredicate != nil {
			if d.Kind != DeclFunction && d.Kind != DeclMethod {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "声明 %q 不是函数或方法，不应带类型谓词", d.Name)
			}
			switch d.TypePredicate.Kind {
			case "identifier", "this", "asserts-identifier", "asserts-this":
			default:
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "声明 %q 的类型谓词种类 %q 不合法", d.Name, d.TypePredicate.Kind)
			}
			if (d.TypePredicate.Kind == "identifier" || d.TypePredicate.Kind == "asserts-identifier") &&
				(d.TypePredicate.ParameterIndex < 0 || d.TypePredicate.ParameterIndex >= len(d.Parameters)) {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "声明 %q 的类型谓词参数索引 %d 越界", d.Name, d.TypePredicate.ParameterIndex)
			}
			if d.TypePredicate.Type != nil {
				nodes := 0
				if err := f.validateType(d.TypePredicate.Type, "类型谓词 "+d.Name, 0, &nodes, typeTableIDs); err != nil {
					return err
				}
			}
		}
		byID[d.ID] = d
	}

	for _, dep := range f.Dependencies {
		if dep.Module == "" || dep.Start < 0 || dep.Length <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-dependency", "模块依赖 %q 的字段不完整", dep.Module)
		}
	}
	for _, imp := range f.Imports {
		if imp.Local == "" || imp.Imported == "" || imp.Module == "" || imp.Start < 0 || imp.Length <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-import", "导入绑定 %q 的字段不完整", imp.Local)
		}
	}
	for _, exp := range f.Exports {
		if exp.Name == "" || exp.Start < 0 || exp.Length <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-export", "导出 %q 的名字或位置不合法", exp.Name)
		}
		if exp.FromModule != "" {
			if exp.FromName == "" {
				return diagnostic.New(diagnostic.Internal, "facts.bad-export", "再导出 %q 缺少来源导出名", exp.Name)
			}
			continue
		}
		if !exp.TypeOnly && !exp.Namespace && exp.ID <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-export", "导出 %q 没有声明 ID", exp.Name)
		}
	}

	for _, alias := range f.Aliases {
		if alias.Name == "" || alias.Start < 0 || alias.Length <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-alias", "类型别名 %q 的名字或位置不合法", alias.Name)
		}
		if !alias.Kind.valid() {
			return diagnostic.New(diagnostic.Internal, "facts.bad-alias-kind", "类型别名 %q 的类别 %q 不认识", alias.Name, alias.Kind)
		}
		if alias.Type != nil {
			nodes := 0
			if err := f.validateType(alias.Type, "类型别名 "+alias.Name, 0, &nodes, typeTableIDs); err != nil {
				return err
			}
		}
	}

	// 检查类成员的 Owner 与类继承的 BaseClass 指向合法的 DeclClass。
	for i := range f.Declarations {
		d := &f.Declarations[i]
		if d.Abstract && d.Kind != DeclClass && d.Kind != DeclMethod {
			return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "%s %q 不应带 abstract 标记", d.Kind, d.Name)
		}
		if d.Kind != DeclClass && (d.BaseClass != 0 || d.BaseModule != "" || d.BaseName != "") {
			return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "%s %q 不应带继承基类字段", d.Kind, d.Name)
		}
		switch d.Kind {
		case DeclClass:
			if d.BaseClass != 0 {
				base, ok := byID[d.BaseClass]
				if !ok || base.Kind != DeclClass || base.ID == d.ID {
					return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "类 %q 的 baseClass ID %d 不指向合法基类声明", d.Name, d.BaseClass)
				}
			}
		case DeclConstructor, DeclMethod, DeclField, DeclStaticField, DeclStaticBlock:
			cls, ok := byID[d.Owner]
			if !ok || cls.Kind != DeclClass {
				return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "%s %q 的 owner ID %d 不指向类声明", d.Kind, d.Name, d.Owner)
			}
		}
	}

	// 每个参数必须恰好属于一个函数、构造器或方法：既不能没有归属，也不能被两个函数共用。
	owner := make(map[int]int, len(f.Declarations))
	for i := range f.Declarations {
		d := &f.Declarations[i]
		if d.Kind != DeclFunction && d.Kind != DeclConstructor && d.Kind != DeclMethod {
			continue
		}
		for _, pid := range d.Parameters {
			target, ok := byID[pid]
			if !ok {
				return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "函数 %q 的参数 ID %d 不存在", d.Name, pid)
			}
			if target.Kind != DeclParameter {
				return diagnostic.New(diagnostic.Internal, "facts.bad-parameter", "函数 %q 的参数 ID %d 指向 %s，不是参数", d.Name, pid, target.Kind)
			}
			if prev, ok := owner[pid]; ok {
				return diagnostic.New(diagnostic.Internal, "facts.shared-parameter", "参数 ID %d 同时属于函数 %d 和 %d", pid, prev, d.ID)
			}
			owner[pid] = d.ID
		}
	}
	for i := range f.Declarations {
		d := &f.Declarations[i]
		if d.Kind == DeclParameter {
			if _, ok := owner[d.ID]; !ok {
				return diagnostic.New(diagnostic.Internal, "facts.orphan-parameter", "参数 %q（ID %d）不属于任何函数", d.Name, d.ID)
			}
		}
	}

	for _, ref := range f.References {
		if ref.Name == "" || ref.Length <= 0 || ref.Start < 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-position", "引用 %q 的位置 %d+%d 不合法", ref.Name, ref.Start, ref.Length)
		}
		if ref.Target == 0 {
			continue // 没有解析到本文件内的声明，例如内建全局。
		}
		if _, ok := byID[ref.Target]; !ok {
			return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "引用 %q 指向不存在的声明 ID %d", ref.Name, ref.Target)
		}
	}

	for _, call := range f.Calls {
		if call.Length <= 0 || call.Start < 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-position", "调用位置 %d+%d 不合法", call.Start, call.Length)
		}
		nodes := 0
		if err := f.validateType(&call.Result, "调用的返回类型", 0, &nodes, typeTableIDs); err != nil {
			return err
		}
		for i := range call.Arguments {
			if err := f.validateType(&call.Arguments[i], "调用实参", 0, &nodes, typeTableIDs); err != nil {
				return err
			}
		}
		if call.Callee == 0 {
			continue // 被调用者不在本文件内，例如 console。
		}
		callee, ok := byID[call.Callee]
		if !ok {
			return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "调用指向不存在的声明 ID %d", call.Callee)
		}
		if callee.Kind != DeclFunction && callee.Kind != DeclMethod {
			if callee.Kind == DeclStdlib && callee.Result != nil {
				if f.ContainsTypeParameter(callee.Result) {
					continue
				}
				gotKind := f.ResolveType(&call.Result).Kind
				want := f.ResolveType(callee.Result)
				if want.Kind == KindNamed && want.Name == "JsonValue" && gotKind == KindUnion {
					continue
				}
				if gotKind != want.Kind {
					return diagnostic.New(diagnostic.Internal, "facts.result-type", "调用 %q 的返回类型摘要与标准库声明不一致", callee.Name)
				}
				continue
			}
			if callee.Type != nil && f.ResolveType(callee.Type).Kind == KindFunction {
				if err := f.validateIndirectCall(call, callee); err != nil {
					return err
				}
				continue
			}
			return diagnostic.New(diagnostic.Internal, "facts.call-target", "调用指向 %s %q，它不是函数", callee.Kind, callee.Name)
		}
		// 含调用点展开（...args）时，实参按元组或数组动态展开，具体个数与类型
		// 由能力检查与降低器在语法骨架上核对，这里只核对返回类型。
		if !call.HasSpread {
			// 参数数量规则与能力检查共用：必填参数个数是下界，可省略的尾部参数
			// 不要求有对应实参。少一个实参的 add(5) 因此是合法事实，不是内部故障。
			arity := f.ArityOf(callee)
			if !arity.Allows(len(call.Arguments)) {
				return diagnostic.New(diagnostic.Internal, "facts.arg-count", "调用 %q 给了 %d 个实参，函数声明需要 %d 到 %d 个", callee.Name, len(call.Arguments), arity.Required, arity.Total)
			}
		}
		// 泛型函数的形参含类型参数，实参和返回值的具体类型由调用点推断；
		// 这里只核对个数，类型匹配留给能力检查和单态化。
		if len(f.TypeParametersOf(callee)) > 0 {
			continue
		}
		if !call.HasSpread {
		for i, pid := range callee.Parameters {
			param, ok := byID[pid]
			if !ok || param.Type == nil {
				return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "函数 %q 的第 %d 个参数没有类型摘要", callee.Name, i+1)
			}
			if param.Rest {
				restType := f.ResolveType(param.Type)
				if restType.Kind == KindArray && restType.Element != nil {
					elem := f.ResolveType(restType.Element)
					for j := i; j < len(call.Arguments); j++ {
						got := f.ResolveType(&call.Arguments[j]).Kind
						if elem.Kind != KindUnknown && elem.Kind != KindAny && got != elem.Kind && !f.memberOfUnion(&call.Arguments[j], elem) {
							return diagnostic.New(diagnostic.Internal, "facts.arg-type", "调用 %q 的第 %d 个实参是 %s，剩余参数元素是 %s", callee.Name, j+1, got, elem.Kind)
						}
					}
				}
				break
			}
			if i >= len(call.Arguments) {
				continue // 省略的尾部参数没有实参可比。
			}
			got := f.ResolveType(&call.Arguments[i]).Kind
			want := f.ResolveType(param.Type)
			if got != want.Kind {
				// 顶层类型 unknown / any 在事实层接受任意实参，具体合法性交由 SEMA 与能力检查裁决。
				if want.Kind == KindUnknown || want.Kind == KindAny {
					continue
				}
				// 带默认值或 ? 的位置允许显式传 undefined。适配层把 undefined
				// 记成独立类别；KindOther 是旧适配层和手写事实的粗粒度写法，
				// 两者都在可省略位置上放行。
				if (got == KindUndefined || got == KindOther) && (param.Optional || param.HasDefault) {
					continue
				}
				// 自定义 Error 子类在类型摘要里是 KindObject，允许向上转型传给 Error 形参。
				if got == KindObject && want.Kind == KindError {
					continue
				}
				// 联合的成员或子联合可以直接作为实参；降低器会负责装箱或重装箱。
				if f.memberOfUnion(&call.Arguments[i], want) {
					continue
				}
				return diagnostic.New(diagnostic.Internal, "facts.arg-type", "调用 %q 的第 %d 个实参是 %s，形参是 %s", callee.Name, i+1, got, want.Kind)
			}
		}
		}
		if callee.Result == nil {
			return diagnostic.New(diagnostic.Internal, "facts.result-type", "调用 %q 的函数声明缺少返回类型摘要", callee.Name)
		}
		callRes := f.ResolveType(&call.Result)
		calleeRes := f.ResolveType(callee.Result)
		if calleeRes.Kind != KindUnknown && calleeRes.Kind != KindAny && callRes.Kind != calleeRes.Kind && !f.memberOfUnion(&call.Result, calleeRes) && !(callRes.Kind == KindObject && calleeRes.Kind == KindError) {
			return diagnostic.New(diagnostic.Internal, "facts.result-type", "调用 %q 的返回类型摘要与函数声明不一致", callee.Name)
		}
	}

	if f.Module != nil {
		if f.Module.Kind != "Block" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-node", "模块体的种类是 %q，应为 Block", f.Module.Kind)
		}
		nodes := 0
		if err := f.validateNode(f.Module, 1, &nodes, typeTableIDs, byID); err != nil {
			return err
		}
	}

	for i := range f.Declarations {
		d := &f.Declarations[i]
		if d.Pattern != nil {
			nodes := 0
			if err := f.validateNode(d.Pattern, 1, &nodes, typeTableIDs, byID); err != nil {
				return err
			}
		}
		if d.Body == nil {
			continue
		}
		if d.Kind == DeclParameter && !d.HasDefault {
			return diagnostic.New(diagnostic.Internal, "facts.bad-body", "参数 %q 不应带语法骨架", d.Name)
		}
		nodes := 0
		if err := f.validateNode(d.Body, 1, &nodes, typeTableIDs, byID); err != nil {
			return err
		}
	}

	for _, expr := range f.Expressions {
		if expr.Kind == "" || expr.Length <= 0 || expr.Start < 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-position", "表达式位置 %d+%d 或类别 %q 不合法", expr.Start, expr.Length, expr.Kind)
		}
		nodes := 0
		if err := f.validateType(&expr.Type, "表达式 "+expr.Kind, 0, &nodes, typeTableIDs); err != nil {
			return err
		}
	}
	return nil
}

// validateIndirectCall 校验通过函数值发起的调用：支持可选、默认与尾部剩余参数。
func (f *Facts) validateIndirectCall(call Call, callee *Declaration) error {
	fn := f.ResolveType(callee.Type)
	required := 0
	variadic := false
	for i, p := range fn.Params {
		if p.Rest {
			variadic = true
			continue
		}
		if p.Optional || p.HasDefault {
			continue
		}
		required = i + 1
	}
	if !call.HasSpread {
		arity := Arity{Required: required, Total: len(fn.Params), Variadic: variadic}
		if !arity.Allows(len(call.Arguments)) {
			return diagnostic.New(diagnostic.Internal, "facts.arg-count", "间接调用 %q 给了 %d 个实参，函数类型需要 %d 到 %d 个", callee.Name, len(call.Arguments), arity.Required, arity.Total)
		}
		for i := range call.Arguments {
			paramIdx := i
			if paramIdx >= len(fn.Params) && variadic {
				paramIdx = len(fn.Params) - 1
			}
			p := fn.Params[paramIdx]
			want := f.ResolveType(&p.Type)
			if p.Rest && want.Kind == KindArray && want.Element != nil {
				want = f.ResolveType(want.Element)
			}
			got := f.ResolveType(&call.Arguments[i]).Kind
			// 函数值类型里可能还带未实例化的类型参数；具体类型留给能力检查和
			// 单态化，事实层只保证形状和个数。
			if f.ContainsTypeParameter(want) {
				continue
			}
			if (got == KindUndefined || got == KindOther) && (p.Optional || p.HasDefault) {
				continue
			}
			if want.Kind == KindUnknown || want.Kind == KindAny || got == want.Kind || (got == KindObject && want.Kind == KindError) || f.memberOfUnion(&call.Arguments[i], want) {
				continue
			}
			return diagnostic.New(diagnostic.Internal, "facts.arg-type", "间接调用 %q 的第 %d 个实参是 %s，形参是 %s", callee.Name, i+1, got, want.Kind)
		}
	}
	if fn.Result == nil {
		return diagnostic.New(diagnostic.Internal, "facts.result-type", "间接调用 %q 的函数类型没有返回类型", callee.Name)
	}
	if f.ContainsTypeParameter(fn.Result) {
		return nil
	}
	fnResKind := f.ResolveType(fn.Result).Kind
	if fnResKind != KindUnknown && fnResKind != KindAny && f.ResolveType(&call.Result).Kind != fnResKind {
		return diagnostic.New(diagnostic.Internal, "facts.result-type", "间接调用 %q 的返回类型摘要与函数类型不一致", callee.Name)
	}
	return nil
}

// memberOfUnion 报告 got 是否是联合类型 want 的某个成员类型，或者 got 本身也是
// 联合且其所有成员种类都包含在 want 中（子联合→超联合传参）。
func (f *Facts) memberOfUnion(got *Type, want *Type) bool {
	if got == nil || want == nil || want.Kind != KindUnion || len(want.Members) < 2 {
		return false
	}
	g := f.ResolveType(got)
	if g.Kind == KindUnion {
		for i := range g.Members {
			if !f.memberOfUnion(&g.Members[i], want) {
				return false
			}
		}
		return true
	}
	for i := range want.Members {
		mKind := f.ResolveType(&want.Members[i]).Kind
		if mKind == g.Kind || (g.Kind == KindObject && mKind == KindError) {
			return true
		}
	}
	return false
}

// validateNode 检查语法骨架的形状：种类非空、位置合法、引用的声明存在，
// 并且深度与节点数在预算内。
func (f *Facts) validateNode(n *Node, depth int, nodes *int, typeTableIDs map[int]bool, byID map[int]*Declaration) error {
	if depth > maxBodyDepth {
		return diagnostic.New(diagnostic.Internal, "facts.body-too-deep", "语法骨架超过 %d 层", maxBodyDepth)
	}
	*nodes++
	if *nodes > maxBodyNodes {
		return diagnostic.New(diagnostic.Internal, "facts.body-too-large", "语法骨架超过 %d 个节点", maxBodyNodes)
	}
	if n.Kind == "" {
		return diagnostic.New(diagnostic.Internal, "facts.bad-node", "语法骨架的节点缺少种类")
	}
	if n.Start < 0 || n.Length <= 0 {
		return diagnostic.New(diagnostic.Internal, "facts.bad-position", "%s 的位置 %d+%d 不合法", n.Kind, n.Start, n.Length)
	}
	if n.Type != nil {
		nodes := 0
		if err := f.validateType(n.Type, n.Kind, 0, &nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if n.TargetType != nil {
		nodes := 0
		if err := f.validateType(n.TargetType, n.Kind+".targetType", 0, &nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if n.Target != 0 {
		if _, ok := byID[n.Target]; !ok {
			return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "%s 指向不存在的声明 ID %d", n.Kind, n.Target)
		}
	}
	if n.Decl != 0 {
		decl, ok := byID[n.Decl]
		if !ok {
			return diagnostic.New(diagnostic.Internal, "facts.unknown-target", "%s 引用了不存在的声明 ID %d", n.Kind, n.Decl)
		}
		if decl.Kind != DeclConst && decl.Kind != DeclLocal && decl.Kind != DeclLet &&
			decl.Kind != DeclModuleLet && decl.Kind != DeclVar && decl.Kind != DeclClass && decl.Kind != DeclEnum {
			return diagnostic.New(diagnostic.Internal, "facts.bad-decl-ref", "%s 引用的声明 %q 不是常量、局部值、类或枚举", n.Kind, decl.Name)
		}
	}
	if n.Bits != "" {
		if len(n.Bits) != 18 || !strings.HasPrefix(n.Bits, "0x") {
			return diagnostic.New(diagnostic.Internal, "facts.bad-bits", "%s 的位模式 %q 不是 0x 加 16 位十六进制", n.Kind, n.Bits)
		}
		for _, r := range n.Bits[2:] {
			if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
				return diagnostic.New(diagnostic.Internal, "facts.bad-bits", "%s 的位模式 %q 含非法字符", n.Kind, n.Bits)
			}
		}
	}
	for i := range n.Children {
		if err := f.validateNode(&n.Children[i], depth+1, nodes, typeTableIDs, byID); err != nil {
			return err
		}
	}
	return nil
}

// requireType 要求 want 存在，且 forbid 不存在。函数有返回类型、没有自身类型；
// 参数与 const 相反。
func (f *Facts) requireType(what string, want, forbid *Type, typeTableIDs map[int]bool) error {
	if want == nil {
		return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 缺少类型摘要", what)
	}
	nodes := 0
	if err := f.validateType(want, what, 0, &nodes, typeTableIDs); err != nil {
		return err
	}
	if forbid != nil {
		return diagnostic.New(diagnostic.Internal, "facts.bad-decl", "%s 不应带多余的类型摘要", what)
	}
	return nil
}

// String 返回声明种类的可读名，用于错误消息。
func (k DeclKind) String() string {
	switch k {
	case DeclFunction:
		return "函数"
	case DeclParameter:
		return "参数"
	case DeclConst:
		return "常量"
	case DeclLocal:
		return "局部常量"
	case DeclLet:
		return "局部变量"
	case DeclModuleLet:
		return "模块级变量"
	case DeclVar:
		return "var 变量"
	case DeclStdlib:
		return "标准库"
	case DeclClass:
		return "类"
	case DeclConstructor:
		return "构造器"
	case DeclMethod:
		return "方法"
	case DeclField:
		return "实例字段"
	case DeclStaticField:
		return "静态字段"
	case DeclStaticBlock:
		return "静态代码块"
	case DeclEnum:
		return "枚举"
	}
	return string(k)
}
