package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/docgen"
	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type docCLIArgs struct {
	targets []string
	root    string
	format  docgen.Format
	output  string
	stdlib  bool
}

func parseDocCLIArgs(args []string) (docCLIArgs, error) {
	parsed := docCLIArgs{format: docgen.FormatMarkdown}
	var seenRoot, seenFormat, seenOutput, seenStdlib bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--root" || strings.HasPrefix(arg, "--root="):
			if seenRoot {
				return parsed, duplicateOption("doc", "--root")
			}
			seenRoot = true
			val, used, err := optionValue("doc", "--root", arg, args, i)
			if err != nil {
				return parsed, err
			}
			parsed.root = val
			i += used
		case arg == "--format" || strings.HasPrefix(arg, "--format="):
			if seenFormat {
				return parsed, duplicateOption("doc", "--format")
			}
			seenFormat = true
			val, used, err := optionValue("doc", "--format", arg, args, i)
			if err != nil {
				return parsed, err
			}
			f, fErr := docgen.ParseFormat(val)
			if fErr != nil {
				return parsed, fErr
			}
			parsed.format = f
			i += used
		case arg == "-o" || strings.HasPrefix(arg, "-o="):
			if seenOutput {
				return parsed, duplicateOption("doc", "-o")
			}
			seenOutput = true
			val, used, err := optionValue("doc", "-o", arg, args, i)
			if err != nil {
				return parsed, err
			}
			parsed.output = val
			i += used
		case arg == "--stdlib":
			if seenStdlib {
				return parsed, duplicateOption("doc", "--stdlib")
			}
			seenStdlib = true
			parsed.stdlib = true
		case strings.HasPrefix(arg, "-"):
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag",
				"doc 不认识选项 %q；用 tynel help doc 查看参数", arg)
		default:
			parsed.targets = append(parsed.targets, arg)
		}
	}

	var stdlibSpecs, sourceTargets []string
	for _, t := range parsed.targets {
		if strings.HasPrefix(t, "@tynel/") {
			stdlibSpecs = append(stdlibSpecs, t)
		} else {
			sourceTargets = append(sourceTargets, t)
		}
	}

	if parsed.stdlib {
		if len(parsed.targets) > 0 {
			return parsed, diagnostic.New(diagnostic.Usage, "cli.unexpected-argument",
				"doc --stdlib 不能与文件、目录或模块参数同时使用：%q", parsed.targets[0])
		}
		if parsed.root != "" {
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "doc --stdlib 不接受 --root")
		}
	}
	if len(stdlibSpecs) > 0 {
		if len(sourceTargets) > 0 {
			return parsed, diagnostic.New(diagnostic.Usage, "cli.unexpected-argument",
				"doc 不能同时指定内置标准库模块 %q 与源文件/目录 %q", stdlibSpecs[0], sourceTargets[0])
		}
		if len(stdlibSpecs) > 1 {
			return parsed, diagnostic.New(diagnostic.Usage, "cli.unexpected-argument",
				"doc 每次只接受一个 @tynel/* 模块名：%q", stdlibSpecs[1])
		}
		if parsed.root != "" {
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag",
				"doc %s 不接受 --root", stdlibSpecs[0])
		}
	}

	return parsed, nil
}

