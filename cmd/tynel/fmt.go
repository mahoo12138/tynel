package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/format"
	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type hostFormatEngine struct {
	host   *host.Host
	runner toolchain.Runner
}

func (e hostFormatEngine) FormatBatch(inputs []format.Input) ([]format.Output, error) {
	return e.host.FormatBatch(inputs, e.runner)
}

type fmtArgs struct {
	targets []string
	check   bool
	diff    bool
	stdin   bool
	json    bool
}

func parseFmtArgs(args []string) (fmtArgs, error) {
	var parsed fmtArgs
	var seenCheck, seenDiff, seenStdin, seenJSON bool
	for _, arg := range args {
		switch {
		case arg == "--check":
			if seenCheck {
				return parsed, duplicateOption("fmt", "--check")
			}
			seenCheck = true
			parsed.check = true
		case arg == "--diff":
			if seenDiff {
				return parsed, duplicateOption("fmt", "--diff")
			}
			seenDiff = true
			parsed.diff = true
		case arg == "--stdin":
			if seenStdin {
				return parsed, duplicateOption("fmt", "--stdin")
			}
			seenStdin = true
			parsed.stdin = true
		case arg == "--json":
			if seenJSON {
				return parsed, duplicateOption("fmt", "--json")
			}
			seenJSON = true
			parsed.json = true
		case strings.HasPrefix(arg, "-"):
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "fmt 不认识选项 %q；用 tynel help fmt 查看参数", arg)
		default:
			parsed.targets = append(parsed.targets, arg)
		}
	}
	if parsed.stdin && len(parsed.targets) > 0 {
		return parsed, diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "fmt --stdin 不能与文件或目录路径同时使用：%q", parsed.targets[0])
	}
	if parsed.stdin && parsed.json && !parsed.check {
		return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "fmt --stdin 不能与 --json 同时使用（除非配合 --check）")
	}
	return parsed, nil
}

