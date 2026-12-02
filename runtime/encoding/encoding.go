// Package encoding 提供 @tynel/encoding 标准库的确定性编解码运行时实现。
//
// 本包仅使用 Go 标准库与值/切片类型，零 any、零 reflect、零 unsafe.Pointer，
// 所有内存分配对 Go GC 100% 可见，并支持四目标 CGO_ENABLED=0 静态交叉编译。
package encoding

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

const hexUpper = "0123456789ABCDEF"

// Base64Encode 按 RFC 4648 标准字母表（含 '=' 填充）编码字节序列。
func Base64Encode(src []byte) string {
	return base64.StdEncoding.EncodeToString(src)
}

// Base64Decode 严格解码 RFC 4648 标准 Base64 字符串（拒绝空白、非法字符与不合法填充）。
func Base64Decode(s string) (bool, []byte, string) {
	if len(s) == 0 {
		return true, []byte{}, ""
	}
	if len(s)%4 != 0 {
		return false, nil, "invalid base64 length"
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' || c == '\n' {
			return false, nil, "invalid base64 character"
		}
	}
	out, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		return false, nil, "invalid base64 input: " + err.Error()
	}
	return true, out, ""
}

// Base64UrlEncode 按 RFC 4648 URL-safe 无填充字母表编码字节序列。
func Base64UrlEncode(src []byte) string {
	return base64.RawURLEncoding.EncodeToString(src)
}

// Base64UrlDecode 严格解码 RFC 4648 URL-safe Base64（兼容无填充或合法 '=' 填充）。
func Base64UrlDecode(s string) (bool, []byte, string) {
	if len(s) == 0 {
		return true, []byte{}, ""
	}
	hasPad := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' || c == '\n' {
			return false, nil, "invalid base64url character"
		}
		if c == '=' {
			hasPad = true
		}
	}
	var (
		out []byte
		err error
	)
	if hasPad {
		if len(s)%4 != 0 {
			return false, nil, "invalid base64url padded length"
		}
		out, err = base64.URLEncoding.Strict().DecodeString(s)
	} else {
		out, err = base64.RawURLEncoding.Strict().DecodeString(s)
	}
	if err != nil {
		return false, nil, "invalid base64url input: " + err.Error()
	}
	return true, out, ""
}

// HexEncode 将字节序列编码为小写十六进制字符串。
func HexEncode(src []byte) string {
	return hex.EncodeToString(src)
}

// HexDecode 严格解码偶数长度十六进制字符串。
func HexDecode(s string) (bool, []byte, string) {
	if len(s)%2 != 0 {
		return false, nil, "hex string must have even length"
	}
	out, err := hex.DecodeString(s)
	if err != nil {
		return false, nil, "invalid hex input: " + err.Error()
	}
	return true, out, ""
}

// Utf8Encode 将 UTF-8 字符串复制为字节切片。
func Utf8Encode(s string) []byte {
	if len(s) == 0 {
		return []byte{}
	}
	out := make([]byte, len(s))
	copy(out, s)
	return out
}

// Utf8Decode 严格校验 UTF-8 并将字节切片解码为字符串。
func Utf8Decode(src []byte) (bool, string, string) {
	if !utf8.Valid(src) {
		return false, "", "invalid UTF-8 byte sequence"
	}
	return true, string(src), ""
}

func isUnreservedRFC3986(b byte) bool {
	return (b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		(b >= '0' && b <= '9') ||
		b == '-' || b == '_' || b == '.' || b == '~'
}

// UrlEncodeComponent 按 RFC 3986 percent-encoding 编码（保留 A-Za-z0-9-_.~）。
func UrlEncodeComponent(s string) string {
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isUnreservedRFC3986(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0f])
		}
	}
	return b.String()
}

func fromHexByte(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	default:
		return 0, false
	}
}

func decodePercent(s string, plusAsSpace bool) (bool, string, string) {
	if len(s) == 0 {
		return true, "", ""
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) {
				return false, "", "truncated percent escape"
			}
			hi, ok1 := fromHexByte(s[i+1])
			lo, ok2 := fromHexByte(s[i+2])
			if !ok1 || !ok2 {
				return false, "", "invalid percent escape"
			}
			out = append(out, (hi<<4)|lo)
			i += 2
		} else if plusAsSpace && c == '+' {
			out = append(out, ' ')
		} else {
			out = append(out, c)
		}
	}
	if !utf8.Valid(out) {
		return false, "", "decoded percent bytes are not valid UTF-8"
	}
	return true, string(out), ""
}

// UrlDecodeComponent 严格解码 RFC 3986 percent-encoding（不把 '+' 转为空格）。
func UrlDecodeComponent(s string) (bool, string, string) {
	return decodePercent(s, false)
}

// UrlEncodeQuery 按 application/x-www-form-urlencoded 编码（空格编为 '+'，保留 A-Za-z0-9-_.~）。
func UrlEncodeQuery(s string) string {
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isUnreservedRFC3986(c) {
			b.WriteByte(c)
		} else if c == ' ' {
			b.WriteByte('+')
		} else {
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0f])
		}
	}
	return b.String()
}

// UrlDecodeQuery 按 application/x-www-form-urlencoded 严格解码（'+' 转为空格）。
func UrlDecodeQuery(s string) (bool, string, string) {
	return decodePercent(s, true)
}

// QueryParse 解析 URL 查询串（自动跳过单个前导 '?'），返回平行键/值切片。
func QueryParse(raw string) (bool, []string, []string, string) {
	if strings.HasPrefix(raw, "?") {
		raw = raw[1:]
	}
	if len(raw) == 0 {
		return true, []string{}, []string{}, ""
	}
	parts := strings.Split(raw, "&")
	keys := make([]string, 0, len(parts))
	vals := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		var rawKey, rawVal string
		if idx := strings.IndexByte(part, '='); idx >= 0 {
			rawKey = part[:idx]
			rawVal = part[idx+1:]
		} else {
			rawKey = part
			rawVal = ""
		}
		ok, k, errMsg := UrlDecodeQuery(rawKey)
		if !ok {
			return false, nil, nil, "invalid query key: " + errMsg
		}
		ok, v, errMsg := UrlDecodeQuery(rawVal)
		if !ok {
			return false, nil, nil, "invalid query value: " + errMsg
		}
		keys = append(keys, k)
		vals = append(vals, v)
	}
	return true, keys, vals, ""
}

// QueryStringify 将平行键/值切片按顺序序列化为 application/x-www-form-urlencoded 查询串。
func QueryStringify(keys, vals []string) string {
	n := len(keys)
	if len(vals) < n {
		n = len(vals)
	}
	if n == 0 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(UrlEncodeQuery(keys[i]))
		b.WriteByte('=')
		b.WriteString(UrlEncodeQuery(vals[i]))
	}
	return b.String()
}
