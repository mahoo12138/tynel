package debuginfo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ServeDAP 在标准输入/输出（或测试管道）上运行遵循 Content-Length 帧协议的
// 最小 Debug Adapter Protocol 服务端。
func ServeDAP(ctx context.Context, r io.Reader, w io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s := &dapServer{
		reader: bufio.NewReader(r),
		writer: w,
	}
	return s.serve(ctx)
}

type dapEnvelope struct {
	Seq       int64           `json:"seq"`
	Type      string          `json:"type"`
	Command   string          `json:"command,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type dapResponse struct {
	Seq        int64  `json:"seq"`
	Type       string `json:"type"`
	RequestSeq int64  `json:"request_seq"`
	Success    bool   `json:"success"`
	Command    string `json:"command"`
	Message    string `json:"message,omitempty"`
	Body       any    `json:"body,omitempty"`
}

type dapEvent struct {
	Seq   int64  `json:"seq"`
	Type  string `json:"type"`
	Event string `json:"event"`
	Body  any    `json:"body,omitempty"`
}

type dapBreakpoint struct {
	ID       int    `json:"id"`
	Verified bool   `json:"verified"`
	Message  string `json:"message,omitempty"`
	Source   *struct {
		Name string `json:"name,omitempty"`
		Path string `json:"path,omitempty"`
	} `json:"source,omitempty"`
	Line                 int    `json:"line,omitempty"`
	InstructionReference string `json:"instructionReference,omitempty"`
	addr                 uint64
}

type dapStopFrame struct {
	Name   string
	Symbol string
	File   string
	Line   int
	Addr   uint64
	Fn     *FunctionInfo
}

type dapServer struct {
	reader      *bufio.Reader
	writer      io.Writer
	writeMu     sync.Mutex
	seq         int64
	initialized bool
	disconnected bool

	program        string
	args           []string
	cwd            string
	stopOnEntry    bool
	noDebug        bool
	timeout        time.Duration
	dwarf          *DWARFData
	report         *InspectReport
	nextBPID       int
	lineBPs        []dapBreakpoint
	funcBPs        []dapBreakpoint
	stoppedFrame   *dapStopFrame
	hasRun         bool
}

func (s *dapServer) nextSeq() int64 {
	s.seq++
	return s.seq
}

func (s *dapServer) sendJSON(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(payload))
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := io.WriteString(s.writer, header); err != nil {
		return err
	}
	_, err = s.writer.Write(payload)
	return err
}

func (s *dapServer) respondOK(reqSeq int64, cmd string, body any) error {
	return s.sendJSON(dapResponse{
		Seq:        s.nextSeq(),
		Type:       "response",
		RequestSeq: reqSeq,
		Success:    true,
		Command:    cmd,
		Body:       body,
	})
}

func (s *dapServer) respondErr(reqSeq int64, cmd, msg string) error {
	return s.sendJSON(dapResponse{
		Seq:        s.nextSeq(),
		Type:       "response",
		RequestSeq: reqSeq,
		Success:    false,
		Command:    cmd,
		Message:    msg,
	})
}

func (s *dapServer) emitEvent(event string, body any) error {
	return s.sendJSON(dapEvent{
		Seq:   s.nextSeq(),
		Type:  "event",
		Event: event,
		Body:  body,
	})
}

func readDAPFrame(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			break
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			return nil, fmt.Errorf("无效 DAP 消息头 %q", trimmed)
		}
		if strings.EqualFold(strings.TrimSpace(key), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil || n < 0 {
				return nil, fmt.Errorf("无效 Content-Length %q", val)
			}
			contentLength = n
		}
	}
	if contentLength < 0 {
		return nil, fmt.Errorf("缺少 Content-Length 头")
	}
	buf := make([]byte, contentLength)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (s *dapServer) serve(ctx context.Context) error {
	for !s.disconnected {
		if err := ctx.Err(); err != nil {
			return nil
		}
		payload, err := readDAPFrame(s.reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			_ = s.emitEvent("output", map[string]any{
				"category": "stderr",
				"output":   fmt.Sprintf("DAP 帧错误：%v\n", err),
			})
			return err
		}
		var env dapEnvelope
		if err := json.Unmarshal(payload, &env); err != nil {
			_ = s.respondErr(0, "", fmt.Sprintf("非法 JSON 请求：%v", err))
			continue
		}
		if env.Type != "request" {
			_ = s.respondErr(env.Seq, env.Command, fmt.Sprintf("不支持的消息类型 %q", env.Type))
			continue
		}
		if err := s.handleRequest(ctx, env); err != nil {
			return err
		}
	}
	return nil
}

func (s *dapServer) handleRequest(ctx context.Context, env dapEnvelope) error {
	if !s.initialized && env.Command != "initialize" && env.Command != "disconnect" {
		return s.respondErr(env.Seq, env.Command, "DAP 尚未完成 initialize 握手")
	}

	switch env.Command {
	case "initialize":
		s.initialized = true
		if err := s.respondOK(env.Seq, "initialize", map[string]any{
			"supportsConfigurationDoneRequest": true,
			"supportsFunctionBreakpoints":      true,
			"supportsTerminateRequest":         true,
		}); err != nil {
			return err
		}
		return s.emitEvent("initialized", map[string]any{})

	case "launch":
		return s.handleLaunch(env)

	case "setBreakpoints":
		return s.handleSetBreakpoints(env)

	case "setFunctionBreakpoints":
		return s.handleSetFunctionBreakpoints(env)

	case "configurationDone":
		return s.handleConfigurationDone(ctx, env)

	case "threads":
		return s.respondOK(env.Seq, "threads", map[string]any{
			"threads": []map[string]any{{"id": 1, "name": "main"}},
		})

	case "stackTrace":
		return s.handleStackTrace(env)

	case "scopes":
		var args struct {
			FrameID int `json:"frameId"`
		}
		_ = json.Unmarshal(env.Arguments, &args)
		if args.FrameID == 0 {
			args.FrameID = 1
		}
		scopes := []map[string]any{
			{"name": "Locals", "variablesReference": args.FrameID*10 + 1, "expensive": false},
			{"name": "Arguments", "variablesReference": args.FrameID*10 + 2, "expensive": false},
		}
		return s.respondOK(env.Seq, "scopes", map[string]any{"scopes": scopes})

	case "variables":
		return s.handleVariables(env)

	case "continue":
		if err := s.respondOK(env.Seq, "continue", map[string]any{"allThreadsContinued": true}); err != nil {
			return err
		}
		return s.runProgram(ctx)

	case "terminate":
		if err := s.respondOK(env.Seq, "terminate", nil); err != nil {
			return err
		}
		return s.emitEvent("terminated", map[string]any{})

	case "disconnect":
		s.disconnected = true
		return s.respondOK(env.Seq, "disconnect", nil)

	default:
		return s.respondErr(env.Seq, env.Command, fmt.Sprintf("未知 DAP 命令 %q", env.Command))
	}
}

func (s *dapServer) handleLaunch(env dapEnvelope) error {
	var args struct {
		Program        string   `json:"program"`
		Args           []string `json:"args"`
		Cwd            string   `json:"cwd"`
		StopOnEntry    bool     `json:"stopOnEntry"`
		NoDebug        bool     `json:"noDebug"`
		AllowOptimized bool     `json:"allowOptimized"`
		DebuggerPath   string   `json:"debuggerPath"`
		TimeoutMs      int      `json:"timeoutMs"`
	}
	if err := json.Unmarshal(env.Arguments, &args); err != nil {
		return s.respondErr(env.Seq, "launch", fmt.Sprintf("launch 参数无效：%v", err))
	}
	if strings.TrimSpace(args.Program) == "" {
		return s.respondErr(env.Seq, "launch", "launch 缺少 program 路径")
	}

	rep, err := Inspect(args.Program, InspectOptions{
		RequireDebug: !args.AllowOptimized && !args.NoDebug,
		DebuggerPath: args.DebuggerPath,
	})
	if err != nil {
		return s.respondErr(env.Seq, "launch", err.Error())
	}
	dw, err := LoadDWARF(args.Program)
	if err != nil {
		return s.respondErr(env.Seq, "launch", err.Error())
	}

	s.program = args.Program
	s.args = append([]string(nil), args.Args...)
	s.cwd = args.Cwd
	s.stopOnEntry = args.StopOnEntry
	s.noDebug = args.NoDebug
	s.timeout = 15 * time.Second
	if args.TimeoutMs > 0 {
		s.timeout = time.Duration(args.TimeoutMs) * time.Millisecond
	}
	s.report = rep
	s.dwarf = dw
	s.hasRun = false
	s.stoppedFrame = nil
	return s.respondOK(env.Seq, "launch", nil)
}

func (s *dapServer) handleSetBreakpoints(env dapEnvelope) error {
	if s.dwarf == nil {
		return s.respondErr(env.Seq, "setBreakpoints", "尚未执行 launch")
	}
	var args struct {
		Source struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"source"`
		Breakpoints []struct {
			Line int `json:"line"`
		} `json:"breakpoints"`
	}
	if err := json.Unmarshal(env.Arguments, &args); err != nil {
		return s.respondErr(env.Seq, "setBreakpoints", fmt.Sprintf("setBreakpoints 参数无效：%v", err))
	}
	srcHint := args.Source.Path
	if srcHint == "" {
		srcHint = args.Source.Name
	}

	out := make([]dapBreakpoint, 0, len(args.Breakpoints))
	for _, reqBP := range args.Breakpoints {
		s.nextBPID++
		bp := dapBreakpoint{
			ID:   s.nextBPID,
			Line: reqBP.Line,
		}
		if file, addr, ok := s.dwarf.LookupLine(srcHint, reqBP.Line); ok {
			bp.Verified = true
			bp.Line = reqBP.Line
			bp.addr = addr
			bp.InstructionReference = FormatAddress(addr)
			bp.Source = &struct {
				Name string `json:"name,omitempty"`
				Path string `json:"path,omitempty"`
			}{
				Name: path.Base(file),
				Path: file,
			}
		} else {
			bp.Message = fmt.Sprintf("在 DWARF 行号表中未找到 %s:%d", srcHint, reqBP.Line)
		}
		out = append(out, bp)
	}
	s.lineBPs = out
	return s.respondOK(env.Seq, "setBreakpoints", map[string]any{"breakpoints": out})
}

