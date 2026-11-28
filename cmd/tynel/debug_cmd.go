package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
)

func (a *app) debugCommand(args []string) error {
	if len(args) == 0 {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument",
			"debug 需要子命令：inspect、lines、stack 或 dap")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "inspect":
		return a.debugInspect(rest)
	case "lines":
		return a.debugLines(rest)
	case "stack":
		return a.debugStack(rest)
	case "dap":
		return a.debugDAP(rest)
	default:
		return diagnostic.New(diagnostic.Usage, "cli.unknown-command",
			"未知 debug 子命令 %q；可用 inspect、lines、stack、dap", sub)
	}
}

func (a *app) debugInspect(args []string) error {
	var binPath, debuggerPath string
	var includeAll, requireDebug, jsonOut bool
	var seenDebugger, seenAll, seenRequireDebug, seenJSON bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all":
			if seenAll {
				return duplicateOption("debug inspect", "--all")
			}
			seenAll = true
			includeAll = true
		case arg == "--require-debug":
			if seenRequireDebug {
				return duplicateOption("debug inspect", "--require-debug")
			}
			seenRequireDebug = true
			requireDebug = true
		case arg == "--json":
			if seenJSON {
				return duplicateOption("debug inspect", "--json")
			}
			seenJSON = true
			jsonOut = true
		case arg == "--debugger" || strings.HasPrefix(arg, "--debugger="):
			if seenDebugger {
				return duplicateOption("debug inspect", "--debugger")
			}
			seenDebugger = true
			val, used, err := optionValue("debug inspect", "--debugger", arg, args, i)
			if err != nil {
				return err
			}
			debuggerPath = val
			i += used
		case strings.HasPrefix(arg, "-"):
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "debug inspect 不认识选项 %q", arg)
		case binPath == "":
			binPath = arg
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "debug inspect 只接受一个产物路径：%q", arg)
		}
	}
	if binPath == "" {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "debug inspect 需要产物路径")
	}

	rep, err := debuginfo.Inspect(binPath, debuginfo.InspectOptions{
		IncludeAll:   includeAll,
		RequireDebug: requireDebug,
		DebuggerPath: debuggerPath,
	})
	if err != nil {
		return err
	}
	if jsonOut {
		return writeIndentedJSON(a.stdout, rep, "无法序列化 debug inspect 结果")
	}

	fmt.Fprintf(a.stdout, "产物     %s（%s/%s", rep.Binary, rep.Format, rep.Arch)
	if rep.Target != "" {
		fmt.Fprintf(a.stdout, "，目标 %s", rep.Target)
	}
	fmt.Fprintln(a.stdout, "）")
	fmt.Fprintf(a.stdout, "调试模式 %t（DWARF=%t，pprof 符号=%t）\n", rep.DebugBuild, rep.HasDWARF, rep.HasPprofSymbols)
	if rep.ProfileMode != "" {
		fmt.Fprintf(a.stdout, "采样模式 %s\n", rep.ProfileMode)
	}
	if rep.DebuggerChecked != "" {
		fmt.Fprintf(a.stdout, "调试器   %s\n", rep.DebuggerChecked)
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(a.stdout, "告警     %s\n", w)
	}
	fmt.Fprintf(a.stdout, "TS 源码  %d 个（%s）\n", len(rep.TSSourceFiles), strings.Join(rep.TSSourceFiles, "、"))
	fmt.Fprintf(a.stdout, "函数列表（%d 个）：\n", len(rep.Functions))
	for _, fn := range rep.Functions {
		fmt.Fprintf(a.stdout, "  [%s] %s (%s) %s:%d [%s..%s]\n",
			fn.Kind, fn.TynelName, fn.Symbol, fn.File, fn.Line, fn.LowPC, fn.HighPC)
		if len(fn.Params) > 0 {
			var parts []string
			for _, p := range fn.Params {
				parts = append(parts, formatVarSummary(p))
			}
			fmt.Fprintf(a.stdout, "    参数：%s\n", strings.Join(parts, "，"))
		}
		if len(fn.Locals) > 0 {
			var parts []string
			for _, l := range fn.Locals {
				parts = append(parts, formatVarSummary(l))
			}
			fmt.Fprintf(a.stdout, "    局部：%s\n", strings.Join(parts, "，"))
		}
	}
	return nil
}

func formatVarSummary(v debuginfo.VarInfo) string {
	s := v.Name
	if v.Type != "" {
		s += ":" + v.Type
	}
	if v.Line > 0 {
		s += fmt.Sprintf("@L%d", v.Line)
	}
	return s
}

