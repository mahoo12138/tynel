package debuginfo

import (
	"debug/dwarf"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// VarInfo 描述 DWARF 调试段中函数形参或局部变量的名称、类型与源码声明行。
type VarInfo struct {
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Line     int    `json:"line,omitempty"`
	IsParam  bool   `json:"isParam,omitempty"`
	Internal bool   `json:"internal,omitempty"`
}

// FunctionInfo 描述 DWARF 中的函数符号及其映射到 TypeScript 的名字、位置和变量表。
type FunctionInfo struct {
	Symbol    string     `json:"symbol"`
	TynelName string     `json:"tynelName"`
	Kind      SymbolKind `json:"kind"`
	File      string     `json:"file,omitempty"`
	Line      int        `json:"line,omitempty"`
	LowPC     string     `json:"lowPc,omitempty"`
	HighPC    string     `json:"highPc,omitempty"`
	lowPCNum  uint64
	highPCNum uint64
	Params    []VarInfo `json:"params,omitempty"`
	Locals    []VarInfo `json:"locals,omitempty"`
}

// LineMapping 记录一段机器指令区间与源文件的行列映射。
type LineMapping struct {
	Address    string `json:"address"`
	EndAddress string `json:"endAddress,omitempty"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Column     int    `json:"column,omitempty"`
	IsStmt     bool   `json:"isStmt,omitempty"`
	addr       uint64
	endAddr    uint64
}

// DWARFData 保存从可执行文件 DWARF 提取并索引的编译单元、行号表和函数表。
type DWARFData struct {
	Binary        *OpenedBinary
	SourceFiles   []string
	TSSourceFiles []string
	Functions     []FunctionInfo
	Lines         []LineMapping
}

// InspectOptions 控制 tynel debug inspect 的检查和过滤行为。
type InspectOptions struct {
	IncludeAll   bool
	RequireDebug bool
	DebuggerPath string
}

// InspectReport 是 tynel debug inspect 输出的完整结构化检查结果。
type InspectReport struct {
	SchemaVersion   int                 `json:"schemaVersion"`
	Binary          string              `json:"binary"`
	Format          string              `json:"format"`
	Arch            string              `json:"arch"`
	GoVersion       string              `json:"goVersion,omitempty"`
	Target          string              `json:"target,omitempty"`
	TextStart       string              `json:"textStart,omitempty"`
	HasDWARF        bool                `json:"hasDWARF"`
	DebugBuild      bool                `json:"debugBuild"`
	ProfileMode     string              `json:"profileMode,omitempty"`
	HasPprofSymbols bool                `json:"hasPprofSymbols"`
	DebuggerChecked string              `json:"debuggerChecked,omitempty"`
	BuildTags       string              `json:"buildTags,omitempty"`
	GCFlags         string              `json:"gcFlags,omitempty"`
	BuildRecord     *BuildRecordSummary `json:"buildRecord,omitempty"`
	Libraries       []string            `json:"libraries,omitempty"`
	Warnings        []string            `json:"warnings,omitempty"`
	TSSourceFiles   []string            `json:"tsSourceFiles"`
	SourceFiles     []string            `json:"sourceFiles,omitempty"`
	Functions       []FunctionInfo      `json:"functions"`
}

// LinesOptions 控制 tynel debug lines 的过滤参数。
type LinesOptions struct {
	File       string
	IncludeAll bool
}

// LinesReport 是 tynel debug lines 的结构化输出。
type LinesReport struct {
	SchemaVersion int           `json:"schemaVersion"`
	Binary        string        `json:"binary"`
	DebugBuild    bool          `json:"debugBuild"`
	Warnings      []string      `json:"warnings,omitempty"`
	Lines         []LineMapping `json:"lines"`
}

// StackOptions 控制调用栈还原行为。
type StackOptions struct {
	BaseAddr uint64
}

// StackFrame 表示还原后的单层调用栈帧。
type StackFrame struct {
	Raw       string     `json:"raw"`
	Address   string     `json:"address,omitempty"`
	Symbol    string     `json:"symbol,omitempty"`
	TynelName string     `json:"tynelName,omitempty"`
	Kind      SymbolKind `json:"kind,omitempty"`
	File      string     `json:"file,omitempty"`
	Line      int        `json:"line,omitempty"`
	Column    int        `json:"column,omitempty"`
	Resolved  bool       `json:"resolved"`
	Note      string     `json:"note,omitempty"`
}

// StackReport 是 tynel debug stack 的结构化输出。
type StackReport struct {
	SchemaVersion int          `json:"schemaVersion"`
	Binary        string       `json:"binary"`
	Format        string       `json:"format"`
	BaseOffset    string       `json:"baseOffset,omitempty"`
	Frames        []StackFrame `json:"frames"`
}

// LoadDWARF 打开二进制并解析全部 DWARF 函数、变量与行号表。
func LoadDWARF(path string) (*DWARFData, error) {
	bin, err := OpenBinary(path)
	if err != nil {
		return nil, err
	}
	if !bin.HasDWARF || bin.DWARF == nil {
		return nil, diagnostic.New(diagnostic.Source, "debug.no-dwarf",
			"%s 不包含 DWARF 调试段（可能已被 strip 或使用 -ldflags=-w 构建）", path)
	}
	return parseDWARF(bin)
}

func parseDWARF(bin *OpenedBinary) (*DWARFData, error) {
	d := bin.DWARF
	data := &DWARFData{Binary: bin}

	seenFiles := make(map[string]bool)
	seenTS := make(map[string]bool)
	recordFile := func(name string) {
		norm := normalizeDWARFFile(name)
		if norm == "" || strings.HasPrefix(norm, "<") {
			return
		}
		if !seenFiles[norm] {
			seenFiles[norm] = true
			data.SourceFiles = append(data.SourceFiles, norm)
		}
		if strings.HasSuffix(norm, ".ts") && !seenTS[norm] {
			seenTS[norm] = true
			data.TSSourceFiles = append(data.TSSourceFiles, norm)
		}
	}

	r := d.Reader()
	var cuFiles []*dwarf.LineFile
	var currentFn *FunctionInfo
	var depth int

	flushFn := func() {
		if currentFn != nil {
			data.Functions = append(data.Functions, *currentFn)
			currentFn = nil
		}
	}

	for {
		entry, err := r.Next()
		if err != nil {
			return nil, diagnostic.New(diagnostic.Source, "debug.invalid-dwarf",
				"解析 %s 的 DWARF 调试段失败", bin.Path).WithDetail(err.Error())
		}
		if entry == nil {
			break
		}
		if entry.Tag == 0 {
			if depth > 0 {
				depth--
				if depth == 1 && currentFn != nil {
					flushFn()
				}
			}
			continue
		}

		switch entry.Tag {
		case dwarf.TagCompileUnit:
			flushFn()
			cuFiles = nil
			depth = 0
			if lr, err := d.LineReader(entry); err == nil && lr != nil {
				cuLines, files := readLineEntries(lr)
				cuFiles = files
				for _, f := range files {
					if f != nil {
						recordFile(f.Name)
					}
				}
				data.Lines = append(data.Lines, cuLines...)
			}
		case dwarf.TagSubprogram:
			flushFn()
			symName, _ := entry.Val(dwarf.AttrName).(string)
			declFile := resolveDeclFile(entry, cuFiles)
			if declFile != "" {
				recordFile(declFile)
			}
			declLine := intAttr(entry, dwarf.AttrDeclLine)
			ranges, _ := d.Ranges(entry)
			var low, high uint64
			if len(ranges) > 0 {
				low = ranges[0][0]
				high = ranges[0][1]
			}
			tynelName, kind := ClassifySymbol(symName, declFile)
			fn := &FunctionInfo{
				Symbol:    symName,
				TynelName: tynelName,
				Kind:      kind,
				File:      declFile,
				Line:      declLine,
				lowPCNum:  low,
				highPCNum: high,
			}
			if low != 0 {
				fn.LowPC = FormatAddress(low)
				fn.HighPC = FormatAddress(high)
			}
			if entry.Children {
				currentFn = fn
			} else {
				data.Functions = append(data.Functions, *fn)
			}
		case dwarf.TagFormalParameter, dwarf.TagVariable:
			if currentFn != nil {
				name, _ := entry.Val(dwarf.AttrName).(string)
				if name != "" {
					v := VarInfo{
						Name:     name,
						Type:     resolveTypeName(d, entry),
						Line:     intAttr(entry, dwarf.AttrDeclLine),
						IsParam:  entry.Tag == dwarf.TagFormalParameter,
						Internal: isInternalVarName(name),
					}
					if v.IsParam {
						currentFn.Params = append(currentFn.Params, v)
					} else {
						currentFn.Locals = append(currentFn.Locals, v)
					}
				}
			}
		}

		if entry.Children {
			depth++
		}
	}
	flushFn()

	sort.Strings(data.SourceFiles)
	sort.Strings(data.TSSourceFiles)
	sort.Slice(data.Lines, func(i, j int) bool {
		if data.Lines[i].addr != data.Lines[j].addr {
			return data.Lines[i].addr < data.Lines[j].addr
		}
		if data.Lines[i].File != data.Lines[j].File {
			return data.Lines[i].File < data.Lines[j].File
		}
		return data.Lines[i].Line < data.Lines[j].Line
	})
	sort.Slice(data.Functions, func(i, j int) bool {
		if data.Functions[i].lowPCNum != data.Functions[j].lowPCNum {
			return data.Functions[i].lowPCNum < data.Functions[j].lowPCNum
		}
		return data.Functions[i].Symbol < data.Functions[j].Symbol
	})
	return data, nil
}

func readLineEntries(lr *dwarf.LineReader) ([]LineMapping, []*dwarf.LineFile) {
	var raw []LineMapping
	var le dwarf.LineEntry
	seqStart := 0
	for {
		err := lr.Next(&le)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			break
		}
		if le.EndSequence {
			if seqStart < len(raw) && le.Address > raw[len(raw)-1].addr {
				raw[len(raw)-1].endAddr = le.Address
				raw[len(raw)-1].EndAddress = FormatAddress(le.Address)
			}
			seqStart = len(raw)
			continue
		}
		file := ""
		if le.File != nil {
			file = normalizeDWARFFile(le.File.Name)
		}
		if len(raw) > seqStart && le.Address > raw[len(raw)-1].addr {
			raw[len(raw)-1].endAddr = le.Address
			raw[len(raw)-1].EndAddress = FormatAddress(le.Address)
		}
		if file == "" {
			continue
		}
		raw = append(raw, LineMapping{
			Address: FormatAddress(le.Address),
			File:    file,
			Line:    le.Line,
			Column:  le.Column,
			IsStmt:  le.IsStmt,
			addr:    le.Address,
		})
	}
	return raw, append([]*dwarf.LineFile(nil), lr.Files()...)
}

func resolveDeclFile(entry *dwarf.Entry, files []*dwarf.LineFile) string {
	idx := intAttr(entry, dwarf.AttrDeclFile)
	if idx <= 0 || idx >= len(files) || files[idx] == nil {
		return ""
	}
	return normalizeDWARFFile(files[idx].Name)
}

func intAttr(entry *dwarf.Entry, attr dwarf.Attr) int {
	val, ok := entry.Val(attr).(int64)
	if !ok {
		return 0
	}
	return int(val)
}

func resolveTypeName(d *dwarf.Data, entry *dwarf.Entry) string {
	off, ok := entry.Val(dwarf.AttrType).(dwarf.Offset)
	if !ok {
		return ""
	}
	typ, err := d.Type(off)
	if err != nil || typ == nil {
		return ""
	}
	return typ.String()
}

func isInternalVarName(name string) bool {
	return strings.HasPrefix(name, "~") ||
		strings.HasPrefix(name, "_") ||
		strings.HasPrefix(name, "autotmp_")
}

func normalizeDWARFFile(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<") {
		return s
	}
	return path.Clean(s)
}

// Inspect 检查原生产物并输出结构化元信息、函数列表及参数/局部变量视图。
func Inspect(path string, opts InspectOptions) (*InspectReport, error) {
	if strings.TrimSpace(opts.DebuggerPath) != "" {
		resolved, err := exec.LookPath(opts.DebuggerPath)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "debug.debugger-missing",
				"找不到宿主调试器 %q", opts.DebuggerPath).WithDetail(err.Error())
		}
		opts.DebuggerPath = resolved
	}

	dw, err := LoadDWARF(path)
	if err != nil {
		return nil, err
	}
	bin := dw.Binary

	if opts.RequireDebug && !bin.DebugBuild {
		return nil, diagnostic.New(diagnostic.Source, "debug.not-debug-build",
			"%s 未使用 --debug 编译；使用 tynel build --debug 重新构建以保留完整局部变量与参数调试信息", path)
	}

	target := ""
	if bin.GOOS != "" && bin.GOARCH != "" {
		target = bin.GOOS + "/" + bin.GOARCH
	}
	rep := &InspectReport{
		SchemaVersion:   1,
		Binary:          bin.Path,
		Format:          bin.Format,
		Arch:            bin.Arch,
		GoVersion:       bin.GoVersion,
		Target:          target,
		TextStart:       FormatAddress(bin.TextStart),
		HasDWARF:        bin.HasDWARF,
		DebugBuild:      bin.DebugBuild,
		ProfileMode:     bin.ProfileMode,
		HasPprofSymbols: bin.HasPprofSymbols,
		DebuggerChecked: opts.DebuggerPath,
		BuildTags:       bin.BuildTags,
		GCFlags:         bin.GCFlags,
		BuildRecord:     bin.BuildRecord,
		Libraries:       bin.Libraries,
		TSSourceFiles:   nonNilStrings(dw.TSSourceFiles),
		Functions:       []FunctionInfo{},
	}
	if !bin.DebugBuild {
		rep.Warnings = append(rep.Warnings, "当前产物未使用 --debug 编译（未传 -gcflags=all=-N -l），部分函数或局部变量可能已被内联或优化")
	}
	if opts.IncludeAll {
		rep.SourceFiles = nonNilStrings(dw.SourceFiles)
	}

	for _, fn := range dw.Functions {
		if !opts.IncludeAll && fn.Kind != KindUser {
			continue
		}
		filtered := fn
		if !opts.IncludeAll {
			filtered.Params = filterVars(fn.Params, false)
			filtered.Locals = filterVars(fn.Locals, false)
		}
		rep.Functions = append(rep.Functions, filtered)
	}
	return rep, nil
}

func filterVars(vars []VarInfo, includeInternal bool) []VarInfo {
	out := make([]VarInfo, 0, len(vars))
	for _, v := range vars {
		if !includeInternal && v.Internal {
			continue
		}
		out = append(out, v)
	}
	return out
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return in
}

// Lines 返回原生产物 DWARF 行号映射表。默认只保留 .ts 源文件，IncludeAll 时输出全部文件。
func Lines(binPath string, opts LinesOptions) (*LinesReport, error) {
	dw, err := LoadDWARF(binPath)
	if err != nil {
		return nil, err
	}
	filter := normalizeDWARFFile(opts.File)
	if filter == "." {
		filter = ""
	}
	rep := &LinesReport{
		SchemaVersion: 1,
		Binary:        dw.Binary.Path,
		DebugBuild:    dw.Binary.DebugBuild,
		Lines:         []LineMapping{},
	}
	if !dw.Binary.DebugBuild {
		rep.Warnings = append(rep.Warnings, "当前产物未使用 --debug 编译，行号表反映优化/内联后的地址分布")
	}
	for _, lm := range dw.Lines {
		if filter != "" {
			if lm.File != filter && !strings.HasSuffix(lm.File, "/"+filter) {
				continue
			}
		} else if !opts.IncludeAll && !strings.HasSuffix(lm.File, ".ts") {
			continue
		}
		rep.Lines = append(rep.Lines, lm)
	}
	return rep, nil
}

// LookupPC 按静态程序计数器（PC）查找最精确的 DWARF 函数、源码文件、行与列。
func (d *DWARFData) LookupPC(pc uint64) (symbol, tynelName string, kind SymbolKind, file string, line, col int, ok bool) {
	if d == nil || pc == 0 {
		return "", "", "", "", 0, 0, false
	}
	fn := d.findFunctionByPC(pc)
	lm := d.findLineByPC(pc)

	if fn != nil {
		symbol = fn.Symbol
		tynelName = fn.TynelName
		kind = fn.Kind
		file = fn.File
		line = fn.Line
	}
	if lm != nil {
		file = lm.File
		line = lm.Line
		col = lm.Column
		if fn != nil {
			tynelName, kind = ClassifySymbol(symbol, file)
		}
	}
	if symbol == "" && d.Binary != nil && d.Binary.SymTable != nil {
		f, l, symFn := d.Binary.SymTable.PCToLine(pc)
		if symFn != nil {
			symbol = symFn.Name
			if file == "" {
				file = normalizeDWARFFile(f)
			}
			if line == 0 {
				line = l
			}
			tynelName, kind = ClassifySymbol(symbol, file)
		}
	}
	if symbol == "" && lm == nil {
		return "", "", "", "", 0, 0, false
	}
	if tynelName == "" && symbol != "" {
		tynelName, kind = ClassifySymbol(symbol, file)
	}
	return symbol, tynelName, kind, file, line, col, true
}

func (d *DWARFData) findFunctionByPC(pc uint64) *FunctionInfo {
	for i := range d.Functions {
		fn := &d.Functions[i]
		if fn.lowPCNum != 0 && pc >= fn.lowPCNum && pc < fn.highPCNum {
			return fn
		}
	}
	return nil
}

func (d *DWARFData) findLineByPC(pc uint64) *LineMapping {
	if len(d.Lines) == 0 {
		return nil
	}
	idx := sort.Search(len(d.Lines), func(i int) bool {
		return d.Lines[i].addr > pc
	}) - 1
	if idx < 0 {
		return nil
	}
	lm := &d.Lines[idx]
	if lm.endAddr != 0 && pc >= lm.endAddr {
		return nil
	}
	return lm
}

// LookupLine 查找给定源文件（完整路径或后缀）与行号匹配的首条或全部机器指令地址。
func (d *DWARFData) LookupLine(filePath string, line int) (resolvedFile string, addr uint64, ok bool) {
	if d == nil || line <= 0 {
		return "", 0, false
	}
	target := normalizeDWARFFile(filePath)
	for _, lm := range d.Lines {
		if lm.Line != line {
			continue
		}
		if lm.File == target || strings.HasSuffix(lm.File, "/"+target) || path.Base(lm.File) == path.Base(target) {
			return lm.File, lm.addr, true
		}
	}
	return "", 0, false
}

var (
	reHexPC    = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	reSymPlus  = regexp.MustCompile(`([A-Za-z0-9_./$]+)\+(0x[0-9a-fA-F]+|[0-9]+)`)
	reCallExpr = regexp.MustCompile(`^([A-Za-z0-9_./$]+)\(.*\)$`)
)

// ResolveStack 将十六进制 PC 地址、symbol+offset 表达式或原生崩溃栈行列表还原为源码位置。
func ResolveStack(binPath string, inputs []string, opts StackOptions) (*StackReport, error) {
	dw, err := LoadDWARF(binPath)
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "debug.missing-stack-input",
			"stack 需要至少一个地址、符号偏移（symbol+0xoff）或 --input 堆栈文件")
	}

	rep := &StackReport{
		SchemaVersion: 1,
		Binary:        dw.Binary.Path,
		Format:        dw.Binary.Format,
		Frames:        make([]StackFrame, 0, len(inputs)),
	}
	if opts.BaseAddr != 0 {
		rep.BaseOffset = FormatAddress(opts.BaseAddr)
	}

	for _, raw := range inputs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		rep.Frames = append(rep.Frames, dw.resolveStackLine(trimmed, opts.BaseAddr))
	}
	if len(rep.Frames) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "debug.missing-stack-input",
			"输入中没有可解析的调用栈地址或符号")
	}
	return rep, nil
}

func (d *DWARFData) resolveStackLine(raw string, baseAddr uint64) StackFrame {
	frame := StackFrame{Raw: raw}

	// 1. 优先尝试 symbol+offset（不依赖 ASLR 基址）。
	if m := reSymPlus.FindStringSubmatch(raw); len(m) == 3 {
		symName, offStr := m[1], m[2]
		if off, err := parseUintAuto(offStr); err == nil {
			if sym, ok := d.Binary.LookupSymbolByName(symName); ok {
				pc := sym.Addr + off
				frame.Address = FormatAddress(pc)
				if s, tn, k, f, l, c, found := d.LookupPC(pc); found {
					frame.Symbol = s
					frame.TynelName = tn
					frame.Kind = k
					frame.File = f
					frame.Line = l
					frame.Column = c
					frame.Resolved = true
					return frame
				}
			}
		}
	}

	// 2. 尝试匹配十六进制 PC 地址，必要时结合 --base 修正 ASLR 偏移。
	if hexTok := reHexPC.FindString(raw); hexTok != "" {
		if pc, err := strconv.ParseUint(strings.TrimPrefix(hexTok, "0x"), 16, 64); err == nil {
			staticPC := pc
			if baseAddr != 0 && d.Binary.TextStart != 0 && pc >= baseAddr {
				staticPC = pc - baseAddr + d.Binary.TextStart
			}
			frame.Address = FormatAddress(staticPC)
			if s, tn, k, f, l, c, found := d.LookupPC(staticPC); found {
				frame.Symbol = s
				frame.TynelName = tn
				frame.Kind = k
				frame.File = f
				frame.Line = l
				frame.Column = c
				frame.Resolved = true
				return frame
			}
			frame.Note = fmt.Sprintf("地址 %s 未命中任何 DWARF 或 gopclntab 条目", FormatAddress(staticPC))
			return frame
		}
	}

	// 3. 尝试纯符号名或 Go 栈函数名行（如 main.m0$foo(...)）。
	symCandidate := raw
	if m := reCallExpr.FindStringSubmatch(raw); len(m) == 2 {
		symCandidate = m[1]
	}
	if sym, ok := d.Binary.LookupSymbolByName(symCandidate); ok {
		frame.Address = FormatAddress(sym.Addr)
		if s, tn, k, f, l, c, found := d.LookupPC(sym.Addr); found {
			frame.Symbol = s
			frame.TynelName = tn
			frame.Kind = k
			frame.File = f
			frame.Line = l
			frame.Column = c
			frame.Resolved = true
			return frame
		}
	}

	frame.Note = "无法识别为十六进制地址或已知符号"
	return frame
}

func parseUintAuto(s string) (uint64, error) {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strconv.ParseUint(s[2:], 16, 64)
	}
	return strconv.ParseUint(s, 10, 64)
}
