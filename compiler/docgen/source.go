package docgen

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

// ExtractSourceModule 从经过前端检查的源码快照和事实中提取仅包含公开导出的模块文档。
// 未导出的私有函数、变量、接口与类型别名绝不会出现在输出符号列表中。
func ExtractSourceModule(moduleName string, snap *source.Snapshot, facts *frontend.Facts) (Module, error) {
	src := snap.Bytes()
	comments := scanComments(src)
	modComment, modSpan, _ := ExtractModuleJSDoc(src, comments)

	aliasesByName := make(map[string]frontend.Alias, len(facts.Aliases))
	for _, a := range facts.Aliases {
		aliasesByName[a.Name] = a
	}

	symbols := make([]Symbol, 0, len(facts.Exports))
	for _, exp := range facts.Exports {
		loc := locate(snap, moduleName, exp.Start)
		if exp.TypeOnly {
			alias, ok := aliasesByName[exp.Name]
			if !ok {
				continue
			}
			loc = locate(snap, moduleName, alias.Start)
			rawDecl := sliceBytes(src, exp.Start, exp.Length)
			jsdoc, _ := ExtractLeadingJSDoc(src, comments, exp.Start, false, modSpan)

			if alias.Kind == frontend.KindInterface {
				header := rawDecl
				if brace := strings.IndexByte(rawDecl, '{'); brace >= 0 {
					header = rawDecl[:brace]
				}
				typeParams := extractHeaderTypeParams(header)
				fieldMeta := ExtractInterfaceFieldMeta([]byte(rawDecl))
				var fields []FieldDoc
				if resolved := facts.ResolveType(alias.Type); resolved != nil {
					for _, prop := range resolved.Properties {
						meta := fieldMeta[prop.Name]
						fields = append(fields, FieldDoc{
							Name:        prop.Name,
							Type:        formatType(&prop.Type),
							Readonly:    meta.Readonly,
							Optional:    prop.Optional,
							Description: meta.Summary,
						})
					}
				}
				sym := Symbol{
					Name:        exp.Name,
					Kind:        KindInterface,
					Signature:   buildInterfaceSignature(exp.Name, typeParams, fields),
					Summary:     jsdoc.Summary,
					Description: jsdoc.Description,
					TypeParams:  typeParams,
					Fields:      fields,
					Examples:    jsdoc.Examples,
					Deprecated:  jsdoc.Deprecated,
					TypeOnly:    true,
					Location:    loc,
				}
				symbols = append(symbols, sym)
				continue
			}

			header := rawDecl
			if eq := strings.IndexByte(rawDecl, '='); eq >= 0 {
				header = rawDecl[:eq]
			}
			typeParams := extractHeaderTypeParams(header)
			valType := formatType(alias.Type)
			if alias.Type == nil || containsOtherType(alias.Type) {
				if eq := strings.IndexByte(rawDecl, '='); eq >= 0 {
					rhs := strings.TrimSpace(rawDecl[eq+1:])
					rhs = strings.TrimSpace(strings.TrimSuffix(rhs, ";"))
					if rhs != "" {
						valType = rhs
					}
				}
			}
			sig := fmt.Sprintf("export type %s%s = %s", exp.Name, formatTypeParams(typeParams), valType)
			symbols = append(symbols, Symbol{
				Name:        exp.Name,
				Kind:        KindTypeAlias,
				Signature:   sig,
				Summary:     jsdoc.Summary,
				Description: jsdoc.Description,
				TypeParams:  typeParams,
				ValueType:   valType,
				Examples:    jsdoc.Examples,
				Deprecated:  jsdoc.Deprecated,
				TypeOnly:    true,
				Location:    loc,
			})
			continue
		}

		decl, ok := facts.Declaration(exp.ID)
		if !ok {
			continue
		}
		loc = locate(snap, moduleName, decl.Start)
		switch decl.Kind {
		case frontend.DeclFunction:
			jsdoc, _ := ExtractLeadingJSDoc(src, comments, decl.Start, false, modSpan)
			rawDecl := sliceBytes(src, decl.Start, decl.Length)
			header := rawDecl
			if paren := strings.IndexByte(rawDecl, '('); paren >= 0 {
				header = rawDecl[:paren]
			}
			typeParams := extractHeaderTypeParams(header)
			if len(typeParams) == 0 {
				typeParams = facts.TypeParametersOf(decl)
			}
			params := make([]ParamDoc, 0, len(decl.Parameters))
			paramSigs := make([]string, 0, len(decl.Parameters))
			for _, pid := range decl.Parameters {
				pDecl, pOk := facts.Declaration(pid)
				if !pOk {
					continue
				}
				pType := formatType(pDecl.Type)
				optMark := ""
				if pDecl.Optional {
					optMark = "?"
				}
				prefix := ""
				if pDecl.Rest {
					prefix = "..."
				}
				paramSigs = append(paramSigs, fmt.Sprintf("%s%s%s: %s", prefix, pDecl.Name, optMark, pType))
				params = append(params, ParamDoc{
					Name:        pDecl.Name,
					Type:        pType,
					Optional:    pDecl.Optional,
					Description: jsdoc.Params[pDecl.Name],
				})
			}
			retType := formatType(decl.Result)
			asyncKw := ""
			if decl.Async {
				asyncKw = "async "
			}
			var sig string
			if exp.Name == "default" {
				fnLabel := ""
				if decl.Name != "" && decl.Name != "default" && !strings.HasPrefix(decl.Name, "$") {
					fnLabel = " " + decl.Name
				}
				sig = fmt.Sprintf("export default %sfunction%s%s(%s): %s",
					asyncKw, fnLabel, formatTypeParams(typeParams), strings.Join(paramSigs, ", "), retType)
			} else {
				sig = fmt.Sprintf("export %sfunction %s%s(%s): %s",
					asyncKw, exp.Name, formatTypeParams(typeParams), strings.Join(paramSigs, ", "), retType)
			}
			symbols = append(symbols, Symbol{
				Name:        exp.Name,
				Kind:        KindFunction,
				Signature:   sig,
				Summary:     jsdoc.Summary,
				Description: jsdoc.Description,
				TypeParams:  typeParams,
				Params:      params,
				Returns:     retType,
				ReturnDoc:   jsdoc.Returns,
				Examples:    jsdoc.Examples,
				Deprecated:  jsdoc.Deprecated,
				Location:    loc,
			})

		case frontend.DeclClass:
			jsdoc, _ := ExtractLeadingJSDoc(src, comments, decl.Start, false, modSpan)
			sig, fields := buildClassDoc(facts, exp.Name, decl)
			symbols = append(symbols, Symbol{
				Name:        exp.Name,
				Kind:        KindClass,
				Signature:   sig,
				Summary:     jsdoc.Summary,
				Description: jsdoc.Description,
				Fields:      fields,
				Examples:    jsdoc.Examples,
				Deprecated:  jsdoc.Deprecated,
				Location:    loc,
			})

		case frontend.DeclEnum:
			jsdoc, _ := ExtractLeadingJSDoc(src, comments, decl.Start, false, modSpan)
			sig, fields := buildEnumDoc(exp.Name, decl)
			symbols = append(symbols, Symbol{
				Name:        exp.Name,
				Kind:        KindEnum,
				Signature:   sig,
				Summary:     jsdoc.Summary,
				Description: jsdoc.Description,
				Fields:      fields,
				Examples:    jsdoc.Examples,
				Deprecated:  jsdoc.Deprecated,
				Location:    loc,
			})

		case frontend.DeclConst, frontend.DeclModuleLet, frontend.DeclVar:
			jsdoc, _ := ExtractLeadingJSDoc(src, comments, decl.Start, true, modSpan)
			kind := KindVariable
			kw := "let"
			if decl.Kind == frontend.DeclConst {
				kind = KindConstant
				kw = "const"
			}
			valType := formatType(decl.Type)
			sig := fmt.Sprintf("export %s %s: %s", kw, exp.Name, valType)
			if exp.Name == "default" {
				sig = fmt.Sprintf("export default %s", valType)
			}
			symbols = append(symbols, Symbol{
				Name:        exp.Name,
				Kind:        kind,
				Signature:   sig,
				Summary:     jsdoc.Summary,
				Description: jsdoc.Description,
				ValueType:   valType,
				Examples:    jsdoc.Examples,
				Deprecated:  jsdoc.Deprecated,
				Location:    loc,
			})
		}
	}

	return Module{
		Name:        moduleName,
		Kind:        "source",
		Summary:     modComment.Summary,
		Description: modComment.Description,
		Symbols:     symbols,
	}, nil
}