func (s *dapServer) handleSetFunctionBreakpoints(env dapEnvelope) error {
	if s.dwarf == nil {
		return s.respondErr(env.Seq, "setFunctionBreakpoints", "尚未执行 launch")
	}
	var args struct {
		Breakpoints []struct {
			Name string `json:"name"`
		} `json:"breakpoints"`
	}
	if err := json.Unmarshal(env.Arguments, &args); err != nil {
		return s.respondErr(env.Seq, "setFunctionBreakpoints", fmt.Sprintf("setFunctionBreakpoints 参数无效：%v", err))
	}
	out := make([]dapBreakpoint, 0, len(args.Breakpoints))
	for _, reqBP := range args.Breakpoints {
		s.nextBPID++
		bp := dapBreakpoint{ID: s.nextBPID}
		if fn := s.findFunctionByName(reqBP.Name); fn != nil {
			bp.Verified = true
			bp.Line = fn.Line
			bp.addr = fn.lowPCNum
			if fn.LowPC != "" {
				bp.InstructionReference = fn.LowPC
			}
			if fn.File != "" {
				bp.Source = &struct {
					Name string `json:"name,omitempty"`
					Path string `json:"path,omitempty"`
				}{Name: path.Base(fn.File), Path: fn.File}
			}
		} else {
			bp.Message = fmt.Sprintf("在 DWARF 函数表中未找到 %q", reqBP.Name)
		}
		out = append(out, bp)
	}
	s.funcBPs = out
	return s.respondOK(env.Seq, "setFunctionBreakpoints", map[string]any{"breakpoints": out})
}

