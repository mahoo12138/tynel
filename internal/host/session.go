package host

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/format"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
)

// SyncFile 描述通过常驻会话同步给前端宿主的一份文件快照（磁盘或未保存缓冲区）。
type SyncFile struct {
	File    string `json:"file"`
	Content string `json:"content"`
}

// SyncParams 是同步工作区快照与包路径映射的参数。
type SyncParams struct {
	Files []SyncFile        `json:"files"`
	Paths map[string]string `json:"paths,omitempty"`
}

// LSPPosition 表示 LSP 0 起始的行列位置（Character 为 UTF-16 code unit）。
type LSPPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// LSPRange 表示 LSP 闭开区间。
type LSPRange struct {
	Start LSPPosition `json:"start"`
	End   LSPPosition `json:"end"`
}

// LSPLocation 表示带源文件路径和 UTF-16 区间的定义/引用位置。
type LSPLocation struct {
	File  string   `json:"file"`
	Range LSPRange `json:"range"`
}

// LSPHover 表示纯数据悬停提示。
type LSPHover struct {
	Contents string    `json:"contents"`
	Range    *LSPRange `json:"range,omitempty"`
}

// LSPDocumentSymbol 表示文档符号大纲节点。
type LSPDocumentSymbol struct {
	Name           string              `json:"name"`
	Detail         string              `json:"detail,omitempty"`
	Kind           int                 `json:"kind"`
	Range          LSPRange            `json:"range"`
	SelectionRange LSPRange            `json:"selectionRange"`
	Children       []LSPDocumentSymbol `json:"children,omitempty"`
}

// LSPCompletionItem 表示补全候选条目。
type LSPCompletionItem struct {
	Label         string `json:"label"`
	Kind          int    `json:"kind,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Documentation string `json:"documentation,omitempty"`
	InsertText    string `json:"insertText,omitempty"`
	SortText      string `json:"sortText,omitempty"`
}

// LSPPrepareRename 表示重命名预检结果。
type LSPPrepareRename struct {
	CanRename   bool      `json:"canRename"`
	Range       *LSPRange `json:"range,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

// LSPTextEdit 表示单文件文本替换。
type LSPTextEdit struct {
	Range   LSPRange `json:"range"`
	NewText string   `json:"newText"`
}

// LSPWorkspaceEdit 表示跨文件工作区文本编辑集合。
type LSPWorkspaceEdit struct {
	Changes map[string][]LSPTextEdit `json:"changes"`
}

// ModuleDiagnostic 表示跨模块检查诊断。
type ModuleDiagnostic struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"endLine,omitempty"`
	EndColumn int    `json:"endColumn,omitempty"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
	Code      string `json:"code"`
	Message   string `json:"message"`
}

// ServeDiagnostics 汇总单文件的三源诊断（TypeScript + 原生能力 + 模块符号）。
type ServeDiagnostics struct {
	File              string                `json:"file"`
	Diagnostics       []pipeline.Diagnostic `json:"diagnostics"`
	Capability        []pipeline.Finding    `json:"capability"`
	ModuleDiagnostics []ModuleDiagnostic    `json:"moduleDiagnostics"`
}

