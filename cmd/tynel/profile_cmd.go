package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/profile"
)

func (a *app) profileCommand(args []string) error {
	var pprofPath, sampleType, binPath string
	var topN int
	var userOnly, linesMode, jsonOut bool
	var seenSample, seenTop, seenBinary, seenUserOnly, seenLines, seenJSON bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--sample" || strings.HasPrefix(arg, "--sample="):
			if seenSample {
				return duplicateOption("profile", "--sample")
			}
			seenSample = true
			val, used, err := optionValue("profile", "--sample", arg, args, i)
			if err != nil {
				return err
			}
			sampleType = val
			i += used
		case arg == "--top" || strings.HasPrefix(arg, "--top="):
			if seenTop {
				return duplicateOption("profile", "--top")
			}
			seenTop = true
			val, used, err := optionValue("profile", "--top", arg, args, i)
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "profile --top %q 必须是正整数", val)
			}
			topN = n
			i += used
		case arg == "--binary" || strings.HasPrefix(arg, "--binary="):
			if seenBinary {
				return duplicateOption("profile", "--binary")
			}
			seenBinary = true
			val, used, err := optionValue("profile", "--binary", arg, args, i)
			if err != nil {
				return err
			}
			binPath = val
			i += used
		case arg == "--user-only":
			if seenUserOnly {
				return duplicateOption("profile", "--user-only")
			}
			seenUserOnly = true
			userOnly = true
		case arg == "--lines":
			if seenLines {
				return duplicateOption("profile", "--lines")
			}
			seenLines = true
			linesMode = true
		case arg == "--json":
			if seenJSON {
				return duplicateOption("profile", "--json")
			}
			seenJSON = true
			jsonOut = true
		case strings.HasPrefix(arg, "-"):
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "profile 不认识选项 %q", arg)
		case pprofPath == "":
			pprofPath = arg
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "profile 只接受一个 .pprof 文件路径：%q", arg)
		}
	}
	if pprofPath == "" {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "profile 需要一个 .pprof 文件路径")
	}

	p, err := profile.DecodeFile(pprofPath)
	if err != nil {
		return err
	}
	rep, err := profile.Analyze(pprofPath, p, profile.Options{
		SampleType: sampleType,
		Top:        topN,
		BinaryPath: binPath,
		UserOnly:   userOnly,
	})
	if err != nil {
		return err
	}
	if jsonOut {
		return writeIndentedJSON(a.stdout, rep, "无法序列化 profile 报告")
	}

	fmt.Fprintf(a.stdout, "文件     %s\n", rep.ProfilePath)
	fmt.Fprintf(a.stdout, "样本类型 %s（%s），样本数 %d，总计 %s（用户代码 Flat 占比 %.1f%%）\n",
		rep.SampleType, rep.Unit, rep.SampleCount, profile.FormatValue(rep.TotalValue, rep.Unit), rep.UserFlatPct)
	if linesMode {
		fmt.Fprintf(a.stdout, "源码行热点（前 %d 项）：\n", len(rep.Lines))
		for _, ent := range rep.Lines {
			fmt.Fprintf(a.stdout, "  %-10s %5.1f%%  %-10s %5.1f%%  [%s] %s  %s:%d\n",
				profile.FormatValue(ent.Flat, rep.Unit), ent.FlatPct,
				profile.FormatValue(ent.Cum, rep.Unit), ent.CumPct,
				ent.Kind, ent.TynelName, ent.File, ent.Line)
		}
		return nil
	}

	fmt.Fprintf(a.stdout, "函数热点（前 %d 项）：\n", len(rep.Functions))
	for _, ent := range rep.Functions {
		loc := ent.File
		if ent.File != "" && ent.Line > 0 {
			loc = fmt.Sprintf("%s:%d", ent.File, ent.Line)
		}
		fmt.Fprintf(a.stdout, "  %-10s %5.1f%%  %-10s %5.1f%%  [%s] %s (%s)  %s\n",
			profile.FormatValue(ent.Flat, rep.Unit), ent.FlatPct,
			profile.FormatValue(ent.Cum, rep.Unit), ent.CumPct,
			ent.Kind, ent.TynelName, ent.Symbol, loc)
	}
	if len(rep.Lines) > 0 {
		limit := len(rep.Lines)
		if limit > 5 {
			limit = 5
		}
		fmt.Fprintf(a.stdout, "关键源码行（前 %d 项）：\n", limit)
		for _, ent := range rep.Lines[:limit] {
			fmt.Fprintf(a.stdout, "  %-10s %5.1f%%  [%s] %s  %s:%d\n",
				profile.FormatValue(ent.Flat, rep.Unit), ent.FlatPct,
				ent.Kind, ent.TynelName, ent.File, ent.Line)
		}
	}
	return nil
}
