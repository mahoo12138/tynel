// Package rtio 提供 Native ABI v1 @tynel/io 的受控标准流读写实现。
package rtio

import (
	"bufio"
	"io"
	"os"
	"sync"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// MaxStdinBytes 是单次标准输入全量读取的 64 MiB 保护上限。
const MaxStdinBytes = 64 << 20

var (
	stdinMu     sync.Mutex
	stdinSource io.Reader = os.Stdin
	stdinBuf    *bufio.Reader
)

func currentStdinReaderLocked() *bufio.Reader {
	if stdinBuf == nil {
		stdinBuf = bufio.NewReader(stdinSource)
	}
	return stdinBuf
}

func withStdinForTest(r io.Reader, fn func()) {
	stdinMu.Lock()
	prevSrc, prevBuf := stdinSource, stdinBuf
	stdinSource = r
	stdinBuf = nil
	stdinMu.Unlock()
	defer func() {
		stdinMu.Lock()
		stdinSource, stdinBuf = prevSrc, prevBuf
		stdinMu.Unlock()
	}()
	fn()
}

func WriteStdout(s tynelrt.String)     { tynelrt.WriteStream(tynelrt.Stdout(), s, false) }
func WriteStdoutLine(s tynelrt.String) { tynelrt.WriteStream(tynelrt.Stdout(), s, true) }
func WriteStderr(s tynelrt.String)     { tynelrt.WriteStream(tynelrt.Stderr(), s, false) }
func WriteStderrLine(s tynelrt.String) { tynelrt.WriteStream(tynelrt.Stderr(), s, true) }

func readAllStdinBytes() ([]byte, error, bool) {
	stdinMu.Lock()
	defer stdinMu.Unlock()
	r := currentStdinReaderLocked()
	data, err := io.ReadAll(io.LimitReader(r, MaxStdinBytes+1))
	if err != nil {
		return nil, err, false
	}
	if len(data) > MaxStdinBytes {
		return nil, nil, true
	}
	return data, nil, false
}

// ReadStdinAll 读取标准输入剩余全部字节并按 UTF-8 解码，返回 IoResult<string>。
func ReadStdinAll() (bool, tynelrt.String, bool, tynelrt.String) {
	data, err, tooLarge := readAllStdinBytes()
	if tooLarge {
		return false, tynelrt.String{}, false, tynelrt.StringFromUTF8("标准输入超过 64 MiB 上限")
	}
	if err != nil {
		return false, tynelrt.String{}, false, tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(string(data)), true, tynelrt.String{}
}

// ReadStdinBytes 读取标准输入剩余全部原始字节，返回 IoResult<Bytes>。
func ReadStdinBytes() (bool, *rtbytes.Buffer, bool, tynelrt.String) {
	data, err, tooLarge := readAllStdinBytes()
	if tooLarge {
		return false, rtbytes.FromSlice(nil), false, tynelrt.StringFromUTF8("标准输入超过 64 MiB 上限")
	}
	if err != nil {
		return false, rtbytes.FromSlice(nil), false, tynelrt.StringFromUTF8(err.Error())
	}
	return true, rtbytes.FromSlice(data), true, tynelrt.String{}
}

// ReadStdinLine 按行读取标准输入（去除行尾 \r\n 或 \n）；EOF 且无剩余字节时返回 eof=true。
func ReadStdinLine() (bool, tynelrt.String, bool, tynelrt.String) {
	stdinMu.Lock()
	defer stdinMu.Unlock()
	r := currentStdinReaderLocked()
	line, err := r.ReadBytes('\n')
	if err == io.EOF && len(line) == 0 {
		return true, tynelrt.String{}, true, tynelrt.String{}
	}
	if err != nil && err != io.EOF {
		return false, tynelrt.String{}, false, tynelrt.StringFromUTF8(err.Error())
	}
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
	}
	return true, tynelrt.StringFromUTF8(string(line)), false, tynelrt.String{}
}
