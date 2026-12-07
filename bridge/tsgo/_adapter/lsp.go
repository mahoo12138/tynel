package tyneladapter

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/microsoft/typescript-go/internal/ast"
	"github.com/microsoft/typescript-go/internal/astnav"
	"github.com/microsoft/typescript-go/internal/bundled"
	"github.com/microsoft/typescript-go/internal/core"
	"github.com/microsoft/typescript-go/internal/ls"
	"github.com/microsoft/typescript-go/internal/ls/autoimport"
	"github.com/microsoft/typescript-go/internal/ls/lsconv"
	"github.com/microsoft/typescript-go/internal/ls/lsutil"
	"github.com/microsoft/typescript-go/internal/lsp/lsproto"
	"github.com/microsoft/typescript-go/internal/sourcemap"
	"github.com/microsoft/typescript-go/internal/tspath"
)

// LSPPosition 表示 LSP 0 起始的行列位置（Character 为 UTF-16 code unit）。
type LSPPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// LSPRange 表示 LSP 文档内闭开区间。
type LSPRange struct {
	Start LSPPosition `json:"start"`
	End   LSPPosition `json:"end"`
}

// LSPLocation 表示可回跳的源文件纯数据位置。
type LSPLocation struct {
	File  string   `json:"file"`
	Range LSPRange `json:"range"`
}

// LSPHover 表示纯数据悬停提示。
type LSPHover struct {
	Contents string    `json:"contents"`
	Range    *LSPRange `json:"range,omitempty"`
}

// LSPDocumentSymbol 表示层级文档符号节点（纯值类型）。
type LSPDocumentSymbol struct {
	Name           string              `json:"name"`
	Detail         string              `json:"detail,omitempty"`
	Kind           int                 `json:"kind"`
	Range          LSPRange            `json:"range"`
	SelectionRange LSPRange            `json:"selectionRange"`
	Children       []LSPDocumentSymbol `json:"children,omitempty"`
}

