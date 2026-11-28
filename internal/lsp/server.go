package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/Mahoo12138/tynel/compiler/format"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/host"
)

// Server 实现 Tynel 的 LSP 3.17 stdio JSON-RPC 2.0 服务端。
type Server struct {
	front *host.Host
	in    *bufio.Reader
	out   io.Writer
	ws    *lspWorkspace

	writeMu      sync.Mutex
	sess         *host.Session
	initialized  bool
	shuttingDown bool
	exitCode     int
}

// NewServer 创建一个绑定指定前端宿主与读写流的 LSP 服务端。
func NewServer(front *host.Host, in io.Reader, out io.Writer, defaultRoot string) *Server {
	return &Server{
		front: front,
		in:    bufio.NewReaderSize(in, 64*1024),
		out:   out,
		ws:    newWorkspace(defaultRoot),
	}
}

// ExitCode 返回 exit 通知后约定的进程退出状态（完成 shutdown 为 0，否则为 1）。
func (s *Server) ExitCode() int {
	return s.exitCode
}

// FrontendPID 返回当前常驻前端子进程 PID（用于观测与恢复测试）。
func (s *Server) FrontendPID() int {
	if s.sess == nil {
		return 0
	}
	return s.sess.PID()
}

// FrontendRestarts 返回常驻前端子进程自动重启恢复次数。
func (s *Server) FrontendRestarts() int {
	if s.sess == nil {
		return 0
	}
	return s.sess.RestartCount()
}

// Serve 阻塞读取 stdin LSP 帧直到收到 `exit` 通知、输入流 EOF 或上下文取消。
func (s *Server) Serve(ctx context.Context) error {
	defer func() {
		if s.sess != nil {
			_ = s.sess.Close()
		}
	}()

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		body, err := readFrame(s.in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if !s.shuttingDown {
					s.exitCode = 1
				}
				return nil
			}
			var fe *frameError
			if errors.As(err, &fe) {
				s.sendError(json.RawMessage("null"), fe.code, fe.message)
				continue
			}
			return err
		}

		var env rpcEnvelope
		if uErr := json.Unmarshal(body, &env); uErr != nil {
			s.sendError(json.RawMessage("null"), ErrParseError, "JSON 解析失败："+uErr.Error())
			continue
		}
		if env.Method == "" {
			if hasID(env.ID) {
				s.sendError(env.ID, ErrInvalidRequest, "缺少请求方法名 method")
			}
			continue
		}

		stop := s.dispatch(env)
		if stop {
			return nil
		}
	}
}

