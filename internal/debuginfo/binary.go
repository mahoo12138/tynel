package debuginfo

import (
	"debug/buildinfo"
	"debug/dwarf"
	"debug/elf"
	"debug/gosym"
	"debug/macho"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// SymbolAddr 记录二进制符号表中的一个代码地址，用于边界查找与栈偏移还原。
type SymbolAddr struct {
	Name string
	Addr uint64
}

// BuildRecordSummary 保存伴随产物旁可选的 <bin>.build.json 摘要信息。
type BuildRecordSummary struct {
	Entry          string `json:"entry,omitempty"`
	Target         string `json:"target,omitempty"`
	IdentityHash   string `json:"identityHash,omitempty"`
	ArtifactSHA256 string `json:"artifactSha256,omitempty"`
	Debug          bool   `json:"debug,omitempty"`
	Profile        string `json:"profile,omitempty"`
}

// OpenedBinary 封装从磁盘 Mach-O / ELF / PE 可执行文件中读取到的调试元信息。
type OpenedBinary struct {
	Path            string
	Format          string // "macho" | "elf" | "pe"
	Arch            string
	TextStart       uint64
	DWARF           *dwarf.Data
	HasDWARF        bool
	SymTable        *gosym.Table
	Symbols         []SymbolAddr
	Libraries       []string
	HasPprofSymbols bool
	GoVersion       string
	GOOS            string
	GOARCH          string
	CGOEnabled      string
	BuildTags       string
	GCFlags         string
	IsTynel         bool
	DebugBuild      bool
	ProfileMode     string
	BuildRecord     *BuildRecordSummary
}

// OpenBinary 打开并解析原生可执行文件；不可读按环境错误退出 4，格式损坏按退出 1 拒绝。
func OpenBinary(path string) (*OpenedBinary, error) {
	if strings.TrimSpace(path) == "" {
		return nil, diagnostic.New(diagnostic.Usage, "debug.missing-binary", "需要指定原生可执行文件路径")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "debug.file-unreadable",
			"无法访问可执行文件 %s", path).WithDetail(err.Error())
	}
	if info.IsDir() {
		return nil, diagnostic.New(diagnostic.Usage, "debug.invalid-binary",
			"路径 %s 是目录而非可执行文件", path)
	}

	bin := &OpenedBinary{Path: path}

	if ok, err := tryOpenMachO(path, bin); ok {
		if err != nil {
			return nil, err
		}
	} else if ok, err := tryOpenELF(path, bin); ok {
		if err != nil {
			return nil, err
		}
	} else if ok, err := tryOpenPE(path, bin); ok {
		if err != nil {
			return nil, err
		}
	} else {
		return nil, diagnostic.New(diagnostic.Source, "debug.invalid-binary",
			"%s 不是有效的 Mach-O、ELF 或 PE 原生可执行文件", path)
	}

	sort.Slice(bin.Symbols, func(i, j int) bool {
		if bin.Symbols[i].Addr != bin.Symbols[j].Addr {
			return bin.Symbols[i].Addr < bin.Symbols[j].Addr
		}
		return bin.Symbols[i].Name < bin.Symbols[j].Name
	})

	readBuildMetadata(path, bin)
	return bin, nil
}

func tryOpenMachO(path string, bin *OpenedBinary) (bool, error) {
	f, err := macho.Open(path)
	if err != nil {
		var fmtErr *macho.FormatError
		if errors.As(err, &fmtErr) {
			return false, nil
		}
		return false, nil
	}
	defer f.Close()

	bin.Format = "macho"
	bin.Arch = machoArch(f.Cpu)
	if seg := f.Segment("__TEXT"); seg != nil {
		bin.TextStart = seg.Addr
	}
	if sec := f.Section("__text"); sec != nil && sec.Addr != 0 {
		bin.TextStart = sec.Addr
	}
	if d, err := f.DWARF(); err == nil && d != nil {
		bin.DWARF = d
		bin.HasDWARF = true
	}
	if libs, err := f.ImportedLibraries(); err == nil {
		bin.Libraries = libs
	}
	if f.Symtab != nil {
		for _, sym := range f.Symtab.Syms {
			if sym.Name == "" || sym.Value == 0 {
				continue
			}
			bin.Symbols = append(bin.Symbols, SymbolAddr{Name: sym.Name, Addr: sym.Value})
			checkSymbolHints(sym.Name, bin)
		}
	}
	if pclnSec := f.Section("__gopclntab"); pclnSec != nil {
		if pclnData, err := pclnSec.Data(); err == nil && len(pclnData) > 0 {
			lt := gosym.NewLineTable(pclnData, bin.TextStart)
			var symData []byte
			if symSec := f.Section("__gosymtab"); symSec != nil {
				symData, _ = symSec.Data()
			}
			if tbl, err := gosym.NewTable(symData, lt); err == nil {
				bin.SymTable = tbl
				for _, fn := range tbl.Funcs {
					checkSymbolHints(fn.Name, bin)
				}
			}
		}
	}
	return true, nil
}

