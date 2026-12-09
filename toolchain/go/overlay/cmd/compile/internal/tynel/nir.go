//go:build tynelgc

package tynel

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// NIR schema 3 的内置类型 ID。桥接包只实现当前后端能表示的类型。
const (
	typeNumber    = 1
	typeBool      = 2
	typeVoid      = 3
	typeString    = 4
	typeNull      = 5
	typeUndefined = 6
)

// loadModuleFile 读取并解析 NIR 文件。完整格式与语义校验仍由仓库内的
// compiler/nir 完成，这里只做最基本的版本与函数存在性兜底。
func loadModuleFile(path string) (*module, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 NIR %s 失败：%w", path, err)
	}
	m, err := decodeModule(data)
	if err != nil {
		return nil, fmt.Errorf("解析 NIR %s 失败：%w", path, err)
	}
	return m, nil
}

func decodeModule(data []byte) (*module, error) {
	var m module
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.SchemaVersion < 1 || m.SchemaVersion > 7 {
		return nil, fmt.Errorf("NIR schemaVersion 为 %d，只接受 1..7", m.SchemaVersion)
	}
	if len(m.Functions) == 0 {
		return nil, fmt.Errorf("NIR 没有函数")
	}
	return &m, nil
}

// NIR 文件的必要字段。完整结构与校验在 compiler/nir，这里只读后端用得上的部分。
type module struct {
	SchemaVersion int          `json:"schemaVersion"`
	Types         []typeDef    `json:"types"`
	Globals       []globalDecl `json:"globals,omitempty"`
	Entry         string       `json:"entry"`
	Functions     []function   `json:"functions"`
	Debug         *debugInfo   `json:"debug,omitempty"`
}

type globalDecl struct {
	Name    string  `json:"name"`
	Type    typeID  `json:"type"`
	Mutable bool    `json:"mutable,omitempty"`
	Pos     *nirPos `json:"pos,omitempty"`
}

type nirPos struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type debugInfo struct {
	Functions []debugFunction `json:"functions"`
}

type debugFunction struct {
	Function string       `json:"function"`
	Scopes   []debugScope `json:"scopes"`
}

type debugScope struct {
	ID     int     `json:"id"`
	Parent int     `json:"parent"`
	Kind   string  `json:"kind"`
	Start  *nirPos `json:"start"`
	End    *nirPos `json:"end"`
}

type constructorParam struct {
	Type       typeID `json:"type"`
	Optional   bool   `json:"optional,omitempty"`
	HasDefault bool   `json:"hasDefault,omitempty"`
	Rest       bool   `json:"rest,omitempty"`
}

type constructorSignature struct {
	Abstract   bool               `json:"abstract,omitempty"`
	TypeParams []typeID           `json:"typeParams,omitempty"`
	Params     []constructorParam `json:"params,omitempty"`
	Result     typeID             `json:"result"`
}

type typeDef struct {
	ID         int                    `json:"id"`
	Kind       string                 `json:"kind"`
	Name       string                 `json:"name"`
	Properties []typeProperty         `json:"properties"`
	Key        typeID                 `json:"key"`
	Element    typeID                 `json:"element"`
	Elements   []typeID               `json:"elements"`
	Members    []typeID               `json:"members"`
	Params     []typeID               `json:"params"`
	Result     typeID                 `json:"result"`
	Signatures []constructorSignature `json:"signatures,omitempty"`
	Statics    typeID                 `json:"statics,omitempty"`
}

type typeProperty struct {
	Name     string `json:"name"`
	Type     typeID `json:"type"`
	Optional bool   `json:"optional"`
}

// typeID 接受 schema 3 的整数 ID，也接受 schema 1/2 的字符串类型名。后端
// 只做最小兼容；完整的版本与类型校验仍由 compiler/nir 负责。
type typeID int

func (t *typeID) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	switch text {
	case `"number"`:
		*t = typeNumber
		return nil
	case `"bool"`:
		*t = typeBool
		return nil
	case `"void"`:
		*t = typeVoid
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("类型字段 %s 既不是类型 ID 也不是旧类型名", text)
	}
	*t = typeID(value)
	return nil
}

type function struct {
	Name   string  `json:"name"`
	Params []param `json:"params"`
	Result typeID  `json:"result"`
	Async  bool    `json:"async,omitempty"`
	Body   []stmt  `json:"body"`
	Pos    *nirPos `json:"pos,omitempty"`
}

