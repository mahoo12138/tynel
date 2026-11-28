package profile

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
)

// Options 控制性能分析报告的聚合维度与筛选策略。
type Options struct {
	SampleType string
	Top        int
	BinaryPath string
	UserOnly   bool
}

// Entry 描述单个函数或单个 .ts 源码行在目标度量维度下的扁平与累计开销。
type Entry struct {
	Symbol    string               `json:"symbol"`
	TynelName string               `json:"tynelName"`
	Kind      debuginfo.SymbolKind `json:"kind"`
	File      string               `json:"file,omitempty"`
	Line      int                  `json:"line,omitempty"`
	Flat      int64                `json:"flat"`
	FlatPct   float64              `json:"flatPct"`
	Cum       int64                `json:"cum"`
	CumPct    float64              `json:"cumPct"`
}

// Report 是 tynel profile 的结构化热点分析结果。
type Report struct {
	SchemaVersion  int         `json:"schemaVersion"`
	ProfilePath    string      `json:"profilePath"`
	SampleType     string      `json:"sampleType"`
	Unit           string      `json:"unit"`
	AvailableTypes []ValueType `json:"availableTypes"`
	SampleCount    int         `json:"sampleCount"`
	TotalValue     int64       `json:"totalValue"`
	UserFlatValue  int64       `json:"userFlatValue"`
	UserFlatPct    float64     `json:"userFlatPct"`
	DurationNanos  int64       `json:"durationNanos,omitempty"`
	Functions      []Entry     `json:"functions"`
	Lines          []Entry     `json:"lines"`
}

// Analyze 对解码后的 pprof Profile 聚合函数与源码行热点；可选通过 BinaryPath
// 补充解析缺失 DWARF 行号信息的地址。
func Analyze(profilePath string, p *Profile, opts Options) (*Report, error) {
	if p == nil {
		return nil, diagnostic.New(diagnostic.Internal, "profile.nil", "缺少已解码的 Profile")
	}
	sampleIdx, vt, err := selectSampleType(p, opts.SampleType)
	if err != nil {
		return nil, err
	}

	var dw *debuginfo.DWARFData
	if strings.TrimSpace(opts.BinaryPath) != "" {
		dw, err = debuginfo.LoadDWARF(opts.BinaryPath)
		if err != nil {
			return nil, err
		}
	}

	type funcKey struct {
		symbol string
		file   string
	}
	type lineKey struct {
		file   string
		line   int
		symbol string
	}

	funcAgg := make(map[funcKey]*Entry)
	lineAgg := make(map[lineKey]*Entry)

	var totalValue int64
	var userFlatValue int64

	resolveLoc := func(locID uint64) []resolvedFrame {
		loc, ok := p.Locations[locID]
		if !ok {
			return nil
		}
		var frames []resolvedFrame
		for _, ln := range loc.Lines {
			fn := p.Functions[ln.FunctionID]
			sym := fn.Name
			if sym == "" {
				sym = fn.SystemName
			}
			file := cleanProfileFile(fn.Filename)
			tynelName, kind := debuginfo.ClassifySymbol(sym, file)
			frames = append(frames, resolvedFrame{
				symbol:    sym,
				tynelName: tynelName,
				kind:      kind,
				file:      file,
				line:      int(ln.Line),
			})
		}
		// 若 pprof 自身缺少符号或行号，且提供了可执行文件，按静态或重定位后地址查 DWARF。
		if len(frames) == 0 || (dw != nil && !hasTSFrame(frames) && loc.Address != 0) {
			if dw != nil {
				for _, pc := range candidatePCs(p, loc, dw) {
					if sym, tn, k, f, l, _, ok := dw.LookupPC(pc); ok {
						return []resolvedFrame{{
							symbol:    sym,
							tynelName: tn,
							kind:      k,
							file:      f,
							line:      l,
						}}
					}
				}
			}
		}
		return frames
	}

	for _, sample := range p.Samples {
		val := sample.Value[sampleIdx]
		if val <= 0 {
			continue
		}
		totalValue += val

		seenFuncs := make(map[funcKey]bool)
		seenLines := make(map[lineKey]bool)
		isLeaf := true

		for _, locID := range sample.LocationID {
			frames := resolveLoc(locID)
			for _, fr := range frames {
				if fr.symbol == "" && fr.file == "" {
					isLeaf = false
					continue
				}
				fk := funcKey{symbol: fr.symbol, file: fr.file}
				ent, exists := funcAgg[fk]
				if !exists {
					ent = &Entry{
						Symbol:    fr.symbol,
						TynelName: fr.tynelName,
						Kind:      fr.kind,
						File:      fr.file,
						Line:      fr.line,
					}
					funcAgg[fk] = ent
				}
				if isLeaf {
					ent.Flat += val
					if fr.kind == debuginfo.KindUser {
						userFlatValue += val
					}
				}
				if !seenFuncs[fk] {
					seenFuncs[fk] = true
					ent.Cum += val
				}

				if fr.file != "" && fr.line > 0 {
					lk := lineKey{file: fr.file, line: fr.line, symbol: fr.symbol}
					lEnt, lExists := lineAgg[lk]
					if !lExists {
						lEnt = &Entry{
							Symbol:    fr.symbol,
							TynelName: fr.tynelName,
							Kind:      fr.kind,
							File:      fr.file,
							Line:      fr.line,
						}
						lineAgg[lk] = lEnt
					}
					if isLeaf {
						lEnt.Flat += val
					}
					if !seenLines[lk] {
						seenLines[lk] = true
						lEnt.Cum += val
					}
				}
				isLeaf = false
			}
		}
	}

	topN := opts.Top
	if topN <= 0 {
		topN = 20
	}

	funcs := finalizeEntries(funcAgg, totalValue, opts.UserOnly, topN)
	lines := finalizeEntries(lineAgg, totalValue, opts.UserOnly, topN)

	userFlatPct := 0.0
	if totalValue > 0 {
		userFlatPct = float64(userFlatValue) * 100.0 / float64(totalValue)
	}

	return &Report{
		SchemaVersion:  1,
		ProfilePath:    profilePath,
		SampleType:     vt.Type,
		Unit:           vt.Unit,
		AvailableTypes: append([]ValueType(nil), p.SampleType...),
		SampleCount:    len(p.Samples),
		TotalValue:     totalValue,
		UserFlatValue:  userFlatValue,
		UserFlatPct:    userFlatPct,
		DurationNanos:  p.DurationNanos,
		Functions:      funcs,
		Lines:          lines,
	}, nil
}

