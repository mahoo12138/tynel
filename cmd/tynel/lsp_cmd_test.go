package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/lsp"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type lspTestHarness struct {
	t      *testing.T
	srv    *lsp.Server
	w      *io.PipeWriter
	r      *bufio.Reader
	done   chan error
	nextID int
}

type lspRawMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func startLSPHarness(t *testing.T, defaultRoot string) *lspTestHarness {
	t.Helper()
	repoRoot := realRepoRoot(t)
	front, err := host.Ensure(repoRoot, toolchain.Exec{}, io.Discard)
	if err != nil {
		t.Fatalf("Ensure 前端宿主失败：%v", err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := lsp.NewServer(front, inR, outW, defaultRoot)
	done := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background())
		_ = outW.Close()
		done <- err
	}()

	h := &lspTestHarness{
		t:    t,
		srv:  srv,
		w:    inW,
		r:    bufio.NewReaderSize(outR, 64*1024),
		done: done,
	}
	t.Cleanup(func() {
		_ = inW.Close()
		_ = outR.Close()
	})
	return h
}

func (h *lspTestHarness) sendRawFrame(payload []byte) {
	h.t.Helper()
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(payload))
	if _, err := io.WriteString(h.w, header); err != nil {
		h.t.Fatalf("写 LSP 帧头失败：%v", err)
	}
	if _, err := h.w.Write(payload); err != nil {
		h.t.Fatalf("写 LSP 帧体失败：%v", err)
	}
}

func (h *lspTestHarness) notify(method string, params any) {
	h.t.Helper()
	data, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.sendRawFrame(data)
}

func (h *lspTestHarness) requestRaw(method string, params any) (int, lspRawMsg) {
	h.t.Helper()
	h.nextID++
	id := h.nextID
	data, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.sendRawFrame(data)

	for {
		msg := h.readMsg()
		if len(msg.ID) > 0 && string(msg.ID) != "null" {
			return id, msg
		}
	}
}

func (h *lspTestHarness) readMsg() lspRawMsg {
	h.t.Helper()
	contentLen := -1
	for {
		line, err := h.r.ReadString('\n')
		if err != nil {
			h.t.Fatalf("读取 LSP 响应头失败：%v", err)
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			if contentLen < 0 {
				continue
			}
			break
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				h.t.Fatalf("响应 Content-Length 无效 %q：%v", v, err)
			}
			contentLen = n
		}
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(h.r, body); err != nil {
		h.t.Fatalf("读取 LSP 响应体失败：%v", err)
	}
	var msg lspRawMsg
	if err := json.Unmarshal(body, &msg); err != nil {
		h.t.Fatalf("解析 LSP 响应体失败：%v\nbody=%s", err, string(body))
	}
	return msg
}

func (h *lspTestHarness) waitPublishDiagnostics() lsp.PublishDiagnosticsParams {
	h.t.Helper()
	for {
		msg := h.readMsg()
		if msg.Method == "textDocument/publishDiagnostics" {
			var p lsp.PublishDiagnosticsParams
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				h.t.Fatalf("解析 publishDiagnostics 失败：%v", err)
			}
			return p
		}
	}
}