type param struct {
	Name string  `json:"name"`
	Type typeID  `json:"type"`
	Pos  *nirPos `json:"pos,omitempty"`
}

type stmt struct {
	Op         string        `json:"op"`
	Name       string        `json:"name,omitempty"`
	Function   string        `json:"function,omitempty"`
	StaticInit string        `json:"staticInit,omitempty"`
	Parent     *expr         `json:"parent"`
	Object     *expr         `json:"object"`
	Value     *expr         `json:"value"`
	Cond      *expr         `json:"cond"`
	Then      []stmt        `json:"then"`
	Else      []stmt        `json:"else"`
	Operator  string        `json:"operator"`
	Left      *expr         `json:"left"`
	Right     []stmt        `json:"right"`
	ThenValue *expr         `json:"thenValue"`
	ElseValue *expr         `json:"elseValue"`
	Type      typeID        `json:"type"`
	Fields    []objectField `json:"fields"`
	Items     []expr        `json:"items"`
	Index     *expr         `json:"index"`
	Mutable   bool          `json:"mutable"`
	CondPre    []stmt        `json:"condPre"`
	Body       []stmt        `json:"body"`
	HasCatch   bool          `json:"hasCatch,omitempty"`
	CatchName  string        `json:"catchName,omitempty"`
	Catch      []stmt        `json:"catch,omitempty"`
	HasFinally bool          `json:"hasFinally,omitempty"`
	Finally    []stmt        `json:"finally,omitempty"`
	ID         int           `json:"id"`
	Target     int           `json:"target"`
	Pos        *nirPos       `json:"pos,omitempty"`
}

type objectField struct {
	Name  string `json:"name"`
	Value expr   `json:"value"`
}

type expr struct {
	Op        string          `json:"op"`
	Bits      string          `json:"bits"`
	Value     json.RawMessage `json:"value"`
	Name      string          `json:"name"`
	Function  string          `json:"function"`
	Args      []expr          `json:"args"`
	TypeArgs  []typeID        `json:"typeArgs"`
	Callee    *expr           `json:"callee"`
	Signature int             `json:"signature,omitempty"`
	Operator  string          `json:"operator"`
	Left     *expr           `json:"left"`
	Right    *expr           `json:"right"`
	Operand  *expr           `json:"operand"`
	Type     typeID          `json:"type"`
	Pos      *nirPos         `json:"pos,omitempty"`
}

// BoolValue 取出 bool 字面量；false 与缺字段靠 RawMessage 的长度区分。
func (e *expr) BoolValue() (bool, bool) {
	if e == nil || len(e.Value) == 0 {
		return false, false
	}
	var value bool
	if err := json.Unmarshal(e.Value, &value); err != nil {
		return false, false
	}
	return value, true
}

// StringValue 取出 string 字面量；空字符串同样是一个存在的值。
func (e *expr) StringValue() (string, bool) {
	if e == nil || len(e.Value) == 0 {
		return "", false
	}
	var value string
	if err := json.Unmarshal(e.Value, &value); err != nil {
		return "", false
	}
	return value, true
}

func needsBits(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || (v == 0 && math.Signbit(v))
}

func parseBits(bits string) (uint64, error) {
	s := strings.TrimSpace(bits)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if len(s) != 16 {
		return 0, fmt.Errorf("bits %q 必须是 16 位十六进制", bits)
	}
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0, fmt.Errorf("bits %q 不是合法的十六进制：%w", bits, err)
	}
	return v, nil
}

// bridgeIndex 取出元组索引要求的非负整数数字字面量。
func bridgeIndex(e *expr) (int, bool) {
	if e == nil || e.Op != "number" || e.Bits == "" {
		return 0, false
	}
	bits, err := parseBits(e.Bits)
	if err != nil {
		return 0, false
	}
	v := math.Float64frombits(bits)
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 1<<31-1 {
		return 0, false
	}
	return int(v), true
}

