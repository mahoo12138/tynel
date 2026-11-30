// Package json 实现 @tynel/json 的严格 RFC 8259 UTF-16 解析与确定性序列化。
//
// 本包零 any、零反射、零 unsafe，仅依赖 Go 标准库与 runtime/tynelrt，
// 可独立运行 go test 并支持 CGO_ENABLED=0 四目标交叉编译。
package json

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// MaxDepth 是解析与序列化允许的最大容器嵌套深度（与 S6B.11 规格一致）。
const MaxDepth = 1024

// Value.Kind 枚举值，与 Go Fork 后端 jsonFromRtHelper 严格对齐。
const (
	KindNull   int32 = 0
	KindBool   int32 = 1
	KindNumber int32 = 2
	KindString int32 = 3
	KindArray  int32 = 4
	KindObject int32 = 5
)

// Entry 表示 JSON 对象中的单个键值对。
type Entry struct {
	Key   tynelrt.String
	Value *Value
}

// Value 是 GC 可见的静态类型 JSON 运行时节点。
type Value struct {
	Kind    int32
	Bool    bool
	Number  float64
	Str     tynelrt.String
	Items   []*Value
	Entries []Entry
}

// 17 个布局无关构造与访问辅助函数（供 bridge/go/support 与 Go Fork 后端调用）。

func MakeNull() *Value                   { return &Value{Kind: KindNull} }
func MakeBool(b bool) *Value             { return &Value{Kind: KindBool, Bool: b} }
func MakeNumber(n float64) *Value        { return &Value{Kind: KindNumber, Number: n} }
func MakeString(s tynelrt.String) *Value { return &Value{Kind: KindString, Str: s} }

func MakeArray(n int) *Value {
	if n < 0 {
		n = 0
	}
	return &Value{Kind: KindArray, Items: make([]*Value, n)}
}

func ArraySet(a *Value, i int, v *Value) {
	if a == nil || i < 0 || i >= len(a.Items) {
		return
	}
	if v == nil {
		v = MakeNull()
	}
	a.Items[i] = v
}

func MakeObject(n int) *Value {
	if n < 0 {
		n = 0
	}
	return &Value{Kind: KindObject, Entries: make([]Entry, n)}
}

func ObjectSet(o *Value, i int, k tynelrt.String, v *Value) {
	if o == nil || i < 0 || i >= len(o.Entries) {
		return
	}
	if v == nil {
		v = MakeNull()
	}
	o.Entries[i] = Entry{Key: k, Value: v}
}

func KindOf(v *Value) int32 {
	if v == nil {
		return KindNull
	}
	return v.Kind
}

func BoolOf(v *Value) bool {
	if v == nil {
		return false
	}
	return v.Bool
}

func NumOf(v *Value) float64 {
	if v == nil {
		return 0
	}
	return v.Number
}

func StrOf(v *Value) tynelrt.String {
	if v == nil {
		return tynelrt.String{}
	}
	return v.Str
}

func ArrayLen(v *Value) int {
	if v == nil {
		return 0
	}
	return len(v.Items)
}

func ArrayGet(v *Value, i int) *Value {
	if v == nil || i < 0 || i >= len(v.Items) || v.Items[i] == nil {
		return MakeNull()
	}
	return v.Items[i]
}

func ObjectLen(v *Value) int {
	if v == nil {
		return 0
	}
	return len(v.Entries)
}

func ObjectKeyAt(v *Value, i int) tynelrt.String {
	if v == nil || i < 0 || i >= len(v.Entries) {
		return tynelrt.String{}
	}
	return v.Entries[i].Key
}

func ObjectValAt(v *Value, i int) *Value {
	if v == nil || i < 0 || i >= len(v.Entries) || v.Entries[i].Value == nil {
		return MakeNull()
	}
	return v.Entries[i].Value
}

