// Command tynel-toolexec 是 Tynel 编译型 Go 工具包装器（替代旧 /bin/sh bridge/go/toolexec）。
//
// go build -toolexec 调用本程序并传入 <toolPath> <args...>。本程序校验工具名白名单与
// 根内路径边界后，将 compile 显式路由至 TYNEL_COMPILE 指向的修改版 Go 编译器，将 link、
// asm 等隔离 SDK 工具原样转交；任何越界路径或非白名单工具均以明确诊断退出。
package main

import (
	"fmt"
	"os"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func main() {
	env := toolchain.ToolExecEnvFromOS()
	route, err := toolchain.ResolveToolExec(os.Args[1:], env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tynel-toolexec: %v\n", err)
		code := diagnostic.ExitCode(err)
		if code == 0 {
			code = diagnostic.ExitEnvironment
		}
		os.Exit(code)
	}
	if err := toolchain.RecordToolExecTrace(env.TracePath, route); err != nil {
		fmt.Fprintf(os.Stderr, "tynel-toolexec: 写入路由追踪失败：%v\n", err)
		os.Exit(diagnostic.ExitEnvironment)
	}
	if err := execRouted(route.ExecPath, route.Args); err != nil {
		fmt.Fprintf(os.Stderr, "tynel-toolexec: 启动 %s 失败：%v\n", route.ExecPath, err)
		os.Exit(diagnostic.ExitEnvironment)
	}
}
