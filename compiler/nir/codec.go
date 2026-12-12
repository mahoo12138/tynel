package nir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// Limits 是读入预算。超过任一限制即拒绝，不做截断，也不尝试继续解析。
type Limits struct {
	// MaxBytes 是输入文件字节数上限。
	MaxBytes int
	// MaxDepth 是表达式的嵌套深度上限，一个字面量或参数算 1 层。
	MaxDepth int
	// MaxNodes 是函数、参数、语句和表达式节点总数的上限。
	MaxNodes int
	// MaxFunctions 是模块内函数数量的上限。
	MaxFunctions int
}

// DefaultLimits 返回当前使用的预算。数值随格式一起演进，改动要同步文档。
func DefaultLimits() Limits {
	return Limits{
		MaxBytes:     16 << 20,
		MaxDepth:     128,
		MaxNodes:     250000,
		MaxFunctions: 4096,
	}
}

func (l Limits) check() error {
	if l.MaxBytes <= 0 || l.MaxDepth <= 0 || l.MaxNodes <= 0 || l.MaxFunctions <= 0 {
		return badf("nir.budget", "读入预算必须全为正数：%+v", l)
	}
	return nil
}

// Decode 从 r 读取模块。读取量先受 MaxBytes 限制，再交给 DecodeBytes。
func Decode(r io.Reader, limits Limits) (*Module, error) {
	if err := limits.check(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limits.MaxBytes)+1))
	if err != nil {
		return nil, iof("读取输入失败：%v", err)
	}
	if len(data) > limits.MaxBytes {
		return nil, badf("nir.budget", "输入超过 %d 字节的读入预算", limits.MaxBytes)
	}
	return DecodeBytes(data, limits)
}

// DecodeBytes 解析一份 NIR JSON。任何错误都返回 nil 模块：调用方不会拿到
// 半个可用的结构。
func DecodeBytes(data []byte, limits Limits) (*Module, error) {
	if err := limits.check(); err != nil {
		return nil, err
	}
	if len(data) > limits.MaxBytes {
		return nil, badf("nir.budget", "输入为 %d 字节，超过预算 %d", len(data), limits.MaxBytes)
	}
	// 先只读版本字段，再按版本选择解码结构。版本 1/2 的类型字段是字符串，
	// 不能直接解进当前 Module；未知版本在读完整棵树之前就拒绝。
	var header struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, malformed(err)
	}
	if !CanRead(header.SchemaVersion) {
		return nil, badf("nir.version", "schemaVersion 为 %d，本版本只接受 1..%d", header.SchemaVersion, SchemaVersion)
	}

	var module *Module
	if header.SchemaVersion >= 3 && header.SchemaVersion <= SchemaVersion {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		var current Module
		if err := dec.Decode(&current); err != nil {
			return nil, malformed(err)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return nil, badf("nir.trailing", "JSON 文档结束后还有多余内容")
		}
		module = &current
	} else {
		legacy, err := decodeLegacy(data, header.SchemaVersion)
		if err != nil {
			return nil, err
		}
		module = legacy
	}

	// 版本迁移先于格式检查：check 只处理当前版本，旧版本已经在这里升级。
	if err := Migrate(module); err != nil {
		return nil, err
	}
	if err := module.check(limits); err != nil {
		return nil, err
	}
	return module, nil
}

// Encode 把模块写成 JSON。它先完整编码再一次性写出，编码失败时不写任何字节。
func Encode(w io.Writer, module *Module) error {
	data, err := EncodeBytes(module)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return iof("写出 NIR 失败：%v", err)
	}
	return nil
}

// EncodeBytes 返回格式化后的 JSON。编码前先按默认预算自检，避免写出自己读不
// 回来的文件。
func EncodeBytes(module *Module) ([]byte, error) {
	if module == nil {
		return nil, badf("nir.missing", "模块为空")
	}
	if err := module.check(DefaultLimits()); err != nil {
		return nil, err
	}
	// 编码器按 ID 升序输出类型表，且总是写出 types 字段。复制一份再排序，
	// 不修改调用方持有的模块。
	out := *module
	out.Types = append([]TypeDef{}, module.Types...)
	sort.SliceStable(out.Types, func(i, j int) bool { return out.Types[i].ID < out.Types[j].ID })
	data, err := json.MarshalIndent(&out, "", "  ")
	if err != nil {
		return nil, iof("序列化 NIR 失败：%v", err)
	}
	return append(data, '\n'), nil
}

// LoadFile 读取一个 NIR 文件。
func LoadFile(path string, limits Limits) (*Module, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, iof("打开 %s 失败：%v", path, err)
	}
	defer f.Close()
	return Decode(f, limits)
}

