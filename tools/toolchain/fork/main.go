// Command fork 管理 Tynel 的仓库内 Go 基础设施补丁集、双模式构筑与上游同步校验。
//
//	./tools/toolchain/build-fork                  # 校验补丁集并以 overlay 模式构筑 .work/bridge/{compile,toolexec}
//	./tools/toolchain/build-fork --verify-patches # 在临时目录对锁定 go1.27.3-src 干跑全部补丁
//	./tools/toolchain/build-fork --test-fork      # 编译并执行 Fork overlay 内部包 Go 单元测试
//	./tools/toolchain/build-fork --go-bin         # 按 .work/toolchain/toolchain.json 输出当前激活的隔离 go 路径
//	./tools/toolchain/build-fork --print-digest   # 校验补丁清单并输出规范 patchSetSha256
//	./tools/toolchain/bootstrap                   # 从锁定 go1.27.3-src + 补丁集经 make.bash 完整自举（source-bootstrap）
//	./tools/toolchain/sync-check                  # 对锁定或候选上游源码树执行严格 -F 0 补丁干跑与冲突检查
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Fork 工具链失败：%v\n", err)
		var d *diagnostic.Diagnostic
		if errors.As(err, &d) && strings.TrimSpace(d.Detail) != "" {
			fmt.Fprintf(os.Stderr, "冲突与原因详情：\n%s\n", strings.TrimSpace(d.Detail))
		}
		code := diagnostic.ExitCode(err)
		if code == 0 {
			code = 1
		}
		os.Exit(code)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `用法：./tools/toolchain/build-fork [选项]
      ./tools/toolchain/bootstrap [--bootstrap-goroot DIR] [--quiet]
      ./tools/toolchain/sync-check [--upstream-src DIR] [--json] [--quiet]

按 tools/toolchain/go.lock.json（v2）与 toolchain/go/patches/manifest.json 校验补丁集，
支持日常 overlay 构筑、全源码 source-bootstrap 自举（make.bash）与上游同步干跑检查。

选项：
  --project DIR          指定项目根目录，默认按当前位置向上查找锁文件
  --verify-patches       只校验补丁清单与锁文件并在临时目录干跑补丁，不构筑编译器
  --test-fork            通过 -overlay 编译并执行 Fork 内部包单元测试（不修改 SDK 与源码树）
  --bootstrap            以 source-bootstrap 模式从锁定 Go 源码经 make.bash 完整自举工具链
  --bootstrap-goroot DIR 配合 --bootstrap 使用：显式指定 GOROOT_BOOTSTRAP，默认使用锁定隔离 SDK
  --sync-check           对锁定或候选上游 Go 源码树执行严格补丁干跑与冲突检查
  --upstream-src DIR     配合 --sync-check 使用：指定候选或模拟漂移的上游源码目录
  --json                 配合 --sync-check 使用：以 JSON 格式输出同步检查报告
  --go-bin               按 .work/toolchain/toolchain.json 输出隔离 go 可执行文件路径
  --print-digest         只校验补丁清单并输出规范 patchSetSha256
  --quiet                减少常规输出
`)
}