// stmtReturns 与 nir.BlockReturns 同构：return 直接结束，if 需要两臂都结束，
// 恒真 while 在循环体必然返回且无可达 break 跳出当前循环时也算结束。
func stmtReturns(s stmt) bool {
	switch s.Op {
	case "return", "throw":
		return true
	case "if":
		return len(s.Then) > 0 && len(s.Else) > 0 &&
			stmtsReturn(s.Then) && stmtsReturn(s.Else)
	case "while":
		if s.Cond != nil && s.Cond.Op == "bool" {
			if v, ok := s.Cond.BoolValue(); ok && v {
				return stmtsReturn(s.Body) && !blockBreaksTo(s.Body, s.ID)
			}
		}
	case "try":
		if s.HasFinally && stmtsReturn(s.Finally) {
			return true
		}
		if s.HasCatch {
			return stmtsReturn(s.Body) && stmtsReturn(s.Catch)
		}
		return stmtsReturn(s.Body)
	}
	return false
}

func blockBreaksTo(stmts []stmt, target int) bool {
	for _, s := range stmts {
		switch s.Op {
		case "break":
			if s.Target == target {
				return true
			}
		case "if":
			if blockBreaksTo(s.Then, target) || blockBreaksTo(s.Else, target) {
				return true
			}
		case "while":
			if blockBreaksTo(s.Body, target) {
				return true
			}
		case "try":
			if blockBreaksTo(s.Body, target) ||
				(s.HasCatch && blockBreaksTo(s.Catch, target)) ||
				(s.HasFinally && blockBreaksTo(s.Finally, target)) {
				return true
			}
		}
		if stmtReturns(s) {
			return false
		}
	}
	return false
}

func stmtsReturn(stmts []stmt) bool {
	for _, s := range stmts {
		if stmtReturns(s) {
			return true
		}
	}
	return false
}

// collectJumpTargets 收集函数体里 break / continue 指向的循环 id。只有被跳转
// 指向的循环才加 Go 标签：Go 拒绝「定义了却没人用」的标签，而无标签跳转本身
// 只能命中最近一层循环。
func collectJumpTargets(stmts []stmt, out map[int]bool) {
	for _, s := range stmts {
		switch s.Op {
		case "break", "continue":
			out[s.Target] = true
		case "if":
			collectJumpTargets(s.Then, out)
			collectJumpTargets(s.Else, out)
		case "while":
			collectJumpTargets(s.CondPre, out)
			collectJumpTargets(s.Body, out)
		case "try":
			collectJumpTargets(s.Body, out)
			if s.HasCatch {
				collectJumpTargets(s.Catch, out)
			}
			if s.HasFinally {
				collectJumpTargets(s.Finally, out)
			}
		}
	}
}

func moduleHasThrow(m *module) bool {
	if m == nil {
		return false
	}
	for _, f := range m.Functions {
		if f.Async || stmtsHaveThrow(f.Body) {
			return true
		}
	}
	return false
}

func stmtsHaveThrow(stmts []stmt) bool {
	for _, s := range stmts {
		switch s.Op {
		case "throw":
			return true
		case "let", "return", "discard", "print", "set", "setGlobal":
			if exprHasAsyncThrow(s.Value) {
				return true
			}
		case "if":
			if exprHasAsyncThrow(s.Cond) || stmtsHaveThrow(s.Then) || stmtsHaveThrow(s.Else) {
				return true
			}
		case "while":
			if stmtsHaveThrow(s.CondPre) || exprHasAsyncThrow(s.Cond) || stmtsHaveThrow(s.Body) {
				return true
			}
		case "short":
			if exprHasAsyncThrow(s.Left) || stmtsHaveThrow(s.Right) || exprHasAsyncThrow(s.Value) {
				return true
			}
		case "select":
			if exprHasAsyncThrow(s.Cond) || stmtsHaveThrow(s.Then) || stmtsHaveThrow(s.Else) || exprHasAsyncThrow(s.ThenValue) || exprHasAsyncThrow(s.ElseValue) {
				return true
			}
		case "try":
			if stmtsHaveThrow(s.Body) || (s.HasCatch && stmtsHaveThrow(s.Catch)) || (s.HasFinally && stmtsHaveThrow(s.Finally)) {
				return true
			}
		}
	}
	return false
}

func exprHasAsyncThrow(e *expr) bool {
	if e == nil {
		return false
	}
	switch e.Op {
	case "await", "promiseReject":
		return true
	}
	if exprHasAsyncThrow(e.Operand) || exprHasAsyncThrow(e.Left) || exprHasAsyncThrow(e.Right) || exprHasAsyncThrow(e.Callee) {
		return true
	}
	for i := range e.Args {
		if exprHasAsyncThrow(&e.Args[i]) {
			return true
		}
	}
	return false
}