// SaveFile 先写同目录临时文件再改名。编码失败、写入失败或改名失败都不会留下
// 半份文件，也不会破坏已有内容。
func SaveFile(path string, module *Module) error {
	data, err := EncodeBytes(module)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".nir-*.tmp")
	if err != nil {
		return iof("创建临时文件失败：%v", err)
	}
	name := tmp.Name()
	defer os.Remove(name)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return iof("写入临时文件失败：%v", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return iof("同步临时文件失败：%v", err)
	}
	if err := tmp.Close(); err != nil {
		return iof("关闭临时文件失败：%v", err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return iof("设置文件权限失败：%v", err)
	}
	if err := os.Rename(name, path); err != nil {
		return iof("发布 %s 失败：%v", path, err)
	}
	return nil
}

// check 检查格式层面的合法性：版本、必填字段、按 op 允许的字段、位串、预算，
// 以及表达式是否为树。引用、参数数量和类型一致性由 Verify 负责。
func (m *Module) check(limits Limits) error {
	if m.SchemaVersion != SchemaVersion {
		return badf("nir.version", "schemaVersion 为 %d，本版本只接受 %d", m.SchemaVersion, SchemaVersion)
	}
	if m.Entry == "" {
		return badf("nir.missing", "缺少 entry")
	}
	if len(m.Functions) == 0 {
		return badf("nir.missing", "模块没有函数")
	}
	if len(m.Functions) > limits.MaxFunctions {
		return badf("nir.budget", "函数数量 %d 超过预算 %d", len(m.Functions), limits.MaxFunctions)
	}

	nodes := 0
	types, err := checkTypes(m.Types, limits, &nodes)
	if err != nil {
		return err
	}
	for i := range m.Globals {
		g := &m.Globals[i]
		gpath := fmt.Sprintf("globals[%d]", i)
		if g.Name == "" {
			return badf("nir.missing", "%s 缺少 name", gpath)
		}
		if g.Type == TypeVoid {
			return badf("nir.type-void", "%s.type 是 void；全局槽位必须是值类型", gpath)
		}
		if !validTypeRef(types, g.Type, false) {
			return badf("nir.type-ref", "%s.type 引用了不存在的类型 id %d", gpath, g.Type)
		}
		nodes++
	}
	for i := range m.Functions {
		f := &m.Functions[i]
		path := fmt.Sprintf("functions[%d]", i)
		if f.Name == "" {
			return badf("nir.missing", "%s 缺少 name", path)
		}
		if !validTypeRef(types, f.Result, true) {
			return badf("nir.type-ref", "%s.result 引用了不存在的类型 id %d", path, f.Result)
		}
		nodes++
		for j := range f.Params {
			p := &f.Params[j]
			ppath := fmt.Sprintf("%s.params[%d]", path, j)
			if p.Name == "" {
				return badf("nir.missing", "%s 缺少 name", ppath)
			}
			if p.Type == TypeVoid {
				return badf("nir.type-void", "%s.type 是 void；void 只能作为函数结果", ppath)
			}
			if !validTypeRef(types, p.Type, false) {
				return badf("nir.type-ref", "%s.type 引用了不存在的类型 id %d", ppath, p.Type)
			}
			nodes++
		}
		if err := checkStmts(f.Body, path+".body", 1, &nodes, limits, make(map[*Stmt]bool), false, types); err != nil {
			return err
		}
	}
	if nodes > limits.MaxNodes {
		return badf("nir.budget", "节点总数 %d 超过预算 %d", nodes, limits.MaxNodes)
	}
	return nil
}