func (s *dapServer) findFunctionByName(name string) *FunctionInfo {
	for i := range s.dwarf.Functions {
		fn := &s.dwarf.Functions[i]
		if fn.Kind == KindUser && (fn.TynelName == name || fn.Symbol == name) {
			return fn
		}
	}
	for i := range s.dwarf.Functions {
		fn := &s.dwarf.Functions[i]
		if fn.TynelName == name || fn.Symbol == name {
			return fn
		}
	}
	return nil
}

func (s *dapServer) handleConfigurationDone(ctx context.Context, env dapEnvelope) error {
	if s.dwarf == nil {
		return s.respondErr(env.Seq, "configurationDone", "尚未执行 launch")
	}
	if err := s.respondOK(env.Seq, "configurationDone", nil); err != nil {
		return err
	}

	if s.noDebug {
		return s.runProgram(ctx)
	}

	if !s.stopOnEntry {
		for _, bp := range append(append([]dapBreakpoint(nil), s.lineBPs...), s.funcBPs...) {
			if !bp.Verified {
				continue
			}
			fn := s.dwarf.findFunctionByPC(bp.addr)
			name := "<breakpoint>"
			file := ""
			if bp.Source != nil {
				file = bp.Source.Path
			}
			if fn != nil {
				name = fn.TynelName
				if file == "" {
					file = fn.File
				}
			}
			s.stoppedFrame = &dapStopFrame{
				Name:   name,
				Symbol: symbolOf(fn),
				File:   file,
				Line:   bp.Line,
				Addr:   bp.addr,
				Fn:     fn,
			}
			return s.emitEvent("stopped", map[string]any{
				"reason":            "breakpoint",
				"threadId":          1,
				"hitBreakpointIds":  []int{bp.ID},
				"allThreadsStopped": true,
			})
		}
		return s.runProgram(ctx)
	}

	entryFn := s.pickEntryFunction()
	if entryFn != nil {
		s.stoppedFrame = &dapStopFrame{
			Name:   entryFn.TynelName,
			Symbol: entryFn.Symbol,
			File:   entryFn.File,
			Line:   entryFn.Line,
			Addr:   entryFn.lowPCNum,
			Fn:     entryFn,
		}
	}
	return s.emitEvent("stopped", map[string]any{
		"reason":            "entry",
		"threadId":          1,
		"allThreadsStopped": true,
	})
}

