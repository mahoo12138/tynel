// Package rtcrypto 提供 Native ABI v1 @tynel/crypto 的纯 Go 密码学摘要实现（零 CGO）。
package rtcrypto

import (
	"crypto/sha256"
	"encoding/hex"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// Sha256Hex 计算 Bytes 缓冲的 SHA-256 摘要并返回 64 位小写十六进制字符串。
func Sha256Hex(data *rtbytes.Buffer) tynelrt.String {
	sum := sha256.Sum256(data.Data())
	return tynelrt.StringFromUTF8(hex.EncodeToString(sum[:]))
}

// Sha256StringHex 将字符串按 UTF-8 编码后计算 SHA-256 摘要，返回 64 位小写十六进制字符串。
func Sha256StringHex(s tynelrt.String) tynelrt.String {
	sum := sha256.Sum256([]byte(s.ToUTF8()))
	return tynelrt.StringFromUTF8(hex.EncodeToString(sum[:]))
}

// Sha256Bytes 计算 Bytes 缓冲的 SHA-256 摘要并返回 32 字节原始 Bytes 缓冲。
func Sha256Bytes(data *rtbytes.Buffer) *rtbytes.Buffer {
	sum := sha256.Sum256(data.Data())
	out := make([]byte, sha256.Size)
	copy(out, sum[:])
	return rtbytes.FromSlice(out)
}
