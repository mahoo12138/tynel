package lsp

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Mahoo12138/tynel/compiler/source"
)

// ByteOffsetToUTF16Position 将源码快照中的 UTF-8 字节偏移精确转换为 LSP 0 起始 UTF-16 位置。
// 对中文与 emoji 代理对（4 字节 UTF-8 → 2 个 UTF-16 code unit）按规范计数。
func ByteOffsetToUTF16Position(snap *source.Snapshot, offset int) Position {
	if snap == nil {
		return Position{}
	}
	size := snap.Size()
	if offset < 0 {
		offset = 0
	}
	if offset > size {
		offset = size
	}
	data := snap.Bytes()
	for offset > 0 && offset < len(data) && !utf8.RuneStart(data[offset]) {
		offset--
	}

	pos, err := snap.Position(offset)
	if err != nil || pos.Line < 1 {
		return Position{}
	}
	lineText, err := snap.LineText(pos.Line)
	if err != nil {
		return Position{Line: pos.Line - 1, Character: 0}
	}

	// pos.Column 是 1 起始的 Unicode 码点序号；累加前 pos.Column-1 个码点的 UTF-16 长度。
	targetRunes := pos.Column - 1
	utf16Col := 0
	runeIdx := 0
	for _, r := range lineText {
		if runeIdx >= targetRunes {
			break
		}
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		utf16Col += n
		runeIdx++
	}
	return Position{
		Line:      pos.Line - 1,
		Character: utf16Col,
	}
}

// UTF16PositionToByteOffset 将 LSP 0 起始 UTF-16 位置转换回快照中的 UTF-8 字节偏移。
func UTF16PositionToByteOffset(snap *source.Snapshot, pos Position) int {
	if snap == nil {
		return 0
	}
	if pos.Line < 0 {
		return 0
	}
	lineCount := snap.LineCount()
	if pos.Line >= lineCount {
		return snap.Size()
	}

	lineStart, err := snap.Offset(source.Position{Line: pos.Line + 1, Column: 1})
	if err != nil {
		return snap.Size()
	}
	lineText, err := snap.LineText(pos.Line + 1)
	if err != nil {
		return lineStart
	}
	if pos.Character <= 0 {
		return lineStart
	}

	utf16Consumed := 0
	byteInLine := 0
	for byteInLine < len(lineText) && utf16Consumed < pos.Character {
		r, size := utf8.DecodeRuneInString(lineText[byteInLine:])
		uLen := utf16.RuneLen(r)
		if uLen < 0 {
			uLen = 1
		}
		utf16Consumed += uLen
		byteInLine += size
	}
	return lineStart + byteInLine
}

// ByteRangeToLSPRange 把 UTF-8 字节区间转换为 LSP UTF-16 Range。
func ByteRangeToLSPRange(snap *source.Snapshot, start, length int) Range {
	if snap == nil {
		return Range{}
	}
	if length < 0 {
		length = 0
	}
	endOffset := start + length
	if endOffset > snap.Size() {
		endOffset = snap.Size()
	}
	s := ByteOffsetToUTF16Position(snap, start)
	e := ByteOffsetToUTF16Position(snap, endOffset)
	if e.Line < s.Line || (e.Line == s.Line && e.Character < s.Character) {
		e = s
	}
	return Range{Start: s, End: e}
}

