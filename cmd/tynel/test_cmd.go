package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mahoo12138/tynel/compiler/capability"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/graph"
	"github.com/Mahoo12138/tynel/compiler/lower"
	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/compiler/merge"
	"github.com/Mahoo12138/tynel/compiler/modules"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/testrunner"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type testCLIArgs struct {
	targets  []string
	root     string
	filter   string
	timeout  time.Duration
	failFast bool
	json     bool
}

func parseTestCLIArgs(args []string) (testCLIArgs, error) {
	parsed := testCLIArgs{timeout: 30 * time.Second}
	var seenRoot, seenFilter, seenTimeout, seenFailFast, seenJSON bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--root" || strings.HasPrefix(arg, "--root="):
			if seenRoot {
				return parsed, duplicateOption("test", "--root")
			}
			seenRoot = true
			val, used, err := optionValue("test", "--root", arg, args, i)
			if err != nil {
				return parsed, err
			}
			parsed.root = val
			i += used
		case arg == "--filter" || strings.HasPrefix(arg, "--filter="):
			if seenFilter {
				return parsed, duplicateOption("test", "--filter")
			}
			seenFilter = true
			val, used, err := optionValue("test", "--filter", arg, args, i)
			if err != nil {
				return parsed, err
			}
			parsed.filter = val
			i += used
		case arg == "--timeout" || strings.HasPrefix(arg, "--timeout="):
			if seenTimeout {
				return parsed, duplicateOption("test", "--timeout")
			}
			seenTimeout = true
			val, used, err := optionValue("test", "--timeout", arg, args, i)
			if err != nil {
				return parsed, err
			}
			dur, dErr := time.ParseDuration(val)
			if dErr != nil || dur <= 0 {
				return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "test --timeout 需要正时长（如 500ms、5s），收到 %q", val)
			}
			parsed.timeout = dur
			i += used
		case arg == "--fail-fast":
			if seenFailFast {
				return parsed, duplicateOption("test", "--fail-fast")
			}
			seenFailFast = true
			parsed.failFast = true
		case arg == "--json":
			if seenJSON {
				return parsed, duplicateOption("test", "--json")
			}
			seenJSON = true
			parsed.json = true
		case strings.HasPrefix(arg, "-"):
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "test 不认识选项 %q；用 tynel help test 查看参数", arg)
		default:
			parsed.targets = append(parsed.targets, arg)
		}
	}
	return parsed, nil
}

