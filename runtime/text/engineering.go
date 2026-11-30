package rttext

import (
	"errors"
	"math"
	"strconv"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

const (
	maxTextUnits = 1 << 28
	maxSafeInt   = 9007199254740991 // 2^53 - 1
)

// Builder 是 @tynel/text StringBuilder 的运行时实体，内部仅持有 Go 原生切片，
// 完全对 Go GC 可见，零反射、零 unsafe。
type Builder struct {
	units []uint16
}

func trimUnits(u []uint16) []uint16 {
	start := 0
	for start < len(u) && isSpace(u[start]) {
		start++
	}
	end := len(u)
	for end > start && isSpace(u[end-1]) {
		end--
	}
	return u[start:end]
}

func toUint16(code float64) uint16 {
	if math.IsNaN(code) || math.IsInf(code, 0) || code == 0 {
		return 0
	}
	trunc := math.Trunc(code)
	mod := math.Mod(trunc, 65536)
	if mod < 0 {
		mod += 65536
	}
	return uint16(mod)
}

func isHighSurrogate(u uint16) bool { return u >= 0xD800 && u <= 0xDBFF }
func isLowSurrogate(u uint16) bool  { return u >= 0xDC00 && u <= 0xDFFF }
func isSurrogate(u uint16) bool     { return u >= 0xD800 && u <= 0xDFFF }

func textErr(msg string) (bool, float64, tynelrt.String) {
	return false, 0, tynelrt.StringFromUTF8(msg)
}

// FormatNumber 按 ECMA-262 Number::toString 规则将数字格式化为字符串。
func FormatNumber(v float64) tynelrt.String {
	return tynelrt.NumberToString(v)
}

// FormatBool 将布尔值格式化为 "true" 或 "false"。
func FormatBool(v bool) tynelrt.String {
	if v {
		return tynelrt.StringFromUTF8("true")
	}
	return tynelrt.StringFromUTF8("false")
}

// ParseNumber 严格解析十进制/科学计数法数字或 ±Infinity，失败返回 ok=false。
func ParseNumber(s tynelrt.String) (bool, float64, tynelrt.String) {
	u := trimUnits(s.Units())
	if len(u) == 0 {
		return textErr("空字符串无法解析为数字")
	}
	buf := make([]byte, len(u))
	for i, c := range u {
		if c >= 0x80 {
			return textErr("数字字符串包含非法非 ASCII 字符")
		}
		buf[i] = byte(c)
	}
	raw := string(buf)
	switch raw {
	case "Infinity", "+Infinity":
		return true, math.Inf(1), tynelrt.String{}
	case "-Infinity":
		return true, math.Inf(-1), tynelrt.String{}
	}
	if !isStrictDecimalFloat(buf) {
		return textErr("无效的数字格式：" + raw)
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return textErr("数字解析失败：" + raw)
	}
	if math.IsNaN(v) {
		return textErr("不支持解析 NaN")
	}
	return true, v, tynelrt.String{}
}

// isStrictDecimalFloat 匹配 ^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$。
func isStrictDecimalFloat(b []byte) bool {
	i := 0
	n := len(b)
	if i < n && (b[i] == '+' || b[i] == '-') {
		i++
	}
	intDigits := 0
	for i < n && b[i] >= '0' && b[i] <= '9' {
		intDigits++
		i++
	}
	fracDigits := 0
	if i < n && b[i] == '.' {
		i++
		for i < n && b[i] >= '0' && b[i] <= '9' {
			fracDigits++
			i++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return false
	}
	if i < n && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < n && (b[i] == '+' || b[i] == '-') {
			i++
		}
		expDigits := 0
		for i < n && b[i] >= '0' && b[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == n
}

// ParseIntRadix 按 [2, 36] 进制严格解析 IEEE 754 安全整数，失败返回 ok=false。
func ParseIntRadix(s tynelrt.String, radix float64) (bool, float64, tynelrt.String) {
	if math.IsNaN(radix) || math.IsInf(radix, 0) || radix != math.Trunc(radix) || radix < 2 || radix > 36 {
		return textErr("radix 必须是 [2, 36] 范围内的整数")
	}
	r := uint64(radix)
	u := trimUnits(s.Units())
	if len(u) == 0 {
		return textErr("空字符串无法解析为整数")
	}
	buf := make([]byte, len(u))
	for i, c := range u {
		if c >= 0x80 {
			return textErr("整数字符串包含非法非 ASCII 字符")
		}
		buf[i] = byte(c)
	}
	i := 0
	neg := false
	if buf[i] == '+' {
		i++
	} else if buf[i] == '-' {
		neg = true
		i++
	}
	if r == 16 && i+2 <= len(buf) && buf[i] == '0' && (buf[i+1] == 'x' || buf[i+1] == 'X') {
		i += 2
	}
	if i >= len(buf) {
		return textErr("缺少有效数字位")
	}
	var acc uint64
	for ; i < len(buf); i++ {
		c := buf[i]
		var d uint64
		switch {
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case c >= 'a' && c <= 'z':
			d = uint64(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = uint64(c-'A') + 10
		default:
			return textErr("包含非法数字字符")
		}
		if d >= r {
			return textErr("数字位超出指定进制范围")
		}
		if acc > (maxSafeInt-d)/r {
			return textErr("整数超出 IEEE 754 安全整数范围")
		}
		acc = acc*r + d
	}
	val := float64(acc)
	if neg && acc > 0 {
		val = -val
	}
	return true, val, tynelrt.String{}
}

func splitUnits(u, sep []uint16, limit int) []tynelrt.String {
	if limit == 0 {
		return []tynelrt.String{}
	}
	if len(sep) == 0 {
		if len(u) == 0 {
			return []tynelrt.String{}
		}
		n := len(u)
		if limit > 0 && n > limit {
			n = limit
		}
		out := make([]tynelrt.String, n)
		for i := 0; i < n; i++ {
			out[i] = tynelrt.StringFromUnits([]uint16{u[i]})
		}
		return out
	}
	var out []tynelrt.String
	pos := 0
	for {
		if limit > 0 && len(out) >= limit {
			return out
		}
		idx := indexUnits(u, sep, pos)
		if idx < 0 {
			out = append(out, tynelrt.CopyRange(u, pos, len(u)))
			return out
		}
		out = append(out, tynelrt.CopyRange(u, pos, idx))
		pos = idx + len(sep)
	}
}

// Split 按字面分隔符拆分字符串；sep 为空时按 UTF-16 code unit 逐个拆分。
func Split(s, sep tynelrt.String) []tynelrt.String {
	return splitUnits(s.Units(), sep.Units(), -1)
}

// SplitN 按字面分隔符最多拆分为 limit 段；limit 为负数、非整数或越限时退出 6。
func SplitN(s, sep tynelrt.String, limit float64) []tynelrt.String {
	if math.IsNaN(limit) || math.IsInf(limit, 0) || limit != math.Trunc(limit) || limit < 0 || limit > float64(maxTextUnits) {
		tynelrt.DataError("splitN 的 limit 参数 " + tynelrt.FormatNumber(limit) + " 必须是非负整数")
	}
	return splitUnits(s.Units(), sep.Units(), int(limit))
}

// Join 按 UTF-16 code unit 精确拼接字符串数组。
func Join(parts []tynelrt.String, sep tynelrt.String) tynelrt.String {
	if len(parts) == 0 {
		return tynelrt.String{}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	su := sep.Units()
	total := 0
	for i, p := range parts {
		if i > 0 {
			if len(su) > maxTextUnits-total {
				tynelrt.DataError("join 结果长度超过上限")
			}
			total += len(su)
		}
		pl := p.Len()
		if pl > maxTextUnits-total {
			tynelrt.DataError("join 结果长度超过上限")
		}
		total += pl
	}
	out := make([]uint16, 0, total)
	for i, p := range parts {
		if i > 0 {
			out = append(out, su...)
		}
		out = append(out, p.Units()...)
	}
	return tynelrt.StringFromUnits(out)
}

// Replace 纯字面替换首次出现的子串（不解释 $& / $1 等正则替换模式）。
func Replace(s, search, replacement tynelrt.String) tynelrt.String {
	u := s.Units()
	su := search.Units()
	ru := replacement.Units()
	if len(su) == 0 {
		if len(ru) > maxTextUnits-len(u) {
			tynelrt.DataError("replace 结果长度超过上限")
		}
		out := make([]uint16, 0, len(ru)+len(u))
		out = append(out, ru...)
		out = append(out, u...)
		return tynelrt.StringFromUnits(out)
	}
	idx := indexUnits(u, su, 0)
	if idx < 0 {
		return s
	}
	newLen := len(u) - len(su) + len(ru)
	if newLen > maxTextUnits {
		tynelrt.DataError("replace 结果长度超过上限")
	}
	out := make([]uint16, 0, newLen)
	out = append(out, u[:idx]...)
	out = append(out, ru...)
	out = append(out, u[idx+len(su):]...)
	return tynelrt.StringFromUnits(out)
}

// ReplaceAll 纯字面替换全部非重叠出现的子串（不解释 $& / $1 等正则替换模式）。
func ReplaceAll(s, search, replacement tynelrt.String) tynelrt.String {
	u := s.Units()
	su := search.Units()
	ru := replacement.Units()
	if len(su) == 0 {
		slots := len(u) + 1
		if len(ru) > 0 && slots > (maxTextUnits-len(u))/len(ru) {
			tynelrt.DataError("replaceAll 结果长度超过上限")
		}
		out := make([]uint16, 0, len(u)+slots*len(ru))
		out = append(out, ru...)
		for _, ch := range u {
			out = append(out, ch)
			out = append(out, ru...)
		}
		return tynelrt.StringFromUnits(out)
	}
	first := indexUnits(u, su, 0)
	if first < 0 {
		return s
	}
	var out []uint16
	pos := 0
	for {
		idx := indexUnits(u, su, pos)
		if idx < 0 {
			if len(u)-pos > maxTextUnits-len(out) {
				tynelrt.DataError("replaceAll 结果长度超过上限")
			}
			out = append(out, u[pos:]...)
			break
		}
		segLen := idx - pos
		if segLen > maxTextUnits-len(out) || len(ru) > maxTextUnits-len(out)-segLen {
			tynelrt.DataError("replaceAll 结果长度超过上限")
		}
		out = append(out, u[pos:idx]...)
		out = append(out, ru...)
		pos = idx + len(su)
	}
	return tynelrt.StringFromUnits(out)
}

func mapCase(s tynelrt.String, fn func(rune) rune) tynelrt.String {
	u := s.Units()
	if len(u) == 0 {
		return s
	}
	out := make([]uint16, 0, len(u))
	for i := 0; i < len(u); {
		c := u[i]
		if isHighSurrogate(c) && i+1 < len(u) && isLowSurrogate(u[i+1]) {
			r := utf16.DecodeRune(rune(c), rune(u[i+1]))
			out = utf16.AppendRune(out, fn(r))
			i += 2
			continue
		}
		if isSurrogate(c) {
			out = append(out, c)
			i++
			continue
		}
		out = utf16.AppendRune(out, fn(rune(c)))
		i++
	}
	return tynelrt.StringFromUnits(out)
}

// ToLowerCase 按 Unicode 规则将字符串转为小写，保留孤立 UTF-16 代理项。
func ToLowerCase(s tynelrt.String) tynelrt.String {
	return mapCase(s, unicode.ToLower)
}

// ToUpperCase 按 Unicode 规则将字符串转为大写，保留孤立 UTF-16 代理项。
func ToUpperCase(s tynelrt.String) tynelrt.String {
	return mapCase(s, unicode.ToUpper)
}

func padUnits(s tynelrt.String, targetLength float64, padString tynelrt.String, atStart bool) tynelrt.String {
	if math.IsNaN(targetLength) || targetLength <= 0 {
		return s
	}
	u := s.Units()
	pu := padString.Units()
	if len(pu) == 0 {
		return s
	}
	if math.IsInf(targetLength, 1) || math.Trunc(targetLength) > float64(maxTextUnits) {
		tynelrt.DataError("pad 目标长度超过上限")
	}
	target := int(math.Trunc(targetLength))
	if target <= len(u) {
		return s
	}
	padLen := target - len(u)
	out := make([]uint16, 0, target)
	if !atStart {
		out = append(out, u...)
	}
	for rem := padLen; rem > 0; {
		if rem >= len(pu) {
			out = append(out, pu...)
			rem -= len(pu)
		} else {
			out = append(out, pu[:rem]...)
			rem = 0
		}
	}
	if atStart {
		out = append(out, u...)
	}
	return tynelrt.StringFromUnits(out)
}

// PadStart 按 ECMA-262 UTF-16 码元长度在开头补齐。
func PadStart(s tynelrt.String, targetLength float64, padString tynelrt.String) tynelrt.String {
	return padUnits(s, targetLength, padString, true)
}

// PadEnd 按 ECMA-262 UTF-16 码元长度在末尾补齐。
func PadEnd(s tynelrt.String, targetLength float64, padString tynelrt.String) tynelrt.String {
	return padUnits(s, targetLength, padString, false)
}

// SbNew 新建空的可变字符串构造器 StringBuilder。
func SbNew() *Builder {
	return &Builder{}
}

// SbWithCapacity 按非负整数容量预分配空 StringBuilder，非法或越限按数据错误退出 6。
func SbWithCapacity(capacity float64) *Builder {
	if math.IsNaN(capacity) || math.IsInf(capacity, 0) || capacity != math.Trunc(capacity) || capacity < 0 || capacity > float64(maxTextUnits) {
		tynelrt.DataError("sbWithCapacity 容量 " + tynelrt.FormatNumber(capacity) + " 必须是非负整数且不超过上限")
	}
	return &Builder{units: make([]uint16, 0, int(capacity))}
}

// SbAppend 向 StringBuilder 末尾追加 UTF-16 字符串内容。
func SbAppend(b *Builder, text tynelrt.String) {
	if b == nil {
		return
	}
	tu := text.Units()
	if len(tu) > maxTextUnits-len(b.units) {
		tynelrt.DataError("StringBuilder 长度超过上限")
	}
	b.units = append(b.units, tu...)
}

// SbAppendChar 按 ECMA-262 ToUint16 向 StringBuilder 追加单个 UTF-16 码元。
func SbAppendChar(b *Builder, code float64) {
	if b == nil {
		return
	}
	if len(b.units) >= maxTextUnits {
		tynelrt.DataError("StringBuilder 长度超过上限")
	}
	b.units = append(b.units, toUint16(code))
}

// SbLen 返回 StringBuilder 当前缓冲的 UTF-16 码元个数。
func SbLen(b *Builder) float64 {
	if b == nil {
		return 0
	}
	return float64(len(b.units))
}

// SbClear 清空 StringBuilder 缓冲区内容并保留底层容量。
func SbClear(b *Builder) {
	if b == nil {
		return
	}
	clear(b.units)
	b.units = b.units[:0]
}

// SbToString 将 StringBuilder 当前内容复制为独立不可变字符串。
func SbToString(b *Builder) tynelrt.String {
	if b == nil || len(b.units) == 0 {
		return tynelrt.String{}
	}
	cp := make([]uint16, len(b.units))
	copy(cp, b.units)
	return tynelrt.StringFromUnits(cp)
}

func stepUTF16CodePoint(u []uint16, i int) (uStep, utf8Bytes int) {
	c := u[i]
	if isHighSurrogate(c) && i+1 < len(u) && isLowSurrogate(u[i+1]) {
		return 2, 4
	}
	if isSurrogate(c) {
		return 1, 3 // U+FFFD
	}
	return 1, utf8.RuneLen(rune(c))
}

// Utf8ByteLen 返回将 s 按 UTF-8 编码后的精确字节数（代理对 4 字节，孤立代理项按 U+FFFD 计 3 字节）。
func Utf8ByteLen(s tynelrt.String) float64 {
	u := s.Units()
	total := 0
	for i := 0; i < len(u); {
		uStep, bStep := stepUTF16CodePoint(u, i)
		i += uStep
		total += bStep
	}
	return float64(total)
}

// Utf8OffsetToUtf16 将 UTF-8 字节偏移映射为 UTF-16 码元偏移；越界、非整数或切分多字节字符返回 ok=false。
func Utf8OffsetToUtf16(s tynelrt.String, byteOffset float64) (bool, float64, tynelrt.String) {
	if math.IsNaN(byteOffset) || math.IsInf(byteOffset, 0) || byteOffset != math.Trunc(byteOffset) || byteOffset < 0 || byteOffset > float64(maxTextUnits*4) {
		return textErr("UTF-8 字节偏移必须是非负整数")
	}
	target := int(byteOffset)
	u := s.Units()
	uOff := 0
	bOff := 0
	for uOff < len(u) {
		if bOff == target {
			return true, float64(uOff), tynelrt.String{}
		}
		if bOff > target {
			return textErr("UTF-8 字节偏移落在多字节字符内部")
		}
		uStep, bStep := stepUTF16CodePoint(u, uOff)
		uOff += uStep
		bOff += bStep
	}
	if bOff == target {
		return true, float64(uOff), tynelrt.String{}
	}
	if target > bOff {
		return textErr("UTF-8 字节偏移越界")
	}
	return textErr("UTF-8 字节偏移落在多字节字符内部")
}

// Utf16OffsetToUtf8 将 UTF-16 码元偏移映射为 UTF-8 字节偏移；越界、非整数或切分代理对返回 ok=false。
func Utf16OffsetToUtf8(s tynelrt.String, utf16Offset float64) (bool, float64, tynelrt.String) {
	if math.IsNaN(utf16Offset) || math.IsInf(utf16Offset, 0) || utf16Offset != math.Trunc(utf16Offset) || utf16Offset < 0 || utf16Offset > float64(maxTextUnits) {
		return textErr("UTF-16 码元偏移必须是非负整数")
	}
	target := int(utf16Offset)
	u := s.Units()
	if target > len(u) {
		return textErr("UTF-16 码元偏移越界")
	}
	uOff := 0
	bOff := 0
	for uOff < len(u) {
		if uOff == target {
			return true, float64(bOff), tynelrt.String{}
		}
		if uOff > target {
			return textErr("UTF-16 码元偏移切分了 UTF-16 代理对")
		}
		uStep, bStep := stepUTF16CodePoint(u, uOff)
		uOff += uStep
		bOff += bStep
	}
	if uOff == target {
		return true, float64(bOff), tynelrt.String{}
	}
	return textErr("UTF-16 码元偏移切分了 UTF-16 代理对")
}