type serveReqEnvelope struct {
	ID     int    `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type serveRespEnvelope struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Session 管理一个长期驻留的 `consumer -serve` 前端宿主子进程，并在子进程异常退出时
// 自动重启并重放已同步的工作区缓冲区与包映射。
type Session struct {
	binaryPath string

	mu       sync.Mutex
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Scanner
	nextID   int
	closed   bool
	restarts int
	lastSync *SyncParams
}

// StartSession 启动受控的常驻前端宿主子进程并建立 NDJSON 会话通道。
func (h *Host) StartSession() (*Session, error) {
	if h == nil || h.Path == "" {
		return nil, diagnostic.New(diagnostic.Environment, "host.no-binary", "前端宿主路径为空")
	}
	s := &Session{binaryPath: h.Path}
	if err := s.spawnLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Session) spawnLocked() error {
	cmd := exec.Command(s.binaryPath, "-serve")
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return diagnostic.New(diagnostic.Internal, "host.session-pipe", "无法创建前端会话标准输入管道").WithDetail(err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return diagnostic.New(diagnostic.Internal, "host.session-pipe", "无法创建前端会话标准输出管道").WithDetail(err.Error())
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return diagnostic.New(diagnostic.Environment, "host.start-failed", "无法启动常驻前端宿主 %s", s.binaryPath).WithDetail(err.Error())
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	s.cmd = cmd
	s.stdin = stdin
	s.stdout = scanner
	return nil
}

func (s *Session) teardownProcessLocked(kill bool) {
	if s.stdin != nil {
		_ = s.stdin.Close()
		s.stdin = nil
	}
	if s.cmd != nil {
		if kill && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.cmd.Wait()
		s.cmd = nil
	}
	s.stdout = nil
}

// PID 返回当前常驻前端子进程 PID（未运行返回 0）。
func (s *Session) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil || s.cmd.Process == nil {
		return 0
	}
	return s.cmd.Process.Pid
}

// RestartCount 返回会话生命周期内自动重启恢复的次数。
func (s *Session) RestartCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restarts
}

// Close 发送 shutdown 并清理常驻子进程；幂等。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.cmd != nil && s.stdin != nil && s.stdout != nil {
		_, _ = s.roundTripLocked("shutdown", map[string]any{})
	}
	s.teardownProcessLocked(false)
	return nil
}

func (s *Session) roundTripLocked(method string, params any) (json.RawMessage, error) {
	if s.cmd == nil || s.stdin == nil || s.stdout == nil {
		return nil, io.EOF
	}
	s.nextID++
	id := s.nextID
	payload, err := json.Marshal(serveReqEnvelope{
		ID:     id,
		Method: method,
		Params: params,
	})
	if err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.session-encode", "序列化会话请求失败").WithDetail(err.Error())
	}
	payload = append(payload, '\n')
	if _, err := s.stdin.Write(payload); err != nil {
		return nil, fmt.Errorf("transport: %w", err)
	}
	if !s.stdout.Scan() {
		if err := s.stdout.Err(); err != nil {
			return nil, fmt.Errorf("transport: %w", err)
		}
		return nil, fmt.Errorf("transport: %w", io.EOF)
	}
	var resp serveRespEnvelope
	if err := json.Unmarshal(s.stdout.Bytes(), &resp); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.session-decode", "解析前端会话响应失败").WithDetail(err.Error())
	}
	if resp.ID != id {
		return nil, diagnostic.New(diagnostic.Internal, "host.session-id-mismatch", "前端会话响应编号不匹配（期望 %d，收到 %d）", id, resp.ID)
	}
	if resp.Error != "" {
		return nil, diagnostic.New(diagnostic.Internal, "host.session-method", "前端会话执行 %s 失败", method).WithDetail(resp.Error)
	}
	return resp.Result, nil
}

func (s *Session) call(method string, params any, out any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return diagnostic.New(diagnostic.Internal, "host.session-closed", "前端常驻会话已关闭")
	}

	const maxAttempts = 3
	for attempt := 0; attempt < maxAttempts; attempt++ {
		raw, err := s.roundTripLocked(method, params)
		if err == nil {
			if out != nil && len(raw) > 0 {
				if uErr := json.Unmarshal(raw, out); uErr != nil {
					return diagnostic.New(diagnostic.Internal, "host.session-decode", "解码 %s 结果失败", method).WithDetail(uErr.Error())
				}
			}
			return nil
		}
		if attempt == maxAttempts-1 || !isTransportErr(err) {
			return err
		}
		// 检测到常驻子进程意外退出：清理死进程、重启并重放上次已同步的工作区缓冲区。
		s.teardownProcessLocked(true)
		if spErr := s.spawnLocked(); spErr != nil {
			return spErr
		}
		s.restarts++
		if method != "sync" && s.lastSync != nil {
			if _, syncErr := s.roundTripLocked("sync", s.lastSync); syncErr != nil {
				continue
			}
		}
	}
	return diagnostic.New(diagnostic.Internal, "host.session-crash", "前端常驻会话连续崩溃，恢复失败")
}

func isTransportErr(err error) bool {
	if err == nil {
		return false
	}
	if err == io.EOF || err == os.ErrClosed {
		return true
	}
	// 非 diagnostic 的 transport error 来自 roundTripLocked 写读管道失败。
	var d *diagnostic.Diagnostic
	if asDiag(err, &d) {
		return false
	}
	return true
}

func asDiag(err error, out **diagnostic.Diagnostic) bool {
	d, ok := err.(*diagnostic.Diagnostic)
	if ok {
		*out = d
		return true
	}
	return false
}

// Sync 同步当前工作区全部内存快照与路径映射到前端会话。
func (s *Session) Sync(params SyncParams) error {
	s.mu.Lock()
	clone := SyncParams{
		Files: append([]SyncFile(nil), params.Files...),
	}
	if len(params.Paths) > 0 {
		clone.Paths = make(map[string]string, len(params.Paths))
		for k, v := range params.Paths {
			clone.Paths[k] = v
		}
	}
	s.lastSync = &clone
	s.mu.Unlock()
	return s.call("sync", clone, nil)
}

// Diagnostics 返回指定文件的三源合并诊断结果。
func (s *Session) Diagnostics(file string) (*ServeDiagnostics, error) {
	var out ServeDiagnostics
	if err := s.call("diagnostics", map[string]string{"file": file}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Hover 返回指定位置的悬停提示。
func (s *Session) Hover(file string, pos LSPPosition) (*LSPHover, error) {
	var out *LSPHover
	err := s.call("hover", map[string]any{"file": file, "position": pos}, &out)
	return out, err
}

// Definition 返回指定位置的跳转定义位置集合。
func (s *Session) Definition(file string, pos LSPPosition) ([]LSPLocation, error) {
	var out []LSPLocation
	err := s.call("definition", map[string]any{"file": file, "position": pos}, &out)
	return out, err
}

// References 返回跨工作区引用位置集合。
func (s *Session) References(file string, pos LSPPosition, includeDecl bool) ([]LSPLocation, error) {
	var out []LSPLocation
	err := s.call("references", map[string]any{
		"file":               file,
		"position":           pos,
		"includeDeclaration": includeDecl,
	}, &out)
	return out, err
}

// DocumentSymbols 返回源文件内的层级符号树。
func (s *Session) DocumentSymbols(file string) ([]LSPDocumentSymbol, error) {
	var out []LSPDocumentSymbol
	err := s.call("documentSymbol", map[string]string{"file": file}, &out)
	return out, err
}

// Completions 返回指定位置的代码补全候选。
func (s *Session) Completions(file string, pos LSPPosition, triggerChar string) ([]LSPCompletionItem, error) {
	var out []LSPCompletionItem
	err := s.call("completion", map[string]any{
		"file":             file,
		"position":         pos,
		"triggerCharacter": triggerChar,
	}, &out)
	return out, err
}

// PrepareRename 检查光标处符号是否可安全重命名。
func (s *Session) PrepareRename(file string, pos LSPPosition) (LSPPrepareRename, error) {
	var out LSPPrepareRename
	err := s.call("prepareRename", map[string]any{"file": file, "position": pos}, &out)
	return out, err
}

// Rename 执行安全重命名，若被拒绝则在 rejected 中给出原因。
func (s *Session) Rename(file string, pos LSPPosition, newName string) (edit *LSPWorkspaceEdit, rejected string, err error) {
	var resp struct {
		Edit     *LSPWorkspaceEdit `json:"edit"`
		Rejected string            `json:"rejected"`
	}
	err = s.call("rename", map[string]any{
		"file":     file,
		"position": pos,
		"newName":  newName,
	}, &resp)
	return resp.Edit, resp.Rejected, err
}

// FormatBatch 实现 format.Engine，在常驻会话内完成格式化而不必每次重启子进程。
func (s *Session) FormatBatch(inputs []format.Input) ([]format.Output, error) {
	if len(inputs) == 0 {
		return []format.Output{}, nil
	}
	var out []format.Output
	if err := s.call("format", inputs, &out); err != nil {
		return nil, err
	}
	return out, nil
}