func selectSampleType(p *Profile, requested string) (int, ValueType, error) {
	req := strings.TrimSpace(requested)
	if req != "" {
		for i, vt := range p.SampleType {
			if vt.Type == req {
				return i, vt, nil
			}
		}
		available := make([]string, 0, len(p.SampleType))
		for _, vt := range p.SampleType {
			available = append(available, vt.Type)
		}
		return 0, ValueType{}, diagnostic.New(diagnostic.Source, "profile.unknown-sample",
			"采样文件中不存在样本类型 %q；可用类型：%s", req, strings.Join(available, "、"))
	}

	for _, prefer := range []string{"cpu", "alloc_space", "inuse_space", p.DefaultSampleType} {
		if prefer == "" {
			continue
		}
		for i, vt := range p.SampleType {
			if vt.Type == prefer {
				return i, vt, nil
			}
		}
	}
	last := len(p.SampleType) - 1
	return last, p.SampleType[last], nil
}

type resolvedFrame struct {
	symbol    string
	tynelName string
	kind      debuginfo.SymbolKind
	file      string
	line      int
}

func hasTSFrame(frames []resolvedFrame) bool {
	for _, fr := range frames {
		if strings.HasSuffix(fr.file, ".ts") {
			return true
		}
	}
	return false
}

func candidatePCs(p *Profile, loc Location, dw *debuginfo.DWARFData) []uint64 {
	if loc.Address == 0 {
		return nil
	}
	pcs := []uint64{loc.Address}
	if p != nil && dw != nil && dw.Binary != nil && dw.Binary.TextStart != 0 {
		if m, ok := p.Mappings[loc.MappingID]; ok && m.Start != 0 && loc.Address >= m.Start {
			adjusted := loc.Address - m.Start + m.Offset + dw.Binary.TextStart
			if adjusted != loc.Address {
				pcs = append([]uint64{adjusted}, pcs...)
			}
		}
	}
	return pcs
}
func cleanProfileFile(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<") {
		return s
	}
	return path.Clean(s)
}

func finalizeEntries[K comparable](m map[K]*Entry, total int64, userOnly bool, topN int) []Entry {
	out := make([]Entry, 0, len(m))
	for _, ent := range m {
		if userOnly && ent.Kind != debuginfo.KindUser {
			continue
		}
		cp := *ent
		if total > 0 {
			cp.FlatPct = float64(cp.Flat) * 100.0 / float64(total)
			cp.CumPct = float64(cp.Cum) * 100.0 / float64(total)
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Flat != out[j].Flat {
			return out[i].Flat > out[j].Flat
		}
		if out[i].Cum != out[j].Cum {
			return out[i].Cum > out[j].Cum
		}
		if out[i].TynelName != out[j].TynelName {
			return out[i].TynelName < out[j].TynelName
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

// FormatValue 把统计值按常见时间/字节单位格式化为人类可读文本。
func FormatValue(val int64, unit string) string {
	switch unit {
	case "nanoseconds":
		switch {
		case val >= 1e9:
			return fmt.Sprintf("%.2fs", float64(val)/1e9)
		case val >= 1e6:
			return fmt.Sprintf("%.2fms", float64(val)/1e6)
		case val >= 1e3:
			return fmt.Sprintf("%.1fus", float64(val)/1e3)
		default:
			return fmt.Sprintf("%dns", val)
		}
	case "bytes":
		switch {
		case val >= 1<<20:
			return fmt.Sprintf("%.2fMB", float64(val)/(1<<20))
		case val >= 1<<10:
			return fmt.Sprintf("%.1fKB", float64(val)/(1<<10))
		default:
			return fmt.Sprintf("%dB", val)
		}
	default:
		if unit == "" {
			return fmt.Sprintf("%d", val)
		}
		return fmt.Sprintf("%d %s", val, unit)
	}
}
