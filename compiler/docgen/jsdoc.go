package docgen

import (
	"bytes"
	"strings"
	"unicode"
)

// Comment 保存一条解析后的 JSDoc 注释结构。
type Comment struct {
	Summary     string
	Description string
	Params      map[string]string
	Returns     string
	Examples    []string
	Deprecated  string
	IsModule    bool
}

type commentSpan struct {
	Start   int
	End     int
	IsJSDoc bool
}

type fieldMeta struct {
	Readonly bool
	Summary  string
}

// scanComments 单趟正向扫描 TypeScript 源码中的全部注释，准确跳过字符串、模板字面量与行注释，
// 避免字面量内部的 `/*`、`/**` 或 `*/` 被误判为 JSDoc。
func scanComments(src []byte) []commentSpan {
	var out []commentSpan
	n := len(src)
	i := 0
	// 记录模板插值 `${ ... }` 的括号嵌套深度，确保插值体内的注释与字面量仍被正确识别。
	var tmplBraceStack []int

	for i < n {
		c := src[i]
		if c == '\'' || c == '"' {
			i = skipQuoted(src, i, c)
			continue
		}
		if c == '`' {
			i = skipTemplateSegment(src, i+1, &tmplBraceStack)
			continue
		}
		if len(tmplBraceStack) > 0 {
			if c == '{' {
				tmplBraceStack[len(tmplBraceStack)-1]++
			} else if c == '}' {
				top := len(tmplBraceStack) - 1
				if tmplBraceStack[top] == 0 {
					tmplBraceStack = tmplBraceStack[:top]
					i = skipTemplateSegment(src, i+1, &tmplBraceStack)
					continue
				}
				tmplBraceStack[top]--
			}
		}
		if c == '/' && i+1 < n {
			next := src[i+1]
			if next == '/' {
				end := i + 2
				for end < n && src[end] != '\n' {
					end++
				}
				out = append(out, commentSpan{Start: i, End: end, IsJSDoc: false})
				i = end
				continue
			}
			if next == '*' {
				end := i + 2
				closed := false
				for end+1 < n {
					if src[end] == '*' && src[end+1] == '/' {
						end += 2
						closed = true
						break
					}
					end++
				}
				if !closed {
					end = n
				}
				rawLen := end - i
				isJSDoc := closed && rawLen >= 5 && src[i+2] == '*' && src[i+3] != '/' && src[i+3] != '*'
				out = append(out, commentSpan{Start: i, End: end, IsJSDoc: isJSDoc})
				i = end
				continue
			}
		}
		i++
	}
	return out
}