// checkStmts 递归检查一个语句块。语句同样必须是树：共享或循环的块会让任何
// 遍历都不终止，所以在进入之前先按指针去重。
func checkStmts(stmts []Stmt, rootPath string, depth int, nodes *int, limits Limits, seen map[*Stmt]bool, prelude bool, types map[int]*TypeDef) error {
	if depth > limits.MaxDepth {
		return badf("nir.budget", "%s 的语句块嵌套超过预算 %d", rootPath, limits.MaxDepth)
	}
	for j := range stmts {
		s := &stmts[j]
		spath := fmt.Sprintf("%s[%d]", rootPath, j)
		if seen[s] {
			return badf("nir.cycle", "%s 重复引用了同一条语句（共享或循环）", spath)
		}
		seen[s] = true
		*nodes++
		if prelude && s.Op != OpLet && s.Op != OpShort && s.Op != OpSelect && s.Op != OpObject &&
			s.Op != OpArray && s.Op != OpTuple && s.Op != OpIndex && s.Op != OpWrap && s.Op != OpUnwrap && s.Op != OpErrorUnwrap && s.Op != OpClosure && s.Op != OpClass {
			return badf("nir.bad-op", "%s（表达式准备块）只接受 let、short、select、object、array、tuple、index、wrap、unwrap、errorUnwrap、closure 或 class", spath)
		}
		if s.Op != OpObject && len(s.Fields) > 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 fields", spath, s.Op)
		}
		if s.Op != OpSetField && s.Op != OpSetIndex && s.Op != OpErrorAttach && s.Op != OpErrorSetName && s.Object != nil {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 object", spath, s.Op)
		}
		if s.Op != OpArray && s.Op != OpTuple && s.Op != OpClosure && s.Op != OpClass && len(s.Items) > 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 items", spath, s.Op)
		}
		if s.Op != OpClosure && s.Op != OpClass && s.Function != "" {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 function", spath, s.Op)
		}
		if s.Op != OpClass && s.StaticInit != "" {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 staticInit", spath, s.Op)
		}
		if s.Op != OpClass && s.Parent != nil {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 parent", spath, s.Op)
		}
		if s.Op != OpIndex && s.Op != OpSetIndex && s.Index != nil {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 index", spath, s.Op)
		}
		if s.Mutable && s.Op != OpLet {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 mutable", spath, s.Op)
		}
		if s.Op != OpWhile && len(s.CondPre) > 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 condPre", spath, s.Op)
		}
		if s.Op != OpWhile && s.Op != OpTry && len(s.Body) > 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 body", spath, s.Op)
		}
		if s.Op != OpTry && (s.HasCatch || s.CatchName != "" || len(s.Catch) > 0 || s.HasFinally || len(s.Finally) > 0) {
			return badf("nir.unexpected-field", "%s（op=%s）不接受 try/catch/finally 字段", spath, s.Op)
		}
		if s.Op != OpWhile && s.Op != OpErrorAttach && s.Op != OpClass && s.ID != 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 id", spath, s.Op)
		}
		if s.Op != OpBreak && s.Op != OpContinue && s.Target != 0 {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 target", spath, s.Op)
		}
		switch s.Op {
		case OpReturn, OpPrint, OpLet, OpDiscard:
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil || s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=%s）不接受字段 cond、then、else、thenValue、elseValue 或 type", spath, s.Op)
			}
			if s.Operator != "" || s.Left != nil || len(s.Right) > 0 {
				return badf("nir.unexpected-field", "%s（op=%s）不接受字段 operator、left 或 right", spath, s.Op)
			}
			if s.Op != OpLet && s.Name != "" {
				return badf("nir.unexpected-field", "%s（op=%s）不接受字段 name", spath, s.Op)
			}
			if s.Op == OpPrint && s.Value == nil {
				return badf("nir.missing", "%s 的 print 缺少 value", spath)
			}
			if s.Op == OpDiscard && s.Value == nil {
				return badf("nir.missing", "%s 的 discard 缺少 value", spath)
			}
			if s.Op == OpLet {
				if s.Name == "" {
					return badf("nir.missing", "%s 的 let 缺少 name", spath)
				}
				if s.Value == nil {
					return badf("nir.missing", "%s 的 let 缺少 value", spath)
				}
			}
			if s.Value != nil {
				if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
					return err
				}
			}
		case OpIf:
			if s.Cond == nil {
				return badf("nir.missing", "%s 的 if 缺少 cond", spath)
			}
			if s.Name != "" {
				return badf("nir.unexpected-field", "%s（op=if）不接受字段 name", spath)
			}
			if s.Value != nil {
				return badf("nir.unexpected-field", "%s（op=if）不接受字段 value", spath)
			}
			if s.ThenValue != nil || s.ElseValue != nil {
				return badf("nir.unexpected-field", "%s（op=if）不接受字段 thenValue 或 elseValue", spath)
			}
			if s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=if）不接受字段 type", spath)
			}
			if s.Operator != "" || s.Left != nil || len(s.Right) > 0 {
				return badf("nir.unexpected-field", "%s（op=if）不接受字段 operator、left 或 right", spath)
			}
			if err := checkExpr(s.Cond, spath+".cond", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkStmts(s.Then, spath+".then", depth+1, nodes, limits, seen, false, types); err != nil {
				return err
			}
			if len(s.Else) > 0 {
				if err := checkStmts(s.Else, spath+".else", depth+1, nodes, limits, seen, false, types); err != nil {
					return err
				}
			}
		case OpShort:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 short 缺少 name", spath)
			}
			if s.Operator != "&&" && s.Operator != "||" {
				return badf("nir.bad-op", "%s 的 short.operator 为 %q，只接受 && 或 ||", spath, s.Operator)
			}
			if s.Left == nil {
				return badf("nir.missing", "%s 的 short 缺少 left", spath)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 short 缺少 value", spath)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 {
				return badf("nir.unexpected-field", "%s（op=short）不接受字段 cond、then 或 else", spath)
			}
			if s.ThenValue != nil || s.ElseValue != nil {
				return badf("nir.unexpected-field", "%s（op=short）不接受字段 thenValue 或 elseValue", spath)
			}
			if s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=short）不接受字段 type", spath)
			}
			if err := checkExpr(s.Left, spath+".left", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkStmts(s.Right, spath+".right", depth+1, nodes, limits, seen, true, types); err != nil {
				return err
			}
		case OpSelect:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 select 缺少 name", spath)
			}
			if s.Cond == nil {
				return badf("nir.missing", "%s 的 select 缺少 cond", spath)
			}
			if s.ThenValue == nil {
				return badf("nir.missing", "%s 的 select 缺少 thenValue", spath)
			}
			if s.ElseValue == nil {
				return badf("nir.missing", "%s 的 select 缺少 elseValue", spath)
			}
			if s.Type == TypeVoid {
				return badf("nir.type-void", "%s 的 select.type 是 void；结果必须是值类型", spath)
			}
			if !validTypeRef(types, s.Type, false) {
				return badf("nir.type-ref", "%s 的 select.type 引用了不存在的类型 id %d", spath, s.Type)
			}
			if s.Value != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 {
				return badf("nir.unexpected-field", "%s（op=select）不接受字段 value、operator、left 或 right", spath)
			}

			if err := checkExpr(s.Cond, spath+".cond", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.ThenValue, spath+".thenValue", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.ElseValue, spath+".elseValue", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkStmts(s.Then, spath+".then", depth+1, nodes, limits, seen, true, types); err != nil {
				return err
			}
			if err := checkStmts(s.Else, spath+".else", depth+1, nodes, limits, seen, true, types); err != nil {
				return err
			}
		case OpAlloc:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 alloc 缺少 name", spath)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 alloc 缺少 type", spath)
			}
			def, ok := types[s.Type]
			if !ok || def.Kind != TypeKindObject {
				return badf("nir.type-kind", "%s 的 alloc.type 必须指向 object 类型，实际为 id %d", spath, s.Type)
			}
			if s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 ||
				s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 {
				return badf("nir.unexpected-field", "%s（op=alloc）只接受 name、type 与 pos", spath)
			}
		case OpObject:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 object 缺少 name", spath)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 object 缺少 type", spath)
			}
			def, ok := types[s.Type]
			if !ok || def.Kind != TypeKindObject {
				return badf("nir.type-kind", "%s 的 object.type 必须指向 object 类型，实际为 id %d", spath, s.Type)
			}
			if s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 ||
				s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 {
				return badf("nir.unexpected-field", "%s（op=object）只接受 name、type、fields 与 pos", spath)
			}
			seenField := make(map[string]bool, len(s.Fields))
			for j := range s.Fields {
				field := &s.Fields[j]
				fpath := fmt.Sprintf("%s.fields[%d]", spath, j)
				if field.Name == "" {
					return badf("nir.missing", "%s 缺少 name", fpath)
				}
				if seenField[field.Name] {
					return badf("nir.duplicate-name", "%s 的字段 %q 重复", spath, field.Name)
				}
				seenField[field.Name] = true
				if err := checkExpr(&field.Value, fpath+".value", 1, nodes, limits); err != nil {
					return err
				}
			}
		case OpSet, OpSetGlobal:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 %s 缺少 name", spath, s.Op)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 %s 缺少 value", spath, s.Op)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil {
				return badf("nir.unexpected-field", "%s（op=%s）不接受 cond、then、else、thenValue 或 elseValue", spath, s.Op)
			}
			if s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=%s）不接受 operator、left、right 或 type", spath, s.Op)
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpSetField:
			if s.Object == nil {
				return badf("nir.missing", "%s 的 setField 缺少 object", spath)
			}
			if s.Name == "" {
				return badf("nir.missing", "%s 的 setField 缺少 name", spath)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 setField 缺少 value", spath)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=setField）只接受 object、name、value 与 pos", spath)
			}
			if err := checkExpr(s.Object, spath+".object", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpSetIndex:
			if s.Object == nil {
				return badf("nir.missing", "%s 的 setIndex 缺少 object", spath)
			}
			if s.Index == nil {
				return badf("nir.missing", "%s 的 setIndex 缺少 index", spath)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 setIndex 缺少 value", spath)
			}
			if s.Name != "" || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=setIndex）只接受 object、index、value 与 pos", spath)
			}
			if err := checkExpr(s.Object, spath+".object", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Index, spath+".index", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpArray, OpTuple:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 %s 缺少 name", spath, s.Op)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 %s 缺少 type", spath, s.Op)
			}
			def, ok := types[s.Type]
			wantKind := TypeKindArray
			if s.Op == OpTuple {
				wantKind = TypeKindTuple
			}
			if !ok || def.Kind != wantKind {
				return badf("nir.type-kind", "%s 的 %s.type 必须指向 %s 类型，实际为 id %d", spath, s.Op, wantKind, s.Type)
			}
			if s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 ||
				s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 ||
				s.Index != nil {
				return badf("nir.unexpected-field", "%s（op=%s）只接受 name、type、items 与 pos", spath, s.Op)
			}
			if s.Op == OpTuple && len(s.Items) != len(def.Elements) {
				return badf("nir.type-shape", "%s 的 tuple 有 %d 个元素，类型需要 %d 个", spath, len(s.Items), len(def.Elements))
			}
			for j := range s.Items {
				if err := checkExpr(&s.Items[j], fmt.Sprintf("%s.items[%d]", spath, j), 1, nodes, limits); err != nil {
					return err
				}
			}
		case OpIndex:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 index 缺少 name", spath)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 index 缺少 type", spath)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 index 缺少 value", spath)
			}
			if s.Index == nil {
				return badf("nir.missing", "%s 的 index 缺少 index", spath)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Mutable ||
				len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 {
				return badf("nir.unexpected-field", "%s（op=index）只接受 name、type、value、index 与 pos", spath)
			}
			if s.Type == TypeVoid {
				return badf("nir.type-void", "%s 的 index.type 是 void；结果必须是值类型", spath)
			}
			if !validTypeRef(types, s.Type, false) {
				return badf("nir.type-ref", "%s 的 index.type 引用了不存在的类型 id %d", spath, s.Type)
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Index, spath+".index", 1, nodes, limits); err != nil {
				return err
			}
		case OpWrap, OpUnwrap:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 %s 缺少 name", spath, s.Op)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 %s 缺少 type", spath, s.Op)
			}
			if s.Value == nil {
				return badf("nir.missing", "%s 的 %s 缺少 value", spath, s.Op)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Mutable || s.Index != nil ||
				len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 {
				return badf("nir.unexpected-field", "%s（op=%s）只接受 name、type、value 与 pos", spath, s.Op)
			}
			if s.Type == TypeVoid {
				return badf("nir.type-void", "%s 的 %s.type 是 void", spath, s.Op)
			}
			if !validTypeRef(types, s.Type, false) {
				return badf("nir.type-ref", "%s 的 %s.type 引用了不存在的类型 id %d", spath, s.Op, s.Type)
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpClosure:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 closure 缺少 name", spath)
			}
			if s.Function == "" {
				return badf("nir.missing", "%s 的 closure 缺少 function", spath)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 closure 缺少 type", spath)
			}
			if len(s.Items) == 0 {
				return badf("nir.missing", "%s 的 closure 至少需要一个捕获项", spath)
			}
			def, ok := types[s.Type]
			if !ok || def.Kind != TypeKindFunction {
				return badf("nir.type-kind", "%s 的 closure.type 必须指向 function 类型，实际为 id %d", spath, s.Type)
			}
			if s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 ||
				s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 || s.Target != 0 || s.Index != nil {
				return badf("nir.unexpected-field", "%s（op=closure）只接受 name、function、type、items 与 pos", spath)
			}
			for j := range s.Items {
				if err := checkExpr(&s.Items[j], fmt.Sprintf("%s.items[%d]", spath, j), 1, nodes, limits); err != nil {
					return err
				}
			}
		case OpClass:
			if s.Name == "" {
				return badf("nir.missing", "%s 的 class 缺少 name", spath)
			}
			if s.Type == 0 {
				return badf("nir.missing", "%s 的 class 缺少 type", spath)
			}
			def, ok := types[s.Type]
			if !ok || def.Kind != TypeKindConstructor {
				return badf("nir.type-kind", "%s 的 class.type 必须指向 constructor 类型，实际为 id %d", spath, s.Type)
			}
			if s.ID < 0 || int64(s.ID) > MaxStaticClassID {
				return badf("nir.bad-op", "%s 的 class.id %d 超出静态类 ID 范围 [0..%d]", spath, s.ID, MaxStaticClassID)
			}
			if s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Operator != "" || s.Left != nil || len(s.Right) > 0 ||
				s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.Target != 0 || s.Index != nil {
				return badf("nir.unexpected-field", "%s（op=class）只接受 name、type、function、staticInit、parent、items、id 与 pos", spath)
			}
			if s.Parent != nil {
				if err := checkExpr(s.Parent, spath+".parent", 1, nodes, limits); err != nil {
					return err
				}
			}
			for j := range s.Items {
				if err := checkExpr(&s.Items[j], fmt.Sprintf("%s.items[%d]", spath, j), 1, nodes, limits); err != nil {
					return err
				}
			}
		case OpWhile:
			if s.Cond == nil {
				return badf("nir.missing", "%s 的 while 缺少 cond", spath)
			}
			if s.ID <= 0 {
				return badf("nir.missing", "%s 的 while 缺少正整数 id", spath)
			}
			if s.Name != "" || s.Value != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.ThenValue != nil || s.ElseValue != nil || s.Type != 0 || s.Mutable ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.Target != 0 {
				return badf("nir.unexpected-field", "%s（op=while）只接受 condPre、cond、body 与 id", spath)
			}
			if err := checkExpr(s.Cond, spath+".cond", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkStmts(s.CondPre, spath+".condPre", depth+1, nodes, limits, seen, true, types); err != nil {
				return err
			}
			if err := checkStmts(s.Body, spath+".body", depth+1, nodes, limits, seen, false, types); err != nil {
				return err
			}
		case OpBreak, OpContinue:
			if s.Target <= 0 {
				return badf("nir.missing", "%s 的 %s 缺少正整数 target", spath, s.Op)
			}
			if s.Name != "" || s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Type != 0 || s.Mutable || len(s.CondPre) > 0 || len(s.Body) > 0 || s.ID != 0 {
				return badf("nir.unexpected-field", "%s（op=%s）只接受 target", spath, s.Op)
			}
		case OpThrow:
			if s.Value == nil {
				return badf("nir.missing", "%s 的 throw 缺少 value", spath)
			}
			if s.Name != "" || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=throw）只接受 value 与 pos", spath)
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpTry:
			if !s.HasCatch && !s.HasFinally {
				return badf("nir.missing", "%s 的 try 至少需要 catch 或 finally", spath)
			}
			if !s.HasCatch && (s.CatchName != "" || len(s.Catch) > 0 || s.Type != 0) {
				return badf("nir.unexpected-field", "%s 的 try 没有 catch 时不接受 catchName、catch 或 type", spath)
			}
			if !s.HasFinally && len(s.Finally) > 0 {
				return badf("nir.unexpected-field", "%s 的 try 没有 finally 时不接受 finally", spath)
			}
			if s.CatchName != "" {
				if s.Type == 0 {
					return badf("nir.missing", "%s 的 try 带 catchName 时必须声明 error type", spath)
				}
				if def, ok := types[s.Type]; !ok || def.Kind != TypeKindError {
					return badf("nir.type-kind", "%s 的 try.type 必须指向 error 类型，实际为 id %d", spath, s.Type)
				}
			} else if s.Type != 0 {
				return badf("nir.unexpected-field", "%s 的 try 无 catchName 时不接受 type", spath)
			}
			if s.Name != "" || s.Value != nil || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil {
				return badf("nir.unexpected-field", "%s（op=try）只接受 body、hasCatch、catchName、type、catch、hasFinally、finally 与 pos", spath)
			}
			if err := checkStmts(s.Body, spath+".body", depth+1, nodes, limits, seen, false, types); err != nil {
				return err
			}
			if s.HasCatch {
				if err := checkStmts(s.Catch, spath+".catch", depth+1, nodes, limits, seen, false, types); err != nil {
					return err
				}
			}
			if s.HasFinally {
				if err := checkStmts(s.Finally, spath+".finally", depth+1, nodes, limits, seen, false, types); err != nil {
					return err
				}
			}
		case OpErrorAttach:
			if s.Object == nil || s.Value == nil || s.ID <= 0 {
				return badf("nir.missing", "%s 的 errorAttach 缺少 object、value 或正整数 id", spath)
			}
			if s.Name != "" || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=errorAttach）只接受 object、value、id 与 pos", spath)
			}
			if err := checkExpr(s.Object, spath+".object", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpErrorSetName:
			if s.Object == nil || s.Value == nil {
				return badf("nir.missing", "%s 的 errorSetName 缺少 object 或 value", spath)
			}
			if s.Name != "" || s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil ||
				s.Type != 0 {
				return badf("nir.unexpected-field", "%s（op=errorSetName）只接受 object、value 与 pos", spath)
			}
			if err := checkExpr(s.Object, spath+".object", 1, nodes, limits); err != nil {
				return err
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case OpErrorUnwrap:
			if s.Name == "" || s.Type == 0 || s.Value == nil {
				return badf("nir.missing", "%s 的 errorUnwrap 缺少 name、type 或 value", spath)
			}
			def, ok := types[s.Type]
			if !ok || def.Kind != TypeKindObject {
				return badf("nir.type-kind", "%s 的 errorUnwrap.type 必须指向 object 类型，实际为 id %d", spath, s.Type)
			}
			if s.Cond != nil || len(s.Then) > 0 || len(s.Else) > 0 ||
				s.Operator != "" || s.Left != nil || len(s.Right) > 0 || s.ThenValue != nil || s.ElseValue != nil {
				return badf("nir.unexpected-field", "%s（op=errorUnwrap）只接受 name、type、value 与 pos", spath)
			}
			if err := checkExpr(s.Value, spath+".value", 1, nodes, limits); err != nil {
				return err
			}
		case "":
			return badf("nir.missing", "%s 缺少 op", spath)
		default:
			return badf("nir.bad-op", "%s.op 为 %q，只接受 return、print、let、discard、if、short、select、set、setGlobal、setField、setIndex、alloc、object、array、tuple、index、wrap、unwrap、closure、while、break、continue、throw、try、errorAttach、errorSetName 或 errorUnwrap", spath, s.Op)
		}
	}
	return nil
}