func hasID(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

func (s *Server) sendResult(id json.RawMessage, result any) {
	if !hasID(id) {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if result == nil {
		_ = writeFrame(s.out, rpcNullResponse{JSONRPC: "2.0", ID: id, Result: nil})
		return
	}
	_ = writeFrame(s.out, rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *Server) sendError(id json.RawMessage, code int, msg string) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	_ = writeFrame(s.out, rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	})
}

func (s *Server) sendNotification(method string, params any) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = writeFrame(s.out, rpcNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (s *Server) dispatch(env rpcEnvelope) (stop bool) {
	isReq := hasID(env.ID)

	if env.Method == "exit" {
		if s.shuttingDown {
			s.exitCode = 0
		} else {
			s.exitCode = 1
		}
		if s.sess != nil {
			_ = s.sess.Close()
			s.sess = nil
		}
		return true
	}

	if s.shuttingDown {
		if isReq {
			s.sendError(env.ID, ErrInvalidRequest, "服务器已收到 shutdown，仅接受 exit 通知")
		}
		return false
	}

	if !s.initialized && env.Method != "initialize" {
		if isReq {
			s.sendError(env.ID, ErrServerNotInitialized, "服务器尚未完成 initialize 握手")
		}
		return false
	}

	switch env.Method {
	case "initialize":
		s.handleInitialize(env)
	case "initialized":
		// 客户端确认握手完成。
	case "shutdown":
		s.shuttingDown = true
		if s.sess != nil {
			_ = s.sess.Close()
			s.sess = nil
		}
		s.sendResult(env.ID, nil)
	case "textDocument/didOpen":
		s.handleDidOpen(env.Params)
	case "textDocument/didChange":
		s.handleDidChange(env.Params)
	case "textDocument/didSave":
		s.handleDidSave(env.Params)
	case "textDocument/didClose":
		s.handleDidClose(env.Params)
	case "textDocument/hover":
		s.handleHover(env)
	case "textDocument/definition":
		s.handleDefinition(env)
	case "textDocument/references":
		s.handleReferences(env)
	case "textDocument/documentSymbol":
		s.handleDocumentSymbol(env)
	case "textDocument/completion":
		s.handleCompletion(env)
	case "textDocument/prepareRename":
		s.handlePrepareRename(env)
	case "textDocument/rename":
		s.handleRename(env)
	case "textDocument/formatting":
		s.handleFormatting(env)
	default:
		if isReq {
			s.sendError(env.ID, ErrMethodNotFound, fmt.Sprintf("不支持的方法 %q", env.Method))
		}
	}
	return false
}

func (s *Server) ensureFrontendSession() (*host.Session, error) {
	if s.sess != nil {
		return s.sess, nil
	}
	sess, err := s.front.StartSession()
	if err != nil {
		return nil, err
	}
	s.sess = sess
	return sess, nil
}

func (s *Server) handleInitialize(env rpcEnvelope) {
	if s.initialized {
		s.sendError(env.ID, ErrInvalidRequest, "重复调用 initialize")
		return
	}
	var params InitializeParams
	if len(env.Params) > 0 && string(env.Params) != "null" {
		if err := json.Unmarshal(env.Params, &params); err != nil {
			s.sendError(env.ID, ErrInvalidParams, "initialize 参数无效："+err.Error())
			return
		}
	}

	rootCandidate := ""
	if params.RootURI != "" {
		if p, err := URIToFilePath(params.RootURI); err == nil {
			rootCandidate = p
		}
	} else if params.RootPath != "" {
		rootCandidate = params.RootPath
	} else if len(params.WorkspaceFolders) > 0 {
		if p, err := URIToFilePath(params.WorkspaceFolders[0].URI); err == nil {
			rootCandidate = p
		}
	}
	if rootCandidate != "" {
		s.ws.setInitRoot(rootCandidate)
	}

	if _, err := s.ensureFrontendSession(); err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	s.initialized = true

	res := InitializeResult{
		Capabilities: ServerCapabilities{
			PositionEncoding: "utf-16",
			TextDocumentSync: TextDocumentSyncOptions{
				OpenClose: true,
				Change:    SyncIncremental,
				Save:      &SaveOptions{IncludeText: true},
			},
			HoverProvider:          true,
			DefinitionProvider:     true,
			ReferencesProvider:     true,
			DocumentSymbolProvider: true,
			CompletionProvider: CompletionOptions{
				TriggerCharacters: []string{".", "\"", "'", "/"},
			},
			RenameProvider: RenameOptions{
				PrepareProvider: true,
			},
			DocumentFormattingProvider: true,
		},
		ServerInfo: &ServerInfo{
			Name:    "tynel-lsp",
			Version: "0.1.0",
		},
	}
	s.sendResult(env.ID, res)
}

func (s *Server) syncAndPublish(hintFile, uri string, version *int) {
	sess, err := s.ensureFrontendSession()
	if err != nil {
		return
	}
	syncParams := s.ws.buildSyncParams(hintFile)
	if err := sess.Sync(syncParams); err != nil {
		return
	}
	s.publishFileDiagnostics(sess, hintFile, uri, version)
}

func (s *Server) publishFileDiagnostics(sess *host.Session, filePath, uri string, version *int) {
	raw, err := sess.Diagnostics(filePath)
	if err != nil {
		return
	}
	doc, hasOpen := s.ws.get(filePath)
	var snap *source.Snapshot
	if hasOpen {
		snap, _ = source.New(filePath, []byte(doc.Text), source.DefaultLimits())
	} else if diskBytes, rErr := os.ReadFile(filePath); rErr == nil {
		snap, _ = source.New(filePath, diskBytes, source.DefaultLimits())
	}

	diags := make([]Diagnostic, 0, len(raw.Diagnostics)+len(raw.Capability)+len(raw.ModuleDiagnostics))
	for _, d := range raw.Diagnostics {
		sev := SeverityError
		if d.Severity == string(source.SeverityWarning) {
			sev = SeverityWarning
		}
		rng := Range{}
		if snap != nil {
			if d.Length > 0 || d.Start > 0 {
				rng = ByteRangeToLSPRange(snap, d.Start, d.Length)
			} else if d.Line > 0 && d.Column > 0 {
				rng = LineColToLSPRange(snap, d.Line, d.Column)
			}
		}
		diags = append(diags, Diagnostic{
			Range:    rng,
			Severity: sev,
			Code:     fmt.Sprintf("TS%d", d.Code),
			Source:   "tynel-ts",
			Message:  d.Message,
		})
	}
	for _, f := range raw.Capability {
		rng := Range{}
		if snap != nil && f.Line > 0 && f.Column > 0 {
			rng = LineColToLSPRange(snap, f.Line, f.Column)
		}
		diags = append(diags, Diagnostic{
			Range:    rng,
			Severity: SeverityError,
			Code:     f.Code,
			Source:   "tynel-capability",
			Message:  f.Message,
		})
	}
	for _, m := range raw.ModuleDiagnostics {
		rng := Range{}
		if snap != nil {
			if m.Length > 0 || m.Start > 0 {
				rng = ByteRangeToLSPRange(snap, m.Start, m.Length)
			} else if m.Line > 0 && m.Column > 0 {
				rng = LineColToLSPRange(snap, m.Line, m.Column)
			}
		}
		diags = append(diags, Diagnostic{
			Range:    rng,
			Severity: SeverityError,
			Code:     m.Code,
			Source:   "tynel-modules",
			Message:  m.Message,
		})
	}

	s.sendNotification("textDocument/publishDiagnostics", PublishDiagnosticsParams{
		URI:         uri,
		Version:     version,
		Diagnostics: diags,
	})
}

func (s *Server) handleDidOpen(raw json.RawMessage) {
	var p DidOpenTextDocumentParams
	if err := json.Unmarshal(raw, &p); err != nil || p.TextDocument.URI == "" {
		return
	}
	filePath, err := URIToFilePath(p.TextDocument.URI)
	if err != nil {
		return
	}
	doc := s.ws.open(p.TextDocument.URI, filePath, p.TextDocument.Version, p.TextDocument.Text)
	v := doc.Version
	s.syncAndPublish(filePath, doc.URI, &v)
}

func (s *Server) handleDidChange(raw json.RawMessage) {
	var p DidChangeTextDocumentParams
	if err := json.Unmarshal(raw, &p); err != nil || p.TextDocument.URI == "" {
		return
	}
	filePath, err := URIToFilePath(p.TextDocument.URI)
	if err != nil {
		return
	}
	doc, ok := s.ws.get(filePath)
	if !ok {
		initial := ""
		if disk, rErr := os.ReadFile(filePath); rErr == nil {
			initial = string(disk)
		}
		doc = s.ws.open(p.TextDocument.URI, filePath, p.TextDocument.Version, initial)
	}
	updated, err := ApplyContentChanges(doc.Text, p.ContentChanges)
	if err != nil {
		return
	}
	doc.Text = updated
	doc.Version = p.TextDocument.Version
	v := doc.Version
	s.syncAndPublish(filePath, doc.URI, &v)
}

func (s *Server) handleDidSave(raw json.RawMessage) {
	var p DidSaveTextDocumentParams
	if err := json.Unmarshal(raw, &p); err != nil || p.TextDocument.URI == "" {
		return
	}
	filePath, err := URIToFilePath(p.TextDocument.URI)
	if err != nil {
		return
	}
	doc, ok := s.ws.get(filePath)
	if ok {
		if p.Text != nil {
			doc.Text = *p.Text
		} else if disk, rErr := os.ReadFile(filePath); rErr == nil {
			doc.Text = string(disk)
		}
		v := doc.Version
		s.syncAndPublish(filePath, doc.URI, &v)
		return
	}
	s.syncAndPublish(filePath, p.TextDocument.URI, nil)
}

func (s *Server) handleDidClose(raw json.RawMessage) {
	var p DidCloseTextDocumentParams
	if err := json.Unmarshal(raw, &p); err != nil || p.TextDocument.URI == "" {
		return
	}
	filePath, err := URIToFilePath(p.TextDocument.URI)
	if err != nil {
		return
	}
	s.ws.remove(filePath)
	if sess, sErr := s.ensureFrontendSession(); sErr == nil {
		_ = sess.Sync(s.ws.buildSyncParams(filePath))
	}
	s.sendNotification("textDocument/publishDiagnostics", PublishDiagnosticsParams{
		URI:         p.TextDocument.URI,
		Diagnostics: []Diagnostic{},
	})
}

func (s *Server) resolveDocumentTarget(uri string) (string, *host.Session, error) {
	filePath, err := URIToFilePath(uri)
	if err != nil {
		return "", nil, err
	}
	sess, err := s.ensureFrontendSession()
	if err != nil {
		return "", nil, err
	}
	if _, ok := s.ws.get(filePath); !ok {
		disk, rErr := os.ReadFile(filePath)
		if rErr == nil {
			s.ws.open(uri, filePath, 0, string(disk))
			if sErr := sess.Sync(s.ws.buildSyncParams(filePath)); sErr != nil {
				return "", nil, sErr
			}
		}
	}
	return filePath, sess, nil
}

func (s *Server) handleHover(env rpcEnvelope) {
	var p TextDocumentPositionParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "hover 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	res, err := sess.Hover(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character})
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	if res == nil {
		s.sendResult(env.ID, nil)
		return
	}
	out := &Hover{Contents: MarkupContent{Kind: "markdown", Value: res.Contents}}
	if res.Range != nil {
		r := toLSPRange(*res.Range)
		out.Range = &r
	}
	s.sendResult(env.ID, out)
}

func (s *Server) handleDefinition(env rpcEnvelope) {
	var p TextDocumentPositionParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "definition 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	locs, err := sess.Definition(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character})
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	s.sendResult(env.ID, s.toLSPLocations(locs))
}

func (s *Server) handleReferences(env rpcEnvelope) {
	var p ReferenceParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "references 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	includeDecl := true
	if p.Context != nil {
		includeDecl = p.Context.IncludeDeclaration
	}
	locs, err := sess.References(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character}, includeDecl)
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	s.sendResult(env.ID, s.toLSPLocations(locs))
}

func (s *Server) handleDocumentSymbol(env rpcEnvelope) {
	var p DocumentSymbolParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "documentSymbol 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	syms, err := sess.DocumentSymbols(filePath)
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	s.sendResult(env.ID, toLSPDocumentSymbols(syms))
}

func (s *Server) handleCompletion(env rpcEnvelope) {
	var p CompletionParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "completion 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	trigger := ""
	if p.Context != nil {
		trigger = p.Context.TriggerCharacter
	}
	items, err := sess.Completions(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character}, trigger)
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	out := make([]CompletionItem, 0, len(items))
	for _, it := range items {
		out = append(out, CompletionItem{
			Label:         it.Label,
			Kind:          it.Kind,
			Detail:        it.Detail,
			Documentation: it.Documentation,
			InsertText:    it.InsertText,
			SortText:      it.SortText,
		})
	}
	s.sendResult(env.ID, CompletionList{IsIncomplete: false, Items: out})
}

