package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type SessionEvent struct {
	Type      string `json:"type"`
	Data      string `json:"data,omitempty"`
	Status    string `json:"status,omitempty"`
	ExitCode  int    `json:"exitCode,omitempty"`
	CompileMs int64  `json:"compileMs,omitempty"`
	RunMs     int64  `json:"runMs,omitempty"`
	HasCode   bool   `json:"hasCode,omitempty"`
}

type Session struct {
	ID string

	mu      sync.Mutex
	events  []SessionEvent
	subs    map[chan SessionEvent]struct{}
	closed  bool
	stdin   io.WriteCloser
	cancel  context.CancelFunc
	tmpDir  string
	started time.Time
}

func (s *Session) emit(ev SessionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.events = append(s.events, ev)
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Session) closeStream() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	for ch := range s.subs {
		close(ch)
	}
	s.subs = nil
}

func (s *Session) subscribe() ([]SessionEvent, chan SessionEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	history := make([]SessionEvent, len(s.events))
	copy(history, s.events)
	if s.closed {
		return history, nil, true
	}
	ch := make(chan SessionEvent, 256)
	if s.subs == nil {
		s.subs = make(map[chan SessionEvent]struct{})
	}
	s.subs[ch] = struct{}{}
	return history, ch, false
}

func (s *Session) unsubscribe(ch chan SessionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs != nil {
		delete(s.subs, ch)
	}
}

func (s *Session) setStdin(w io.WriteCloser) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stdin = w
}

func (s *Session) WriteStdin(data string) error {
	s.mu.Lock()
	w := s.stdin
	s.mu.Unlock()
	if w == nil {
		return errors.New("当前没有可写入的标准输入流")
	}
	_, err := io.WriteString(w, data)
	return err
}

func (s *Session) CloseStdin() error {
	s.mu.Lock()
	w := s.stdin
	s.stdin = nil
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	return w.Close()
}

func (s *Session) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	w := s.stdin
	s.stdin = nil
	s.mu.Unlock()
	if w != nil {
		_ = w.Close()
	}
	if cancel != nil {
		cancel()
	}
}

type SessionManager struct {
	tynelBin string
	timeout  time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
}

func NewSessionManager(tynelBin string, timeout time.Duration) *SessionManager {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &SessionManager{
		tynelBin: tynelBin,
		timeout:  timeout,
		sessions: make(map[string]*Session),
	}
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m *SessionManager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

func (m *SessionManager) StopAll() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	for _, s := range list {
		s.Stop()
	}
}

func normalizeWorkspaceFiles(files map[string]string, code, entry string) (map[string]string, string, error) {
	out := make(map[string]string)
	if len(files) == 0 {
		out["main.ts"] = code
		return out, "main.ts", nil
	}
	for name, content := range files {
		clean, err := sanitizeRelPath(name)
		if err != nil {
			return nil, "", err
		}
		out[clean] = content
	}
	if entry == "" {
		if _, ok := out["main.ts"]; ok {
			entry = "main.ts"
		} else {
			for k := range out {
				entry = k
				break
			}
		}
	} else {
		var err error
		entry, err = sanitizeRelPath(entry)
		if err != nil {
			return nil, "", err
		}
	}
	if _, ok := out[entry]; !ok {
		return nil, "", fmt.Errorf("入口文件不存在: %s", entry)
	}
	return out, entry, nil
}

func sanitizeRelPath(raw string) (string, error) {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	clean := path.Clean(p)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("非法文件名: %q", raw)
	}
	return clean, nil
}

func writeWorkspaceDir(prefix string, files map[string]string, entry string) (string, string, error) {
	tmpDir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", "", fmt.Errorf("创建临时目录失败: %w", err)
	}
	for rel, content := range files {
		target := filepath.Join(tmpDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", "", fmt.Errorf("创建目录失败: %w", err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", "", fmt.Errorf("写入文件 %s 失败: %w", rel, err)
		}
	}
	return tmpDir, filepath.Join(tmpDir, filepath.FromSlash(entry)), nil
}

func (m *SessionManager) Start(parent context.Context, files map[string]string, entry string) (*Session, error) {
	normFiles, normEntry, err := normalizeWorkspaceFiles(files, "", entry)
	if err != nil {
		return nil, err
	}
	tmpDir, srcPath, err := writeWorkspaceDir("tynel-playground-*", normFiles, normEntry)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(parent, m.timeout)
	s := &Session{
		ID:      newSessionID(),
		cancel:  cancel,
		tmpDir:  tmpDir,
		started: time.Now(),
	}

	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	go m.execute(ctx, s, srcPath)
	return s, nil
}

