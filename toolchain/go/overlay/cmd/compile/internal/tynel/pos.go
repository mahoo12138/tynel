//go:build tynelgc

package tynel

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// posError 把编译期桥接错误与最精确的 Go src.XPos 绑定在一起，确保坏 NIR 在
// 带有合法源码位置时能够输出 file:line:column 定位信息。
type posError struct {
	pos irPos
	err error
}

func (e *posError) Error() string { return e.err.Error() }
func (e *posError) Unwrap() error { return e.err }

func errAt(pos irPos, err error) error {
	if err == nil {
		return nil
	}
	var existing *posError
	if errors.As(err, &existing) {
		return err
	}
	return &posError{pos: pos, err: err}
}

func errAtf(pos irPos, format string, args ...any) error {
	return &posError{pos: pos, err: fmt.Errorf(format, args...)}
}

// posMapper 把 NIR 里的源码位置映射为 Go 编译器使用的 src.XPos。
//
// 路径规范化只依赖当前 NIR 模块自身引用的文件名：模块内所有绝对路径剥离
// 公共目录前缀后才写入 src.PosBase，既避免把开发机绝对目录带进二进制行号表，
// 也保证 tynel build 与 tynel build-ir 对同一份 NIR 产出逐字节一致的产物。
type posMapper struct {
	table     *irPosTable
	absRoot   string
	commonDir []string
	hasCommon bool
	fileNames map[string]string
	bases     map[string]*irPosBase
	debugEnd  map[string]*nirPos
}

func newPosMapper(m *module) *posMapper {
	return newPosMapperWithTable(m, irActivePosTable())
}

func newPosMapperWithTable(m *module, table *irPosTable) *posMapper {
	pm := &posMapper{
		table:     table,
		fileNames: make(map[string]string),
		bases:     make(map[string]*irPosBase),
		debugEnd:  make(map[string]*nirPos),
	}
	if m == nil {
		return pm
	}

	var absFiles []absPathEntry
	seenAbs := make(map[string]bool)
	record := func(p *nirPos) {
		if !validNIRPos(p) {
			return
		}
		cleaned, root, isAbs := cleanPosPath(p.File)
		if !isAbs || cleaned == "" || seenAbs[cleaned] {
			return
		}
		seenAbs[cleaned] = true
		absFiles = append(absFiles, absPathEntry{cleaned: cleaned, root: root})
	}

	for _, f := range m.Functions {
		record(f.Pos)
		for _, p := range f.Params {
			record(p.Pos)
		}
		walkStmtsPos(f.Body, record)
	}
	if m.Debug != nil {
		for _, df := range m.Debug.Functions {
			for i := range df.Scopes {
				sc := &df.Scopes[i]
				record(sc.Start)
				record(sc.End)
				if sc.Parent == 0 && sc.Kind == "function" && validNIRPos(sc.End) {
					if _, exists := pm.debugEnd[df.Function]; !exists {
						pm.debugEnd[df.Function] = sc.End
					}
				}
			}
		}
	}

	pm.computeCommonPrefix(absFiles)
	return pm
}

type absPathEntry struct {
	cleaned string
	root    string
}

func (pm *posMapper) computeCommonPrefix(entries []absPathEntry) {
	if len(entries) == 0 {
		return
	}
	root := entries[0].root
	for _, e := range entries[1:] {
		if e.root != root {
			// 不同根（如不同盘符）不强行剥离，避免同名碰撞。
			return
		}
	}
	common := absDirSegments(entries[0].cleaned, root)
	for _, e := range entries[1:] {
		segs := absDirSegments(e.cleaned, root)
		n := len(common)
		if len(segs) < n {
			n = len(segs)
		}
		k := 0
		for k < n && common[k] == segs[k] {
			k++
		}
		common = common[:k]
	}
	pm.absRoot = root
	pm.commonDir = common
	pm.hasCommon = true
}

// normalizeFile 返回用于 src.PosBase 的规范化逻辑文件名。
func (pm *posMapper) normalizeFile(raw string) string {
	if cached, ok := pm.fileNames[raw]; ok {
		return cached
	}
	cleaned, root, isAbs := cleanPosPath(raw)
	if cleaned == "" {
		pm.fileNames[raw] = ""
		return ""
	}
	result := cleaned
	if isAbs && pm.hasCommon && root == pm.absRoot {
		segs := absPathSegments(cleaned, root)
		if len(segs) > len(pm.commonDir) && hasSegmentPrefix(segs, pm.commonDir) {
			result = strings.Join(segs[len(pm.commonDir):], "/")
		} else if len(segs) > 0 {
			result = strings.Join(segs, "/")
		}
	}
	pm.fileNames[raw] = result
	return result
}

