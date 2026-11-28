package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/lsp"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func parseLSPCLIArgs(args []string) (string, error) {
	var root string
	var seenRoot bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--root" || strings.HasPrefix(arg, "--root="):
			if seenRoot {
				return "", duplicateOption("lsp", "--root")
			}
			seenRoot = true
			val, used, err := optionValue("lsp", "--root", arg, args, i)
			if err != nil {
				return "", err
			}
			root = val
			i += used
		case strings.HasPrefix(arg, "-"):
			return "", diagnostic.New(diagnostic.Usage, "cli.bad-flag",
				"lsp 不认识选项 %q；用 tynel help lsp 查看参数", arg)
		default:
			return "", diagnostic.New(diagnostic.Usage, "cli.unexpected-argument",
				"lsp 不接受位置参数：%q", arg)
		}
	}
	return root, nil
}

// lspCommand 启动遵循 LSP 3.17（Content-Length JSON-RPC stdio）的语言服务器。
// 前端宿主准备日志仅写入 stderr，确保不污染 stdout 协议帧流。
func (a *app) lspCommand(args []string) error {
	defaultRoot, err := parseLSPCLIArgs(args)
	if err != nil {
		return err
	}
	if !a.hasRoot {
		return diagnostic.New(diagnostic.Environment, "project.not-found", "不在项目目录内：向上找不到 %s", toolchain.LockPath)
	}
	if defaultRoot != "" {
		info, statErr := os.Stat(defaultRoot)
		if statErr != nil || !info.IsDir() {
			return diagnostic.New(diagnostic.Environment, "lsp.bad-root", "找不到指定 LSP 工作区目录 %s", defaultRoot)
		}
	} else if found, ok := manifest.FindProjectRoot("."); ok {
		defaultRoot = found
	}

	front, err := host.Ensure(a.root, a.runner, a.progressWriter())
	if err != nil {
		return err
	}
	srv := lsp.NewServer(front, a.stdinReader(), a.stdout, defaultRoot)
	if err := srv.Serve(a.context()); err != nil && !errors.Is(err, context.Canceled) {
		return diagnostic.New(diagnostic.Internal, "lsp.serve-failed", "LSP 会话异常中止").WithDetail(err.Error())
	}
	if code := srv.ExitCode(); code != 0 {
		return silentExit{code}
	}
	return nil
}