// Parse 按 RFC 8259 严格解析 UTF-16 JSON 文本。
func Parse(input tynelrt.String) (bool, *Value, tynelrt.String, float64, float64, float64) {
	p := parser{
		units: input.Units(),
		line:  1,
		col:   1,
	}
	p.skipWS()
	if p.pos >= len(p.units) {
		return p.failHere("JSON 输入为空")
	}
	val, ok := p.parseValue(0)
	if !ok {
		return false, MakeNull(), tynelrt.StringFromUTF8(p.errMsg), float64(p.errOff), float64(p.errLine), float64(p.errCol)
	}
	p.skipWS()
	if p.pos < len(p.units) {
		return p.failHere("JSON 根节点后存在多余字符")
	}
	return true, val, tynelrt.String{}, 0, 0, 0
}

type parser struct {
	units   []uint16
	pos     int
	line    int
	col     int
	errMsg  string
	errOff  int
	errLine int
	errCol  int
}

func (p *parser) failAt(off, line, col int, msg string) (bool, *Value, tynelrt.String, float64, float64, float64) {
	return false, MakeNull(), tynelrt.StringFromUTF8(msg), float64(off), float64(line), float64(col)
}

func (p *parser) failHere(msg string) (bool, *Value, tynelrt.String, float64, float64, float64) {
	return p.failAt(p.pos, p.line, p.col, msg)
}

func (p *parser) setErrorAt(off, line, col int, msg string) {
	if p.errMsg != "" {
		return
	}
	p.errMsg = msg
	p.errOff = off
	p.errLine = line
	p.errCol = col
}

func (p *parser) setError(msg string) {
	p.setErrorAt(p.pos, p.line, p.col, msg)
}