// docCommand 为内置标准库或用户项目源码生成确定性的 Markdown / JSON API 文档。
func (a *app) docCommand(args []string) error {
	parsed, err := parseDocCLIArgs(args)
	if err != nil {
		return err
	}

	if parsed.stdlib || (len(parsed.targets) == 1 && strings.HasPrefix(parsed.targets[0], "@tynel/")) {
		spec := ""
		if len(parsed.targets) == 1 {
			spec = parsed.targets[0]
		}
		doc, err := docgen.BuildStdlib(spec)
		if err != nil {
			return err
		}
		return a.emitDocOutput(doc, parsed.format, parsed.output)
	}

	if !a.hasRoot {
		return diagnostic.New(diagnostic.Environment, "project.not-found", "不在项目目录内：向上找不到 %s", toolchain.LockPath)
	}

	var effectiveRoot string
	if parsed.root != "" {
		effectiveRoot = parsed.root
	} else if found, ok := manifest.FindProjectRoot("."); ok {
		effectiveRoot = found
	}

	targets := parsed.targets
	if len(targets) == 0 {
		if effectiveRoot != "" {
			targets = []string{effectiveRoot}
		} else {
			return diagnostic.New(diagnostic.Usage, "cli.missing-argument",
				"doc 需要源文件、目录参数、--stdlib/@tynel/<模块>，或在含 tynel.json 的项目目录内运行")
		}
	} else if parsed.root != "" {
		resolved := make([]string, 0, len(targets))
		for _, t := range targets {
			if !filepath.IsAbs(t) {
				if _, statErr := os.Stat(t); os.IsNotExist(statErr) {
					candidate := filepath.Join(parsed.root, t)
					if _, candErr := os.Stat(candidate); candErr == nil {
						resolved = append(resolved, candidate)
						continue
					}
				}
			}
			resolved = append(resolved, t)
		}
		targets = resolved
	}

	files, err := docgen.DiscoverSourceFiles(targets)
	if err != nil {
		return err
	}

	baseDir := resolveDocBaseDir(effectiveRoot, targets, files)
	doc := docgen.Document{
		SchemaVersion: docgen.SchemaVersion,
		Kind:          "project",
		Title:         "Tynel API 文档",
		Modules:       make([]docgen.Module, 0, len(files)),
	}

	contexts := make(map[string]*projectContext)
	projectTitle := ""
	allSameWorkspace := true

	for _, absFile := range files {
		fileRoot := chooseDocFileRoot(effectiveRoot, absFile)
		pctx, ok := contexts[fileRoot]
		if !ok {
			var pErr error
			pctx, pErr = a.openProjectContext("doc", "TypeScript 文件", sourceArgs{root: fileRoot, file: absFile})
			if pErr != nil {
				return pErr
			}
			contexts[fileRoot] = pctx
		}
		fileCtx := *pctx
		fileCtx.entry = absFile

		g, gErr := a.loadGraph(&fileCtx)
		if gErr != nil {
			return gErr
		}
		result, aErr := a.analyze(absFile, "facts", graphDeps(g), fileCtx.pathMap)
		if aErr != nil {
			return aErr
		}
		if result.HasSourceErrors() {
			if rErr := a.render(result); rErr != nil {
				return rErr
			}
			return silentExit{diagnostic.ExitSource}
		}
		if result.Facts == nil {
			return diagnostic.New(diagnostic.Internal, "doc.no-facts", "前端未能提供 %s 的事实数据", absFile)
		}

		snap, sErr := source.Read(absFile, source.DefaultLimits())
		if sErr != nil {
			return sErr
		}

		modName := docModuleName(baseDir, absFile)
		modDoc, mErr := docgen.ExtractSourceModule(modName, snap, result.Facts)
		if mErr != nil {
			return mErr
		}
		doc.Modules = append(doc.Modules, modDoc)

		if fileCtx.workspace != nil && fileCtx.workspace.Manifest().Name != "" {
			name := fileCtx.workspace.Manifest().Name
			if projectTitle == "" {
				projectTitle = name + " API 参考"
			} else if projectTitle != name+" API 参考" {
				allSameWorkspace = false
			}
		} else {
			allSameWorkspace = false
		}
	}

	if allSameWorkspace && projectTitle != "" {
		doc.Title = projectTitle
	}

	docgen.Finalize(&doc)
	return a.emitDocOutput(doc, parsed.format, parsed.output)
}

func (a *app) emitDocOutput(doc docgen.Document, format docgen.Format, outputPath string) error {
	data, err := docgen.Render(doc, format)
	if err != nil {
		return err
	}
	if outputPath != "" {
		return docgen.WriteAtomic(outputPath, data)
	}
	if _, err := a.stdout.Write(data); err != nil {
		return diagnostic.New(diagnostic.Internal, "cli.write-failed", "写出文档输出失败").WithDetail(err.Error())
	}
	return nil
}

func resolveDocBaseDir(effectiveRoot string, targets []string, files []string) string {
	canon := func(p string) string {
		if p == "" {
			return ""
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return ""
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		return filepath.Clean(abs)
	}
	if effectiveRoot != "" {
		if c := canon(effectiveRoot); c != "" {
			return c
		}
	}
	if len(targets) == 1 {
		c := canon(targets[0])
		if c != "" {
			if info, err := os.Stat(c); err == nil {
				if info.IsDir() {
					return c
				}
				return filepath.Dir(c)
			}
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		if c := canon(cwd); c != "" {
			return c
		}
	}
	if len(files) > 0 {
		return filepath.Dir(files[0])
	}
	return ""
}

func chooseDocFileRoot(effectiveRoot, absFile string) string {
	canon := func(p string) string {
		abs, err := filepath.Abs(p)
		if err != nil {
			return p
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		return filepath.Clean(abs)
	}
	if effectiveRoot != "" {
		cRoot := canon(effectiveRoot)
		rel, err := filepath.Rel(cRoot, absFile)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return cRoot
		}
	}
	if found, ok := manifest.FindProjectRoot(filepath.Dir(absFile)); ok {
		return canon(found)
	}
	return filepath.Dir(absFile)
}

func docModuleName(baseDir, absFile string) string {
	if baseDir != "" {
		if rel, err := filepath.Rel(baseDir, absFile); err == nil && rel != "" {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(filepath.Base(absFile))
}