func (s *Server) handlePrepareRename(env rpcEnvelope) {
	var p TextDocumentPositionParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "prepareRename 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	prep, err := sess.PrepareRename(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character})
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	if !prep.CanRename || prep.Range == nil {
		reason := prep.Reason
		if reason == "" {
			reason = "该符号不允许重命名"
		}
		s.sendError(env.ID, ErrInvalidParams, reason)
		return
	}
	s.sendResult(env.ID, PrepareRenameResult{
		Range:       toLSPRange(*prep.Range),
		Placeholder: prep.Placeholder,
	})
}

func (s *Server) handleRename(env rpcEnvelope) {
	var p RenameParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "rename 参数无效")
		return
	}
	filePath, sess, err := s.resolveDocumentTarget(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	edit, rejected, err := sess.Rename(filePath, host.LSPPosition{Line: p.Position.Line, Character: p.Position.Character}, p.NewName)
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	if rejected != "" || edit == nil {
		if rejected == "" {
			rejected = "无法重命名该符号"
		}
		s.sendError(env.ID, ErrInvalidParams, rejected)
		return
	}
	changes := make(map[string][]TextEdit, len(edit.Changes))
	for path, edits := range edit.Changes {
		targetURI := s.ws.uriForFile(path)
		outEdits := make([]TextEdit, 0, len(edits))
		for _, e := range edits {
			outEdits = append(outEdits, TextEdit{
				Range:   toLSPRange(e.Range),
				NewText: e.NewText,
			})
		}
		changes[targetURI] = outEdits
	}
	s.sendResult(env.ID, WorkspaceEdit{Changes: changes})
}