func (s *dapServer) pickEntryFunction() *FunctionInfo {
	for _, want := range []string{"main", "<module-init>"} {
		if fn := s.findFunctionByName(want); fn != nil {
			return fn
		}
	}
	for i := range s.dwarf.Functions {
		if s.dwarf.Functions[i].Kind == KindUser {
			return &s.dwarf.Functions[i]
		}
	}
	return nil
}

func symbolOf(fn *FunctionInfo) string {
	if fn == nil {
		return ""
	}
	return fn.Symbol
}

func (s *dapServer) handleStackTrace(env dapEnvelope) error {
	var frames []map[string]any
	if s.stoppedFrame != nil {
		f := map[string]any{
			"id":   1,
			"name": s.stoppedFrame.Name,
			"line": s.stoppedFrame.Line,
		}
		if s.stoppedFrame.File != "" {
			f["source"] = map[string]any{
				"name": path.Base(s.stoppedFrame.File),
				"path": s.stoppedFrame.File,
			}
		}
		if s.stoppedFrame.Addr != 0 {
			f["instructionPointerReference"] = FormatAddress(s.stoppedFrame.Addr)
		}
		frames = append(frames, f)
	}
	return s.respondOK(env.Seq, "stackTrace", map[string]any{
		"stackFrames": frames,
		"totalFrames": len(frames),
	})
}

func (s *dapServer) handleVariables(env dapEnvelope) error {
	var args struct {
		VariablesReference int `json:"variablesReference"`
	}
	_ = json.Unmarshal(env.Arguments, &args)

	vars := []map[string]any{}
	if s.stoppedFrame != nil && s.stoppedFrame.Fn != nil {
		var list []VarInfo
		switch args.VariablesReference % 10 {
		case 1:
			list = filterVars(s.stoppedFrame.Fn.Locals, false)
		case 2:
			list = filterVars(s.stoppedFrame.Fn.Params, false)
		}
		for _, v := range list {
			desc := fmt.Sprintf("DWARF line %d", v.Line)
			if v.Type != "" {
				desc = fmt.Sprintf("%s (%s)", v.Type, desc)
			}
			vars = append(vars, map[string]any{
				"name":               v.Name,
				"type":               v.Type,
				"value":              desc,
				"variablesReference": 0,
			})
		}
	}
	return s.respondOK(env.Seq, "variables", map[string]any{"variables": vars})
}

func (s *dapServer) runProgram(ctx context.Context) error {
	if s.hasRun || s.program == "" {
		return s.emitEvent("terminated", map[string]any{})
	}
	s.hasRun = true
	runCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, s.program, s.args...)
	if s.cwd != "" {
		cmd.Dir = s.cwd
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()

	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
			_ = s.emitEvent("output", map[string]any{
				"category": "stderr",
				"output":   fmt.Sprintf("运行目标程序失败：%v\n", err),
			})
		}
	}
	if outBuf.Len() > 0 {
		_ = s.emitEvent("output", map[string]any{"category": "stdout", "output": outBuf.String()})
	}
	if errBuf.Len() > 0 {
		_ = s.emitEvent("output", map[string]any{"category": "stderr", "output": errBuf.String()})
	}
	if err := s.emitEvent("exited", map[string]any{"exitCode": exitCode}); err != nil {
		return err
	}
	return s.emitEvent("terminated", map[string]any{})
}