// checkExpr 用显式栈遍历表达式，避免为了测深度而先递归到栈溢出。
func checkExpr(root *Expr, rootPath string, depth int, nodes *int, limits Limits) error {
	type item struct {
		expr  *Expr
		path  string
		depth int
	}
	seen := make(map[*Expr]bool)
	stack := []item{{root, rootPath, depth}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		e := it.expr
		if seen[e] {
			// 表达式必须是树。共享节点在写回文件时会被复制成两份，循环节点会
			// 让任何遍历都不终止，两者都拒绝。
			return badf("nir.cycle", "%s 重复引用了同一个节点（共享或循环）", it.path)
		}
		seen[e] = true
		*nodes++
		if it.depth > limits.MaxDepth {
			return badf("nir.budget", "%s 的嵌套深度超过预算 %d", it.path, limits.MaxDepth)
		}

		switch e.Op {
		case OpNumber:
			if err := onlyFields(e, it.path, "bits"); err != nil {
				return err
			}
			if e.Bits == "" {
				return badf("nir.missing", "%s 缺少 bits", it.path)
			}
			if _, err := parseBits(e.Bits); err != nil {
				return badf("nir.bad-bits", "%s 的 bits 不合法：%v", it.path, err)
			}
		case OpBool:
			if err := onlyFields(e, it.path, "value"); err != nil {
				return err
			}
			if _, ok := e.BoolValue(); !ok {
				// false 是合法值，不能靠「零值」判断缺失；这里看字段是否存在。
				return badf("nir.missing", "%s 的 bool 缺少布尔 value", it.path)
			}
		case OpString:
			if err := onlyFields(e, it.path, "value"); err != nil {
				return err
			}
			if _, ok := e.StringValue(); !ok {
				return badf("nir.missing", "%s 的 string 缺少字符串 value", it.path)
			}
		case OpNull, OpUndefined:
			if err := onlyFields(e, it.path, ""); err != nil {
				return err
			}
		case OpConcat:
			if err := onlyFields(e, it.path, "left,right"); err != nil {
				return err
			}
			if e.Left == nil || e.Right == nil {
				return badf("nir.missing", "%s 的 concat 缺少 left 或 right", it.path)
			}
			stack = append(stack,
				item{e.Left, it.path + ".left", it.depth + 1},
				item{e.Right, it.path + ".right", it.depth + 1},
			)
		case OpStrlen:
			if err := onlyFields(e, it.path, "operand"); err != nil {
				return err
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 strlen 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpToString:
			if err := onlyFields(e, it.path, "operand"); err != nil {
				return err
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 toString 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpField:
			if err := onlyFields(e, it.path, "name,operand"); err != nil {
				return err
			}
			if e.Name == "" {
				return badf("nir.missing", "%s 的 field 缺少 name", it.path)
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 field 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpIs:
			if err := onlyFields(e, it.path, "type,operand"); err != nil {
				return err
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 is 缺少 type", it.path)
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 is 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpLen:
			if err := onlyFields(e, it.path, "operand"); err != nil {
				return err
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 len 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpNot:
			if err := onlyFields(e, it.path, "operand"); err != nil {
				return err
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 not 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpUnary:
			if err := onlyFields(e, it.path, "operator,operand"); err != nil {
				return err
			}
			if !IsUnaryOperator(e.Operator) {
				return badf("nir.bad-op", "%s.operator 为 %q，只接受 %s", it.path, e.Operator, strings.Join(UnaryOperators, "、"))
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 unary 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpNewError:
			if err := onlyFields(e, it.path, "name,operand,type"); err != nil {
				return err
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 newError 缺少 type", it.path)
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 newError 缺少 operand", it.path)
			}
			if e.Name != "" && !IsBuiltinErrorName(e.Name) {
				return badf("nir.bad-op", "%s 的 newError.name %q 不是受支持的内置错误名", it.path, e.Name)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpErrorClassID:
			if err := onlyFields(e, it.path, "operand"); err != nil {
				return err
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 errorClassId 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpAwait:
			if err := onlyFields(e, it.path, "operand,type"); err != nil {
				return err
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 await 缺少 type", it.path)
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 await 缺少 operand", it.path)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpPromiseResolve:
			if err := onlyFields(e, it.path, "operand,type"); err != nil {
				return err
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 promiseResolve 缺少 type", it.path)
			}
			if e.Operand != nil {
				stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
			}
		case OpPromiseReject, OpPromiseAll, OpPromiseRace, OpPromiseAllSettled:
			if err := onlyFields(e, it.path, "operand,type"); err != nil {
				return err
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 %s 缺少 type", it.path, e.Op)
			}
			if e.Operand == nil {
				return badf("nir.missing", "%s 的 %s 缺少 operand", it.path, e.Op)
			}
			stack = append(stack, item{e.Operand, it.path + ".operand", it.depth + 1})
		case OpParam, OpLocal, OpGlobal:
			if err := onlyFields(e, it.path, "name"); err != nil {
				return err
			}
			if e.Name == "" {
				return badf("nir.missing", "%s 缺少 name", it.path)
			}
		case OpCall:
			if err := onlyFields(e, it.path, "function,args"); err != nil {
				return err
			}
			if e.Function == "" {
				return badf("nir.missing", "%s 缺少 function", it.path)
			}
			for i := range e.Args {
				stack = append(stack, item{&e.Args[i], fmt.Sprintf("%s.args[%d]", it.path, i), it.depth + 1})
			}
		case OpFunc:
			if err := onlyFields(e, it.path, "function,type"); err != nil {
				return err
			}
			if e.Function == "" {
				return badf("nir.missing", "%s 的 func 缺少 function", it.path)
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 func 缺少 type", it.path)
			}
		case OpInvoke:
			if err := onlyFields(e, it.path, "callee,args,type"); err != nil {
				return err
			}
			if e.Callee == nil {
				return badf("nir.missing", "%s 的 invoke 缺少 callee", it.path)
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 invoke 缺少 type", it.path)
			}
			stack = append(stack, item{e.Callee, it.path + ".callee", it.depth + 1})
			for i := range e.Args {
				stack = append(stack, item{&e.Args[i], fmt.Sprintf("%s.args[%d]", it.path, i), it.depth + 1})
			}
		case OpConstruct:
			if err := onlyFields(e, it.path, "callee,signature,args,type"); err != nil {
				return err
			}
			if e.Callee == nil {
				return badf("nir.missing", "%s 的 construct 缺少 callee", it.path)
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 construct 缺少 type", it.path)
			}
			if e.Signature < 0 {
				return badf("nir.bad-op", "%s 的 construct.signature 不能为负数：%d", it.path, e.Signature)
			}
			stack = append(stack, item{e.Callee, it.path + ".callee", it.depth + 1})
			for i := range e.Args {
				stack = append(stack, item{&e.Args[i], fmt.Sprintf("%s.args[%d]", it.path, i), it.depth + 1})
			}
		case OpInstanceOf:
			if err := onlyFields(e, it.path, "left,right"); err != nil {
				return err
			}
			if e.Left == nil || e.Right == nil {
				return badf("nir.missing", "%s 的 instanceof 缺少 left 或 right", it.path)
			}
			stack = append(stack,
				item{e.Left, it.path + ".left", it.depth + 1},
				item{e.Right, it.path + ".right", it.depth + 1},
			)
		case OpNative:
			if err := onlyFields(e, it.path, "function,args,type,typeArgs"); err != nil {
				return err
			}
			if e.Function == "" {
				return badf("nir.missing", "%s 的 native 缺少 function", it.path)
			}
			if e.Type == 0 {
				return badf("nir.missing", "%s 的 native 缺少 type", it.path)
			}
			*nodes += len(e.TypeArgs)
			for i := range e.Args {
				stack = append(stack, item{&e.Args[i], fmt.Sprintf("%s.args[%d]", it.path, i), it.depth + 1})
			}
		case OpBinary:
			if err := onlyFields(e, it.path, "operator,left,right"); err != nil {
				return err
			}
			if !IsBinaryOperator(e.Operator) {
				return badf("nir.bad-op", "%s.operator 为 %q，只接受 %s", it.path, e.Operator, strings.Join(BinaryOperators, "、"))
			}
			if e.Left == nil || e.Right == nil {
				return badf("nir.missing", "%s 的 binary 缺少 left 或 right", it.path)
			}
			stack = append(stack,
				item{e.Left, it.path + ".left", it.depth + 1},
				item{e.Right, it.path + ".right", it.depth + 1},
			)
		case OpCompare:
			if err := onlyFields(e, it.path, "operator,left,right"); err != nil {
				return err
			}
			if !IsCompareOperator(e.Operator) {
				return badf("nir.bad-op", "%s.operator 为 %q，只接受 %s", it.path, e.Operator, strings.Join(CompareOperators, "、"))
			}
			if e.Left == nil || e.Right == nil {
				return badf("nir.missing", "%s 的 compare 缺少 left 或 right", it.path)
			}
			stack = append(stack,
				item{e.Left, it.path + ".left", it.depth + 1},
				item{e.Right, it.path + ".right", it.depth + 1},
			)
		case "":
			return badf("nir.missing", "%s 缺少 op", it.path)
		default:
			return badf("nir.bad-op", "%s.op 为 %q，只接受 number、bool、string、null、undefined、param、local、global、call、func、invoke、native、binary、concat、strlen、len、field、is、compare、not 或 unary", it.path, e.Op)
		}
	}
	return nil
}

// onlyFields 拒绝不属于当前 op 的字段。JSON 没有联合类型，只能在这里补上。
func onlyFields(e *Expr, path, allowed string) error {
	permitted := make(map[string]bool)
	for _, name := range strings.Split(allowed, ",") {
		permitted[name] = true
	}
	present := map[string]bool{
		"bits":     e.Bits != "",
		"value":    len(e.Value) > 0,
		"name":     e.Name != "",
		"function": e.Function != "",
		"args":     len(e.Args) > 0,
		"typeArgs":  len(e.TypeArgs) > 0,
		"callee":    e.Callee != nil,
		"signature": e.Signature != 0,
		"operator":  e.Operator != "",
		"left":     e.Left != nil,
		"right":    e.Right != nil,
		"operand":  e.Operand != nil,
		"type":     e.Type != 0,
	}
	for name, ok := range present {
		if ok && !permitted[name] {
			return badf("nir.unexpected-field", "%s（op=%s）不接受字段 %s", path, e.Op, name)
		}
	}
	return nil
}

func malformed(err error) error {
	d := badf("nir.malformed", "NIR JSON 无法解析")
	return d.WithDetail(err.Error())
}

func badf(code, format string, args ...any) *diagnostic.Diagnostic {
	return diagnostic.New(diagnostic.Source, code, format, args...)
}

func iof(format string, args ...any) *diagnostic.Diagnostic {
	return diagnostic.New(diagnostic.Environment, "nir.io", format, args...)
}