func tryOpenELF(path string, bin *OpenedBinary) (bool, error) {
	f, err := elf.Open(path)
	if err != nil {
		return false, nil
	}
	defer f.Close()

	bin.Format = "elf"
	bin.Arch = elfArch(f.Machine)
	if sec := f.Section(".text"); sec != nil {
		bin.TextStart = sec.Addr
	}
	if d, err := f.DWARF(); err == nil && d != nil {
		bin.DWARF = d
		bin.HasDWARF = true
	}
	if libs, err := f.ImportedLibraries(); err == nil {
		bin.Libraries = libs
	}
	if syms, err := f.Symbols(); err == nil {
		for _, sym := range syms {
			if sym.Name == "" || sym.Value == 0 {
				continue
			}
			bin.Symbols = append(bin.Symbols, SymbolAddr{Name: sym.Name, Addr: sym.Value})
			checkSymbolHints(sym.Name, bin)
		}
	}
	if pclnSec := f.Section(".gopclntab"); pclnSec != nil {
		if pclnData, err := pclnSec.Data(); err == nil && len(pclnData) > 0 {
			lt := gosym.NewLineTable(pclnData, bin.TextStart)
			var symData []byte
			if symSec := f.Section(".gosymtab"); symSec != nil {
				symData, _ = symSec.Data()
			}
			if tbl, err := gosym.NewTable(symData, lt); err == nil {
				bin.SymTable = tbl
				for _, fn := range tbl.Funcs {
					checkSymbolHints(fn.Name, bin)
				}
			}
		}
	}
	return true, nil
}

func tryOpenPE(path string, bin *OpenedBinary) (bool, error) {
	f, err := pe.Open(path)
	if err != nil {
		return false, nil
	}
	defer f.Close()

	bin.Format = "pe"
	bin.Arch = peArch(f.Machine)
	if sec := f.Section(".text"); sec != nil {
		bin.TextStart = uint64(sec.VirtualAddress)
		if opt, ok := f.OptionalHeader.(*pe.OptionalHeader64); ok {
			bin.TextStart += opt.ImageBase
		}
	}
	if d, err := f.DWARF(); err == nil && d != nil {
		bin.DWARF = d
		bin.HasDWARF = true
	}
	if libs, err := f.ImportedLibraries(); err == nil {
		bin.Libraries = libs
	}
	for _, sym := range f.Symbols {
		if sym.Name == "" {
			continue
		}
		bin.Symbols = append(bin.Symbols, SymbolAddr{Name: sym.Name, Addr: uint64(sym.Value)})
		checkSymbolHints(sym.Name, bin)
	}
	return true, nil
}

func checkSymbolHints(name string, bin *OpenedBinary) {
	if strings.Contains(name, "runtime/pprof.") ||
		strings.Contains(name, "github.com/Mahoo12138/tynel/runtime/prof.") {
		bin.HasPprofSymbols = true
	}
	if strings.HasPrefix(name, "main.tynelPrint") || strings.HasPrefix(name, "main.m0$") {
		bin.IsTynel = true
	}
}