func TestLSPEndToEndWorkflowAndCrashRecovery(t *testing.T) {
	_ = realRepoRoot(t)
	parent := t.TempDir()
	if real, err := filepath.EvalSymlinks(parent); err == nil {
		parent = real
	}
	libDir := filepath.Join(parent, "math-lib")
	appDir := filepath.Join(parent, "lsp-app")

	writeSource(t, filepath.Join(libDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "@acme/math",
  "version": "1.0.0",
  "exports": {
    ".": "src/index.ts"
  }
}
`)
	libFile := filepath.Join(libDir, "src", "index.ts")
	writeSource(t, libFile, "/** 计算二倍值 */\nexport function doubleVal(n: number): number {\n  return n * 2;\n}\nexport type Tag = number;\n")

	writeSource(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "lsp-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "@acme/math": {
      "version": "^1.0.0",
      "path": "../math-lib"
    }
  }
}
`)
	mainFile := filepath.Join(appDir, "src", "main.ts")
	writeSource(t, mainFile, "import { doubleVal } from \"@acme/math\";\nexport function runApp(v: number): number {\n  return doubleVal(v);\n}\n")

	var lockOut, lockErr bytes.Buffer
	if code := run([]string{"pkg", "lock", "--root", appDir}, &lockOut, &lockErr); code != diagnostic.ExitOK {
		t.Fatalf("pkg lock 失败：%s", lockErr.String())
	}

	h := startLSPHarness(t, appDir)
	mainURI := lsp.FilePathToURI(mainFile)
	libURI := lsp.FilePathToURI(libFile)

	// 1. 负向：未 initialize 前发送请求必须返回 -32002。
	_, preInitResp := h.requestRaw("textDocument/hover", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 0, Character: 0},
	})
	if preInitResp.Error == nil || preInitResp.Error.Code != lsp.ErrServerNotInitialized {
		t.Fatalf("未初始化前 hover 应返回 -32002，实际：%+v", preInitResp)
	}

	// 2. initialize / initialized 握手。
	_, initResp := h.requestRaw("initialize", lsp.InitializeParams{
		RootURI: lsp.FilePathToURI(appDir),
	})
	if initResp.Error != nil {
		t.Fatalf("initialize 失败：%+v", initResp.Error)
	}
	var initRes lsp.InitializeResult
	if err := json.Unmarshal(initResp.Result, &initRes); err != nil {
		t.Fatal(err)
	}
	if initRes.Capabilities.PositionEncoding != "utf-16" || !initRes.Capabilities.HoverProvider || !initRes.Capabilities.DocumentFormattingProvider {
		t.Fatalf("ServerCapabilities 不完整：%+v", initRes.Capabilities)
	}
	h.notify("initialized", map[string]any{})

	// 3. 负向：畸形 JSON 帧返回 -32700 且服务不崩溃；未知方法返回 -32601。
	h.sendRawFrame([]byte("{bad-json"))
	malformedResp := h.readMsg()
	if malformedResp.Error == nil || malformedResp.Error.Code != lsp.ErrParseError {
		t.Fatalf("畸形 JSON 应返回 -32700，实际：%+v", malformedResp)
	}
	_, unknownResp := h.requestRaw("tynel/unknownMethod", map[string]any{})
	if unknownResp.Error == nil || unknownResp.Error.Code != lsp.ErrMethodNotFound {
		t.Fatalf("未知方法应返回 -32601，实际：%+v", unknownResp)
	}

	// 4. didOpen 内存未保存错误代码 -> 实时推送 TS2322。
	badSrc := "// 中文注释 😀\nconst wrong: number = \"oops\";\n"
	h.notify("textDocument/didOpen", lsp.DidOpenTextDocumentParams{
		TextDocument: lsp.TextDocumentItem{
			URI:        mainURI,
			LanguageID: "typescript",
			Version:    1,
			Text:       badSrc,
		},
	})
	pub1 := h.waitPublishDiagnostics()
	if len(pub1.Diagnostics) == 0 || pub1.Diagnostics[0].Source != "tynel-ts" || pub1.Diagnostics[0].Code != "TS2322" {
		t.Fatalf("didOpen 应推送 TS2322，实际：%+v", pub1)
	}

	// 5. didChange 在含中文与 emoji 行内做增量替换：触发 cap.any 并检查精确 UTF-16 坐标。
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 2},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{
				Range: &lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 2, Character: 0}},
				Text:  "// 😀\nconst escapeVal: any = 1;\n",
			},
		},
	})
	pubCap := h.waitPublishDiagnostics()
	if len(pubCap.Diagnostics) == 0 || pubCap.Diagnostics[0].Source != "tynel-capability" || pubCap.Diagnostics[0].Code != "cap.any" {
		t.Fatalf("didChange 应推送 cap.any，实际：%+v", pubCap)
	}

	// 验证含 emoji 的同一行在 UTF-16 坐标偏移下准确定位（/* 中文 😀 */ const  前缀占 17 个码点但占 18 个 UTF-16 码元）。
	emojiLineCap := "/* 中文 😀 */ const escapeVal: any = 1;\n"
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 3},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{Text: emojiLineCap},
		},
	})
	pubEmoji := h.waitPublishDiagnostics()
	if len(pubEmoji.Diagnostics) == 0 || pubEmoji.Diagnostics[0].Code != "cap.any" ||
		pubEmoji.Diagnostics[0].Range.Start.Character != 18 || pubEmoji.Diagnostics[0].Range.End.Character != 27 {
		t.Fatalf("含 😀 的行 capability 诊断应位于 UTF-16 [18, 27)，实际：%+v", pubEmoji)
	}

	// 6. 触发 module.type-import 实时诊断。
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 4},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{Text: "import { Tag } from \"@acme/math\";\nexport const t = Tag;\n"},
		},
	})
	pubMod := h.waitPublishDiagnostics()
	hasModDiag := false
	for _, d := range pubMod.Diagnostics {
		if d.Source == "tynel-modules" || d.Code == "TS2693" || d.Code == "module.type-import" {
			hasModDiag = true
		}
	}
	if !hasModDiag {
		t.Fatalf("应实时推送模块/类型当值诊断，实际：%+v", pubMod)
	}
	// 纯有效 module.type-import（类型名用于值导入但未报错于 TS 类型检查外）验证。
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 5},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{Text: "import { Tag } from \"@acme/math\";\nexport function f(x: Tag): Tag { return x; }\n"},
		},
	})
	pubTypeImp := h.waitPublishDiagnostics()
	if len(pubTypeImp.Diagnostics) == 0 || pubTypeImp.Diagnostics[0].Source != "tynel-modules" || pubTypeImp.Diagnostics[0].Code != "module.type-import" {
		t.Fatalf("值导入纯类型 Tag 应推送 tynel-modules/module.type-import，实际：%+v", pubTypeImp)
	}

	// 7. 修复为完整多文件+标准库合法程序（含未格式化的空格与本地包调用），校验诊断清空。
	cleanBuf := "// 😀 中文会话测试\nimport {doubleVal} from \"@acme/math\";\nimport {abs} from \"@tynel/math\";\nexport function compute(x:number):number{return abs(x)+doubleVal(x);}\n"
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 6},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{Text: cleanBuf},
		},
	})
	pubClean := h.waitPublishDiagnostics()
	if len(pubClean.Diagnostics) != 0 {
		t.Fatalf("修复后应推送空诊断，实际：%+v", pubClean.Diagnostics)
	}

	// 8. hover / 跨包 definition / 跨包 references / documentSymbol。
	doubleCol := strings.Index("export function compute(x:number):number{return abs(x)+doubleVal(x);}", "doubleVal")
	_, hoverResp := h.requestRaw("textDocument/hover", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: doubleCol},
	})
	var hoverRes lsp.Hover
	if hoverResp.Error != nil || json.Unmarshal(hoverResp.Result, &hoverRes) != nil || !strings.Contains(hoverRes.Contents.Value, "doubleVal") {
		t.Fatalf("hover 异常：resp=%+v parsed=%+v", hoverResp, hoverRes)
	}

	_, defResp := h.requestRaw("textDocument/definition", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: doubleCol},
	})
	var defLocs []lsp.Location
	if defResp.Error != nil || json.Unmarshal(defResp.Result, &defLocs) != nil || len(defLocs) == 0 || defLocs[0].URI != libURI {
		t.Fatalf("跨包 definition 应跳到 %s，实际：%s / %+v", libURI, string(defResp.Result), defResp.Error)
	}

	_, refResp := h.requestRaw("textDocument/references", lsp.ReferenceParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: libURI},
		Position:     lsp.Position{Line: 1, Character: len("export function ")},
		Context:      &lsp.ReferenceContext{IncludeDeclaration: true},
	})
	var refLocs []lsp.Location
	if refResp.Error != nil || json.Unmarshal(refResp.Result, &refLocs) != nil || len(refLocs) < 2 {
		t.Fatalf("跨包 references 失败：%s / %+v", string(refResp.Result), refResp.Error)
	}

	_, symResp := h.requestRaw("textDocument/documentSymbol", lsp.DocumentSymbolParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
	})
	var docSyms []lsp.DocumentSymbol
	if symResp.Error != nil || json.Unmarshal(symResp.Result, &docSyms) != nil || len(docSyms) == 0 {
		t.Fatalf("documentSymbol 失败：%s / %+v", string(symResp.Result), symResp.Error)
	}

	// 9. prepareRename / rename 拒绝标准库 abs 与保留字 const；允许跨包安全重命名 doubleVal。
	absCol := strings.Index("export function compute(x:number):number{return abs(x)+doubleVal(x);}", "abs")
	_, prepStdResp := h.requestRaw("textDocument/prepareRename", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: absCol},
	})
	if prepStdResp.Error == nil || prepStdResp.Error.Code != lsp.ErrInvalidParams {
		t.Fatalf("标准库 abs prepareRename 应按 -32602 拒绝，实际：%+v", prepStdResp)
	}
	_, renameKWResp := h.requestRaw("textDocument/rename", lsp.RenameParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: doubleCol},
		NewName:      "const",
	})
	if renameKWResp.Error == nil || renameKWResp.Error.Code != lsp.ErrInvalidParams {
		t.Fatalf("重命名为保留字 const 应按 -32602 拒绝，实际：%+v", renameKWResp)
	}
	_, renameOkResp := h.requestRaw("textDocument/rename", lsp.RenameParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: doubleCol},
		NewName:      "timesTwo",
	})
	var wsEdit lsp.WorkspaceEdit
	if renameOkResp.Error != nil || json.Unmarshal(renameOkResp.Result, &wsEdit) != nil ||
		len(wsEdit.Changes[mainURI]) == 0 || len(wsEdit.Changes[libURI]) == 0 {
		t.Fatalf("安全重命名 doubleVal 失败：%s / %+v", string(renameOkResp.Result), renameOkResp.Error)
	}

	// 10. formatting 复用 compiler/format 返回规范 2 空格 TextEdit。
	_, fmtResp := h.requestRaw("textDocument/formatting", lsp.DocumentFormattingParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Options:      lsp.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	var edits []lsp.TextEdit
	if fmtResp.Error != nil || json.Unmarshal(fmtResp.Result, &edits) != nil || len(edits) == 0 ||
		!strings.Contains(edits[0].NewText, "function compute(x: number): number") {
		t.Fatalf("formatting 失败：%s / %+v", string(fmtResp.Result), fmtResp.Error)
	}

	// 11. 强杀底层 consumer -serve 子进程后发送 hover，验证自动重启重放并恢复服务。
	pidBefore := h.srv.FrontendPID()
	if pidBefore <= 0 {
		t.Fatalf("期望运行中前端 PID > 0，实际 %d", pidBefore)
	}
	proc, err := os.FindProcess(pidBefore)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill 前端子进程失败：%v", err)
	}
	_, recHoverResp := h.requestRaw("textDocument/hover", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 3, Character: doubleCol},
	})
	if recHoverResp.Error != nil {
		t.Fatalf("崩溃恢复后 hover 应成功，实际：%+v", recHoverResp.Error)
	}
	if h.srv.FrontendRestarts() < 1 {
		t.Fatalf("期望 FrontendRestarts >= 1，实际 %d", h.srv.FrontendRestarts())
	}

	// 12. @tynel/* 模块说明符与导入成员补全（未闭合引号缓冲区）。
	h.notify("textDocument/didChange", lsp.DidChangeTextDocumentParams{
		TextDocument: lsp.VersionedTextDocumentIdentifier{URI: mainURI, Version: 7},
		ContentChanges: []lsp.TextDocumentContentChangeEvent{
			{Text: "import { } from \"@tynel/\n"},
		},
	})
	_ = h.waitPublishDiagnostics()
	_, compResp := h.requestRaw("textDocument/completion", lsp.CompletionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 0, Character: len(`import { } from "@tynel/`)},
	})
	var compList lsp.CompletionList
	if compResp.Error != nil || json.Unmarshal(compResp.Result, &compList) != nil || len(compList.Items) < 9 {
		t.Fatalf("@tynel/* 补全应返回全部 9 个模块：%s / %+v", string(compResp.Result), compResp.Error)
	}

	// 13. shutdown -> exit 退出码 0，且 shutdown 后拒绝业务请求（-32600）。
	_, shutResp := h.requestRaw("shutdown", nil)
	if shutResp.Error != nil {
		t.Fatalf("shutdown 失败：%+v", shutResp.Error)
	}
	_, afterShut := h.requestRaw("textDocument/hover", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: mainURI},
		Position:     lsp.Position{Line: 0, Character: 0},
	})
	if afterShut.Error == nil || afterShut.Error.Code != lsp.ErrInvalidRequest {
		t.Fatalf("shutdown 后请求应返回 -32600，实际：%+v", afterShut)
	}
	h.notify("exit", nil)
	if err := <-h.done; err != nil {
		t.Fatalf("Serve 退出错误：%v", err)
	}
	if h.srv.ExitCode() != 0 {
		t.Fatalf("期望退出码 0，实际 %d", h.srv.ExitCode())
	}
}

func TestLSPCLIFlagsAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help", "lsp"}, &stdout, &stderr); code != diagnostic.ExitOK {
		t.Fatalf("help lsp 退出 %d：stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "tynel lsp") || !strings.Contains(stdout.String(), "--root") {
		t.Fatalf("help lsp 内容不完整：\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"lsp", "extra"}, &stdout, &stderr); code != diagnostic.ExitUsage {
		t.Fatalf("tynel lsp 带多余位置参数应退出 2，实际 %d", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"lsp", "--root", filepath.Join(t.TempDir(), "missing")}, &stdout, &stderr); code != diagnostic.ExitEnvironment {
		t.Fatalf("tynel lsp 不存在 --root 应退出 4，实际 %d", code)
	}
}