func (s *Server) handleFormatting(env rpcEnvelope) {
	var p DocumentFormattingParams
	if err := json.Unmarshal(env.Params, &p); err != nil || p.TextDocument.URI == "" {
		s.sendError(env.ID, ErrInvalidParams, "formatting 参数无效")
		return
	}
	filePath, err := URIToFilePath(p.TextDocument.URI)
	if err != nil {
		s.sendError(env.ID, ErrInvalidParams, err.Error())
		return
	}
	sess, err := s.ensureFrontendSession()
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	var content []byte
	if doc, ok := s.ws.get(filePath); ok {
		content = []byte(doc.Text)
	} else {
		disk, rErr := os.ReadFile(filePath)
		if rErr != nil {
			s.sendError(env.ID, ErrInvalidParams, "无法读取待格式化文件："+rErr.Error())
			return
		}
		content = disk
	}

	results, hasSyntaxErr, err := format.FormatFiles(sess, []format.FileInput{{Path: filePath, Bytes: content}}, source.DefaultLimits())
	if err != nil {
		s.sendError(env.ID, ErrInternalError, err.Error())
		return
	}
	if hasSyntaxErr || len(results) == 0 || !results[0].Changed {
		s.sendResult(env.ID, []TextEdit{})
		return
	}
	origSnap, sErr := source.New(filePath, results[0].Original, source.DefaultLimits())
	if sErr != nil {
		s.sendError(env.ID, ErrInternalError, sErr.Error())
		return
	}
	fullRange := ByteRangeToLSPRange(origSnap, 0, origSnap.Size())
	s.sendResult(env.ID, []TextEdit{{
		Range:   fullRange,
		NewText: string(results[0].Formatted),
	}})
}

func (s *Server) toLSPLocations(in []host.LSPLocation) []Location {
	out := make([]Location, 0, len(in))
	for _, loc := range in {
		out = append(out, Location{
			URI:   s.ws.uriForFile(loc.File),
			Range: toLSPRange(loc.Range),
		})
	}
	return out
}

func toLSPRange(r host.LSPRange) Range {
	return Range{
		Start: Position{Line: r.Start.Line, Character: r.Start.Character},
		End:   Position{Line: r.End.Line, Character: r.End.Character},
	}
}

func toLSPDocumentSymbols(in []host.LSPDocumentSymbol) []DocumentSymbol {
	out := make([]DocumentSymbol, 0, len(in))
	for _, s := range in {
		item := DocumentSymbol{
			Name:           s.Name,
			Detail:         s.Detail,
			Kind:           s.Kind,
			Range:          toLSPRange(s.Range),
			SelectionRange: toLSPRange(s.SelectionRange),
		}
		if len(s.Children) > 0 {
			item.Children = toLSPDocumentSymbols(s.Children)
		}
		out = append(out, item)
	}
	return out
}