func (m *SessionManager) execute(ctx context.Context, s *Session, srcPath string) {
	defer func() {
		s.CloseStdin()
		s.Stop()
		s.closeStream()
		_ = os.RemoveAll(s.tmpDir)
		go func(id string) {
			time.Sleep(5 * time.Minute)
			m.mu.Lock()
			delete(m.sessions, id)
			m.mu.Unlock()
		}(s.ID)
	}()

	s.emit(SessionEvent{Type: "status", Status: "compiling"})
	compileStart := time.Now()

	binName := "app"
	if runtime.GOOS == "windows" {
		binName = "app.exe"
	}
	outBin := filepath.Join(s.tmpDir, binName)

	buildCmd := exec.CommandContext(ctx, m.tynelBin, "build", "--root", s.tmpDir, "-o", outBin, srcPath)
	var buildOut, buildErr bytes.Buffer
	buildCmd.Stdout = &buildOut
	buildCmd.Stderr = &buildErr

	err := buildCmd.Run()
	compileMs := time.Since(compileStart).Milliseconds()

	if err != nil {
		if ctx.Err() == context.Canceled {
			s.emit(SessionEvent{Type: "stderr", Data: "编译已取消\n"})
			s.emit(SessionEvent{Type: "done", Status: "stopped", ExitCode: -1, HasCode: true, CompileMs: compileMs})
			return
		}
		if ctx.Err() == context.DeadlineExceeded {
			s.emit(SessionEvent{Type: "stderr", Data: "编译超时\n"})
			s.emit(SessionEvent{Type: "done", Status: "timeout", ExitCode: -1, HasCode: true, CompileMs: compileMs})
			return
		}
		diagText := cleanTempPaths(buildErr.String(), s.tmpDir)
		if strings.TrimSpace(diagText) == "" {
			diagText = cleanTempPaths(buildOut.String(), s.tmpDir)
		}
		if strings.TrimSpace(diagText) == "" {
			diagText = err.Error() + "\n"
		}
		s.emit(SessionEvent{Type: "stderr", Data: diagText})
		code := 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		s.emit(SessionEvent{Type: "done", Status: "compile_error", ExitCode: code, HasCode: true, CompileMs: compileMs})
		return
	}

	s.emit(SessionEvent{Type: "status", Status: "running", CompileMs: compileMs})
	runStart := time.Now()

	runCmd := exec.CommandContext(ctx, outBin)
	runCmd.Dir = s.tmpDir

	stdinPipe, err := runCmd.StdinPipe()
	if err != nil {
		s.emit(SessionEvent{Type: "stderr", Data: fmt.Sprintf("创建标准输入管道失败: %v\n", err)})
		s.emit(SessionEvent{Type: "done", Status: "error", ExitCode: -1, HasCode: true, CompileMs: compileMs})
		return
	}
	stdoutPipe, err := runCmd.StdoutPipe()
	if err != nil {
		s.emit(SessionEvent{Type: "stderr", Data: fmt.Sprintf("创建标准输出管道失败: %v\n", err)})
		s.emit(SessionEvent{Type: "done", Status: "error", ExitCode: -1, HasCode: true, CompileMs: compileMs})
		return
	}
	stderrPipe, err := runCmd.StderrPipe()
	if err != nil {
		s.emit(SessionEvent{Type: "stderr", Data: fmt.Sprintf("创建标准错误管道失败: %v\n", err)})
		s.emit(SessionEvent{Type: "done", Status: "error", ExitCode: -1, HasCode: true, CompileMs: compileMs})
		return
	}

	if err := runCmd.Start(); err != nil {
		s.emit(SessionEvent{Type: "stderr", Data: fmt.Sprintf("启动程序失败: %v\n", err)})
		s.emit(SessionEvent{Type: "done", Status: "error", ExitCode: -1, HasCode: true, CompileMs: compileMs})
		return
	}
	s.setStdin(stdinPipe)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		streamPipe(stdoutPipe, func(chunk string) {
			s.emit(SessionEvent{Type: "stdout", Data: chunk})
		})
	}()
	go func() {
		defer wg.Done()
		streamPipe(stderrPipe, func(chunk string) {
			s.emit(SessionEvent{Type: "stderr", Data: chunk})
		})
	}()

	wg.Wait()
	waitErr := runCmd.Wait()
	runMs := time.Since(runStart).Milliseconds()
	s.CloseStdin()

	if ctx.Err() == context.Canceled {
		s.emit(SessionEvent{Type: "done", Status: "stopped", ExitCode: -1, HasCode: true, CompileMs: compileMs, RunMs: runMs})
		return
	}
	if ctx.Err() == context.DeadlineExceeded {
		s.emit(SessionEvent{Type: "stderr", Data: fmt.Sprintf("\n运行超时（限制 %s）\n", m.timeout)})
		s.emit(SessionEvent{Type: "done", Status: "timeout", ExitCode: -1, HasCode: true, CompileMs: compileMs, RunMs: runMs})
		return
	}

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
			s.emit(SessionEvent{Type: "stderr", Data: waitErr.Error() + "\n"})
		}
	}
	s.emit(SessionEvent{Type: "done", Status: "exited", ExitCode: exitCode, HasCode: true, CompileMs: compileMs, RunMs: runMs})
}

func streamPipe(r io.Reader, onChunk func(string)) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			onChunk(string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}

func cleanTempPaths(text, tmpDir string) string {
	cleaned := text
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil && resolved != tmpDir {
		cleaned = strings.ReplaceAll(cleaned, resolved+string(filepath.Separator), "")
	}
	cleaned = strings.ReplaceAll(cleaned, tmpDir+string(filepath.Separator), "")
	return cleaned
}
