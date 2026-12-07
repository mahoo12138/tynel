package toolchain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// ToolExecEnv 是编译型 Go 工具包装器读取的受控环境变量。
type ToolExecEnv struct {
	Compile    string // TYNEL_COMPILE：修改版 Go 编译器路径
	ToolRoot   string // TYNEL_TOOL_ROOT：允许执行的工具根边界（可选但后端始终设置）
	ToolSDK    string // TYNEL_TOOL_SDK：允许执行标准 Go 工具的隔离 SDK 根（可选）
	TracePath  string // TYNEL_TOOL_TRACE：可选的 JSONL 路由记录文件
	ImportPath string // TOOLEXEC_IMPORTPATH：go build 传入的当前构建包路径
}

// ToolExecEnvFromOS 从当前进程环境变量读取包装器配置。
func ToolExecEnvFromOS() ToolExecEnv {
	return ToolExecEnv{
		Compile:    os.Getenv("TYNEL_COMPILE"),
		ToolRoot:   os.Getenv("TYNEL_TOOL_ROOT"),
		ToolSDK:    os.Getenv("TYNEL_TOOL_SDK"),
		TracePath:  os.Getenv("TYNEL_TOOL_TRACE"),
		ImportPath: os.Getenv("TOOLEXEC_IMPORTPATH"),
	}
}

// ToolExecRoute 描述一次经过校验的工具路由结果。
type ToolExecRoute struct {
	Tool       string   `json:"tool"`
	Requested  string   `json:"requested"`
	ExecPath   string   `json:"resolved"`
	Args       []string `json:"-"`
	ImportPath string   `json:"importPath,omitempty"`
}

// allowedGoSDKTools 列出 go build -toolexec 允许转发的 Go 工具链子工具白名单。
// 除 compile 路由到 TYNEL_COMPILE 外，其余白名单工具在校验根边界与可执行性后原样转发。
var allowedGoSDKTools = map[string]bool{
	"compile":    true,
	"link":       true,
	"asm":        true,
	"cgo":        true,
	"pack":       true,
	"vet":        true,
	"buildid":    true,
	"covdata":    true,
	"cover":      true,
	"fix":        true,
	"preprofile": true,
	"pprof":      true,
	"trace":      true,
	"addr2line":  true,
	"nm":         true,
	"objdump":    true,
}

// ResolveToolExec 校验并解析一次 go build -toolexec 调用的目标路径与参数。
//
// 它替代原来的 /bin/sh bridge/go/toolexec 脚本：
//  1. 强制工具名落在 Go 工具链白名单内，拒绝任意外部程序；
//  2. 若设置 TYNEL_TOOL_ROOT，强制请求路径与 TYNEL_COMPILE 都在根内（含符号链接真实路径）；
//  3. 若设置 TYNEL_TOOL_SDK，强制请求工具位于 <SDK>/pkg/tool/ 下；
//  4. 显式把 compile 路由至 TYNEL_COMPILE，将 link/asm 等工具原样路由至隔离 SDK。
func ResolveToolExec(args []string, env ToolExecEnv) (ToolExecRoute, error) {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return ToolExecRoute{}, diagnostic.New(diagnostic.Usage, "toolexec.missing-tool",
			"toolexec 需要被包装的 Go 工具路径作为首个参数").
			WithStage(diagnostic.StageToolchain)
	}
	requested := args[0]
	toolArgs := args[1:]

	base := filepath.Base(requested)
	toolName := strings.TrimSuffix(base, ".exe")
	if base == "" || base == "." || base == ".." || !allowedGoSDKTools[toolName] {
		return ToolExecRoute{}, diagnostic.New(diagnostic.Environment, "toolexec.disallowed-tool",
			"工具包装拒绝未知或非白名单工具 %q（路径 %s）", base, requested).
			WithStage(diagnostic.StageToolchain)
	}

	// 校验被 go build 请求的工具路径没有逃逸出项目根与隔离 SDK 工具目录。
	resolvedRequested := requested
	if env.ToolRoot != "" {
		var err error
		resolvedRequested, err = resolveWithinRoot(env.ToolRoot, requested)
		if err != nil {
			return ToolExecRoute{}, err
		}
	}
	if env.ToolSDK != "" {
		sdkToolRoot := filepath.Join(env.ToolSDK, "pkg", "tool")
		if _, err := resolveWithinRoot(sdkToolRoot, resolvedRequested); err != nil {
			return ToolExecRoute{}, err
		}
	}

	if toolName == "compile" {
		if strings.TrimSpace(env.Compile) == "" {
			return ToolExecRoute{}, diagnostic.New(diagnostic.Environment, "toolexec.missing-compile",
				"工具包装缺少 TYNEL_COMPILE，无法路由修改版 Go 编译器").
				WithStage(diagnostic.StageToolchain)
		}
		execPath := env.Compile
		if env.ToolRoot != "" {
			var err error
			execPath, err = resolveWithinRoot(env.ToolRoot, env.Compile)
			if err != nil {
				return ToolExecRoute{}, err
			}
		}
		if err := verifyExecutableFile("compile", execPath); err != nil {
			return ToolExecRoute{}, err
		}
		return ToolExecRoute{
			Tool:       toolName,
			Requested:  requested,
			ExecPath:   execPath,
			Args:       toolArgs,
			ImportPath: env.ImportPath,
		}, nil
	}

	if err := verifyExecutableFile(toolName, resolvedRequested); err != nil {
		return ToolExecRoute{}, err
	}
	return ToolExecRoute{
		Tool:       toolName,
		Requested:  requested,
		ExecPath:   resolvedRequested,
		Args:       toolArgs,
		ImportPath: env.ImportPath,
	}, nil
}

// RecordToolExecTrace 在配置了 TYNEL_TOOL_TRACE 时追加写入一条 JSONL 路由记录。
func RecordToolExecTrace(path string, route ToolExecRoute) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	line, err := json.Marshal(route)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

// resolveWithinRoot 在 ResolvePath 的词法边界检查之上追加符号链接真实路径校验，
// 防止通过根内符号链接逃逸到根外文件。
func resolveWithinRoot(root, candidate string) (string, error) {
	resolved, err := ResolvePath(root, candidate)
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "toolchain.path-invalid",
			"无法解析允许根 %s", root).WithDetail(err.Error()).
			WithStage(diagnostic.StageToolchain)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		// 根目录尚未物化时，词法校验已足够。
		return resolved, nil
	}
	if realTarget, err := filepath.EvalSymlinks(resolved); err == nil {
		if _, err := ResolvePath(realRoot, realTarget); err != nil {
			return "", err
		}
		return resolved, nil
	}
	// 目标文件不存在时检查其父目录是否经符号链接指向根外。
	if realParent, err := filepath.EvalSymlinks(filepath.Dir(resolved)); err == nil {
		if _, err := ResolvePath(realRoot, filepath.Join(realParent, filepath.Base(resolved))); err != nil {
			return "", err
		}
	}
	return resolved, nil
}

func verifyExecutableFile(name, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return Missing(name, err)
	}
	if !info.Mode().IsRegular() {
		return diagnostic.New(diagnostic.Environment, "tool.missing",
			"工具 %s 的路径 %s 不是普通文件", name, path).
			WithStage(diagnostic.StageToolchain)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return diagnostic.New(diagnostic.Environment, "tool.missing",
			"工具 %s 的路径 %s 没有可执行权限", name, path).
			WithStage(diagnostic.StageToolchain)
	}
	return nil
}