// LSPCompletionItem 表示代码补全候选条目的纯数据结构。
type LSPCompletionItem struct {
	Label         string `json:"label"`
	Kind          int    `json:"kind,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Documentation string `json:"documentation,omitempty"`
	InsertText    string `json:"insertText,omitempty"`
	SortText      string `json:"sortText,omitempty"`
}

// LSPPrepareRename 表示重命名可行性检验结果。
type LSPPrepareRename struct {
	CanRename   bool      `json:"canRename"`
	Range       *LSPRange `json:"range,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

// LSPTextEdit 表示单文件的一处纯文本替换。
type LSPTextEdit struct {
	Range   LSPRange `json:"range"`
	NewText string   `json:"newText"`
}

// LSPWorkspaceEdit 表示按规范文件路径索引的工作区编辑集合。
type LSPWorkspaceEdit struct {
	Changes map[string][]LSPTextEdit `json:"changes"`
}

type adapterLSHost struct {
	session    *Session
	converters *lsconv.Converters
	lineMaps   map[string]*lsconv.LSPLineMap
}

func (s *Session) newLanguageService(activeFile string) (*ls.LanguageService, *adapterLSHost) {
	h := &adapterLSHost{
		session:  s,
		lineMaps: make(map[string]*lsconv.LSPLineMap),
	}
	h.converters = lsconv.NewConverters(lsproto.PositionEncodingKindUTF16, func(fileName string) *lsconv.LSPLineMap {
		norm := tspath.NormalizeSlashes(fileName)
		if lm, ok := h.lineMaps[norm]; ok {
			return lm
		}
		sf := s.program.GetSourceFile(norm)
		if sf == nil {
			sf = s.program.GetSourceFile(fileName)
		}
		if sf == nil {
			return lsconv.ComputeLSPLineStarts("")
		}
		lm := lsconv.ComputeLSPLineStarts(sf.Text())
		h.lineMaps[norm] = lm
		return lm
	})
	svc := ls.NewLanguageService(
		tspath.ToPath(s.program.GetCurrentDirectory(), "", s.useCaseSensitive),
		s.program,
		h,
		activeFile,
	)
	return svc, h
}

func (h *adapterLSHost) UseCaseSensitiveFileNames() bool { return h.session.useCaseSensitive }
func (h *adapterLSHost) Converters() *lsconv.Converters { return h.converters }
func (h *adapterLSHost) AutoImportRegistry() *autoimport.Registry { return nil }
func (h *adapterLSHost) GetECMALineInfo(string) *sourcemap.ECMALineInfo { return nil }
func (h *adapterLSHost) ReadDirectory(string, string, []string, []string, []string, int) []string {
	return nil
}
func (h *adapterLSHost) GetDirectories(string) []string { return nil }
func (h *adapterLSHost) DirectoryExists(string) bool    { return false }

func (h *adapterLSHost) ReadFile(fileName string) (string, bool) {
	sf := h.session.program.GetSourceFile(tspath.NormalizeSlashes(fileName))
	if sf == nil {
		return "", false
	}
	return sf.Text(), true
}

func (h *adapterLSHost) FileExists(fileName string) bool {
	return h.session.program.GetSourceFile(tspath.NormalizeSlashes(fileName)) != nil
}

func (h *adapterLSHost) GetPreferences(string) lsutil.UserPreferences {
	prefs := lsutil.NewDefaultUserPreferences()
	prefs.FormatCodeSettings = canonicalFormatSettings()
	prefs.IncludeCompletionsForModuleExports = core.TSFalse
	prefs.IncludeCompletionsForImportStatements = core.TSFalse
	prefs.AllowRenameOfImportPath = core.TSFalse
	prefs.UseAliasesForRename = core.TSFalse
	return prefs
}

func lspClientContext() context.Context {
	hier := true
	caps := (&lsproto.ClientCapabilities{
		TextDocument: &lsproto.TextDocumentClientCapabilities{
			Hover: &lsproto.HoverClientCapabilities{
				ContentFormat: &[]lsproto.MarkupKind{lsproto.MarkupKindMarkdown, lsproto.MarkupKindPlainText},
			},
			DocumentSymbol: &lsproto.DocumentSymbolClientCapabilities{
				HierarchicalDocumentSymbolSupport: &hier,
			},
		},
	}).Resolve()
	return lsproto.WithClientCapabilities(context.Background(), &caps)
}

func (s *Session) sourceFileLocked(fileName string) (*ast.SourceFile, string, error) {
	norm := tspath.NormalizeSlashes(fileName)
	sf := s.program.GetSourceFile(norm)
	if sf == nil {
		return nil, "", fmt.Errorf("tyneladapter: 文件 %s 不在当前检查会话内", fileName)
	}
	return sf, norm, nil
}

// DiagnosticsForFile 仅提取工作区中指定用户文件的语法与语义诊断。
func (s *Session) DiagnosticsForFile(fileName string) ([]Diagnostic, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	sf, _, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	if sf.IsDeclarationFile {
		return []Diagnostic{}, nil
	}
	ctx := context.Background()
	raw := append([]*ast.Diagnostic(nil), s.program.GetSyntacticDiagnostics(ctx, sf)...)
	raw = append(raw, s.program.GetSemanticDiagnostics(ctx, sf)...)
	out := make([]Diagnostic, 0, len(raw))
	for _, d := range raw {
		item := Diagnostic{
			File:     sf.FileName(),
			Code:     d.Code(),
			Category: d.Category().Name(),
			Message:  d.String(),
			Start:    d.Pos(),
			Length:   d.Len(),
		}
		if f := d.File(); f != nil {
			item.File = f.FileName()
		}
		out = append(out, item)
	}
	return out, nil
}

// FactsForFile 提取工作区中指定源文件的纯粹 frontend.Facts JSON。
func (s *Session) FactsForFile(fileName string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	sf, _, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	chk, release := s.program.GetTypeCheckerForFile(ctx, sf)
	defer release()

	b := &factBuilder{
		file:          sf,
		program:       s.program,
		checker:       chk,
		stdlibByFile:  s.stdlibByFile,
		ids:           make(map[*ast.Symbol]int),
		declNameNodes: make(map[*ast.Node]bool),
		payload: factsPayload{
			SchemaVersion: 1,
			Session:       s.id,
			File:          sf.FileName(),
			ModulePath:    sf.FileName(),
		},
	}
	b.collect(sf)
	if b.err != nil {
		return nil, b.err
	}
	return json.MarshalIndent(b.payload, "", "  ")
}

// Hover 返回指定 UTF-16 光标位置处符号的悬停 Markdown 文档与覆盖范围。
func (s *Session) Hover(fileName string, pos LSPPosition) (*LSPHover, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	_, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	svc, _ := s.newLanguageService(norm)
	resp, err := svc.ProvideHover(lspClientContext(), &lsproto.HoverParams{
		TextDocument: lsproto.TextDocumentIdentifier{Uri: lsconv.FileNameToDocumentURI(norm)},
		Position:     lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))},
	})
	if err != nil || resp.Hover == nil {
		return nil, err
	}
	content := markupText(resp.Hover.Contents)
	if content == "" {
		return nil, nil
	}
	out := &LSPHover{Contents: content}
	if resp.Hover.Range != nil {
		r := convertLSPRange(*resp.Hover.Range)
		out.Range = &r
	}
	return out, nil
}