func skipQuoted(src []byte, start int, quote byte) int {
	n := len(src)
	i := start + 1
	for i < n {
		c := src[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == quote || c == '\n' {
			return i + 1
		}
		i++
	}
	return n
}

func skipTemplateSegment(src []byte, i int, stack *[]int) int {
	n := len(src)
	for i < n {
		c := src[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '`' {
			return i + 1
		}
		if c == '$' && i+1 < n && src[i+1] == '{' {
			*stack = append(*stack, 0)
			return i + 2
		}
		i++
	}
	return n
}

// ParseJSDoc 解析单个 `/** ... */` 注释文本，提取摘要、正文段落、@param、@returns、
// @example、@deprecated 与 @module / @packageDocumentation。
func ParseJSDoc(raw string) Comment {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "/**") || !strings.HasSuffix(trimmed, "*/") || len(trimmed) < 5 {
		return Comment{}
	}
	inner := trimmed[3 : len(trimmed)-2]
	rawLines := strings.Split(inner, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		cleaned := strings.TrimLeft(l, " \t\r")
		if strings.HasPrefix(cleaned, "*") {
			cleaned = cleaned[1:]
			if strings.HasPrefix(cleaned, " ") || strings.HasPrefix(cleaned, "\t") {
				cleaned = cleaned[1:]
			}
		}
		cleaned = strings.TrimRight(cleaned, " \t\r")
		lines = append(lines, cleaned)
	}

	c := Comment{Params: make(map[string]string)}
	var bodyLines []string
	var curTag string
	var tagLines []string

	flushTag := func() {
		switch curTag {
		case "module":
			c.IsModule = true
			if !hasNonEmptyLines(bodyLines) && len(tagLines) > 0 {
				bodyLines = append(bodyLines, tagLines...)
			}
		case "param":
			if name, desc := parseParamTag(tagLines); name != "" {
				c.Params[name] = desc
			}
		case "returns", "return":
			c.Returns = parseReturnTag(tagLines)
		case "example":
			if ex := formatExampleLines(tagLines); ex != "" {
				c.Examples = append(c.Examples, ex)
			}
		case "deprecated":
			text := joinProseLines(tagLines)
			if text == "" {
				text = "已废弃"
			}
			c.Deprecated = text
		}
		curTag = ""
		tagLines = nil
	}

	for _, line := range lines {
		left := strings.TrimSpace(line)
		if strings.HasPrefix(left, "@") {
			flushTag()
			tagName, rest := splitTagHeader(left)
			switch tagName {
			case "packageDocumentation":
				c.IsModule = true
			case "module":
				c.IsModule = true
				curTag = "module"
				if rest != "" {
					tagLines = []string{rest}
				}
			case "param", "returns", "return", "deprecated":
				curTag = tagName
				if rest != "" {
					tagLines = []string{rest}
				}
			case "example":
				curTag = "example"
				if rest != "" {
					tagLines = []string{rest}
				}
			default:
				curTag = tagName
				tagLines = nil
			}
			continue
		}
		if curTag == "" {
			bodyLines = append(bodyLines, line)
		} else {
			tagLines = append(tagLines, line)
		}
	}
	flushTag()

	paras := splitParagraphs(bodyLines)
	if len(paras) > 0 {
		c.Summary = paras[0]
	}
	if len(paras) > 1 {
		c.Description = strings.Join(paras[1:], "\n\n")
	}
	if len(c.Params) == 0 {
		c.Params = nil
	}
	return c
}

func splitTagHeader(line string) (tag, rest string) {
	line = strings.TrimPrefix(line, "@")
	idx := strings.IndexAny(line, " \t")
	if idx < 0 {
		return line, ""
	}
	return line[:idx], strings.TrimSpace(line[idx+1:])
}

func parseParamTag(lines []string) (name, desc string) {
	joined := joinProseLines(lines)
	if joined == "" {
		return "", ""
	}
	rest := joined
	if strings.HasPrefix(rest, "{") {
		if end := matchBalancedBraces(rest); end > 0 {
			rest = strings.TrimSpace(rest[end:])
		}
	}
	if rest == "" {
		return "", ""
	}
	idx := strings.IndexAny(rest, " \t")
	if idx < 0 {
		rawName := rest
		rawName = strings.TrimPrefix(rawName, "[")
		rawName = strings.TrimSuffix(rawName, "]")
		return rawName, ""
	}
	rawName := rest[:idx]
	rawName = strings.TrimPrefix(rawName, "[")
	rawName = strings.TrimSuffix(rawName, "]")
	if eq := strings.IndexByte(rawName, '='); eq >= 0 {
		rawName = rawName[:eq]
	}
	desc = strings.TrimSpace(rest[idx+1:])
	desc = trimTagConnector(desc)
	return rawName, desc
}

func parseReturnTag(lines []string) string {
	joined := joinProseLines(lines)
	if joined == "" {
		return ""
	}
	rest := joined
	if strings.HasPrefix(rest, "{") {
		if end := matchBalancedBraces(rest); end > 0 {
			rest = strings.TrimSpace(rest[end:])
		}
	}
	return trimTagConnector(rest)
}

func trimTagConnector(s string) string {
	for _, prefix := range []string{"- ", "— ", ": "} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(s, prefix))
		}
	}
	if s == "-" || s == "—" || s == ":" {
		return ""
	}
	return strings.TrimSpace(s)
}