func (p *parser) advance() uint16 {
	u := p.units[p.pos]
	p.pos++
	if u == '\n' {
		p.line++
		p.col = 1
	} else if u == '\r' {
		if p.pos < len(p.units) && p.units[p.pos] == '\n' {
			p.pos++
		}
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return u
}

func (p *parser) skipWS() {
	for p.pos < len(p.units) {
		switch p.units[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.advance()
		default:
			return
		}
	}
}

func (p *parser) parseValue(depth int) (*Value, bool) {
	p.skipWS()
	if p.pos >= len(p.units) {
		p.setError("意外到达输入末尾，期望 JSON 值")
		return nil, false
	}
	switch p.units[p.pos] {
	case 'n':
		return p.parseLiteral("null", MakeNull)
	case 't':
		return p.parseLiteral("true", func() *Value { return MakeBool(true) })
	case 'f':
		return p.parseLiteral("false", func() *Value { return MakeBool(false) })
	case '"':
		s, ok := p.parseString()
		if !ok {
			return nil, false
		}
		return MakeString(s), true
	case '[':
		return p.parseArray(depth)
	case '{':
		return p.parseObject(depth)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber()
	default:
		p.setError(fmt.Sprintf("非法的 JSON 字符 U+%04X", p.units[p.pos]))
		return nil, false
	}
}

func (p *parser) parseLiteral(lit string, ctor func() *Value) (*Value, bool) {
	startOff, startLine, startCol := p.pos, p.line, p.col
	for i := 0; i < len(lit); i++ {
		if p.pos >= len(p.units) || p.units[p.pos] != uint16(lit[i]) {
			p.setErrorAt(startOff, startLine, startCol, fmt.Sprintf("非法字面量，期望 %s", lit))
			return nil, false
		}
		p.advance()
	}
	return ctor(), true
}

func (p *parser) parseString() (tynelrt.String, bool) {
	p.advance()
	var out []uint16
	for p.pos < len(p.units) {
		u := p.units[p.pos]
		if u == '"' {
			p.advance()
			return tynelrt.StringFromUnits(out), true
		}
		if u < 0x20 {
			p.setError(fmt.Sprintf("字符串中包含未转义的控制字符 U+%04X", u))
			return tynelrt.String{}, false
		}
		if u != '\\' {
			p.advance()
			out = append(out, u)
			continue
		}
		escOff, escLine, escCol := p.pos, p.line, p.col
		p.advance()
		if p.pos >= len(p.units) {
			p.setErrorAt(escOff, escLine, escCol, "字符串转义序列未结束")
			return tynelrt.String{}, false
		}
		e := p.advance()
		switch e {
		case '"', '\\', '/':
			out = append(out, e)
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			if p.pos+4 > len(p.units) {
				p.setErrorAt(escOff, escLine, escCol, "\\u 转义序列不足 4 位十六进制数字")
				return tynelrt.String{}, false
			}
			var code uint16
			for i := 0; i < 4; i++ {
				d, ok := hexVal(p.units[p.pos])
				if !ok {
					p.setError(fmt.Sprintf("\\u 转义包含非法十六进制字符 U+%04X", p.units[p.pos]))
					return tynelrt.String{}, false
				}
				p.advance()
				code = (code << 4) | d
			}
			out = append(out, code)
		default:
			p.setErrorAt(escOff, escLine, escCol, fmt.Sprintf("非法的字符串转义 \\%c", rune(e)))
			return tynelrt.String{}, false
		}
	}
	p.setError("字符串未闭合")
	return tynelrt.String{}, false
}

func hexVal(u uint16) (uint16, bool) {
	switch {
	case u >= '0' && u <= '9':
		return u - '0', true
	case u >= 'a' && u <= 'f':
		return u - 'a' + 10, true
	case u >= 'A' && u <= 'F':
		return u - 'A' + 10, true
	default:
		return 0, false
	}
}

func (p *parser) parseNumber() (*Value, bool) {
	startOff, startLine, startCol := p.pos, p.line, p.col
	var buf []byte
	consume := func() uint16 {
		u := p.advance()
		buf = append(buf, byte(u))
		return u
	}
	if p.pos < len(p.units) && p.units[p.pos] == '-' {
		consume()
	}
	if p.pos >= len(p.units) {
		p.setErrorAt(startOff, startLine, startCol, "非法数字：负号后缺少数字")
		return nil, false
	}
	if p.units[p.pos] == '0' {
		consume()
		if p.pos < len(p.units) && p.units[p.pos] >= '0' && p.units[p.pos] <= '9' {
			p.setError("非法数字：禁止前导零")
			return nil, false
		}
	} else if p.units[p.pos] >= '1' && p.units[p.pos] <= '9' {
		consume()
		for p.pos < len(p.units) && p.units[p.pos] >= '0' && p.units[p.pos] <= '9' {
			consume()
		}
	} else {
		p.setError("非法数字：缺少整数部分")
		return nil, false
	}
	if p.pos < len(p.units) && p.units[p.pos] == '.' {
		consume()
		if p.pos >= len(p.units) || p.units[p.pos] < '0' || p.units[p.pos] > '9' {
			p.setError("非法数字：小数点后缺少数字")
			return nil, false
		}
		for p.pos < len(p.units) && p.units[p.pos] >= '0' && p.units[p.pos] <= '9' {
			consume()
		}
	}
	if p.pos < len(p.units) && (p.units[p.pos] == 'e' || p.units[p.pos] == 'E') {
		consume()
		if p.pos < len(p.units) && (p.units[p.pos] == '+' || p.units[p.pos] == '-') {
			consume()
		}
		if p.pos >= len(p.units) || p.units[p.pos] < '0' || p.units[p.pos] > '9' {
			p.setError("非法数字：指数部分缺少数字")
			return nil, false
		}
		for p.pos < len(p.units) && p.units[p.pos] >= '0' && p.units[p.pos] <= '9' {
			consume()
		}
	}
	num, err := strconv.ParseFloat(string(buf), 64)
	if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
		p.setErrorAt(startOff, startLine, startCol, "数字超出 IEEE-754 binary64 有限值范围")
		return nil, false
	}
	return MakeNumber(num), true
}