// testCommand 发现 *.test.ts 测试套件，校验并原生编译（带内容缓存），在独立子进程中运行每个用例。
func (a *app) testCommand(args []string) error {
	parsed, err := parseTestCLIArgs(args)
	if err != nil {
		return err
	}
	if !a.hasRoot {
		return diagnostic.New(diagnostic.Environment, "project.not-found", "不在项目目录内：向上找不到 %s", toolchain.LockPath)
	}

	// 解析项目根（显式 --root 优先；其次自动查找 tynel.json；再退回测试目标所在目录或编译器仓库根）。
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
				"test 需要测试文件、目录参数，或通过 --root / 在含 tynel.json 的项目目录内运行")
		}
	} else if parsed.root != "" {
		// 当同时给出 --root 与相对路径目标且该路径相对 CWD 不存在时，按 --root 解释。
		resolvedTargets := make([]string, 0, len(targets))
		for _, t := range targets {
			if !filepath.IsAbs(t) {
				if _, statErr := os.Stat(t); os.IsNotExist(statErr) {
					candidate := filepath.Join(parsed.root, t)
					if _, candErr := os.Stat(candidate); candErr == nil {
						resolvedTargets = append(resolvedTargets, candidate)
						continue
					}
				}
			}
			resolvedTargets = append(resolvedTargets, t)
		}
		targets = resolvedTargets
	}

	testFiles, err := testrunner.DiscoverFiles(targets)
	if err != nil {
		return err
	}

	startedAll := time.Now()
	report := testrunner.Report{
		Suites: make([]testrunner.SuiteResult, 0, len(testFiles)),
	}
	matchedAnyCase := false

	for _, absFile := range testFiles {
		fileRoot := effectiveRoot
		if fileRoot == "" {
			if found, ok := manifest.FindProjectRoot(filepath.Dir(absFile)); ok {
				fileRoot = found
			} else {
				fileRoot = filepath.Dir(absFile)
			}
		}
		pctx, pErr := a.openProjectContext("test", "测试文件", sourceArgs{root: fileRoot, file: absFile})
		if pErr != nil {
			// 如锁文件缺失或篡改属于环境级阻塞错误，直接中止报告。
			if diagnostic.ExitCode(pErr) == diagnostic.ExitEnvironment || diagnostic.ExitCode(pErr) == diagnostic.ExitCapability {
				return pErr
			}
			suite := testrunner.SuiteResult{
				File:               absFile,
				Status:             testrunner.SuiteCompileError,
				CompileDiagnostics: []string{pErr.Error()},
				Cases:              []testrunner.CaseResult{},
			}
			report.Suites = append(report.Suites, suite)
			report.Summary.CompileErrors++
			if parsed.failFast {
				break
			}
			continue
		}

		relLabel := displayPath(pctx.rootDir, absFile)
		suiteStart := time.Now()
		cases, nirMod, g, srcMeta, compileDiags, fatalEnvErr := a.prepareTestSuite(pctx, absFile)
		if fatalEnvErr != nil {
			return fatalEnvErr
		}
		if len(compileDiags) > 0 {
			matchedAnyCase = true
			suite := testrunner.SuiteResult{
				File:               relLabel,
				Status:             testrunner.SuiteCompileError,
				CompileDiagnostics: compileDiags,
				Cases:              []testrunner.CaseResult{},
				DurationMillis:     time.Since(suiteStart).Milliseconds(),
			}
			report.Suites = append(report.Suites, suite)
			report.Summary.Files++
			report.Summary.CompileErrors++
			if !parsed.json {
				fmt.Fprintf(a.stdout, "FAIL %s（编译失败）\n", relLabel)
				for _, line := range compileDiags {
					fmt.Fprintf(a.diagnosticWriter(), "  %s\n", line)
				}
			}
			if parsed.failFast {
				break
			}
			continue
		}

		selected := testrunner.FilterCases(relLabel, cases, parsed.filter)
		if len(selected) == 0 {
			continue
		}
		matchedAnyCase = true
		report.Summary.Files++

		dispatched, dErr := testrunner.InjectDispatcher(nirMod, selected)
		if dErr != nil {
			suite := testrunner.SuiteResult{
				File:               relLabel,
				Status:             testrunner.SuiteCompileError,
				CompileDiagnostics: []string{dErr.Error()},
				Cases:              []testrunner.CaseResult{},
				DurationMillis:     time.Since(suiteStart).Milliseconds(),
			}
			report.Suites = append(report.Suites, suite)
			report.Summary.CompileErrors++
			if !parsed.json {
				fmt.Fprintf(a.stdout, "FAIL %s（签名错误）\n", relLabel)
				fmt.Fprintf(a.diagnosticWriter(), "  %s\n", dErr.Error())
			}
			if parsed.failFast {
				break
			}
			continue
		}

		nirBytes, encErr := nir.EncodeBytes(dispatched)
		if encErr != nil {
			return diagnostic.New(diagnostic.Internal, "test.encode-nir", "无法编码测试套件 NIR").WithDetail(encErr.Error())
		}
		binPath, cached, bErr := testrunner.EnsureSuiteBinary(a.context(), testrunner.SuiteBuildInput{
			Root:        a.root,
			ProjectRoot: pctx.rootDir,
			NIRBytes:    nirBytes,
			Source:      srcMeta,
			Entry:       entryPath(g),
			LockSHA256:  pctx.lockSHA256,
			GraphHash:   graphHash(g),
			Files:       graphFiles(g),
		}, a.runner)
		if bErr != nil {
			return bErr
		}
		if cached {
			report.Summary.CachedFiles++
		}

		suite := testrunner.SuiteResult{
			File:   relLabel,
			Status: testrunner.SuitePassed,
			Cached: cached,
			Cases:  make([]testrunner.CaseResult, 0, len(selected)),
		}
		stopAll := false
		for _, caseName := range selected {
			res := testrunner.RunCase(a.context(), binPath, caseName, parsed.timeout)
			suite.Cases = append(suite.Cases, res)
			report.Summary.TotalCases++
			if res.Status == testrunner.StatusPassed {
				report.Summary.Passed++
				if !parsed.json {
					fmt.Fprintf(a.stdout, "  PASS  %s::%s (%dms)\n", relLabel, caseName, res.DurationMillis)
				}
			} else {
				report.Summary.Failed++
				suite.Status = testrunner.SuiteFailed
				if !parsed.json {
					fmt.Fprintf(a.stdout, "  FAIL  %s::%s [%s] (%dms)\n", relLabel, caseName, res.Status, res.DurationMillis)
					if res.Message != "" {
						fmt.Fprintf(a.diagnosticWriter(), "        %s\n", res.Message)
					}
				}
				if parsed.failFast {
					stopAll = true
					break
				}
			}
		}
		suite.DurationMillis = time.Since(suiteStart).Milliseconds()
		report.Suites = append(report.Suites, suite)
		if stopAll {
			break
		}
	}

	if !matchedAnyCase {
		return diagnostic.New(diagnostic.Usage, "test.no-match", "过滤器 %q 未匹配任何测试用例", parsed.filter)
	}

	report.Summary.DurationMillis = time.Since(startedAll).Milliseconds()
	hasFailure := report.Summary.Failed > 0 || report.Summary.CompileErrors > 0

	if parsed.json {
		if err := a.writeJSONOut(report); err != nil {
			return err
		}
	} else {
		statusWord := "ok"
		if hasFailure {
			statusWord = "FAIL"
		}
		fmt.Fprintf(a.stdout, "%s: %d 个文件，%d 个用例（通过 %d，失败 %d，编译失败 %d，缓存复用 %d，耗时 %dms）\n",
			statusWord,
			report.Summary.Files,
			report.Summary.TotalCases,
			report.Summary.Passed,
			report.Summary.Failed,
			report.Summary.CompileErrors,
			report.Summary.CachedFiles,
			report.Summary.DurationMillis,
		)
	}
	if hasFailure {
		return silentExit{diagnostic.ExitSource}
	}
	return nil
}