func readBuildMetadata(path string, bin *OpenedBinary) {
	if bi, err := buildinfo.ReadFile(path); err == nil && bi != nil {
		bin.GoVersion = bi.GoVersion
		for _, s := range bi.Settings {
			switch s.Key {
			case "GOOS":
				bin.GOOS = s.Value
			case "GOARCH":
				bin.GOARCH = s.Value
			case "CGO_ENABLED":
				bin.CGOEnabled = s.Value
			case "-tags":
				bin.BuildTags = s.Value
			case "-gcflags":
				bin.GCFlags = s.Value
			}
		}
		if hasBuildTag(bin.BuildTags, "tynelapp") {
			bin.IsTynel = true
		}
		if hasBuildTag(bin.BuildTags, "tyneldebug") ||
			(strings.Contains(bin.GCFlags, "-N") && strings.Contains(bin.GCFlags, "-l")) {
			bin.DebugBuild = true
		}
		switch {
		case hasBuildTag(bin.BuildTags, "tynelprof_cpu"):
			bin.ProfileMode = "cpu"
		case hasBuildTag(bin.BuildTags, "tynelprof_mem"):
			bin.ProfileMode = "mem"
		}
	}

	if raw, err := os.ReadFile(path + ".build.json"); err == nil {
		var rec struct {
			Source *struct {
				Path string `json:"path"`
			} `json:"source"`
			Identity struct {
				Hash           string `json:"hash"`
				ArtifactSHA256 string `json:"artifactSha256"`
				Entry          string `json:"entry"`
				Config         struct {
					Target  string `json:"target"`
					Debug   bool   `json:"debug"`
					Profile string `json:"profile"`
				} `json:"config"`
			} `json:"identity"`
		}
		if json.Unmarshal(raw, &rec) == nil {
			entry := rec.Identity.Entry
			if entry == "" && rec.Source != nil {
				entry = rec.Source.Path
			}
			bin.BuildRecord = &BuildRecordSummary{
				Entry:          entry,
				Target:         rec.Identity.Config.Target,
				IdentityHash:   rec.Identity.Hash,
				ArtifactSHA256: rec.Identity.ArtifactSHA256,
				Debug:          rec.Identity.Config.Debug,
				Profile:        rec.Identity.Config.Profile,
			}
			bin.IsTynel = true
			if rec.Identity.Config.Debug {
				bin.DebugBuild = true
			}
			if rec.Identity.Config.Profile != "" && bin.ProfileMode == "" {
				bin.ProfileMode = rec.Identity.Config.Profile
			}
		}
	}
}

func hasBuildTag(tagsField, want string) bool {
	if tagsField == "" {
		return false
	}
	for _, field := range strings.FieldsFunc(tagsField, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	}) {
		if field == want {
			return true
		}
	}
	return false
}

// LookupSymbolByName 按完整符号名（如 main.m0$add）或未消歧前缀（支持 _tynel_entry_main）查找起始地址。
func (b *OpenedBinary) LookupSymbolByName(name string) (SymbolAddr, bool) {
	if b == nil {
		return SymbolAddr{}, false
	}
	for _, sym := range b.Symbols {
		if sym.Name == name {
			return sym, true
		}
	}
	if b.SymTable != nil {
		if fn := b.SymTable.LookupFunc(name); fn != nil {
			return SymbolAddr{Name: fn.Name, Addr: fn.Entry}, true
		}
	}
	return SymbolAddr{}, false
}

// FormatAddress 将地址格式化为带 0x 前缀的十六进制字符串。
func FormatAddress(addr uint64) string {
	return "0x" + strconv.FormatUint(addr, 16)
}

func machoArch(cpu macho.Cpu) string {
	switch cpu {
	case macho.CpuArm64:
		return "arm64"
	case macho.CpuAmd64:
		return "amd64"
	case macho.Cpu386:
		return "386"
	default:
		return fmt.Sprintf("0x%x", uint32(cpu))
	}
}

func elfArch(m elf.Machine) string {
	switch m {
	case elf.EM_AARCH64:
		return "arm64"
	case elf.EM_X86_64:
		return "amd64"
	case elf.EM_386:
		return "386"
	default:
		return m.String()
	}
}

func peArch(m uint16) string {
	switch m {
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return "amd64"
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return "arm64"
	case pe.IMAGE_FILE_MACHINE_I386:
		return "386"
	default:
		return fmt.Sprintf("0x%x", m)
	}
}