// Definition 返回指定光标位置处符号在工作区用户文件中的定义位置集合。
func (s *Session) Definition(fileName string, pos LSPPosition) ([]LSPLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	_, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	svc, _ := s.newLanguageService(norm)
	resp, err := svc.ProvideDefinition(
		lspClientContext(),
		lsconv.FileNameToDocumentURI(norm),
		lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))},
	)
	if err != nil {
		return nil, err
	}
	var out []LSPLocation
	if resp.Location != nil {
		if loc, ok := s.filterLocation(*resp.Location); ok {
			out = append(out, loc)
		}
	}
	if resp.Locations != nil {
		for _, raw := range *resp.Locations {
			if loc, ok := s.filterLocation(raw); ok {
				out = append(out, loc)
			}
		}
	}
	if resp.DefinitionLinks != nil {
		for _, link := range *resp.DefinitionLinks {
			if link == nil {
				continue
			}
			if loc, ok := s.filterLocation(lsproto.Location{Uri: link.TargetUri, Range: link.TargetSelectionRange}); ok {
				out = append(out, loc)
			}
		}
	}
	return sortLocations(out), nil
}

// References 返回当前工作区用户文件中引用指定符号的全部位置。
func (s *Session) References(fileName string, pos LSPPosition, includeDecl bool) ([]LSPLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	_, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	svc, _ := s.newLanguageService(norm)
	resp, err := svc.ProvideReferences(lspClientContext(), &lsproto.ReferenceParams{
		TextDocument: lsproto.TextDocumentIdentifier{Uri: lsconv.FileNameToDocumentURI(norm)},
		Position:     lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))},
		Context:      &lsproto.ReferenceContext{IncludeDeclaration: includeDecl},
	}, nil)
	if err != nil {
		return nil, err
	}
	var out []LSPLocation
	if resp.Locations != nil {
		for _, raw := range *resp.Locations {
			if loc, ok := s.filterLocation(raw); ok {
				out = append(out, loc)
			}
		}
	}
	return sortLocations(out), nil
}

// DocumentSymbols 返回源文件内的层级符号大纲。
func (s *Session) DocumentSymbols(fileName string) ([]LSPDocumentSymbol, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	_, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	svc, _ := s.newLanguageService(norm)
	resp, err := svc.ProvideDocumentSymbols(lspClientContext(), lsconv.FileNameToDocumentURI(norm))
	if err != nil || resp.DocumentSymbols == nil {
		return nil, err
	}
	return convertDocSymbols(*resp.DocumentSymbols), nil
}