// fmtCommand 执行确定性代码格式化、格式检查（--check）、差异预览（--diff）与标准输入格式化（--stdin）。
func (a *app) fmtCommand(args []string) error {
	parsed, err := parseFmtArgs(args)
	if err != nil {
		return err
	}
	if !a.hasRoot {
		return diagnostic.New(diagnostic.Environment, "project.not-found", "不在项目目录内：向上找不到 %s", toolchain.LockPath)
	}
	front, err := host.Ensure(a.root, a.runner, a.progressWriter())
	if err != nil {
		return err
	}
	engine := hostFormatEngine{host: front, runner: a.runner}

	if parsed.stdin {
		data, err := io.ReadAll(a.stdinReader())
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "fmt.io", "读取标准输入失败").WithDetail(err.Error())
		}
		results, hasSyntaxErr, err := format.FormatFiles(engine, []format.FileInput{{Path: "<stdin>", Bytes: data}}, source.DefaultLimits())
		if err != nil {
			return err
		}
		if hasSyntaxErr {
			if err := a.renderFmtDiagnostics(results); err != nil {
				return err
			}
			return silentExit{diagnostic.ExitSource}
		}
		res := results[0]
		switch {
		case parsed.diff:
			if res.Changed {
				if _, err := io.WriteString(a.stdout, format.UnifiedDiff("stdin.ts", res.Original, res.Formatted)); err != nil {
					return diagnostic.New(diagnostic.Internal, "cli.write-failed", "写出 diff 失败").WithDetail(err.Error())
				}
			}
			if parsed.check && res.Changed {
				return silentExit{diagnostic.ExitSource}
			}
			return nil
		case parsed.check:
			if parsed.json {
				unformatted := []string{}
				if res.Changed {
					unformatted = append(unformatted, "<stdin>")
				}
				if err := a.writeJSONOut(map[string]any{
					"checked":     1,
					"unformatted": unformatted,
				}); err != nil {
					return err
				}
			} else if res.Changed {
				fmt.Fprintln(a.stdout, "<stdin>")
			}
			if res.Changed {
				return silentExit{diagnostic.ExitSource}
			}
			return nil
		default:
			if _, err := a.stdout.Write(res.Formatted); err != nil {
				return diagnostic.New(diagnostic.Internal, "cli.write-failed", "写出标准输出失败").WithDetail(err.Error())
			}
			return nil
		}
	}

	targets := parsed.targets
	var displayBase string
	if len(targets) == 0 {
		if projectDir, ok := manifest.FindProjectRoot("."); ok {
			targets = []string{projectDir}
			displayBase = projectDir
		} else {
			return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "fmt 需要文件、目录或 --stdin（或在包含 tynel.json 的项目目录内运行）")
		}
	} else if cwd, cwdErr := os.Getwd(); cwdErr == nil {
		displayBase = cwd
	}

	files, err := format.DiscoverTargets(targets)
	if err != nil {
		return err
	}
	inputs := make([]format.FileInput, 0, len(files))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "fmt.io", "无法读取源文件 %s", f).WithDetail(err.Error())
		}
		inputs = append(inputs, format.FileInput{Path: f, Bytes: raw})
	}

	results, hasSyntaxErr, err := format.FormatFiles(engine, inputs, source.DefaultLimits())
	if err != nil {
		return err
	}
	// 事务性保护：只要任一文件存在语法错误，整批不写盘并报告全部语法诊断（退出 1）。
	if hasSyntaxErr {
		if err := a.renderFmtDiagnostics(results); err != nil {
			return err
		}
		return silentExit{diagnostic.ExitSource}
	}

	changedPaths := make([]string, 0)
	for _, r := range results {
		if !r.Changed {
			continue
		}
		rel := displayPath(displayBase, r.Path)
		changedPaths = append(changedPaths, rel)
		if !parsed.check && !parsed.diff {
			if err := format.WriteAtomic(r.Path, r.Formatted); err != nil {
				return err
			}
		}
	}

	if parsed.diff {
		for _, r := range results {
			if !r.Changed {
				continue
			}
			rel := displayPath(displayBase, r.Path)
			if _, err := io.WriteString(a.stdout, format.UnifiedDiff(rel, r.Original, r.Formatted)); err != nil {
				return diagnostic.New(diagnostic.Internal, "cli.write-failed", "写出 diff 失败").WithDetail(err.Error())
			}
		}
		if parsed.check && len(changedPaths) > 0 {
			return silentExit{diagnostic.ExitSource}
		}
		return nil
	}

	if parsed.check {
		if parsed.json {
			if err := a.writeJSONOut(map[string]any{
				"checked":     len(results),
				"unformatted": changedPaths,
			}); err != nil {
				return err
			}
		} else {
			for _, p := range changedPaths {
				fmt.Fprintln(a.stdout, p)
			}
		}
		if len(changedPaths) > 0 {
			return silentExit{diagnostic.ExitSource}
		}
		return nil
	}

	if parsed.json {
		return a.writeJSONOut(map[string]any{
			"checked":   len(results),
			"formatted": changedPaths,
		})
	}
	for _, p := range changedPaths {
		fmt.Fprintln(a.stdout, p)
	}
	return nil
}

func (a *app) renderFmtDiagnostics(results []format.FileResult) error {
	if a.jsonDiagnostics {
		var items []*diagnostic.Diagnostic
		for _, r := range results {
			for _, d := range r.Diagnostics {
				items = append(items, diagnostic.New(diagnostic.Source, fmt.Sprintf("TS%d", d.Code), "%s", d.Message).
					At(d.File, d.Line, d.Column).
					WithSeverity(d.Severity).
					WithStage(diagnostic.StageFrontend))
			}
		}
		if len(items) > 0 {
			return diagnostic.WriteItems(a.diagnosticWriter(), items, diagnostic.ExitSource)
		}
		return nil
	}
	for _, r := range results {
		for _, d := range r.Diagnostics {
			fmt.Fprintf(a.diagnosticWriter(), "%s:%d:%d: %s TS%d: %s\n", d.File, d.Line, d.Column, d.Severity, d.Code, d.Message)
		}
	}
	return nil
}

func displayPath(base, target string) string {
	if base != "" {
		if rel, err := filepath.Rel(base, target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(target)
}
