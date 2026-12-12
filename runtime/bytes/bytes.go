// Package rtbytes 提供 Native ABI v1 @tynel/bytes 的 GC 可见字节缓冲与二进制编解码实现。
package rtbytes

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"unicode/utf8"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// MaxBytes 是单次字节缓冲分配与拼接的 64 MiB 保护上限。
const MaxBytes = 64 << 20

// Buffer 是 @tynel/bytes Bytes 的运行时实体，内部仅持有 Go 原生切片，
// 完全对 Go GC 可见，零反射、零 unsafe。
type Buffer struct {
	data []byte
}

// FromSlice 包装一个已分配字节切片为 Buffer（由 runtime/fs 与 runtime/crypto 内部调用）。
func FromSlice(b []byte) *Buffer {
	return &Buffer{data: b}
}

// Data 返回底层只读切片视图（供 runtime/fs 与 runtime/crypto 使用）。
func (b *Buffer) Data() []byte {
	if b == nil {
		return nil
	}
	return b.data
}

// AppendSlice 向缓冲末尾批量追加原始字节（供 runtime/font 等内部运行时零拷贝写入）。
func (b *Buffer) AppendSlice(p []byte) {
	if b == nil || len(p) == 0 {
		return
	}
	b.data = append(b.data, p...)
}

func checkNonNegInt(label string, v float64, max int) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > float64(max) {
		tynelrt.DataError(label + " " + tynelrt.FormatNumber(v) + " 必须是非负整数且不超过上限")
	}
	return int(v)
}

func checkIndex(label string, idx float64, length int) int {
	if math.IsNaN(idx) || math.IsInf(idx, 0) || idx != math.Trunc(idx) || idx < 0 || idx >= float64(length) {
		tynelrt.DataError(label + " 下标 " + tynelrt.FormatNumber(idx) + " 越界")
	}
	return int(idx)
}

func checkByte(label string, val float64) byte {
	if math.IsNaN(val) || math.IsInf(val, 0) || val != math.Trunc(val) || val < 0 || val > 255 {
		tynelrt.DataError(label + " 字节值 " + tynelrt.FormatNumber(val) + " 必须是 [0, 255] 范围内的整数")
	}
	return byte(uint8(val))
}

func checkU32(label string, val float64) uint32 {
	if math.IsNaN(val) || math.IsInf(val, 0) || val != math.Trunc(val) || val < 0 || val > float64(math.MaxUint32) {
		tynelrt.DataError(label + " 整数值 " + tynelrt.FormatNumber(val) + " 必须是 [0, 4294967295] 范围内的整数")
	}
	return uint32(val)
}

func checkU32Offset(label string, offset float64, length int) int {
	if length < 4 {
		tynelrt.DataError(label + " 缓冲区长度不足 4 字节")
	}
	if math.IsNaN(offset) || math.IsInf(offset, 0) || offset != math.Trunc(offset) || offset < 0 || offset > float64(length-4) {
		tynelrt.DataError(label + " 偏移 " + tynelrt.FormatNumber(offset) + " 越界")
	}
	return int(offset)
}

func clampSliceIndex(length int, raw float64) int {
	if math.IsNaN(raw) {
		return 0
	}
	if math.IsInf(raw, -1) {
		return 0
	}
	if math.IsInf(raw, 1) {
		return length
	}
	t := math.Trunc(raw)
	if t < 0 {
		if t <= -float64(length) {
			return 0
		}
		return length + int(t)
	}
	if t >= float64(length) {
		return length
	}
	return int(t)
}

// BytesNew 分配指定长度的零填充 Bytes 缓冲。
func BytesNew(length float64) *Buffer {
	n := checkNonNegInt("bytesNew 长度", length, MaxBytes)
	return &Buffer{data: make([]byte, n)}
}

// BytesFromUtf8 将 UTF-16 字符串编码为 UTF-8 字节缓冲 Bytes。
func BytesFromUtf8(s tynelrt.String) *Buffer {
	raw := []byte(s.ToUTF8())
	return &Buffer{data: raw}
}

// BytesToUtf8 严格校验 UTF-8 并将 Bytes 解码为字符串，非法 UTF-8 返回 ok=false。
func BytesToUtf8(b *Buffer) (bool, tynelrt.String, tynelrt.String) {
	data := b.Data()
	if !utf8.Valid(data) {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8("无效的 UTF-8 字节序列")
	}
	return true, tynelrt.StringFromUTF8(string(data)), tynelrt.String{}
}

