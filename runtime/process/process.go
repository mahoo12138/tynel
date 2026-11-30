// Package rtprocess 提供 Native ABI v1 @tynel/process 的参数、环境、工作目录、退出与受控子进程实现。
package rtprocess

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

const maxTimeoutMs = 9_223_372_036_854 // math.MaxInt64 / 1e6

var (
	testMu        sync.Mutex
	argsFunc      = func() []string { return os.Args }
	exitFunc      = os.Exit
	lookupEnvFunc = os.LookupEnv
	environFunc   = os.Environ
	getwdFunc     = os.Getwd
)

func userArgCount() int {
	args := argsFunc()
	if len(args) <= 1 {
		return 0
	}
	return len(args) - 1
}

func ArgCount() float64 {
	return float64(userArgCount())
}

func ArgAt(index float64) tynelrt.String {
	args := argsFunc()
	count := len(args) - 1
	if count < 0 {
		count = 0
	}
	idx := tynelrt.RequireIntInRange("参数索引", index, 0, count-1)
	return tynelrt.StringFromUTF8(args[1+idx])
}

// Args 返回用户命令行参数数组的新副本（不含 argv[0]）。
func Args() []tynelrt.String {
	args := argsFunc()
	if len(args) <= 1 {
		return []tynelrt.String{}
	}
	out := make([]tynelrt.String, len(args)-1)
	for i := 1; i < len(args); i++ {
		out[i-1] = tynelrt.StringFromUTF8(args[i])
	}
	return out
}

// GetEnv 查询指定名称的环境变量；未设置返回 ("", false)，空值返回 ("", true)。
func GetEnv(name tynelrt.String) (tynelrt.String, bool) {
	val, ok := lookupEnvFunc(name.ToUTF8())
	if !ok {
		return tynelrt.String{}, false
	}
	return tynelrt.StringFromUTF8(val), true
}

// EnvKeys 返回当前进程环境变量键名的去重字典序数组。
func EnvKeys() []tynelrt.String {
	entries := environFunc()
	seen := make(map[string]struct{}, len(entries))
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			continue
		}
		k := entry[:idx]
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]tynelrt.String, len(keys))
	for i, k := range keys {
		out[i] = tynelrt.StringFromUTF8(k)
	}
	return out
}

// Cwd 返回当前进程工作目录，失败时返回 ok=false。
func Cwd() (bool, tynelrt.String, tynelrt.String) {
	dir, err := getwdFunc()
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(dir), tynelrt.String{}
}

// Exec 以受控参数、工作目录、环境与超时同步执行子进程，返回扁平 ExecResult。
func Exec(
	program tynelrt.String,
	args []tynelrt.String,
	cwd tynelrt.String,
	env []tynelrt.String,
	clearEnv bool,
	stdin tynelrt.String,
	timeoutMs float64,
) (bool, float64, tynelrt.String, tynelrt.String, bool, tynelrt.String) {
	if math.IsNaN(timeoutMs) || math.IsInf(timeoutMs, 0) || math.Trunc(timeoutMs) != timeoutMs || timeoutMs < 0 || timeoutMs > maxTimeoutMs {
		tynelrt.DataError("exec timeoutMs " + tynelrt.FormatNumber(timeoutMs) + " 必须是非负有限整数")
	}

	prog := program.ToUTF8()
	if prog == "" {
		return false, -1, tynelrt.String{}, tynelrt.String{}, false, tynelrt.StringFromUTF8("子进程命令名不能为空")
	}

	goArgs := make([]string, len(args))
	for i, a := range args {
		goArgs[i] = a.ToUTF8()
	}

	goEnv := make([]string, len(env))
	for i, e := range env {
		s := e.ToUTF8()
		idx := strings.IndexByte(s, '=')
		if idx <= 0 {
			return false, -1, tynelrt.String{}, tynelrt.String{}, false, tynelrt.StringFromUTF8("环境变量条目格式非法，必须为 KEY=VALUE")
		}
		goEnv[i] = s
	}

	ctx := context.Background()
	var cancel context.CancelFunc
	if timeoutMs > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(int64(timeoutMs))*time.Millisecond)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, prog, goArgs...)
	if cwdStr := cwd.ToUTF8(); cwdStr != "" {
		cmd.Dir = cwdStr
	}
	if clearEnv {
		cmd.Env = goEnv
	} else if len(goEnv) > 0 {
		base := environFunc()
		merged := make([]string, 0, len(base)+len(goEnv))
		merged = append(merged, base...)
		merged = append(merged, goEnv...)
		cmd.Env = merged
	}
	if stdin.Len() > 0 {
		cmd.Stdin = strings.NewReader(stdin.ToUTF8())
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	outStr := tynelrt.StringFromUTF8(stdoutBuf.String())
	errOutStr := tynelrt.StringFromUTF8(stderrBuf.String())

	if ctx.Err() == context.DeadlineExceeded {
		return false, -1, outStr, errOutStr, true, tynelrt.StringFromUTF8("子进程执行超时")
	}
	if err == nil {
		return true, 0, outStr, errOutStr, false, tynelrt.String{}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return false, float64(exitErr.ExitCode()), outStr, errOutStr, false, tynelrt.StringFromUTF8(err.Error())
	}
	return false, -1, outStr, errOutStr, false, tynelrt.StringFromUTF8(err.Error())
}

func Exit(code float64) {
	status := tynelrt.RequireIntInRange("退出状态码", code, 0, 255)
	tynelrt.RunExitHooks()
	exitFunc(status)
}