func (p *parser) parseArray(depth int) (*Value, bool) {
	if depth+1 > MaxDepth {
		p.setError("JSON 嵌套深度超过 1024 上限")
		return nil, false
	}
	p.advance()
	p.skipWS()
	var items []*Value
	if p.pos < len(p.units) && p.units[p.pos] == ']' {
		p.advance()
		return &Value{Kind: KindArray, Items: items}, true
	}
	for {
		elem, ok := p.parseValue(depth + 1)
		if !ok {
			return nil, false
		}
		items = append(items, elem)
		p.skipWS()
		if p.pos >= len(p.units) {
			p.setError("数组未闭合，期望 ',' 或 ']'")
			return nil, false
		}
		switch p.units[p.pos] {
		case ',':
			p.advance()
		case ']':
			p.advance()
			return &Value{Kind: KindArray, Items: items}, true
		default:
			p.setError("数组元素后期望 ',' 或 ']'")
			return nil, false
		}
	}
}

func (p *parser) parseObject(depth int) (*Value, bool) {
	if depth+1 > MaxDepth {
		p.setError("JSON 嵌套深度超过 1024 上限")
		return nil, false
	}
	p.advance()
	p.skipWS()
	var entries []Entry
	if p.pos < len(p.units) && p.units[p.pos] == '}' {
		p.advance()
		return &Value{Kind: KindObject, Entries: entries}, true
	}
	indexByKey := make(map[string]int)
	for {
		p.skipWS()
		if p.pos >= len(p.units) || p.units[p.pos] != '"' {
			p.setError("对象键必须是字符串")
			return nil, false
		}
		key, ok := p.parseString()
		if !ok {
			return nil, false
		}
		p.skipWS()
		if p.pos >= len(p.units) || p.units[p.pos] != ':' {
			p.setError("对象键后期望 ':'")
			return nil, false
		}
		p.advance()
		val, ok := p.parseValue(depth + 1)
		if !ok {
			return nil, false
		}
		mapKey := utf16MapKey(key.Units())
		if idx, exists := indexByKey[mapKey]; exists {
			entries[idx].Value = val
		} else {
			indexByKey[mapKey] = len(entries)
			entries = append(entries, Entry{Key: key, Value: val})
		}
		p.skipWS()
		if p.pos >= len(p.units) {
			p.setError("对象未闭合，期望 ',' 或 '}'")
			return nil, false
		}
		switch p.units[p.pos] {
		case ',':
			p.advance()
		case '}':
			p.advance()
			return &Value{Kind: KindObject, Entries: entries}, true
		default:
			p.setError("对象成员后期望 ',' 或 '}'")
			return nil, false
		}
	}
}

func utf16MapKey(units []uint16) string {
	b := make([]byte, len(units)*2)
	for i, u := range units {
		b[i*2] = byte(u >> 8)
		b[i*2+1] = byte(u)
	}
	return string(b)
}

// Stringify 以紧凑、确定性格式序列化 JSON 值。
func Stringify(v *Value) (bool, tynelrt.String, tynelrt.String, float64, float64, float64) {
	return stringifyWithIndent(v, 0)
}

// StringifyPretty 以指定缩进空格数（[0, 16] 整数）确定性序列化 JSON 值。
func StringifyPretty(v *Value, indent float64) (bool, tynelrt.String, tynelrt.String, float64, float64, float64) {
	if math.IsNaN(indent) || math.IsInf(indent, 0) || math.Trunc(indent) != indent || indent < 0 || indent > 16 {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8("JSON 缩进必须是 0 到 16 之间的整数"), 0, 0, 0
	}
	return stringifyWithIndent(v, int(indent))
}

func stringifyWithIndent(v *Value, indent int) (bool, tynelrt.String, tynelrt.String, float64, float64, float64) {
	w := writer{indent: indent}
	if err := w.writeValue(v, 0); err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(err.Error()), 0, 0, 0
	}
	return true, tynelrt.StringFromUnits(w.out), tynelrt.String{}, 0, 0, 0
}

type writer struct {
	indent int
	out    []uint16
}

func (w *writer) writeASCII(s string) {
	for i := 0; i < len(s); i++ {
		w.out = append(w.out, uint16(s[i]))
	}
}