// Completions 返回指定位置处的补全候选列表；处于 import 路径字符串内时优先提供 @tynel/* 与工作区依赖包说明符。
func (s *Session) Completions(fileName string, pos LSPPosition, triggerChar string) ([]LSPCompletionItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	sf, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, err
	}
	svc, host := s.newLanguageService(norm)
	lsPos := lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))}
	offset := int(host.converters.LineAndCharacterToPosition(sf, lsPos))

	if prefix, inImportPath := importSpecifierAt(sf.Text(), offset); inImportPath {
		return s.completeModuleSpecifiers(prefix), nil
	}

	var compCtx *lsproto.CompletionContext
	if triggerChar != "" {
		compCtx = &lsproto.CompletionContext{
			TriggerKind:      lsproto.CompletionTriggerKindTriggerCharacter,
			TriggerCharacter: &triggerChar,
		}
	}
	resp, err := svc.ProvideCompletion(lspClientContext(), lsconv.FileNameToDocumentURI(norm), lsPos, compCtx)
	if err != nil {
		return nil, err
	}
	var rawItems []*lsproto.CompletionItem
	if resp.List != nil {
		rawItems = resp.List.Items
	} else if resp.Items != nil {
		rawItems = *resp.Items
	}
	seen := make(map[string]bool, len(rawItems))
	out := make([]LSPCompletionItem, 0, minInt(len(rawItems), 200))
	for _, item := range rawItems {
		if item == nil || item.Label == "" || seen[item.Label] {
			continue
		}
		seen[item.Label] = true
		entry := LSPCompletionItem{
			Label: item.Label,
		}
		if item.Kind != nil {
			entry.Kind = int(*item.Kind)
		}
		if item.Detail != nil {
			entry.Detail = *item.Detail
		}
		if item.Documentation != nil {
			if item.Documentation.String != nil {
				entry.Documentation = *item.Documentation.String
			} else if item.Documentation.MarkupContent != nil {
				entry.Documentation = item.Documentation.MarkupContent.Value
			}
		}
		if item.InsertText != nil {
			entry.InsertText = *item.InsertText
		}
		if item.SortText != nil {
			entry.SortText = *item.SortText
		}
		out = append(out, entry)
		if len(out) >= 200 {
			break
		}
	}
	return out, nil
}

func (s *Session) completeModuleSpecifiers(prefix string) []LSPCompletionItem {
	const moduleKind = int(lsproto.CompletionItemKindModule)
	specSet := make(map[string]string)
	for _, spec := range s.stdlibByFile {
		specSet[spec] = "Tynel 内置标准库模块"
	}
	for spec := range s.paths {
		if _, exists := specSet[spec]; !exists {
			specSet[spec] = "Tynel 工作区依赖包"
		}
	}
	keys := make([]string, 0, len(specSet))
	for k := range specSet {
		if prefix == "" || strings.HasPrefix(k, prefix) || strings.Contains(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]LSPCompletionItem, 0, len(keys))
	for _, k := range keys {
		out = append(out, LSPCompletionItem{
			Label:      k,
			Kind:       moduleKind,
			Detail:     specSet[k],
			InsertText: k,
			SortText:   "0_" + k,
		})
	}
	return out
}

// PrepareRename 校验给定位置的符号是否允许安全重命名；内置标准库与 .d.ts 符号一律拒绝。
func (s *Session) PrepareRename(fileName string, pos LSPPosition) (LSPPrepareRename, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return LSPPrepareRename{}, ErrSessionClosed
	}
	sf, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return LSPPrepareRename{}, err
	}
	svc, host := s.newLanguageService(norm)
	return s.prepareRenameLocked(sf, norm, pos, svc, host), nil
}

func (s *Session) prepareRenameLocked(sf *ast.SourceFile, norm string, pos LSPPosition, svc *ls.LanguageService, host *adapterLSHost) LSPPrepareRename {
	lsPos := lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))}
	offset := int(host.converters.LineAndCharacterToPosition(sf, lsPos))
	if reason := s.checkProtectedSymbol(sf, offset); reason != "" {
		return LSPPrepareRename{CanRename: false, Reason: reason}
	}
	info := svc.GetRenameInfo(lspClientContext(), "", lsconv.FileNameToDocumentURI(norm), lsPos)
	if !info.CanRename {
		reason := info.LocalizedErrorMessage
		if reason == "" {
			reason = "该元素不允许重命名"
		}
		return LSPPrepareRename{CanRename: false, Reason: reason}
	}
	rng := convertLSPRange(info.TriggerSpan)
	return LSPPrepareRename{
		CanRename:   true,
		Range:       &rng,
		Placeholder: info.DisplayName,
	}
}