func (a *app) debugLines(args []string) error {
	var binPath, fileFilter string
	var includeAll, jsonOut bool
	var seenFile, seenAll, seenJSON bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all":
			if seenAll {
				return duplicateOption("debug lines", "--all")
			}
			seenAll = true
			includeAll = true
		case arg == "--json":
			if seenJSON {
				return duplicateOption("debug lines", "--json")
			}
			seenJSON = true
			jsonOut = true
		case arg == "--file" || strings.HasPrefix(arg, "--file="):
			if seenFile {
				return duplicateOption("debug lines", "--file")
			}
			seenFile = true
			val, used, err := optionValue("debug lines", "--file", arg, args, i)
			if err != nil {
				return err
			}
			fileFilter = val
			i += used
		case strings.HasPrefix(arg, "-"):
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "debug lines 不认识选项 %q", arg)
		case binPath == "":
			binPath = arg
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "debug lines 只接受一个产物路径：%q", arg)
		}
	}
	if binPath == "" {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "debug lines 需要产物路径")
	}

	rep, err := debuginfo.Lines(binPath, debuginfo.LinesOptions{
		File:       fileFilter,
		IncludeAll: includeAll,
	})
	if err != nil {
		return err
	}
	if jsonOut {
		return writeIndentedJSON(a.stdout, rep, "无法序列化 debug lines 结果")
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(a.stdout, "告警：%s\n", w)
	}
	for _, lm := range rep.Lines {
		fmt.Fprintf(a.stdout, "%s\t%s:%d:%d\n", lm.Address, lm.File, lm.Line, lm.Column)
	}
	return nil
}

func (a *app) debugStack(args []string) error {
	var binPath, inputPath, baseRaw string
	var inputs []string
	var jsonOut, seenInput, seenBase, seenJSON bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			if seenJSON {
				return duplicateOption("debug stack", "--json")
			}
			seenJSON = true
			jsonOut = true
		case arg == "--input" || strings.HasPrefix(arg, "--input="):
			if seenInput {
				return duplicateOption("debug stack", "--input")
			}
			seenInput = true
			val, used, err := optionValue("debug stack", "--input", arg, args, i)
			if err != nil {
				return err
			}
			inputPath = val
			i += used
		case arg == "--base" || strings.HasPrefix(arg, "--base="):
			if seenBase {
				return duplicateOption("debug stack", "--base")
			}
			seenBase = true
			val, used, err := optionValue("debug stack", "--base", arg, args, i)
			if err != nil {
				return err
			}
			baseRaw = val
			i += used
		case strings.HasPrefix(arg, "-"):
			if arg == "-" && inputPath == "" {
				// 允许 - 作为 --input - 后的值以外出现时仍按选项拒绝
			}
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "debug stack 不认识选项 %q", arg)
		case binPath == "":
			binPath = arg
		default:
			inputs = append(inputs, arg)
		}
	}
	if binPath == "" {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "debug stack 需要产物路径")
	}

	var baseAddr uint64
	if baseRaw != "" {
		val, err := strconv.ParseUint(baseRaw, 0, 64)
		if err != nil {
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag",
				"debug stack --base %q 必须是整数或十六进制地址", baseRaw)
		}
		baseAddr = val
	}

	if inputPath != "" {
		var raw []byte
		var err error
		if inputPath == "-" {
			raw, err = io.ReadAll(a.stdinReader())
		} else {
			raw, err = os.ReadFile(inputPath)
		}
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "debug.input-unreadable",
				"无法读取堆栈输入 %s", inputPath).WithDetail(err.Error())
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				inputs = append(inputs, trimmed)
			}
		}
	}

	rep, err := debuginfo.ResolveStack(binPath, inputs, debuginfo.StackOptions{BaseAddr: baseAddr})
	if err != nil {
		return err
	}
	if jsonOut {
		return writeIndentedJSON(a.stdout, rep, "无法序列化 debug stack 结果")
	}

	for i, fr := range rep.Frames {
		if !fr.Resolved {
			fmt.Fprintf(a.stdout, "#%d %s [未解析：%s]\n", i, fr.Raw, fr.Note)
			continue
		}
		fmt.Fprintf(a.stdout, "#%d %s %s (%s) %s:%d [%s]\n",
			i, fr.Address, fr.TynelName, fr.Symbol, fr.File, fr.Line, fr.Kind)
	}
	return nil
}

func (a *app) debugDAP(args []string) error {
	var debuggerPath string
	var seenDebugger bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--debugger" || strings.HasPrefix(arg, "--debugger="):
			if seenDebugger {
				return duplicateOption("debug dap", "--debugger")
			}
			seenDebugger = true
			val, used, err := optionValue("debug dap", "--debugger", arg, args, i)
			if err != nil {
				return err
			}
			debuggerPath = val
			i += used
		case strings.HasPrefix(arg, "-"):
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "debug dap 不认识选项 %q", arg)
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "debug dap 不接受多余参数 %q", arg)
		}
	}
	if debuggerPath != "" {
		if _, err := exec.LookPath(debuggerPath); err != nil {
			return diagnostic.New(diagnostic.Environment, "debug.debugger-missing",
				"找不到宿主调试器 %q", debuggerPath).WithDetail(err.Error())
		}
	}
	if err := debuginfo.ServeDAP(a.context(), a.stdinReader(), a.stdout); err != nil {
		return diagnostic.New(diagnostic.Internal, "debug.dap-failed", "DAP 服务异常终止").WithDetail(err.Error())
	}
	return nil
}

func writeIndentedJSON(w io.Writer, v any, errMsg string) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return diagnostic.New(diagnostic.Internal, "cli.encode-failed", "%s", errMsg).WithDetail(err.Error())
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		return diagnostic.New(diagnostic.Internal, "cli.write-failed", "%s", errMsg).WithDetail(err.Error())
	}
	return nil
}