func run() error {
	fs := flag.NewFlagSet("fork", flag.ContinueOnError)
	projectFlag := fs.String("project", "", "项目根目录")
	verifyPatches := fs.Bool("verify-patches", false, "只干跑校验补丁集")
	testFork := fs.Bool("test-fork", false, "运行 Fork overlay 内部包单元测试")
	bootstrap := fs.Bool("bootstrap", false, "以 source-bootstrap 模式执行全源码自举")
	bootstrapGOROOT := fs.String("bootstrap-goroot", "", "显式指定 GOROOT_BOOTSTRAP")
	syncCheck := fs.Bool("sync-check", false, "执行上游同步补丁干跑与冲突检查")
	upstreamSrc := fs.String("upstream-src", "", "候选上游 Go 源码目录")
	jsonOut := fs.Bool("json", false, "以 JSON 格式输出同步报告")
	goBinOnly := fs.Bool("go-bin", false, "输出隔离 go 路径")
	printDigest := fs.Bool("print-digest", false, "输出规范 patchSetSha256")
	quiet := fs.Bool("quiet", false, "减少常规输出")
	fs.SetOutput(os.Stderr)
	fs.Usage = usage
	if err := fs.Parse(os.Args[1:]); err != nil {
		return diagnostic.New(diagnostic.Usage, "fork.bad-args", "%v", err)
	}
	if fs.NArg() > 0 {
		return diagnostic.New(diagnostic.Usage, "fork.bad-args", "不接受位置参数：%s", strings.Join(fs.Args(), " "))
	}

	modes := 0
	for _, enabled := range []bool{*verifyPatches, *testFork, *bootstrap, *syncCheck, *goBinOnly, *printDigest} {
		if enabled {
			modes++
		}
	}
	if modes > 1 {
		return diagnostic.New(diagnostic.Usage, "fork.bad-args",
			"--verify-patches、--test-fork、--bootstrap、--sync-check、--go-bin 与 --print-digest 不能同时指定")
	}
	if *bootstrapGOROOT != "" && !*bootstrap {
		return diagnostic.New(diagnostic.Usage, "fork.bad-args", "--bootstrap-goroot 只能配合 --bootstrap 使用")
	}
	if (*upstreamSrc != "" || *jsonOut) && !*syncCheck {
		return diagnostic.New(diagnostic.Usage, "fork.bad-args", "--upstream-src 与 --json 只能配合 --sync-check 使用")
	}

	root, err := resolveRoot(*projectFlag)
	if err != nil {
		return err
	}

	if *syncCheck {
		rep, syncErr := toolchain.RunSyncCheck(toolchain.ForkSyncOptions{
			Root:        root,
			UpstreamSrc: *upstreamSrc,
		})
		if *jsonOut && rep != nil {
			raw, merr := json.MarshalIndent(rep, "", "  ")
			if merr == nil {
				fmt.Println(string(raw))
			}
		} else if syncErr == nil && !*quiet && rep != nil {
			fmt.Printf("上游同步干跑通过：%s（锁定 %s，目标源码 %s，%d 条补丁，摘要 %s）\n",
				rep.ToolchainVersion, rep.LockedVersion, rep.CandidateVersion, len(rep.Patches), short(rep.PatchSetSHA256))
		}
		return syncErr
	}

	if *bootstrap {
		res, err := toolchain.BuildForkBootstrap(toolchain.ForkBootstrapOptions{
			Root:            root,
			BootstrapGOROOT: *bootstrapGOROOT,
			Quiet:           *quiet,
		})
		if err != nil {
			return err
		}
		if *quiet {
			fmt.Println(res.BootstrapDir)
			return nil
		}
		fmt.Printf("全源码自举完成：%s（go %s，引导 %s，耗时 %d ms）\n",
			res.BootstrapDir, res.UpstreamVersion, res.BootstrapGoVersion, res.DurationMillis)
		fmt.Printf("  编译器     %s（%s）\n", res.CompilerPath, short(res.CompilerSHA256))
		fmt.Printf("  工具包装   %s（%s）\n", res.ToolexecPath, short(res.ToolexecSHA256))
		fmt.Printf("  戳记       %s（%s，模式 %s，补丁集 %s）\n",
			res.StampPath, res.ToolchainVersion, res.BuildMode, short(res.PatchSetSHA256))
		return nil
	}

	if *testFork {
		var stdout, stderr *os.File
		if !*quiet {
			stdout, stderr = os.Stdout, os.Stderr
		}
		pkgs, err := toolchain.TestForkPackages(toolchain.ForkTestOptions{
			Root:    root,
			Verbose: !*quiet,
			Stdout:  stdout,
			Stderr:  stderr,
		})
		if err != nil {
			return err
		}
		if !*quiet {
			fmt.Printf("Fork 内部包单测通过：%s（%d 个包）\n", strings.Join(pkgs, ", "), len(pkgs))
		}
		return nil
	}

	if *goBinOnly {
		goBin, err := toolchain.ResolveGoBin(root)
		if err != nil {
			return err
		}
		fmt.Println(goBin)
		return nil
	}

	if *printDigest {
		m, err := toolchain.LoadForkManifest(root)
		if err != nil {
			return err
		}
		digest, err := m.PatchSetDigest()
		if err != nil {
			return err
		}
		fmt.Println(digest)
		return nil
	}

	if *verifyPatches {
		lock, err := toolchain.LoadLock(filepath.Join(root, filepath.FromSlash(toolchain.LockPath)))
		if err != nil {
			return err
		}
		m, err := toolchain.LoadForkManifest(root)
		if err != nil {
			return err
		}
		if err := toolchain.VerifyForkAgainstLock(lock, m); err != nil {
			return err
		}
		report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
		if err != nil {
			return err
		}
		srcInst, ok := report.Source()
		if !ok {
			return diagnostic.New(diagnostic.Environment, "fork.no-source", "准备报告里没有上游 Go 源码记录；先运行 ./tools/toolchain/prep").
				WithStage(diagnostic.StageToolchain)
		}
		srcDir, err := toolchain.ResolvePath(root, srcInst.Dir)
		if err != nil {
			return err
		}
		if err := toolchain.VerifyForkPatches(root, srcDir, m); err != nil {
			return err
		}
		if !*quiet {
			digest, _ := m.PatchSetDigest()
			fmt.Printf("补丁干跑校验通过：%s（%s，%d 条补丁，摘要 %s）\n",
				m.ToolchainVersion, m.UpstreamGo.Version, len(m.Patches), short(digest))
		}
		return nil
	}

	res, err := toolchain.BuildForkOverlay(toolchain.ForkBuildOptions{
		Root:  root,
		Quiet: *quiet,
	})
	if err != nil {
		return err
	}
	if *quiet {
		fmt.Println(res.CompilerPath)
		return nil
	}
	fmt.Printf("已生成 %s 与 %s（戳记 %s，%s，模式 %s，补丁集 %s）\n",
		res.CompilerPath, res.ToolexecPath, res.StampPath, res.ToolchainVersion, res.BuildMode, short(res.PatchSetSHA256))
	return nil
}

func resolveRoot(project string) (string, error) {
	if project != "" {
		abs, err := filepath.Abs(project)
		if err != nil {
			return "", diagnostic.New(diagnostic.Usage, "fork.bad-root", "无法解析 --project 路径 %q", project).WithDetail(err.Error())
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return "", diagnostic.New(diagnostic.Usage, "fork.bad-root", "项目根目录 %s 不可访问", abs)
		}
		return abs, nil
	}
	if root, ok := toolchain.FindRoot("."); ok {
		return root, nil
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("无法定位项目根目录，请用 --project 指定")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(abs)))), nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