func (w *writer) writeIndent(depth int) {
	n := w.indent * depth
	for i := 0; i < n; i++ {
		w.out = append(w.out, ' ')
	}
}

func (w *writer) writeString(s tynelrt.String) {
	const hexDigits = "0123456789abcdef"
	w.out = append(w.out, '"')
	for _, u := range s.Units() {
		switch u {
		case '"':
			w.out = append(w.out, '\\', '"')
		case '\\':
			w.out = append(w.out, '\\', '\\')
		case '\b':
			w.out = append(w.out, '\\', 'b')
		case '\f':
			w.out = append(w.out, '\\', 'f')
		case '\n':
			w.out = append(w.out, '\\', 'n')
		case '\r':
			w.out = append(w.out, '\\', 'r')
		case '\t':
			w.out = append(w.out, '\\', 't')
		default:
			if u < 0x20 {
				w.out = append(w.out, '\\', 'u', '0', '0', uint16(hexDigits[(u>>4)&0xF]), uint16(hexDigits[u&0xF]))
			} else {
				w.out = append(w.out, u)
			}
		}
	}
	w.out = append(w.out, '"')
}

func (w *writer) writeValue(v *Value, depth int) error {
	if v == nil {
		w.writeASCII("null")
		return nil
	}
	switch v.Kind {
	case KindNull:
		w.writeASCII("null")
		return nil
	case KindBool:
		if v.Bool {
			w.writeASCII("true")
		} else {
			w.writeASCII("false")
		}
		return nil
	case KindNumber:
		if math.IsNaN(v.Number) || math.IsInf(v.Number, 0) {
			return fmt.Errorf("JSON 数值不支持 NaN 或 Infinity")
		}
		if v.Number == 0 {
			w.writeASCII("0")
			return nil
		}
		w.writeASCII(strconv.FormatFloat(v.Number, 'g', -1, 64))
		return nil
	case KindString:
		w.writeString(v.Str)
		return nil
	case KindArray:
		if depth+1 > MaxDepth {
			return fmt.Errorf("JSON 嵌套深度超过 1024 上限")
		}
		if len(v.Items) == 0 {
			w.writeASCII("[]")
			return nil
		}
		w.out = append(w.out, '[')
		for i, item := range v.Items {
			if i > 0 {
				w.out = append(w.out, ',')
			}
			if w.indent > 0 {
				w.out = append(w.out, '\n')
				w.writeIndent(depth + 1)
			}
			if err := w.writeValue(item, depth+1); err != nil {
				return err
			}
		}
		if w.indent > 0 {
			w.out = append(w.out, '\n')
			w.writeIndent(depth)
		}
		w.out = append(w.out, ']')
		return nil
	case KindObject:
		if depth+1 > MaxDepth {
			return fmt.Errorf("JSON 嵌套深度超过 1024 上限")
		}
		if len(v.Entries) == 0 {
			w.writeASCII("{}")
			return nil
		}
		sorted := make([]Entry, len(v.Entries))
		copy(sorted, v.Entries)
		sort.SliceStable(sorted, func(i, j int) bool {
			return compareUnits(sorted[i].Key.Units(), sorted[j].Key.Units()) < 0
		})
		w.out = append(w.out, '{')
		for i, ent := range sorted {
			if i > 0 {
				w.out = append(w.out, ',')
			}
			if w.indent > 0 {
				w.out = append(w.out, '\n')
				w.writeIndent(depth + 1)
			}
			w.writeString(ent.Key)
			w.out = append(w.out, ':')
			if w.indent > 0 {
				w.out = append(w.out, ' ')
			}
			if err := w.writeValue(ent.Value, depth+1); err != nil {
				return err
			}
		}
		if w.indent > 0 {
			w.out = append(w.out, '\n')
			w.writeIndent(depth)
		}
		w.out = append(w.out, '}')
		return nil
	default:
		w.writeASCII("null")
		return nil
	}
}

func compareUnits(a, b []uint16) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}
