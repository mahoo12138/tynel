package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxFrameBytes = 16 << 20

type frameError struct {
	code    int
	message string
}

func (e *frameError) Error() string { return e.message }

// readFrame 读取一条标准的 LSP `Content-Length` 帧；若头部畸形则返回 frameError 以供上层回送标准错误而不崩溃。
func readFrame(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	seenHeader := false

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && !seenHeader && line == "" {
				return nil, io.EOF
			}
			if errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			if !seenHeader {
				// 允许帧间意外多余空行并继续读取下一条。
				continue
			}
			break
		}
		seenHeader = true
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			return nil, &frameError{code: ErrParseError, message: fmt.Sprintf("畸形 LSP 消息头：%q", trimmed)}
		}
		key := strings.TrimSpace(trimmed[:colon])
		val := strings.TrimSpace(trimmed[colon+1:])
		if strings.EqualFold(key, "Content-Length") {
			n, convErr := strconv.Atoi(val)
			if convErr != nil || n < 0 || n > maxFrameBytes {
				return nil, &frameError{code: ErrParseError, message: fmt.Sprintf("非法的 Content-Length：%q", val)}
			}
			contentLength = n
		}
	}

	if contentLength < 0 {
		return nil, &frameError{code: ErrInvalidRequest, message: "缺少必需的 Content-Length 消息头"}
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(r, body); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		return nil, err
	}
	return body, nil
}

func writeFrame(w io.Writer, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(payload))
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}
