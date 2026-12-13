// Package tyneladapter 是 Tynel 对 TypeScript 前端的唯一入口。
//
// 它必须放在上游模块树内：只有模块树内的代码才能导入 internal/*，而模块外
// 的宿主只依赖本包导出的普通数据类型。包名和导出面因此都按「稳定接口」设计，
// 不跟随上游重构；上游升级时只改本文件，不改调用方。
//
// 本包由 tools/toolchain/prep 从 bridge/tsgo/_adapter 复制进已校验的源码树，
// 复制后的位置是 <tree>/tyneladapter。不要直接编辑 .work 下的副本。
//
// 目录名以下划线开头是有意的：Go 工具忽略这样的目录，因此仓库根模块的
// go vet ./... 不会尝试在这里解析上游 internal 包。这份源码只在被复制进
// 上游模块树之后才参与编译。
package tyneladapter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/microsoft/typescript-go/internal/ast"
	"github.com/microsoft/typescript-go/internal/bundled"
	"github.com/microsoft/typescript-go/internal/collections"
	"github.com/microsoft/typescript-go/internal/compiler"
	"github.com/microsoft/typescript-go/internal/core"
	"github.com/microsoft/typescript-go/internal/tsoptions"
	"github.com/microsoft/typescript-go/internal/tspath"
	"github.com/microsoft/typescript-go/internal/vfs/vfstest"
)

// ErrSessionClosed 在会话关闭后继续查询时返回。
var ErrSessionClosed = errors.New("tyneladapter: 会话已关闭")

// Input 是一份参与程序的源文件。FileName 必须是绝对路径，Source 是调用方
// 已经读好的字节；适配包不会再去磁盘读它。
type Input struct {
	FileName string
	Source   []byte
}

// StdlibModule 描述一个随编译器内置的 @tynel/* 标准库声明模块。
// Specifier 是标准库说明符（如 "@tynel/math"），FileName 是其在内存 VFS 中的
// 虚拟绝对路径，Source 是对应的 .d.ts 声明字节。
type StdlibModule struct {
	Specifier string
	FileName  string
	Source    []byte
}

// Options 是一次检查的全部输入。
//
// Source 是调用方已经读好的字节快照：Open 不再访问磁盘，因此检查期间即使
// 原文件被改写，结果仍对应快照那一刻的内容。FileName 只作为身份和相对路径
// 的基准，必须是与 Source 对应的绝对路径。
//
// Files 非空时，程序会同时载入这些文件，入口仍是 FileName。这样 tsgo 的模块
// 解析能看到依赖，而不是只看到入口一个文件。
type Options struct {
	FileName string
	Source   []byte
	Files    []Input
	Stdlib   []StdlibModule
	// Paths 是工作区包解析器给出的模块说明符到绝对 .ts 文件路径映射（如 "@acme/math" → "/abs/.../index.ts"）。
	Paths map[string]string
	// AllowEmptySource 允许在编辑器新建或清空未保存缓冲区时以 0 字节源码建立会话。
	AllowEmptySource bool
	// SyntaxOnly 启用后 Diagnostics 仅返回语法诊断，跳过 tsgo 语义类型检查器，
	// 由 Tynel 独立语义层 compiler/sema 承担语义与类型校验。
	SyntaxOnly bool
}