// BytesFromHex 严格解析偶数长度十六进制字符串为 Bytes，失败返回 ok=false。
func BytesFromHex(s tynelrt.String) (bool, *Buffer, tynelrt.String) {
	u := s.Units()
	if len(u)%2 != 0 {
		return false, &Buffer{}, tynelrt.StringFromUTF8("十六进制字符串长度必须为偶数")
	}
	if len(u)/2 > MaxBytes {
		return false, &Buffer{}, tynelrt.StringFromUTF8("十六进制解码结果超过 64 MiB 上限")
	}
	ascii := make([]byte, len(u))
	for i, c := range u {
		if c >= 0x80 {
			return false, &Buffer{}, tynelrt.StringFromUTF8("十六进制字符串包含非法字符")
		}
		ascii[i] = byte(c)
	}
	decoded := make([]byte, len(ascii)/2)
	if _, err := hex.Decode(decoded, ascii); err != nil {
		return false, &Buffer{}, tynelrt.StringFromUTF8("十六进制解析失败：" + err.Error())
	}
	return true, &Buffer{data: decoded}, tynelrt.String{}
}

// BytesToHex 将 Bytes 编码为小写十六进制字符串。
func BytesToHex(b *Buffer) tynelrt.String {
	return tynelrt.StringFromUTF8(hex.EncodeToString(b.Data()))
}

// BytesLen 返回 Bytes 当前字节长度。
func BytesLen(b *Buffer) float64 {
	return float64(len(b.Data()))
}

// BytesGet 读取指定偏移处的无符号字节值 [0, 255]。
func BytesGet(b *Buffer, index float64) float64 {
	data := b.Data()
	i := checkIndex("bytesGet", index, len(data))
	return float64(data[i])
}

// BytesSet 原地写入指定偏移处的无符号字节值 [0, 255]。
func BytesSet(b *Buffer, index, value float64) {
	if b == nil {
		tynelrt.DataError("bytesSet 目标为空缓冲")
	}
	i := checkIndex("bytesSet", index, len(b.data))
	b.data[i] = checkByte("bytesSet", value)
}

// BytesSlice 按 ECMA-262 slice 规则复制 Bytes 子区间为独立新缓冲。
func BytesSlice(b *Buffer, start, end float64) *Buffer {
	data := b.Data()
	from := clampSliceIndex(len(data), start)
	to := clampSliceIndex(len(data), end)
	if to <= from {
		return &Buffer{}
	}
	cp := make([]byte, to-from)
	copy(cp, data[from:to])
	return &Buffer{data: cp}
}

// BytesAppend 向 Bytes 缓冲末尾追加单个字节 [0, 255] 并返回新长度。
func BytesAppend(b *Buffer, value float64) float64 {
	if b == nil {
		tynelrt.DataError("bytesAppend 目标为空缓冲")
	}
	if len(b.data) >= MaxBytes {
		tynelrt.DataError("bytesAppend 长度超过 64 MiB 上限")
	}
	b.data = append(b.data, checkByte("bytesAppend", value))
	return float64(len(b.data))
}

// BytesConcat 拼接两段 Bytes 缓冲为独立新分配的 Bytes。
func BytesConcat(a, b *Buffer) *Buffer {
	da := a.Data()
	db := b.Data()
	if len(da) > MaxBytes-len(db) {
		tynelrt.DataError("bytesConcat 结果长度超过 64 MiB 上限")
	}
	out := make([]byte, len(da)+len(db))
	copy(out, da)
	copy(out[len(da):], db)
	return &Buffer{data: out}
}

// BytesEqual 按内容逐字节比较两段 Bytes 是否相等。
func BytesEqual(a, b *Buffer) bool {
	return bytes.Equal(a.Data(), b.Data())
}

// BytesReadU32LE 从指定字节偏移按小端序读取无符号 32 位整数。
func BytesReadU32LE(b *Buffer, offset float64) float64 {
	data := b.Data()
	off := checkU32Offset("bytesReadU32LE", offset, len(data))
	return float64(binary.LittleEndian.Uint32(data[off : off+4]))
}

// BytesWriteU32LE 向指定字节偏移按小端序写入无符号 32 位整数。
func BytesWriteU32LE(b *Buffer, offset, value float64) {
	if b == nil {
		tynelrt.DataError("bytesWriteU32LE 目标为空缓冲")
	}
	off := checkU32Offset("bytesWriteU32LE", offset, len(b.data))
	binary.LittleEndian.PutUint32(b.data[off:off+4], checkU32("bytesWriteU32LE", value))
}

