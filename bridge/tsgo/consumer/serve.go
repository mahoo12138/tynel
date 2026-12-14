package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/capability"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/format"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/modules"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/microsoft/typescript-go/tyneladapter"
)

type serveRequest struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type serveResponse struct {
	ID     int    `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

type syncFile struct {
	File    string `json:"file"`
	Content string `json:"content"`
}

type syncParams struct {
	Files []syncFile        `json:"files"`
	Paths map[string]string `json:"paths,omitempty"`
}

type filePosParams struct {
	File     string                   `json:"file"`
	Position tyneladapter.LSPPosition `json:"position"`
}

type referencesParams struct {
	File               string                   `json:"file"`
	Position           tyneladapter.LSPPosition `json:"position"`
	IncludeDeclaration bool                     `json:"includeDeclaration"`
}

type completionParams struct {
	File             string                   `json:"file"`
	Position         tyneladapter.LSPPosition `json:"position"`
	TriggerCharacter string                   `json:"triggerCharacter,omitempty"`
}

type renameParams struct {
	File     string                   `json:"file"`
	Position tyneladapter.LSPPosition `json:"position"`
	NewName  string                   `json:"newName"`
}

type renameResult struct {
	Edit     *tyneladapter.LSPWorkspaceEdit `json:"edit,omitempty"`
	Rejected string                         `json:"rejected,omitempty"`
}

type moduleDiagnostic struct {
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

type serveDiagnostics struct {
	File              string                `json:"file"`
	Diagnostics       []pipeline.Diagnostic `json:"diagnostics"`
	Capability        []pipeline.Finding    `json:"capability"`
	ModuleDiagnostics []moduleDiagnostic    `json:"moduleDiagnostics"`
}

type serveState struct {
	files   map[string][]byte
	paths   map[string]string
	session *tyneladapter.Session
}

func newServeState() *serveState {
	return &serveState{
		files: make(map[string][]byte),
		paths: make(map[string]string),
	}
}

func (s *serveState) closeSession() {
	if s.session != nil {
		_ = s.session.Close()
		s.session = nil
	}
}

func (s *serveState) sync(p syncParams) error {
	s.closeSession()
	files := make(map[string][]byte, len(p.Files))
	for _, f := range p.Files {
		norm := normalizeServePath(f.File)
		if norm == "" {
			return errors.New("sync 文件路径不能为空")
		}
		files[norm] = []byte(f.Content)
	}
	paths := make(map[string]string, len(p.Paths))
	for k, v := range p.Paths {
		paths[k] = normalizeServePath(v)
	}
	s.files = files
	s.paths = paths
	return nil
}

func (s *serveState) ensureSession(activeFile string) (*tyneladapter.Session, error) {
	if s.session != nil {
		return s.session, nil
	}
	normActive := normalizeServePath(activeFile)
	if len(s.files) == 0 {
		return nil, errors.New("前端会话中没有任何已同步源文件")
	}
	if normActive != "" {
		if _, ok := s.files[normActive]; !ok {
			return nil, fmt.Errorf("文件 %s 未同步到前端会话", normActive)
		}
	}
	keys := make([]string, 0, len(s.files))
	for k := range s.files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if normActive == "" {
		normActive = keys[0]
	}

	inputs := make([]tyneladapter.Input, 0, len(keys))
	for _, k := range keys {
		inputs = append(inputs, tyneladapter.Input{FileName: k, Source: s.files[k]})
	}
	sess, err := tyneladapter.Open(tyneladapter.Options{
		FileName:         normActive,
		Source:           s.files[normActive],
		Files:            inputs,
		Stdlib:           stdlibModules(),
		Paths:            s.paths,
		AllowEmptySource: true,
	})
	if err != nil {
		return nil, err
	}
	s.session = sess
	return sess, nil
}

func (s *serveState) handle(req serveRequest) (result any, stop bool, err error) {
	switch req.Method {
	case "sync":
		var p syncParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		if err := s.sync(p); err != nil {
			return nil, false, err
		}
		return map[string]bool{"ok": true}, false, nil

	case "diagnostics":
		var p struct {
			File string `json:"file"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		res, err := s.collectDiagnostics(p.File)
		return res, false, err

	case "hover":
		var p filePosParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.Hover(norm, p.Position)
		return res, false, err

	case "definition":
		var p filePosParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.Definition(norm, p.Position)
		return res, false, err

	case "references":
		var p referencesParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.References(norm, p.Position, p.IncludeDeclaration)
		return res, false, err

	case "documentSymbol":
		var p struct {
			File string `json:"file"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.DocumentSymbols(norm)
		return res, false, err

	case "completion":
		var p completionParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.Completions(norm, p.Position, p.TriggerCharacter)
		return res, false, err

	case "prepareRename":
		var p filePosParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		res, err := sess.PrepareRename(norm, p.Position)
		return res, false, err

	case "rename":
		var p renameParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, false, err
		}
		norm := normalizeServePath(p.File)
		sess, err := s.ensureSession(norm)
		if err != nil {
			return nil, false, err
		}
		edit, rejected, err := sess.Rename(norm, p.Position, p.NewName)
		if err != nil {
			return nil, false, err
		}
		return renameResult{Edit: edit, Rejected: rejected}, false, nil

	case "format":
		var inputs []format.Input
		if err := json.Unmarshal(req.Params, &inputs); err != nil {
			return nil, false, err
		}
		outputs := make([]format.Output, 0, len(inputs))
		for _, in := range inputs {
			formatted, diags, fErr := tyneladapter.Format(in.Path, in.Source)
			if fErr != nil {
				return nil, false, fErr
			}
			outputs = append(outputs, format.Output{
				Path:        in.Path,
				Formatted:   formatted,
				Diagnostics: convert(diags),
			})
		}
		return outputs, false, nil

	case "shutdown":
		s.closeSession()
		return map[string]bool{"ok": true}, true, nil

	default:
		return nil, false, fmt.Errorf("未知会话方法 %q", req.Method)
	}
}

func (s *serveState) collectDiagnostics(file string) (*serveDiagnostics, error) {
	norm := normalizeServePath(file)
	content, ok := s.files[norm]
	if !ok {
		return nil, fmt.Errorf("文件 %s 未同步到前端会话", norm)
	}
	snap, err := source.New(norm, content, source.DefaultLimits())
	if err != nil {
		return nil, err
	}
	sess, err := s.ensureSession(norm)
	if err != nil {
		return nil, err
	}

	rawTS, err := sess.DiagnosticsForFile(norm)
	if err != nil {
		return nil, err
	}
	mappedTS, err := snap.MapDiagnostics(convert(rawTS))
	if err != nil {
		return nil, err
	}

	out := &serveDiagnostics{
		File:              norm,
		Diagnostics:       make([]pipeline.Diagnostic, 0, len(mappedTS)),
		Capability:        []pipeline.Finding{},
		ModuleDiagnostics: []moduleDiagnostic{},
	}
	hasTSErr := false
	for _, d := range mappedTS {
		if d.Severity == source.SeverityError {
			hasTSErr = true
		}
		out.Diagnostics = append(out.Diagnostics, flatten(d))
	}
	if hasTSErr {
		return out, nil
	}

	rawFacts, err := sess.FactsForFile(norm)
	if err != nil {
		return nil, err
	}
	entryFacts, err := frontend.Decode(rawFacts)
	if err != nil {
		return nil, err
	}

	hasSemaErr := false
	for _, f := range sema.Check(snap, entryFacts) {
		if f.Code == "sema.definite-assignment" || f.Code == "sema.readonly-assign" {
			out.Diagnostics = append(out.Diagnostics, semaFindingToPipeline(f))
			hasSemaErr = true
		}
	}
	if hasSemaErr {
		return out, nil
	}

	findings, err := capability.Check(snap, entryFacts)
	if err != nil {
		return nil, err
	}
	for _, d := range findings {
		out.Capability = append(out.Capability, pipeline.Finding{
			File:     d.File,
			Line:     d.Line,
			Column:   d.Column,
			Category: d.Category.String(),
			Code:     d.Code,
			Message:  d.Message,
		})
	}

	// 检查跨模块符号绑定与初始化规则（如 module.type-import、module.missing-export、module.captured-variable）。
	depFacts, err := s.collectReachableDepFacts(sess, entryFacts)
	if err == nil {
		table, modErr := modules.Build(entryFacts, depFacts)
		if modErr == nil {
			_, modErr = modules.Plan(table)
		}
		if modErr != nil {
			var d *diagnostic.Diagnostic
			if errors.As(modErr, &d) && d.Category == diagnostic.Source &&
				(strings.HasPrefix(d.Code, "module.") || strings.HasPrefix(d.Code, "init.")) {
				out.ModuleDiagnostics = append(out.ModuleDiagnostics, mapModuleDiagnostic(snap, entryFacts, d))
			}
		}
	}

	return out, nil
}

func (s *serveState) collectReachableDepFacts(sess *tyneladapter.Session, entry *frontend.Facts) ([]*frontend.Facts, error) {
	seen := map[string]bool{entry.ModulePath: true}
	queue := make([]string, 0)
	enqueue := func(f *frontend.Facts) {
		for _, dep := range f.Dependencies {
			if _, isStd := stdlib.Lookup(dep.Module); isStd {
				continue
			}
			m := normalizeServePath(dep.Module)
			if !seen[m] {
				if _, ok := s.files[m]; ok {
					seen[m] = true
					queue = append(queue, m)
				}
			}
		}
	}
	enqueue(entry)
	var depFacts []*frontend.Facts
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		raw, err := sess.FactsForFile(cur)
		if err != nil {
			return nil, err
		}
		decoded, err := frontend.Decode(raw)
		if err != nil {
			return nil, err
		}
		depFacts = append(depFacts, decoded)
		enqueue(decoded)
	}
	return depFacts, nil
}

func mapModuleDiagnostic(snap *source.Snapshot, facts *frontend.Facts, d *diagnostic.Diagnostic) moduleDiagnostic {
	start, length := findModuleDiagnosticSpan(facts, d)
	if start >= 0 && start <= snap.Size() && start+length <= snap.Size() {
		if sp, err := snap.Position(start); err == nil {
			ep := sp
			if length > 0 {
				if p2, err := snap.Position(start + length); err == nil {
					ep = p2
				}
			}
			return moduleDiagnostic{
				File:      snap.Path(),
				Line:      sp.Line,
				Column:    sp.Column,
				EndLine:   ep.Line,
				EndColumn: ep.Column,
				Start:     start,
				Length:    length,
				Code:      d.Code,
				Message:   d.Message,
			}
		}
	}
	return moduleDiagnostic{
		File:      snap.Path(),
		Line:      1,
		Column:    1,
		EndLine:   1,
		EndColumn: 1,
		Code:      d.Code,
		Message:   d.Message,
	}
}

func findModuleDiagnosticSpan(facts *frontend.Facts, d *diagnostic.Diagnostic) (int, int) {
	switch d.Code {
	case "module.type-import", "module.missing-export":
		for _, imp := range facts.Imports {
			if !imp.TypeOnly && strings.Contains(d.Message, fmt.Sprintf("%q", imp.Imported)) {
				return imp.Start, imp.Length
			}
		}
	case "module.duplicate-export":
		for _, exp := range facts.Exports {
			if strings.Contains(d.Message, fmt.Sprintf("%q", exp.Name)) {
				return exp.Start, exp.Length
			}
		}
	case "module.captured-variable":
		for _, decl := range facts.Declarations {
			if decl.Kind == frontend.DeclFunction && strings.Contains(d.Message, fmt.Sprintf("%q", decl.Name)) {
				return decl.Start, decl.Length
			}
		}
	}
	return 0, 0
}

func normalizeServePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(p))
}

func runServe(in io.Reader, out io.Writer) {
	state := newServeState()
	defer state.closeSession()

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req serveRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(serveResponse{ID: 0, Error: err.Error()})
			continue
		}
		res, stop, err := state.handle(req)
		resp := serveResponse{ID: req.ID}
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.Result = res
		}
		_ = enc.Encode(resp)
		if stop {
			return
		}
	}
}