func buildClassDoc(facts *frontend.Facts, exportName string, decl *frontend.Declaration) (string, []FieldDoc) {
	className := exportName
	if exportName == "default" {
		if decl.Name != "" && decl.Name != "default" && !strings.HasPrefix(decl.Name, "$") {
			className = decl.Name
		} else if decl.Type != nil && decl.Type.Name != "" && decl.Type.Name != "default" {
			className = decl.Type.Name
		} else {
			className = ""
		}
	}
	var head strings.Builder
	head.WriteString("export ")
	if exportName == "default" {
		head.WriteString("default ")
	}
	if decl.Abstract {
		head.WriteString("abstract ")
	}
	head.WriteString("class")
	if className != "" {
		head.WriteByte(' ')
		head.WriteString(className)
	}
	if decl.BaseName != "" {
		head.WriteString(" extends ")
		head.WriteString(decl.BaseName)
	}

	var members []string
	var fields []FieldDoc
	for i := range facts.Declarations {
		m := &facts.Declarations[i]
		if m.Owner != decl.ID {
			continue
		}
		switch m.Kind {
		case frontend.DeclField, frontend.DeclStaticField:
			fType := formatType(m.Type)
			prefix := ""
			if m.Static || m.Kind == frontend.DeclStaticField {
				prefix += "static "
			}
			if !m.Mutable {
				prefix += "readonly "
			}
			members = append(members, fmt.Sprintf("  %s%s: %s;", prefix, m.Name, fType))
			desc := ""
			if m.Static || m.Kind == frontend.DeclStaticField {
				desc = "static"
			}
			fields = append(fields, FieldDoc{
				Name:        m.Name,
				Type:        fType,
				Readonly:    !m.Mutable,
				Description: desc,
			})
		case frontend.DeclConstructor:
			members = append(members, fmt.Sprintf("  constructor(%s);", formatDeclParams(facts, m.Parameters)))
		case frontend.DeclMethod:
			prefix := ""
			if m.Static {
				prefix += "static "
			}
			if m.Abstract {
				prefix += "abstract "
			}
			if m.Async {
				prefix += "async "
			}
			retType := formatType(m.Result)
			members = append(members, fmt.Sprintf("  %s%s(%s): %s;", prefix, m.Name, formatDeclParams(facts, m.Parameters), retType))
		}
	}
	if len(members) == 0 {
		return head.String() + " {}", fields
	}
	var sb strings.Builder
	sb.WriteString(head.String())
	sb.WriteString(" {\n")
	for _, line := range members {
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	sb.WriteByte('}')
	return sb.String(), fields
}

func formatDeclParams(facts *frontend.Facts, paramIDs []int) string {
	parts := make([]string, 0, len(paramIDs))
	for _, pid := range paramIDs {
		p, ok := facts.Declaration(pid)
		if !ok {
			continue
		}
		prefix := ""
		if p.Rest {
			prefix = "..."
		}
		opt := ""
		if p.Optional {
			opt = "?"
		}
		parts = append(parts, fmt.Sprintf("%s%s%s: %s", prefix, p.Name, opt, formatType(p.Type)))
	}
	return strings.Join(parts, ", ")
}

func buildEnumDoc(exportName string, decl *frontend.Declaration) (string, []FieldDoc) {
	head := fmt.Sprintf("export enum %s", exportName)
	if len(decl.EnumMembers) == 0 {
		return head + " {}", nil
	}
	var sb strings.Builder
	sb.WriteString(head)
	sb.WriteString(" {\n")
	fields := make([]FieldDoc, 0, len(decl.EnumMembers))
	for _, m := range decl.EnumMembers {
		valText := formatEnumMemberValue(m)
		sb.WriteString(fmt.Sprintf("  %s = %s,\n", m.Name, valText))
		fields = append(fields, FieldDoc{
			Name:        m.Name,
			Type:        string(m.Kind),
			Readonly:    true,
			Description: "= " + valText,
		})
	}
	sb.WriteByte('}')
	return sb.String(), fields
}

func formatEnumMemberValue(m frontend.EnumMember) string {
	if m.Kind == frontend.KindString {
		return strconv.Quote(m.StringValue)
	}
	bits, err := strconv.ParseUint(strings.TrimPrefix(m.Bits, "0x"), 16, 64)
	if err != nil {
		return "0"
	}
	v := math.Float64frombits(bits)
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func locate(snap *source.Snapshot, moduleName string, start int) *SourceLocation {
	if snap == nil || start < 0 || start > snap.Size() {
		return nil
	}
	pos, err := snap.Position(start)
	if err != nil {
		return nil
	}
	return &SourceLocation{
		File:   moduleName,
		Line:   pos.Line,
		Column: pos.Column,
	}
}

func sliceBytes(src []byte, start, length int) string {
	if start < 0 || length <= 0 || start >= len(src) {
		return ""
	}
	end := start + length
	if end > len(src) {
		end = len(src)
	}
	return string(src[start:end])
}

func buildInterfaceSignature(name string, typeParams []string, fields []FieldDoc) string {
	head := fmt.Sprintf("export interface %s%s", name, formatTypeParams(typeParams))
	if len(fields) == 0 {
		return head + " {}"
	}
	var sb strings.Builder
	sb.WriteString(head)
	sb.WriteString(" {\n")
	for _, f := range fields {
		sb.WriteString("  ")
		if f.Readonly {
			sb.WriteString("readonly ")
		}
		sb.WriteString(f.Name)
		if f.Optional {
			sb.WriteString("?")
		}
		sb.WriteString(": ")
		sb.WriteString(f.Type)
		sb.WriteString(";\n")
	}
	sb.WriteByte('}')
	return sb.String()
}

func formatTypeParams(params []string) string {
	if len(params) == 0 {
		return ""
	}
	return "<" + strings.Join(params, ", ") + ">"
}

// extractHeaderTypeParams 从 `function foo<T, U>`、`interface Box<T>` 等头部文本中提取顶层类型参数列表。
func extractHeaderTypeParams(header string) []string {
	open := strings.IndexByte(header, '<')
	if open < 0 {
		return nil
	}
	depth := 0
	closeIdx := -1
	for i := open; i < len(header); i++ {
		switch header[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				closeIdx = i
			}
		}
		if closeIdx >= 0 {
			break
		}
	}
	if closeIdx <= open+1 {
		return nil
	}
	rawList := splitTopLevel(header[open+1:closeIdx], ',')
	out := make([]string, 0, len(rawList))
	for _, item := range rawList {
		t := strings.TrimSpace(item)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// formatType 将 frontend.Type 完整格式化为人类可读 TypeScript 类型字符串。
// 与 frontend.Type.String() 不同，它保留具名泛型的类型实参并展开匿名对象字面量属性。
func formatType(t *frontend.Type) string {
	return formatTypeDepth(t, 0)
}

func formatTypeDepth(t *frontend.Type, depth int) string {
	if t == nil {
		return "unknown"
	}
	if depth > 8 {
		if t.Name != "" {
			return t.Name
		}
		return string(t.Kind)
	}
	switch t.Kind {
	case frontend.KindRef:
		if t.Name != "" {
			return t.Name
		}
		return fmt.Sprintf("#%d", t.Ref)
	case frontend.KindNamed:
		if len(t.TypeArgs) == 0 {
			if t.Name == "" {
				return "named"
			}
			return t.Name
		}
		args := make([]string, len(t.TypeArgs))
		for i := range t.TypeArgs {
			args[i] = formatTypeDepth(&t.TypeArgs[i], depth+1)
		}
		return t.Name + "<" + strings.Join(args, ", ") + ">"
	case frontend.KindArray:
		if t.Element == nil {
			return "unknown[]"
		}
		inner := formatTypeDepth(t.Element, depth+1)
		if t.Element.Kind == frontend.KindUnion || t.Element.Kind == frontend.KindIntersection || t.Element.Kind == frontend.KindFunction {
			return "(" + inner + ")[]"
		}
		return inner + "[]"
	case frontend.KindList:
		if t.Element == nil {
			return "List<unknown>"
		}
		return "List<" + formatTypeDepth(t.Element, depth+1) + ">"
	case frontend.KindMap:
		if t.Key == nil || t.Element == nil {
			return "Map<unknown, unknown>"
		}
		return "Map<" + formatTypeDepth(t.Key, depth+1) + ", " + formatTypeDepth(t.Element, depth+1) + ">"
	case frontend.KindSet:
		if t.Element == nil {
			return "Set<unknown>"
		}
		return "Set<" + formatTypeDepth(t.Element, depth+1) + ">"
	case frontend.KindStringBuilder:
		return "StringBuilder"
	case frontend.KindBytes:
		return "Bytes"
	case frontend.KindError:
		return "Error"
	case frontend.KindPromise:
		if t.Element == nil {
			return "Promise<unknown>"
		}
		return "Promise<" + formatTypeDepth(t.Element, depth+1) + ">"
	case frontend.KindTuple:
		parts := make([]string, len(t.Elements))
		for i := range t.Elements {
			parts[i] = formatTypeDepth(&t.Elements[i], depth+1)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case frontend.KindUnion:
		parts := make([]string, len(t.Members))
		for i := range t.Members {
			parts[i] = formatTypeDepth(&t.Members[i], depth+1)
		}
		return strings.Join(parts, " | ")
	case frontend.KindIntersection:
		parts := make([]string, len(t.Members))
		for i := range t.Members {
			parts[i] = formatTypeDepth(&t.Members[i], depth+1)
		}
		return strings.Join(parts, " & ")
	case frontend.KindFunction:
		params := make([]string, len(t.Params))
		for i := range t.Params {
			f := &t.Params[i]
			pType := formatTypeDepth(&f.Type, depth+1)
			if f.Name != "" {
				opt := ""
				if f.Optional {
					opt = "?"
				}
				params[i] = f.Name + opt + ": " + pType
			} else {
				params[i] = pType
			}
		}
		return "(" + strings.Join(params, ", ") + ") => " + formatTypeDepth(t.Result, depth+1)
	case frontend.KindObject:
		if t.Name != "" {
			if len(t.TypeArgs) > 0 {
				args := make([]string, len(t.TypeArgs))
				for i := range t.TypeArgs {
					args[i] = formatTypeDepth(&t.TypeArgs[i], depth+1)
				}
				return t.Name + "<" + strings.Join(args, ", ") + ">"
			}
			return t.Name
		}
		if len(t.Properties) == 0 {
			return "{}"
		}
		props := make([]string, len(t.Properties))
		for i := range t.Properties {
			p := &t.Properties[i]
			opt := ""
			if p.Optional {
				opt = "?"
			}
			props[i] = p.Name + opt + ": " + formatTypeDepth(&p.Type, depth+1)
		}
		return "{ " + strings.Join(props, "; ") + " }"
	case frontend.KindTypeParameter:
		if t.Name != "" {
			return t.Name
		}
		return "T"
	default:
		return string(t.Kind)
	}
}

func containsOtherType(t *frontend.Type) bool {
	if t == nil {
		return true
	}
	if t.Kind == frontend.KindOther {
		return true
	}
	if t.Key != nil && containsOtherType(t.Key) {
		return true
	}
	if t.Element != nil && containsOtherType(t.Element) {
		return true
	}
	for i := range t.Elements {
		if containsOtherType(&t.Elements[i]) {
			return true
		}
	}
	for i := range t.Members {
		if containsOtherType(&t.Members[i]) {
			return true
		}
	}
	for i := range t.TypeArgs {
		if containsOtherType(&t.TypeArgs[i]) {
			return true
		}
	}
	for i := range t.Properties {
		if containsOtherType(&t.Properties[i].Type) {
			return true
		}
	}
	for i := range t.Params {
		if containsOtherType(&t.Params[i].Type) {
			return true
		}
	}
	if t.Result != nil && containsOtherType(t.Result) {
		return true
	}
	return false
}