// BytesReadU32BE 从指定字节偏移按大端序读取无符号 32 位整数。
func BytesReadU32BE(b *Buffer, offset float64) float64 {
	data := b.Data()
	off := checkU32Offset("bytesReadU32BE", offset, len(data))
	return float64(binary.BigEndian.Uint32(data[off : off+4]))
}

func checkU16(label string, val float64) uint16 {
	if math.IsNaN(val) || math.IsInf(val, 0) || val != math.Trunc(val) || val < 0 || val > float64(math.MaxUint16) {
		tynelrt.DataError(label + " 整数值 " + tynelrt.FormatNumber(val) + " 必须是 [0, 65535] 范围内的整数")
	}
	return uint16(val)
}

func checkU16Offset(label string, offset float64, length int) int {
	if length < 2 {
		tynelrt.DataError(label + " 缓冲区长度不足 2 字节")
	}
	if math.IsNaN(offset) || math.IsInf(offset, 0) || offset != math.Trunc(offset) || offset < 0 || offset > float64(length-2) {
		tynelrt.DataError(label + " 偏移 " + tynelrt.FormatNumber(offset) + " 越界")
	}
	return int(offset)
}

// BytesWriteU32BE 向指定字节偏移按大端序写入无符号 32 位整数。
func BytesWriteU32BE(b *Buffer, offset, value float64) {
	if b == nil {
		tynelrt.DataError("bytesWriteU32BE 目标为空缓冲")
	}
	off := checkU32Offset("bytesWriteU32BE", offset, len(b.data))
	binary.BigEndian.PutUint32(b.data[off:off+4], checkU32("bytesWriteU32BE", value))
}

// BytesReadU16LE 从指定字节偏移按小端序读取无符号 16 位整数。
func BytesReadU16LE(b *Buffer, offset float64) float64 {
	data := b.Data()
	off := checkU16Offset("bytesReadU16LE", offset, len(data))
	return float64(binary.LittleEndian.Uint16(data[off : off+2]))
}

// BytesWriteU16LE 向指定字节偏移按小端序写入无符号 16 位整数。
func BytesWriteU16LE(b *Buffer, offset, value float64) {
	if b == nil {
		tynelrt.DataError("bytesWriteU16LE 目标为空缓冲")
	}
	off := checkU16Offset("bytesWriteU16LE", offset, len(b.data))
	binary.LittleEndian.PutUint16(b.data[off:off+2], checkU16("bytesWriteU16LE", value))
}

// BytesReadF32LE 从指定字节偏移按小端序读取 IEEE 754 32 位浮点数。
func BytesReadF32LE(b *Buffer, offset float64) float64 {
	data := b.Data()
	off := checkU32Offset("bytesReadF32LE", offset, len(data))
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(data[off : off+4])))
}

// BytesWriteF32LE 向指定字节偏移按小端序写入 IEEE 754 32 位浮点数。
func BytesWriteF32LE(b *Buffer, offset, value float64) {
	if b == nil {
		tynelrt.DataError("bytesWriteF32LE 目标为空缓冲")
	}
	off := checkU32Offset("bytesWriteF32LE", offset, len(b.data))
	binary.LittleEndian.PutUint32(b.data[off:off+4], math.Float32bits(float32(value)))
}

// BytesEnsureCapacity 原地确保 Bytes 缓冲底层容量至少为 capacity，保留已有字节。
func BytesEnsureCapacity(b *Buffer, capacity float64) {
	if b == nil {
		tynelrt.DataError("bytesEnsureCapacity 目标为空缓冲")
	}
	want := checkNonNegInt("bytesEnsureCapacity 容量", capacity, MaxBytes)
	if cap(b.data) >= want {
		return
	}
	nc := cap(b.data) * 2
	if nc < want {
		nc = want
	}
	if nc > MaxBytes {
		nc = MaxBytes
	}
	grown := make([]byte, len(b.data), nc)
	copy(grown, b.data)
	b.data = grown
}

// BytesReset 原地将 Bytes 缓冲长度清零并保留底层容量。
func BytesReset(b *Buffer) {
	if b == nil {
		tynelrt.DataError("bytesReset 目标为空缓冲")
	}
	b.data = b.data[:0]
}
