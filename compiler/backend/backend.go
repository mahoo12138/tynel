// Package backend 定义 Tynel 原生代码生成与链接后端的中立契约。
//
// 本包不依赖任何具体工具链或 internal/ 实现：上层构建编排只通过本包接口
// 准备后端上下文、提交 NIR 快照产出原生可执行文件并做发布前复核；具体
// Go Fork、-toolexec 与隔离环境变量细节全部留在 internal/backend/gofork。
package backend

import (
	"context"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// 支持的性能采样模式常量。
const (
	ProfileNone = ""
	ProfileCPU  = "cpu"
	ProfileMem  = "mem"
)

// ValidateProfile 校验性能采样模式是否受支持。
func ValidateProfile(mode string) error {
	switch mode {
	case ProfileNone, ProfileCPU, ProfileMem:
		return nil
	default:
		return diagnostic.New(diagnostic.Usage, "build.bad-profile",
			"不支持的性能采样模式 %q；只支持 cpu 或 mem", mode)
	}
}

// Config 描述后端固定下来的目标与环境配置，参与构建身份计算。
type Config struct {
	Target     string `json:"target"`
	SupportDir string `json:"supportDir"`
	CGOEnabled string `json:"cgoEnabled"`
	Debug      bool   `json:"debug,omitempty"`
	Profile    string `json:"profile,omitempty"`
}

// ToolRoutes 显式记录一次原生构建解析出的外部工具路由。
type ToolRoutes struct {
	Go       string `json:"go"`
	Compile  string `json:"compile"`
	Link     string `json:"link"`
	Asm      string `json:"asm"`
	Toolexec string `json:"toolexec"`
}

// ToolchainIdentity 描述后端工具链版本、构筑模式与关键组件摘要。
type ToolchainIdentity struct {
	ToolchainVersion string `json:"toolchainVersion"`
	BuildMode        string `json:"buildMode"`
	UpstreamGo       string `json:"upstreamGo"`
	UpstreamCommit   string `json:"upstreamCommit,omitempty"`
	PatchSetSHA256   string `json:"patchSetSha256"`
	RuntimeSHA256    string `json:"runtimeSha256"`
	GoSHA256         string `json:"goSha256"`
	CompilerSHA256   string `json:"compilerSha256"`
	ToolexecSHA256   string `json:"toolexecSha256"`
	SupportSHA256    string `json:"supportSha256"`
}

// Prepared 是后端在正式编译前完成校验和摘要计算后的不可变上下文。
// AvailableTargets 记录当前宿主已安装工具链实际可构建的目标列表；
// State 仅供同一后端实现在 Build 与 VerifyPostBuild 之间传递私有状态。
type Prepared struct {
	Backend          string
	Config           Config
	Toolchain        ToolchainIdentity
	Routes           ToolRoutes
	AvailableTargets []string
	State            any
}

// Request 是交给后端执行一次原生构建的输入参数。
type Request struct {
	Root           string
	Target         string // 可选：目标 GOOS/GOARCH；为空时使用 Prepared.Config.Target
	SnapshotPath   string
	OutputPath     string
	ArtifactSHA256 string
	Debug          bool
	Profile        string
}

// Result 是后端成功产出原生可执行文件后的构建回执。
type Result struct {
	BuildTag string
	Routes   ToolRoutes
}

// Backend 隔离原生代码生成与链接后端的具体工具链实现。
type Backend interface {
	// Name 返回后端的稳定标识（例如 "gofork"）。
	Name() string
	// Prepare 解析并校验项目根下的工具链、戳记、运行时与工具路由。
	Prepare(root string) (*Prepared, error)
	// Build 把已验证的 NIR 快照编成目标路径上的原生可执行文件。
	Build(ctx context.Context, prepared *Prepared, req Request) (*Result, error)
	// VerifyPostBuild 在产物发布前复核后端工具与运行时输入没有被替换。
	VerifyPostBuild(prepared *Prepared) error
}