// prepareTestSuite 完成单个测试文件的依赖图加载、类型检查、能力检查、测试函数提取与合并降低。
// 源码或能力错误收集到 compileDiags；工具链或宿主缺失作为 fatalEnvErr 返回。
func (a *app) prepareTestSuite(pctx *projectContext, absFile string) (
	cases []string,
	mergedNIR *nir.Module,
	g *graph.Graph,
	srcMeta *build.Source,
	compileDiags []string,
	fatalEnvErr error,
) {
	g, err := a.loadGraph(pctx)
	if err != nil {
		if isEnvOrInternal(err) {
			return nil, nil, nil, nil, nil, err
		}
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}

	result, err := a.analyze(absFile, "check", graphDeps(g), pctx.pathMap)
	if err != nil {
		if isEnvOrInternal(err) {
			return nil, nil, nil, nil, nil, err
		}
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	if result.ExitCode() != diagnostic.ExitOK {
		var lines []string
		for _, d := range result.Diagnostics {
			lines = append(lines, fmt.Sprintf("%s:%d:%d: %s TS%d: %s", d.File, d.Line, d.Column, d.Severity, d.Code, d.Message))
		}
		for _, f := range result.Capability {
			lines = append(lines, fmt.Sprintf("%s:%d:%d: %s %s: %s", f.File, f.Line, f.Column, f.Category, f.Code, f.Message))
		}
		return nil, nil, nil, nil, lines, nil
	}

	front, err := host.Ensure(a.root, a.runner, a.progressWriter())
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	facts := make([]*frontend.Facts, 0, len(g.Files))
	units := make([]merge.Unit, 0, len(g.Files))
	useLogical := pctx.workspace != nil
	for _, file := range g.Files {
		deps := make([]string, 0, len(g.Files)-1)
		for _, other := range g.Files {
			if other.Abs != file.Abs {
				deps = append(deps, other.Abs)
			}
		}
		item, fErr := front.FactsWithPaths(file.Abs, deps, pctx.pathMap, a.runner)
		if fErr != nil {
			if isEnvOrInternal(fErr) {
				return nil, nil, nil, nil, nil, fErr
			}
			return nil, nil, nil, nil, []string{fErr.Error()}, nil
		}
		snap, sErr := file.Snapshot(source.DefaultLimits())
		if sErr != nil {
			return nil, nil, nil, nil, []string{sErr.Error()}, nil
		}
		findings, cErr := capability.Check(snap, item)
		if cErr != nil {
			return nil, nil, nil, nil, nil, cErr
		}
		if len(findings) > 0 {
			var lines []string
			for _, f := range findings {
				lines = append(lines, f.Error())
			}
			return nil, nil, nil, nil, lines, nil
		}
		lowerSnap := snap
		if useLogical {
			lowerSnap, sErr = source.New(file.Path, file.Bytes, source.DefaultLimits())
			if sErr != nil {
				return nil, nil, nil, nil, nil, sErr
			}
		}
		facts = append(facts, item)
		units = append(units, merge.Unit{Snapshot: lowerSnap, Facts: item})
	}

	cases, err = testrunner.ExtractCases(absFile, facts[0])
	if err != nil {
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	table, err := modules.Build(facts[0], facts[1:])
	if err != nil {
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	plan, err := modules.Plan(table)
	if err != nil {
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	merged, err := merge.Build(units, plan.Order)
	if err != nil {
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	mod, err := lower.LowerMerged(merged.Facts, merged.Snapshots, merged.Bodies, plan.Order)
	if err != nil {
		if isEnvOrInternal(err) {
			return nil, nil, nil, nil, nil, err
		}
		return nil, nil, nil, nil, []string{err.Error()}, nil
	}
	return cases, mod, g, sourceOf(pctx.rootDir, result), nil, nil
}

func isEnvOrInternal(err error) bool {
	code := diagnostic.ExitCode(err)
	return code == diagnostic.ExitEnvironment || code == diagnostic.ExitInternal
}
