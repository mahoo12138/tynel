package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

type server struct {
	tynelBin string
	version  string
	sessions *SessionManager
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8765", "HTTP 监听地址")
	tynelPath := flag.String("tynel", "", "tynel 可执行文件路径（留空则自动探测）")
	noOpen := flag.Bool("no-open", false, "启动后不自动打开浏览器")
	timeout := flag.Duration("timeout", 60*time.Second, "单次运行最大超时时间")
	flag.Parse()

	tynelBin, err := resolveTynelBinary(*tynelPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}

	version := detectVersion(tynelBin)
	srv := &server{
		tynelBin: tynelBin,
		version:  version,
		sessions: NewSessionManager(tynelBin, *timeout),
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "监听 %s 失败: %v\n", *addr, err)
		os.Exit(1)
	}

	url := "http://" + ln.Addr().String()
	httpServer := &http.Server{
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		srv.sessions.StopAll()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	}()

	fmt.Printf("Tynel Playground 已启动: %s\n", url)
	fmt.Printf("编译器: %s (%s)\n", tynelBin, version)
	fmt.Println("按 Ctrl+C 停止服务")

	if !*noOpen {
		go openBrowser(url)
	}

	if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "HTTP 服务异常: %v\n", err)
		os.Exit(1)
	}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/check", s.handleCheck)
	mux.HandleFunc("POST /api/fmt", s.handleFmt)
	mux.HandleFunc("POST /api/run", s.handleRun)
	mux.HandleFunc("GET /api/sessions/{id}/events", s.handleEvents)
	mux.HandleFunc("POST /api/sessions/{id}/stdin", s.handleStdin)
	mux.HandleFunc("POST /api/sessions/{id}/eof", s.handleEOF)
	mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStop)
	return mux
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(webFS, "web/index.html")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.version,
		"presets": defaultPresets,
	})
}

type workspaceRequest struct {
	Code  string            `json:"code"`
	Entry string            `json:"entry"`
	Files map[string]string `json:"files"`
}

func (s *server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req workspaceRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "请求格式无效"})
		return
	}

	normFiles, normEntry, err := normalizeWorkspaceFiles(req.Files, req.Code, req.Entry)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": err.Error()})
		return
	}

	tmpDir, srcPath, err := writeWorkspaceDir("tynel-check-*", normFiles, normEntry)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "output": err.Error()})
		return
	}
	defer os.RemoveAll(tmpDir)

	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.tynelBin, "check", "--root", tmpDir, srcPath)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	durationMs := time.Since(start).Milliseconds()

	combined := cleanTempPaths(outBuf.String()+errBuf.String(), tmpDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         err == nil,
		"output":     combined,
		"durationMs": durationMs,
	})
}

func (s *server) handleFmt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.tynelBin, "fmt", "--stdin")
	cmd.Stdin = strings.NewReader(req.Code)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "code": outBuf.String()})
}

func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	var req workspaceRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式无效"})
		return
	}
	normFiles, normEntry, err := normalizeWorkspaceFiles(req.Files, req.Code, req.Entry)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	sess, err := s.sessions.Start(context.Background(), normFiles, normEntry)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessionId": sess.ID})
}

func (s *server) handleEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.sessions.Get(id)
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	history, ch, closed := sess.subscribe()
	if ch != nil {
		defer sess.unsubscribe(ch)
	}

	send := func(ev SessionEvent) bool {
		payload, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	for _, ev := range history {
		if !send(ev) {
			return
		}
	}
	if closed || ch == nil {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !send(ev) {
				return
			}
		}
	}
}

func (s *server) handleStdin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.sessions.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "会话不存在"})
		return
	}
	var req struct {
		Data string `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	if err := sess.WriteStdin(req.Data); err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleEOF(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.sessions.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "会话不存在"})
		return
	}
	if err := sess.CloseStdin(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.sessions.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "会话不存在"})
		return
	}
	sess.Stop()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func resolveTynelBinary(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", fmt.Errorf("找不到指定的 tynel 可执行文件: %s", abs)
		}
		return abs, nil
	}

	binName := "tynel"
	if runtime.GOOS == "windows" {
		binName = "tynel.exe"
	}

	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, binName),
			filepath.Join(exeDir, "..", "bin", binName),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		dir := cwd
		for i := 0; i < 6; i++ {
			candidates = append(candidates, filepath.Join(dir, "bin", binName))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, nil
			}
			return c, nil
		}
	}

	if pathBin, err := exec.LookPath(binName); err == nil {
		return pathBin, nil
	}
	return "", errors.New("未找到 tynel 可执行文件，请先构建 bin/tynel 或使用 --tynel 指定路径")
}

func detectVersion(tynelBin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, tynelBin, "version").Output()
	if err != nil {
		return "unknown"
	}
	firstLine := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	return strings.TrimSpace(firstLine)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