// LineColToLSPRange 把 compiler/source 的 1 起始 Unicode 码点行列转换为 LSP UTF-16 Range。
// 用于将 capability / modules 的诊断精确定位在包含中文或 emoji 的源码行中。
func LineColToLSPRange(snap *source.Snapshot, line, col int) Range {
	if snap == nil {
		return Range{}
	}
	if line < 1 {
		line = 1
	}
	if line > snap.LineCount() {
		line = snap.LineCount()
	}
	if col < 1 {
		col = 1
	}
	offset, err := snap.Offset(source.Position{Line: line, Column: col})
	if err != nil {
		// 若列号超过该行尾，回退至该行最后一个可用位置。
		if lineText, lErr := snap.LineText(line); lErr == nil {
			maxCol := utf8.RuneCountInString(lineText) + 1
			if off2, err2 := snap.Offset(source.Position{Line: line, Column: maxCol}); err2 == nil {
				offset = off2
			}
		}
	}
	start := ByteOffsetToUTF16Position(snap, offset)

	// 尝试高亮光标处完整记号宽度，提升编辑器下划线可读性。
	data := snap.Bytes()
	endOffset := offset
	for endOffset < len(data) {
		r, sz := utf8.DecodeRune(data[endOffset:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
			break
		}
		endOffset += sz
	}
	if endOffset == offset && offset < len(data) && data[offset] != '\n' && data[offset] != '\r' {
		_, sz := utf8.DecodeRune(data[offset:])
		endOffset += sz
	}
	end := ByteOffsetToUTF16Position(snap, endOffset)
	return Range{Start: start, End: end}
}

// utf16PositionToByteOffsetInString 直接在字符串上将 0 起始 UTF-16 位置转换为 UTF-8 字节偏移，
// 避免在 ApplyContentChanges 的每次增量编辑中重建完整 source.Snapshot。
func utf16PositionToByteOffsetInString(s string, pos Position) int {
	if pos.Line < 0 {
		return 0
	}
	lineStart := 0
	for line := 0; line < pos.Line; line++ {
		nl := strings.IndexByte(s[lineStart:], '\n')
		if nl < 0 {
			return len(s)
		}
		lineStart += nl + 1
	}
	if pos.Character <= 0 {
		return lineStart
	}
	lineEnd := len(s)
	if nl := strings.IndexByte(s[lineStart:], '\n'); nl >= 0 {
		lineEnd = lineStart + nl
	}
	if lineEnd > lineStart && s[lineEnd-1] == '\r' {
		lineEnd--
	}

	lineText := s[lineStart:lineEnd]
	utf16Consumed := 0
	byteInLine := 0
	for byteInLine < len(lineText) && utf16Consumed < pos.Character {
		if lineText[byteInLine] < utf8.RuneSelf {
			utf16Consumed++
			byteInLine++
			continue
		}
		r, size := utf8.DecodeRuneInString(lineText[byteInLine:])
		uLen := utf16.RuneLen(r)
		if uLen < 0 {
			uLen = 1
		}
		utf16Consumed += uLen
		byteInLine += size
	}
	return lineStart + byteInLine
}

// ApplyContentChanges 按顺序对内存文本应用全量或 UTF-16 增量编辑。
func ApplyContentChanges(text string, changes []TextDocumentContentChangeEvent) (string, error) {
	current := text
	for _, ch := range changes {
		if ch.Range == nil {
			current = ch.Text
			continue
		}
		start := utf16PositionToByteOffsetInString(current, ch.Range.Start)
		end := utf16PositionToByteOffsetInString(current, ch.Range.End)
		if start > end {
			start, end = end, start
		}
		if start < 0 {
			start = 0
		}
		if end > len(current) {
			end = len(current)
		}
		current = current[:start] + ch.Text + current[end:]
	}
	return current, nil
}

// FilePathToURI 将本地文件绝对路径编码为规范 `file://` URI。
func FilePathToURI(filePath string) string {
	slash := filepath.ToSlash(filepath.Clean(filePath))
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

// URIToFilePath 将 `file://` URI 解码为规范绝对路径，并沿已有父目录展开符号链接。
func URIToFilePath(rawURI string) (string, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return "", fmt.Errorf("无效 URI %q：%w", rawURI, err)
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("不支持的 URI 协议 %q；仅支持 file://", u.Scheme)
	}
	p := filepath.FromSlash(u.Path)
	if p == "" {
		return "", fmt.Errorf("URI %q 缺少路径", rawURI)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.ToSlash(filepath.Clean(real)), nil
	}
	parent := filepath.Dir(abs)
	if realParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.ToSlash(filepath.Clean(filepath.Join(realParent, filepath.Base(abs)))), nil
	}
	return filepath.ToSlash(filepath.Clean(abs)), nil
}