// Import 是一条导入声明。Resolved 是 tsgo 模块解析给出的绝对文件名；
// 依赖文件不在程序里时为空。TypeOnly 表示整条导入只用于类型空间。
type Import struct {
	Specifier string `json:"specifier"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
	TypeOnly  bool   `json:"typeOnly"`
	Resolved  string `json:"resolved,omitempty"`
}

// Diagnostic 是一条源级诊断。字段全是普通数据类型，不含任何上游指针。
//
// Start 和 Length 是 UTF-8 字节偏移，不是字符数：上游按字节处理源码，中文
// 注释会让同一个字符位置出现不同的字节偏移。换算成行列由调用方按自己的源码
// 快照完成，本包不缓存行表。
type Diagnostic struct {
	File     string `json:"file"`
	Code     int32  `json:"code"`
	Category string `json:"category"`
	Message  string `json:"message"`
	Start    int    `json:"start"`
	Length   int    `json:"length"`
}

// Session 持有一份程序的上游句柄。句柄不出本包：调用方拿到的只有 Session
// 指针和普通数据，无法把 *compiler.Program 或 *ast.SourceFile 存到别处继续用。
//
// 一个会话对应一次检查。关闭后句柄被清空，后续查询返回 ErrSessionClosed，
// 这样「会话结束后还能读到旧程序」不会变成隐式行为。
type Session struct {
	mu           sync.Mutex
	closed       bool
	id           string
	program      *compiler.Program
	file         *ast.SourceFile
	stdlibByFile     map[string]string // 虚拟 .d.ts 规范路径 → 标准库说明符（如 @tynel/math）
	userFiles        map[string]bool   // 调用方显式载入的用户与包 .ts 文件规范路径
	paths            map[string]string // 归一化后的工作区包说明符映射
	syntaxOnly       bool              // 为 true 时跳过 tsgo 语义检查
	useCaseSensitive bool              // POSIX 路径大小写敏感，Windows 盘符路径大小写不敏感
}

func (s *Session) canonicalPath(p string) string {
	return tspath.GetCanonicalFileName(normalizeVFSPath(p), s.useCaseSensitive)
}

// normalizeModulePath 将内置标准库虚拟路径归一化为其规范说明符，避免内部路径外泄。
func (s *Session) normalizeModulePath(resolved string) string {
	if spec, ok := s.stdlibByFile[s.canonicalPath(resolved)]; ok {
		return spec
	}
	return resolved
}

// Open 为一个单文件程序建立检查会话。
//
// 程序在内存里组装：源文件来自 Options.Source，声明库来自编译进二进制的
// 内置副本，因此不需要磁盘上的 lib 目录，也不会读到调用方没提供的文件。
func normalizeVFSPath(p string) string {
	return tspath.RemoveTrailingDirectorySeparator(tspath.NormalizePath(p))
}

func Open(opts Options) (*Session, error) {
	if opts.FileName == "" {
		return nil, errors.New("tyneladapter: FileName 不能为空")
	}
	name := normalizeVFSPath(opts.FileName)
	if !tspath.IsRootedDiskPath(name) {
		return nil, fmt.Errorf("tyneladapter: FileName 必须是绝对路径：%q", opts.FileName)
	}
	rootPrefix := tspath.EnsureTrailingDirectorySeparator(name[:tspath.GetRootLength(name)])
	useCaseSensitive := strings.HasPrefix(rootPrefix, "/")

	inputs := opts.Files
	if len(inputs) == 0 {
		inputs = []Input{{FileName: opts.FileName, Source: opts.Source}}
	}
	files := make(map[string]any, len(inputs))
	names := make([]string, 0, len(inputs))
	userFiles := make(map[string]bool, len(inputs))
	entryFound := false
	for _, input := range inputs {
		if input.FileName == "" {
			return nil, errors.New("tyneladapter: 依赖文件名不能为空")
		}
		depName := normalizeVFSPath(input.FileName)
		if !tspath.IsRootedDiskPath(depName) {
			return nil, fmt.Errorf("tyneladapter: 依赖文件名必须是绝对路径：%q", input.FileName)
		}
		if len(input.Source) == 0 && !opts.AllowEmptySource {
			return nil, fmt.Errorf("tyneladapter: 源文件 %s 不能为空", depName)
		}
		if _, dup := files[depName]; dup {
			return nil, fmt.Errorf("tyneladapter: 源文件 %s 重复", depName)
		}
		files[depName] = string(input.Source)
		names = append(names, depName)
		userFiles[tspath.GetCanonicalFileName(depName, useCaseSensitive)] = true
		if depName == name {
			entryFound = true
		}
	}
	if !entryFound {
		return nil, fmt.Errorf("tyneladapter: 程序没有入口文件 %s", name)
	}

	globalsFile := rootPrefix + "__tynel_globals__.d.ts"
	if _, dup := files[globalsFile]; !dup {
		files[globalsFile] = "interface ImportMeta {\n  readonly url: string;\n  readonly filename: string;\n  readonly dirname: string;\n}\n"
		names = append(names, globalsFile)
	}

	options := &core.CompilerOptions{
		Target:                     core.ScriptTargetESNext,
		Module:                     core.ModuleKindESNext,
		Strict:                     core.TSTrue,
		UseUnknownInCatchVariables: core.TSFalse,
		NoEmit:                     core.TSTrue,
		AllowImportingTsExtensions: core.TSTrue,
		ResolveJsonModule:          core.TSTrue,
	}
	stdlibByFile := make(map[string]string, len(opts.Stdlib))
	normPaths := make(map[string]string, len(opts.Paths))
	if len(opts.Stdlib) > 0 || len(opts.Paths) > 0 {
		paths := collections.NewOrderedMapWithSizeHint[string, []string](len(opts.Stdlib) + len(opts.Paths))
		stdlibSpecs := make(map[string]bool, len(opts.Stdlib))
		for _, lib := range opts.Stdlib {
			if lib.Specifier == "" || lib.FileName == "" {
				return nil, errors.New("tyneladapter: Stdlib 模块缺少 Specifier 或 FileName")
			}
			vname := normalizeVFSPath(lib.FileName)
			if !tspath.IsRootedDiskPath(vname) {
				return nil, fmt.Errorf("tyneladapter: Stdlib FileName 必须是绝对路径：%q", lib.FileName)
			}
			if !strings.HasPrefix(rootPrefix, "/") && strings.HasPrefix(vname, "/") {
				vname = rootPrefix + strings.TrimPrefix(vname, "/")
			}
			if _, dup := files[vname]; dup {
				return nil, fmt.Errorf("tyneladapter: 源文件 %s 与标准库路径冲突", vname)
			}
			files[vname] = string(lib.Source)
			stdlibByFile[vname] = lib.Specifier
			stdlibByFile[tspath.GetCanonicalFileName(vname, useCaseSensitive)] = lib.Specifier
			stdlibSpecs[lib.Specifier] = true
			paths.Set(lib.Specifier, []string{vname})
		}
		if len(opts.Paths) > 0 {
			specs := make([]string, 0, len(opts.Paths))
			for spec := range opts.Paths {
				specs = append(specs, spec)
			}
			sort.Strings(specs)
			for _, spec := range specs {
				if spec == "" {
					return nil, errors.New("tyneladapter: Paths 说明符不能为空")
				}
				if stdlibSpecs[spec] {
					return nil, fmt.Errorf("tyneladapter: Paths 说明符 %q 与内置标准库冲突", spec)
				}
				target := normalizeVFSPath(opts.Paths[spec])
				if !tspath.IsRootedDiskPath(target) {
					return nil, fmt.Errorf("tyneladapter: Paths[%q] 必须是绝对路径：%q", spec, opts.Paths[spec])
				}
				normPaths[spec] = target
				paths.Set(spec, []string{target})
			}
		}
		options.Paths = paths
		options.PathsBasePath = rootPrefix
	}
	fs := bundled.WrapFS(vfstest.FromMap(files, useCaseSensitive))
	program := compiler.NewProgram(compiler.ProgramOptions{
		Config: &tsoptions.ParsedCommandLine{
			ParsedConfig: &core.ParsedOptions{
				FileNames:       names,
				CompilerOptions: options,
			},
		},
		Host: compiler.NewCompilerHost(
			tspath.GetDirectoryPath(name),
			fs,
			bundled.LibPath(),
			nil,
			nil,
		),
	})
	file := program.GetSourceFile(name)
	if file == nil {
		return nil, fmt.Errorf("tyneladapter: 程序没有载入 %s", name)
	}
	return &Session{
		id:               newSessionID(),
		program:          program,
		file:             file,
		stdlibByFile:     stdlibByFile,
		userFiles:        userFiles,
		paths:            normPaths,
		syntaxOnly:       opts.SyntaxOnly,
		useCaseSensitive: useCaseSensitive,
	}, nil
}

// Diagnostics 返回程序级、语法和语义诊断，顺序是程序级在前、文件级在后。
//
// 程序里可能有多份源码：入口和它显式导入的依赖。只查入口会漏掉依赖里的
// 类型错误，让它们在降低阶段变成「内部故障」——那是错误分类，不是源码诊断。
// 内置声明库不参与检查，只报告调用方提供的源码。
//
// 调用方要区分「源码有问题」和「前端自己出错」：本方法只返回诊断，不返回
// 错误；返回 error 只有一种情况——会话已经关闭。
func (s *Session) Diagnostics() ([]Diagnostic, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	ctx := context.Background()
	raw := s.program.GetProgramDiagnostics()
	for _, file := range s.program.GetSourceFiles() {
		if file.IsDeclarationFile {
			continue
		}
		raw = append(raw, s.program.GetSyntacticDiagnostics(ctx, file)...)
		if !s.syntaxOnly {
			raw = append(raw, s.program.GetSemanticDiagnostics(ctx, file)...)
		}
	}

	out := make([]Diagnostic, 0, len(raw))
	for _, d := range raw {
		item := Diagnostic{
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

// Imports 返回入口文件里的导入声明。它只读语法树，不按字符串搜索：
// import、import type、import { type X } 和副作用导入都由 tsgo 的 AST 给出。
// 依赖文件已经放进程序时，Resolved 使用 tsgo 的模块解析结果。
func (s *Session) Imports() ([]Import, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrSessionClosed
	}
	var out []Import
	var walk func(*ast.Node)
	walk = func(node *ast.Node) {
		if node == nil {
			return
		}
		if node.Kind == ast.KindImportDeclaration {
			decl := node.AsImportDeclaration()
			if decl.ModuleSpecifier != nil && ast.IsStringLiteralLike(decl.ModuleSpecifier) {
				literal := decl.ModuleSpecifier.AsStringLiteral()
				resolved := ""
				if m := s.program.GetResolvedModuleFromModuleSpecifier(s.file, decl.ModuleSpecifier); m != nil {
					resolved = s.normalizeModulePath(m.ResolvedFileName)
				}
				out = append(out, Import{
					Specifier: literal.Text,
					Start:     decl.ModuleSpecifier.Pos(),
					Length:    decl.ModuleSpecifier.End() - decl.ModuleSpecifier.Pos(),
					TypeOnly:  importIsTypeOnly(decl.ImportClause),
					Resolved:  resolved,
				})
			}
		} else if node.Kind == ast.KindExportDeclaration {
			decl := node.AsExportDeclaration()
			if decl.ModuleSpecifier != nil && ast.IsStringLiteralLike(decl.ModuleSpecifier) {
				literal := decl.ModuleSpecifier.AsStringLiteral()
				resolved := ""
				if m := s.program.GetResolvedModuleFromModuleSpecifier(s.file, decl.ModuleSpecifier); m != nil {
					resolved = s.normalizeModulePath(m.ResolvedFileName)
				}
				out = append(out, Import{
					Specifier: literal.Text,
					Start:     decl.ModuleSpecifier.Pos(),
					Length:    decl.ModuleSpecifier.End() - decl.ModuleSpecifier.Pos(),
					TypeOnly:  exportIsTypeOnly(decl),
					Resolved:  resolved,
				})
			}
		} else if node.Kind == ast.KindImportType {
			it := node.AsImportTypeNode()
			if it.Argument != nil && it.Argument.Kind == ast.KindLiteralType {
				if lit := it.Argument.AsLiteralTypeNode().Literal; lit != nil && ast.IsStringLiteralLike(lit) {
					literal := lit.AsStringLiteral()
					resolved := ""
					if m := s.program.GetResolvedModuleFromModuleSpecifier(s.file, lit); m != nil {
						resolved = s.normalizeModulePath(m.ResolvedFileName)
					}
					out = append(out, Import{
						Specifier: literal.Text,
						Start:     lit.Pos(),
						Length:    lit.End() - lit.Pos(),
						TypeOnly:  true,
						Resolved:  resolved,
					})
				}
			}
		}
		node.ForEachChild(func(child *ast.Node) bool {
			walk(child)
			return false
		})
	}
	walk(s.file.AsNode())
	return out, nil
}

// exportIsTypeOnly 判断整条再导出声明是否只用于类型空间。
func exportIsTypeOnly(decl *ast.ExportDeclaration) bool {
	if decl == nil {
		return false
	}
	if decl.IsTypeOnly {
		return true
	}
	clause := decl.ExportClause
	if clause == nil || clause.Kind != ast.KindNamedExports {
		return false
	}
	elements := clause.AsNamedExports().Elements
	if elements == nil || len(elements.Nodes) == 0 {
		return false
	}
	for _, element := range elements.Nodes {
		if !element.IsTypeOnly() {
			return false
		}
	}
	return true
}

// importIsTypeOnly 判断整条导入是否只用于类型空间。默认导入和命名空间导入
// 都是值；命名导入要全部带 type 才算纯类型。
func importIsTypeOnly(clause *ast.Node) bool {
	if clause == nil {
		return false
	}
	if clause.IsTypeOnly() {
		return true
	}
	named := clause.AsImportClause().NamedBindings
	if named == nil || named.Kind != ast.KindNamedImports {
		return false
	}
	elements := named.AsNamedImports().Elements
	if elements == nil || len(elements.Nodes) == 0 {
		return false
	}
	for _, element := range elements.Nodes {
		if !element.IsTypeOnly() {
			return false
		}
	}
	return true
}

// importKind 归类导入声明的形状：side-effect（无子句）、default（含默认绑定，
// 包括 import x, {y}）、namespace（import * as x）或 named（import {x}）。
// 能力检查据此拒绝默认导入和命名空间导入。
func importKind(decl *ast.ImportDeclaration) string {
	clause := decl.ImportClause
	if clause == nil {
		return "side-effect"
	}
	if clause.Name() != nil {
		return "default"
	}
	named := clause.AsImportClause().NamedBindings
	if named == nil {
		return "default"
	}
	if named.Kind == ast.KindNamespaceImport {
		return "namespace"
	}
	return "named"
}

// newSessionID 给每次检查一个短标识。事实带上它，把两份来自不同会话的事实
// 拼在一起时就能被发现，而不是悄悄混用。
func newSessionID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(buf[:])
}

// Close 释放会话并清空上游句柄。
//
// 重复关闭返回 nil：关闭是幂等操作，调用方不需要记住自己是否关过。关闭后
// 再查询返回 ErrSessionClosed，而不是空诊断——空诊断会被误读成「没有错误」。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.program = nil
	s.file = nil
	s.stdlibByFile = nil
	s.userFiles = nil
	s.paths = nil
	return nil
}
