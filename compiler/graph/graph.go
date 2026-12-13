// Package graph 在项目根下递归发现显式相对导入，固定每个文件的字节快照，
// 并在进入检查和降低之前拒绝缺失目标与值依赖环。
//
// 图只认 tsgo 给出的导入声明：调用方通过 Scanner 提供每条导入的 specifier、
// 位置和 type-only 标记。路径解析仍由 project 负责，所以裸模块、越界和大小写
// 歧义会在同一处失败。图不执行 TypeScript，也不按正则扫描源码。
package graph

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/project"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// Import 是扫描器返回的一条导入声明。
type Import struct {
	Specifier string
	Start     int
	Length    int
	TypeOnly  bool
	Resolved  string // tsgo 解析出的绝对路径；未知时为空
}

// Scanner 读取一个文件的导入声明。实现必须使用 TypeScript 语法树，
// 不能用正则或字符串搜索代替。
type Scanner interface {
	Imports(file project.File) ([]Import, error)
}

// Edge 是图中的一条有向边。TypeOnly 为真时，这条边只用于类型空间，
// 不产生运行时值。
type Edge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Specifier string `json:"specifier"`
	TypeOnly  bool   `json:"typeOnly"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
}

// FileInfo 是报告里的文件身份，不包含源字节。
type FileInfo struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// StdlibInfo 是图引用的内置标准库模块身份。它不参与用户磁盘文件的哈希校验，
// 其实际内容摘要由编译器工具链和构建身份记录。
type StdlibInfo struct {
	Specifier string `json:"specifier"`
	SHA256    string `json:"sha256"`
}

// Graph 是一次依赖载入的结果。Files 按发现顺序排列，Entry 是第一项；
// 同一个文件只出现一次。
type Graph struct {
	Entry  project.File
	Files  []project.File
	Stdlib []StdlibInfo
	Edges  []Edge
	Hash   string
}

// Report 是给命令行输出的稳定形状，不含源字节。
type Report struct {
	Entry  string       `json:"entry"`
	Files  []FileInfo   `json:"files"`
	Stdlib []StdlibInfo `json:"stdlib,omitempty"`
	Edges  []Edge       `json:"edges"`
	Hash   string       `json:"hash"`
}

// Load 从 entry 出发递归载入依赖。遇到缺失目标、越界路径或值依赖环时返回
// 错误，不返回半个图。类型边同样递归载入，让检查器看到全部声明，但不参与
// 环检测。
//
// resolver 只负责把导入请求变成项目文件；本包不假设它一定是 *project.Root。
// 当前相对路径解析和未来的 @tynel/* 解析器因此可以共用同一套图构建与环检测。
func Load(resolver project.Resolver, entry project.File, scan Scanner) (*Graph, error) {
	if resolver == nil || scan == nil {
		return nil, diagnostic.New(diagnostic.Internal, "graph.missing-input", "依赖图缺少解析器或扫描器")
	}
	g := &Graph{Entry: entry}
	seen := make(map[string]bool)
	seenStdlib := make(map[string]bool)

	var visit func(project.File) error
	visit = func(file project.File) error {
		if seen[file.Path] {
			return nil
		}
		seen[file.Path] = true
		g.Files = append(g.Files, file)
		if strings.HasSuffix(strings.ToLower(file.Path), ".json") {
			return nil
		}

		imports, err := scan.Imports(file)
		if err != nil {
			return err
		}
		for _, imp := range imports {
			if stdlib.IsSpecifier(imp.Specifier) {
				mod, ok := stdlib.Lookup(imp.Specifier)
				if !ok {
					return diagnostic.New(diagnostic.Source, "stdlib.unknown-module", "找不到标准库模块 %q", imp.Specifier)
				}
				if imp.Resolved != "" && imp.Resolved != mod.Specifier {
					return diagnostic.New(diagnostic.Source, "graph.resolution-mismatch",
						"tsgo 把 %q 解析为 %s，标准库解析为 %s", imp.Specifier, imp.Resolved, mod.Specifier)
				}
				g.Edges = append(g.Edges, Edge{
					From:      file.Path,
					To:        mod.Specifier,
					Specifier: imp.Specifier,
					TypeOnly:  imp.TypeOnly,
					Start:     imp.Start,
					Length:    imp.Length,
				})
				if !seenStdlib[mod.Specifier] {
					seenStdlib[mod.Specifier] = true
					g.Stdlib = append(g.Stdlib, StdlibInfo{Specifier: mod.Specifier, SHA256: mod.SHA256})
				}
				continue
			}
			target, err := resolver.ResolveImport(file, imp.Specifier)
			if err != nil {
				return err
			}
			if imp.Resolved != "" && imp.Resolved != target.Abs {
				return diagnostic.New(diagnostic.Source, "graph.resolution-mismatch",
					"tsgo 把 %q 解析为 %s，项目解析为 %s", imp.Specifier, imp.Resolved, target.Abs)
			}
			g.Edges = append(g.Edges, Edge{
				From:      file.Path,
				To:        target.Path,
				Specifier: imp.Specifier,
				TypeOnly:  imp.TypeOnly,
				Start:     imp.Start,
				Length:    imp.Length,
			})
			if err := visit(target); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(entry); err != nil {
		return nil, err
	}
	if err := checkValueCycle(g); err != nil {
		return nil, err
	}
	infos := make([]FileInfo, 0, len(g.Files))
	for _, file := range g.Files {
		infos = append(infos, FileInfo{Path: file.Path, SHA256: file.SHA256})
	}
	g.Hash = HashFiles(infos)
	return g, nil
}

// checkValueCycle 从入口只沿值边检测环，与 modules.Plan 的初始化规则一致：
// 类型边不产生执行顺序，纯类型环和只经类型边才能到达的环都不拒绝。
func checkValueCycle(g *Graph) error {
	files := make(map[string]project.File, len(g.Files))
	for _, file := range g.Files {
		files[file.Path] = file
	}
	deps := make(map[string][]string)
	for _, edge := range g.Edges {
		if !edge.TypeOnly && !stdlib.IsSpecifier(edge.To) {
			deps[edge.From] = append(deps[edge.From], edge.To)
		}
	}
	state := make(map[string]int) // 0 未访问，1 正在访问，2 完成
	var stack []project.File

	var visit func(string) error
	visit = func(path string) error {
		switch state[path] {
		case 1:
			return diagnostic.New(diagnostic.Source, "graph.cycle", "依赖环：%s", cycleText(stack, files[path]))
		case 2:
			return nil
		}
		state[path] = 1
		stack = append(stack, files[path])
		for _, dep := range deps[path] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[path] = 2
		return nil
	}
	return visit(g.Entry.Path)
}

// cycleText 从第一次进入环的位置开始列出完整文件路径。只用文件名会在
// 不同目录存在同名模块时指向不明，所以这里使用依赖图里的绝对路径。
func cycleText(stack []project.File, repeated project.File) string {
	start := 0
	for i, file := range stack {
		if file.Path == repeated.Path {
			start = i
			break
		}
	}
	parts := append([]project.File{}, stack[start:]...)
	parts = append(parts, repeated)
	out := ""
	for i, file := range parts {
		if i > 0 {
			out += " -> "
		}
		out += file.Abs
	}
	return out
}

// HashFiles 计算稳定的图哈希：把「项目内相对路径 + 内容哈希」排序后串联。
// 同一组文件换一个发现顺序，哈希不变；构建身份也复用这套算法核对图身份。
func HashFiles(files []FileInfo) string {
	lines := make([]string, 0, len(files))
	for _, file := range files {
		lines = append(lines, file.Path+"\x00"+file.SHA256)
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, line := range lines {
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Snapshot 用图里已经固定的字节建立快照，不再读磁盘。
func (g *Graph) Snapshot(file project.File, limits source.Limits) (*source.Snapshot, error) {
	if g == nil {
		return nil, diagnostic.New(diagnostic.Internal, "graph.nil", "依赖图为空")
	}
	return file.Snapshot(limits)
}

// Report 返回不含源字节的报告。
func (g *Graph) Report() Report {
	report := Report{Entry: g.Entry.Path, Hash: g.Hash}
	for _, file := range g.Files {
		report.Files = append(report.Files, FileInfo{Path: file.Path, SHA256: file.SHA256})
	}
	if len(g.Stdlib) > 0 {
		report.Stdlib = append([]StdlibInfo{}, g.Stdlib...)
	}
	report.Edges = append([]Edge{}, g.Edges...)
	return report
}

func (g *Graph) String() string {
	return fmt.Sprintf("graph(%s, %d files, %d edges)", g.Entry.Path, len(g.Files), len(g.Edges))
}