// Rename 执行安全重命名并返回工作区编辑或清晰拒绝原因；禁止重命名为保留字或修改标准库/声明文件。
func (s *Session) Rename(fileName string, pos LSPPosition, newName string) (*LSPWorkspaceEdit, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, "", ErrSessionClosed
	}
	if !isValidRenameIdentifier(newName) {
		return nil, fmt.Sprintf("非法的标识符或保留字 %q，不能作为重命名目标", newName), nil
	}
	sf, norm, err := s.sourceFileLocked(fileName)
	if err != nil {
		return nil, "", err
	}
	svc, host := s.newLanguageService(norm)
	prep := s.prepareRenameLocked(sf, norm, pos, svc, host)
	if !prep.CanRename {
		return nil, prep.Reason, nil
	}
	lsPos := lsproto.Position{Line: uint32(maxInt(pos.Line, 0)), Character: uint32(maxInt(pos.Character, 0))}
	resp, err := svc.ProvideRename(lspClientContext(), &lsproto.RenameParams{
		TextDocument: lsproto.TextDocumentIdentifier{Uri: lsconv.FileNameToDocumentURI(norm)},
		Position:     lsPos,
		NewName:      newName,
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if resp.WorkspaceEdit == nil || resp.WorkspaceEdit.Changes == nil || len(*resp.WorkspaceEdit.Changes) == 0 {
		return nil, "未能生成重命名编辑", nil
	}
	changes := make(map[string][]LSPTextEdit, len(*resp.WorkspaceEdit.Changes))
	for uri, edits := range *resp.WorkspaceEdit.Changes {
		targetFile := tspath.NormalizeSlashes(uri.FileName())
		if s.isProtectedFile(targetFile) || !s.userFiles[s.canonicalPath(targetFile)] {
			return nil, "不能重命名或修改内置标准库与外部声明文件", nil
		}
		outEdits := make([]LSPTextEdit, 0, len(edits))
		for _, e := range edits {
			if e == nil {
				continue
			}
			outEdits = append(outEdits, LSPTextEdit{
				Range:   convertLSPRange(e.Range),
				NewText: e.NewText,
			})
		}
		sort.Slice(outEdits, func(i, j int) bool {
			a, b := outEdits[i].Range.Start, outEdits[j].Range.Start
			if a.Line != b.Line {
				return a.Line < b.Line
			}
			return a.Character < b.Character
		})
		changes[targetFile] = outEdits
	}
	return &LSPWorkspaceEdit{Changes: changes}, "", nil
}

func (s *Session) checkProtectedSymbol(sf *ast.SourceFile, offset int) string {
	if s.isProtectedFile(tspath.NormalizeSlashes(sf.FileName())) {
		return "不能重命名内置标准库或声明文件符号"
	}
	node := astnav.GetTouchingPropertyName(sf, offset)
	if node == nil || node.Kind == ast.KindSourceFile {
		return ""
	}
	chk, release := s.program.GetTypeCheckerForFile(context.Background(), sf)
	defer release()

	sym := chk.GetSymbolAtLocation(node)
	if sym == nil {
		return ""
	}
	checkSym := func(target *ast.Symbol) string {
		if target == nil {
			return ""
		}
		for _, decl := range target.Declarations {
			declFile := ast.GetSourceFileOfNode(decl)
			if declFile == nil {
				continue
			}
			declName := tspath.NormalizeSlashes(declFile.FileName())
			if s.isProtectedFile(declName) {
				return "不能重命名内置标准库或声明文件符号"
			}
		}
		return ""
	}
	if sym.Flags&ast.SymbolFlagsAlias != 0 {
		if reason := checkSym(chk.GetAliasedSymbol(sym)); reason != "" {
			return reason
		}
	}
	return ""
}

func (s *Session) isProtectedFile(normName string) bool {
	if _, isStdlib := s.stdlibByFile[s.canonicalPath(normName)]; isStdlib {
		return true
	}
	if bundled.IsBundled(normName) || tspath.IsDeclarationFileName(normName) {
		return true
	}
	return false
}

func (s *Session) filterLocation(loc lsproto.Location) (LSPLocation, bool) {
	targetFile := tspath.NormalizeSlashes(loc.Uri.FileName())
	if s.isProtectedFile(targetFile) || !s.userFiles[s.canonicalPath(targetFile)] {
		return LSPLocation{}, false
	}
	return LSPLocation{
		File:  targetFile,
		Range: convertLSPRange(loc.Range),
	}, true
}

func sortLocations(locs []LSPLocation) []LSPLocation {
	sort.Slice(locs, func(i, j int) bool {
		if locs[i].File != locs[j].File {
			return locs[i].File < locs[j].File
		}
		if locs[i].Range.Start.Line != locs[j].Range.Start.Line {
			return locs[i].Range.Start.Line < locs[j].Range.Start.Line
		}
		return locs[i].Range.Start.Character < locs[j].Range.Start.Character
	})
	return locs
}

func convertLSPRange(r lsproto.Range) LSPRange {
	return LSPRange{
		Start: LSPPosition{Line: int(r.Start.Line), Character: int(r.Start.Character)},
		End:   LSPPosition{Line: int(r.End.Line), Character: int(r.End.Character)},
	}
}

func convertDocSymbols(in []*lsproto.DocumentSymbol) []LSPDocumentSymbol {
	out := make([]LSPDocumentSymbol, 0, len(in))
	for _, s := range in {
		if s == nil {
			continue
		}
		item := LSPDocumentSymbol{
			Name:           s.Name,
			Kind:           int(s.Kind),
			Range:          convertLSPRange(s.Range),
			SelectionRange: convertLSPRange(s.SelectionRange),
		}
		if s.Detail != nil {
			item.Detail = *s.Detail
		}
		if s.Children != nil && len(*s.Children) > 0 {
			item.Children = convertDocSymbols(*s.Children)
		}
		out = append(out, item)
	}
	return out
}

func markupText(c lsproto.MarkupContentOrStringOrMarkedStringWithLanguageOrMarkedStrings) string {
	if c.MarkupContent != nil {
		return c.MarkupContent.Value
	}
	if c.String != nil {
		return *c.String
	}
	if c.MarkedStringWithLanguage != nil {
		return fmt.Sprintf("```%s\n%s\n```", c.MarkedStringWithLanguage.Language, c.MarkedStringWithLanguage.Value)
	}
	return ""
}

// importSpecifierAt 检测光标是否落在同一行的 `import ... from "<prefix>` 字符串内部。
func importSpecifierAt(text string, offset int) (string, bool) {
	if offset < 0 || offset > len(text) {
		return "", false
	}
	lineStart := strings.LastIndexByte(text[:offset], '\n') + 1
	before := text[lineStart:offset]
	fromIdx := strings.LastIndex(before, "from")
	if fromIdx < 0 || !strings.Contains(before, "import") {
		return "", false
	}
	afterFrom := strings.TrimLeft(before[fromIdx+len("from"):], " \t")
	if len(afterFrom) == 0 {
		return "", false
	}
	quote := afterFrom[0]
	if quote != '"' && quote != '\'' {
		return "", false
	}
	spec := afterFrom[1:]
	if strings.IndexByte(spec, quote) >= 0 {
		return "", false
	}
	return spec, true
}

func isValidRenameIdentifier(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if i > 0 && !isLetter && !isDigit {
			return false
		}
	}
	switch name {
	case "await", "break", "case", "catch", "class", "const", "continue", "debugger",
		"default", "delete", "do", "else", "enum", "export", "extends", "false",
		"finally", "for", "function", "if", "import", "in", "instanceof", "new",
		"null", "return", "super", "switch", "this", "throw", "true", "try",
		"typeof", "var", "void", "while", "with", "yield", "let", "static",
		"implements", "interface", "package", "private", "protected", "public",
		"as", "any", "boolean", "constructor", "declare", "get", "infer", "is",
		"keyof", "module", "namespace", "never", "number", "object", "readonly",
		"require", "set", "string", "symbol", "type", "undefined", "unique", "unknown":
		return false
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