// resolve 把单个 NIR Pos 转成 Go src.XPos；缺失或非法时稳定回退到 fallback。
func (pm *posMapper) resolve(p *nirPos, fallback irPos) irPos {
	if !validNIRPos(p) {
		return fallback
	}
	norm := pm.normalizeFile(p.File)
	if norm == "" {
		return fallback
	}
	if pm.table == nil {
		return fallback
	}
	fb := pm.bases[norm]
	if fb == nil {
		fb = irNewFileBase(norm)
		pm.bases[norm] = fb
	}
	return irTableXPos(pm.table, fb, uint(p.Line), uint(p.Column))
}

// funcPos 解析函数声明位置；合成函数没有 f.Pos 时退回函数体第一条有效位置。
func (pm *posMapper) funcPos(f function) irPos {
	if validNIRPos(f.Pos) {
		return pm.resolve(f.Pos, irDefaultPos())
	}
	if first := firstValidPosInStmts(f.Body); first != nil {
		return pm.resolve(first, irDefaultPos())
	}
	return irDefaultPos()
}

// funcEndPos 解析函数结束行（用于 Go IR 的 fn.Endlineno）。优先使用同文件的
// debug 根作用域 end，其次取函数体最后一条有效位置，否则退回 fallback。
func (pm *posMapper) funcEndPos(f function, fallback irPos) irPos {
	if end, ok := pm.debugEnd[f.Name]; ok && validNIRPos(end) {
		var anchor *nirPos
		if validNIRPos(f.Pos) {
			anchor = f.Pos
		} else {
			anchor = firstValidPosInStmts(f.Body)
		}
		if anchor != nil && pm.normalizeFile(anchor.File) == pm.normalizeFile(end.File) {
			return pm.resolve(end, fallback)
		}
	}
	if last := lastValidPosInStmts(f.Body); last != nil {
		return pm.resolve(last, fallback)
	}
	return fallback
}

func validNIRPos(p *nirPos) bool {
	if p == nil || p.Line <= 0 || p.Column < 0 {
		return false
	}
	cleaned, _, _ := cleanPosPath(p.File)
	return cleaned != ""
}

func cleanPosPath(raw string) (cleaned, root string, isAbs bool) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		return "", "", false
	}
	if len(s) >= 3 && isASCIIAlpha(s[0]) && s[1] == ':' && s[2] == '/' {
		vol := strings.ToUpper(s[:2])
		rest := path.Clean("/" + s[2:])
		if rest == "/" {
			return "", "", false
		}
		return vol + rest, vol + "/", true
	}
	if strings.HasPrefix(s, "/") {
		c := path.Clean(s)
		if c == "/" {
			return "", "", false
		}
		return c, "/", true
	}
	c := path.Clean(s)
	c = strings.TrimPrefix(c, "./")
	if c == "" || c == "." {
		return "", "", false
	}
	return c, "", false
}

func absPathSegments(cleaned, root string) []string {
	rel := strings.TrimPrefix(cleaned, root)
	if rel == "" {
		return nil
	}
	return strings.Split(rel, "/")
}

func absDirSegments(cleaned, root string) []string {
	segs := absPathSegments(cleaned, root)
	if len(segs) <= 1 {
		return nil
	}
	return segs[:len(segs)-1]
}

func hasSegmentPrefix(segs, prefix []string) bool {
	if len(prefix) > len(segs) {
		return false
	}
	for i := range prefix {
		if segs[i] != prefix[i] {
			return false
		}
	}
	return true
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func walkStmtsPos(stmts []stmt, fn func(*nirPos)) {
	for i := range stmts {
		s := &stmts[i]
		fn(s.Pos)
		walkExprPos(s.Value, fn)
		walkExprPos(s.Cond, fn)
		walkExprPos(s.Left, fn)
		walkExprPos(s.ThenValue, fn)
		walkExprPos(s.ElseValue, fn)
		walkExprPos(s.Index, fn)
		for j := range s.Fields {
			walkExprPos(&s.Fields[j].Value, fn)
		}
		for j := range s.Items {
			walkExprPos(&s.Items[j], fn)
		}
		walkStmtsPos(s.CondPre, fn)
		walkStmtsPos(s.Then, fn)
		walkStmtsPos(s.Else, fn)
		walkStmtsPos(s.Right, fn)
		walkStmtsPos(s.Body, fn)
	}
}

func walkExprPos(e *expr, fn func(*nirPos)) {
	if e == nil {
		return
	}
	fn(e.Pos)
	walkExprPos(e.Callee, fn)
	walkExprPos(e.Left, fn)
	walkExprPos(e.Right, fn)
	walkExprPos(e.Operand, fn)
	for i := range e.Args {
		walkExprPos(&e.Args[i], fn)
	}
}

func firstValidPosInStmts(stmts []stmt) *nirPos {
	var found *nirPos
	walkStmtsPos(stmts, func(p *nirPos) {
		if found == nil && validNIRPos(p) {
			found = p
		}
	})
	return found
}

func lastValidPosInStmts(stmts []stmt) *nirPos {
	var found *nirPos
	walkStmtsPos(stmts, func(p *nirPos) {
		if validNIRPos(p) {
			found = p
		}
	})
	return found
}