func matchBalancedBraces(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func splitParagraphs(lines []string) []string {
	var paras []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			if p := joinProseLines(cur); p != "" {
				paras = append(paras, p)
			}
			cur = nil
		}
	}
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			flush()
			continue
		}
		cur = append(cur, l)
	}
	flush()
	return paras
}

func joinProseLines(lines []string) string {
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

func hasNonEmptyLines(lines []string) bool {
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}

func formatExampleLines(lines []string) string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if start >= end {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

// ExtractModuleJSDoc 从文件开头提取合法的模块级 JSDoc：
// 1. 显式带 @module 或 @packageDocumentation 标签；
// 2. 或后面紧跟 `import` 声明或另一段 JSDoc 注释；
// 若文件首段 JSDoc 直接位于未导出私有声明之前且未标记 @module，则不提升为模块文档，防止私有注释泄漏。
func ExtractModuleJSDoc(src []byte, comments []commentSpan) (Comment, commentSpan, bool) {
	firstPos := skipASCIIWhitespace(src, 0)
	var firstSpan *commentSpan
	for i := range comments {
		if comments[i].Start == firstPos {
			firstSpan = &comments[i]
			break
		}
		if comments[i].Start > firstPos {
			break
		}
	}
	if firstSpan == nil || !firstSpan.IsJSDoc {
		return Comment{}, commentSpan{}, false
	}
	parsed := ParseJSDoc(string(src[firstSpan.Start:firstSpan.End]))
	if parsed.IsModule {
		return parsed, *firstSpan, true
	}
	after := skipASCIIWhitespace(src, firstSpan.End)
	for i := range comments {
		if comments[i].Start == after && comments[i].IsJSDoc {
			return parsed, *firstSpan, true
		}
		if comments[i].Start > after {
			break
		}
	}
	if startsWithImportKeyword(src[after:]) {
		return parsed, *firstSpan, true
	}
	return Comment{}, commentSpan{}, false
}

func startsWithImportKeyword(rest []byte) bool {
	if !bytes.HasPrefix(rest, []byte("import")) {
		return false
	}
	if len(rest) == len("import") {
		return true
	}
	next := rest[len("import")]
	return next == ' ' || next == '\t' || next == '\r' || next == '\n' ||
		next == '{' || next == '*' || next == '"' || next == '\''
}

func skipASCIIWhitespace(src []byte, pos int) int {
	for pos < len(src) {
		switch src[pos] {
		case ' ', '\t', '\r', '\n':
			pos++
		default:
			return pos
		}
	}
	return pos
}

// ExtractLeadingJSDoc 提取紧贴声明前方的 JSDoc 注释，并跳过已被用作模块文档的 span。
// 对 const / let / var 变量声明，前端事实的 decl.Start 指向变量标识符而非 `export`，
// 因此回溯前导关键字后再定位语句起点前的 JSDoc。
func ExtractLeadingJSDoc(src []byte, comments []commentSpan, declStart int, isVarDecl bool, skip commentSpan) (Comment, bool) {
	if declStart < 0 || declStart > len(src) {
		return Comment{}, false
	}
	if c, ok := findPrecedingJSDoc(src, comments, declStart, skip); ok {
		return c, true
	}
	if !isVarDecl {
		return Comment{}, false
	}

	pos := declStart
	for pos > 0 {
		wsStart := pos
		for wsStart > 0 && isASCIIWhitespace(src[wsStart-1]) {
			wsStart--
		}
		if wsStart == 0 {
			break
		}
		wordEnd := wsStart
		wordStart := wordEnd
		for wordStart > 0 && isASCIIIdentChar(src[wordStart-1]) {
			wordStart--
		}
		if wordStart == wordEnd {
			break
		}
		word := string(src[wordStart:wordEnd])
		switch word {
		case "const", "let", "var", "export", "declare":
			pos = wordStart
			if c, ok := findPrecedingJSDoc(src, comments, pos, skip); ok {
				return c, true
			}
		default:
			return Comment{}, false
		}
	}
	return Comment{}, false
}

func findPrecedingJSDoc(src []byte, comments []commentSpan, pos int, skip commentSpan) (Comment, bool) {
	var cand *commentSpan
	for i := range comments {
		if comments[i].End <= pos {
			cand = &comments[i]
		} else {
			break
		}
	}
	if cand == nil || !cand.IsJSDoc {
		return Comment{}, false
	}
	if skip.End > skip.Start && cand.Start == skip.Start && cand.End == skip.End {
		return Comment{}, false
	}
	if !isAllASCIIWhitespace(src[cand.End:pos]) {
		return Comment{}, false
	}
	return ParseJSDoc(string(src[cand.Start:cand.End])), true
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func isAllASCIIWhitespace(data []byte) bool {
	for _, b := range data {
		if !isASCIIWhitespace(b) {
			return false
		}
	}
	return true
}

func isASCIIIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

// ExtractInterfaceFieldMeta 提取接口源码块 `{ ... }` 内各属性的 readonly 标志与行前 JSDoc 摘要。
func ExtractInterfaceFieldMeta(raw []byte) map[string]fieldMeta {
	openIdx := bytes.IndexByte(raw, '{')
	closeIdx := bytes.LastIndexByte(raw, '}')
	if openIdx < 0 || closeIdx <= openIdx {
		return nil
	}
	body := raw[openIdx+1 : closeIdx]
	comments := scanComments(body)
	meta := make(map[string]fieldMeta)

	// 仅在花括号深度 0 位置解析成员行，避免嵌套对象类型属性干扰。
	depth := 0
	lineStart := 0
	for i := 0; i <= len(body); i++ {
		atEnd := i == len(body)
		if !atEnd {
			switch body[i] {
			case '{':
				depth++
			case '}':
				if depth > 0 {
					depth--
				}
			}
			if body[i] != '\n' {
				continue
			}
		}
		if depth == 0 {
			lineBytes := body[lineStart:i]
			// 若整行本身在注释内部则跳过。
			if !insideComment(comments, lineStart) {
				if name, readonly, ok := parseInterfaceMemberLine(string(lineBytes)); ok {
					entry := meta[name]
					entry.Readonly = readonly
					if entry.Summary == "" {
						// 向前查找紧贴成员行或成员行首之前的 JSDoc。
						tokenOffset := lineStart + skipASCIIWhitespace(lineBytes, 0)
						if c, has := findPrecedingJSDoc(body, comments, tokenOffset, commentSpan{}); has {
							entry.Summary = c.Summary
						}
					}
					meta[name] = entry
				}
			}
		}
		lineStart = i + 1
	}
	return meta
}

func insideComment(comments []commentSpan, pos int) bool {
	for _, c := range comments {
		if pos >= c.Start && pos < c.End {
			return true
		}
	}
	return false
}

func parseInterfaceMemberLine(line string) (name string, readonly bool, ok bool) {
	// 去除行尾 // 注释。
	if idx := strings.Index(line, "//"); idx >= 0 {
		line = line[:idx]
	}
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "/*") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "[") {
		return "", false, false
	}
	if strings.HasPrefix(s, "readonly") && len(s) > len("readonly") && unicode.IsSpace(rune(s[len("readonly")])) {
		readonly = true
		s = strings.TrimSpace(s[len("readonly"):])
	}
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return "", false, false
	}
	rawName := strings.TrimSpace(s[:colon])
	rawName = strings.TrimSuffix(rawName, "?")
	rawName = strings.TrimSpace(rawName)
	if rawName == "" {
		return "", false, false
	}
	for i := 0; i < len(rawName); i++ {
		if !isASCIIIdentChar(rawName[i]) {
			return "", false, false
		}
	}
	return rawName, readonly, true
}
