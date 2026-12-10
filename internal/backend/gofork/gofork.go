// Package gofork 实现 compiler/backend.Backend，把修改版 Go 编译器、编译型工具包装器、
// 隔离 Go SDK 环境与固定支持/分层运行时收敛在后端实现层内。
package gofork

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// Go Fork 后端使用的仓库内固定位置与配置。
const (
	Name         = toolchain.DefaultBackendName
	SupportDir   = toolchain.SupportDir
	RuntimeDir   = toolchain.RuntimeDir
	ToolexecPath = toolchain.ForkToolexecPath
	CompilerPath = toolchain.ForkCompilerPath
	StampPath    = toolchain.ForkStampPath
	// CGOEnabled 是后端强制使用的 CGO_ENABLED 值。固定支持与分层运行时均为纯 Go，
	// 关闭 cgo 让产物不依赖宿主 C 编译器，构建环境完全由锁定输入决定。
	CGOEnabled = "0"
)

// FeatureMatrix 返回 Go Fork 后端对 NIR Schema 7 的完整支持矩阵。
// 静态类型能力（如 intersection）在 SEMA / Lower 阶段完全求值并展平，标记为 SupportErased。
func FeatureMatrix() *backend.FeatureMatrix {
	return &backend.FeatureMatrix{
		TypeKinds: map[string]backend.SupportLevel{
			nir.TypeKindObject:        backend.SupportFull,
			nir.TypeKindArray:         backend.SupportFull,
			nir.TypeKindList:          backend.SupportFull,
			nir.TypeKindMap:           backend.SupportFull,
			nir.TypeKindSet:           backend.SupportFull,
			nir.TypeKindStringBuilder: backend.SupportFull,
			nir.TypeKindBytes:         backend.SupportFull,
			nir.TypeKindError:         backend.SupportFull,
			nir.TypeKindPromise:       backend.SupportFull,
			nir.TypeKindTuple:         backend.SupportFull,
			nir.TypeKindUnion:         backend.SupportFull,
			nir.TypeKindIntersect:     backend.SupportErased,
			nir.TypeKindFunction:      backend.SupportFull,
			nir.TypeKindConstructor:   backend.SupportFull,
		},
		StmtOps: map[string]backend.SupportLevel{
			nir.OpReturn:       backend.SupportFull,
			nir.OpPrint:        backend.SupportFull,
			nir.OpLet:          backend.SupportFull,
			nir.OpDiscard:      backend.SupportFull,
			nir.OpIf:           backend.SupportFull,
			nir.OpShort:        backend.SupportFull,
			nir.OpSelect:       backend.SupportFull,
			nir.OpSet:          backend.SupportFull,
			nir.OpSetGlobal:    backend.SupportFull,
			nir.OpSetField:     backend.SupportFull,
			nir.OpSetIndex:     backend.SupportFull,
			nir.OpAlloc:        backend.SupportFull,
			nir.OpObject:       backend.SupportFull,
			nir.OpArray:        backend.SupportFull,
			nir.OpTuple:        backend.SupportFull,
			nir.OpIndex:        backend.SupportFull,
			nir.OpWrap:         backend.SupportFull,
			nir.OpUnwrap:       backend.SupportFull,
			nir.OpClosure:      backend.SupportFull,
			nir.OpWhile:        backend.SupportFull,
			nir.OpBreak:        backend.SupportFull,
			nir.OpContinue:     backend.SupportFull,
			nir.OpThrow:        backend.SupportFull,
			nir.OpTry:          backend.SupportFull,
			nir.OpErrorAttach:  backend.SupportFull,
			nir.OpErrorSetName: backend.SupportFull,
			nir.OpErrorUnwrap:  backend.SupportFull,
			nir.OpClass:        backend.SupportFull,
		},
		ExprOps: map[string]backend.SupportLevel{
			nir.OpNumber:            backend.SupportFull,
			nir.OpBool:              backend.SupportFull,
			nir.OpString:            backend.SupportFull,
			nir.OpNull:              backend.SupportFull,
			nir.OpUndefined:         backend.SupportFull,
			nir.OpParam:             backend.SupportFull,
			nir.OpLocal:             backend.SupportFull,
			nir.OpGlobal:            backend.SupportFull,
			nir.OpCall:              backend.SupportFull,
			nir.OpFunc:              backend.SupportFull,
			nir.OpInvoke:            backend.SupportFull,
			nir.OpNative:            backend.SupportFull,
			nir.OpBinary:            backend.SupportFull,
			nir.OpConcat:            backend.SupportFull,
			nir.OpStrlen:            backend.SupportFull,
			nir.OpToString:          backend.SupportFull,
			nir.OpLen:               backend.SupportFull,
			nir.OpField:             backend.SupportFull,
			nir.OpIs:                backend.SupportFull,
			nir.OpCompare:           backend.SupportFull,
			nir.OpNot:               backend.SupportFull,
			nir.OpUnary:             backend.SupportFull,
			nir.OpNewError:          backend.SupportFull,
			nir.OpErrorClassID:      backend.SupportFull,
			nir.OpAwait:             backend.SupportFull,
			nir.OpPromiseResolve:    backend.SupportFull,
			nir.OpPromiseReject:     backend.SupportFull,
			nir.OpPromiseAll:        backend.SupportFull,
			nir.OpPromiseRace:       backend.SupportFull,
			nir.OpPromiseAllSettled: backend.SupportFull,
			nir.OpConstruct:         backend.SupportFull,
			nir.OpInstanceOf:        backend.SupportFull,
		},
		Features: map[string]backend.SupportLevel{
			"basic-types":  backend.SupportFull,
			"control-flow": backend.SupportFull,
			"objects":      backend.SupportFull,
			"arrays":       backend.SupportFull,
			"tuples":       backend.SupportFull,
			"unions":       backend.SupportFull,
			"strings":      backend.SupportFull,
			"async":        backend.SupportFull,
			"closures":     backend.SupportFull,
			"exceptions":   backend.SupportFull,
			"native-abi":          backend.SupportFull,
			"collections":         backend.SupportFull,
			"gc":                  backend.SupportFull,
			"first-class-classes": backend.SupportFull,
			"dynamic-class-gc":    backend.SupportFull,
		},
	}
}

// Capabilities 返回 Go Fork 后端的能力描述。
func Capabilities() backend.Capabilities {
	return backend.Capabilities{
		Name:              Name,
		ABIVersion:        abi.VersionV4String(),
		NIRContract:       nir.ContractVersion,
		RequiresGoRuntime: true,
		Targets: []string{
			"darwin/arm64",
			"darwin/amd64",
			"linux/amd64",
			"linux/arm64",
			"windows/amd64",
		},
		Features: FeatureMatrix(),
	}
}

// Register 显式向全局后端注册表注册 Go Fork 内置后端。
func Register() {
	backend.Register(Capabilities(), func() backend.Backend {
		return New(nil)
	})
}

// Backend 是基于 Tynel Go Fork 与编译型 toolexec 的原生构建后端。
type Backend struct {
	runner toolchain.Runner
}

// New 构造一个 Go Fork 后端实例；runner 为 nil 时使用真实进程执行器。
func New(runner toolchain.Runner) *Backend {
	if runner == nil {
		runner = toolchain.Exec{}
	}
	return &Backend{runner: runner}
}

// Name 返回后端名称。
func (b *Backend) Name() string { return Name }

type preparedState struct {
	root        string
	sdkDir      string
	target      string
	routes      backend.ToolRoutes
	goSHA       string
	compilerSHA string
	toolexecSHA string
	runtimeSHA  string
}

// Prepare 校验工具链报告、修改版编译器、编译型工具包装、戳记与运行时摘要，
// 并显式解析 go / compile / link / asm / toolexec 五条路由。
func (b *Backend) Prepare(root string) (*backend.Prepared, error) {
	if strings.TrimSpace(root) == "" {
		return nil, diagnostic.New(diagnostic.Usage, "build.missing-argument", "后端准备需要项目根")
	}
	report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		return nil, err
	}
	sdk, ok := report.SDK()
	if !ok {
		return nil, diagnostic.New(diagnostic.Environment, "build.no-sdk",
			"准备报告里没有 SDK 记录；重新运行 ./tools/toolchain/prep")
	}
	sdkDir, err := toolchain.ResolvePath(root, sdk.Dir)
	if err != nil {
		return nil, err
	}
	srcDir := ""
	if src, ok := report.Source(); ok {
		srcDir, err = toolchain.ResolvePath(root, src.Dir)
		if err != nil {
			return nil, err
		}
	}
	goos, goarch, err := splitTarget(report.Target)
	if err != nil {
		return nil, err
	}

	exeSuffix := ""
	if goos == "windows" || runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}
	goTool, err := resolveToolRoute(root, report, "go", filepath.Join(sdkDir, "bin", "go"+exeSuffix))
	if err != nil {
		return nil, err
	}
	linkTool, err := resolveToolRoute(root, report, "link", filepath.Join(sdkDir, "pkg", "tool", goos+"_"+goarch, "link"+exeSuffix))
	if err != nil {
		return nil, err
	}
	asmTool, err := resolveToolRoute(root, report, "asm", filepath.Join(sdkDir, "pkg", "tool", goos+"_"+goarch, "asm"+exeSuffix))
	if err != nil {
		return nil, err
	}

	compiler := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(CompilerPath)))
	compilerSHA, err := hashFile(compiler)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.no-compiler",
			"找不到修改版编译器 %s；先运行 ./tools/toolchain/build-fork（或 ./bridge/go/build）", CompilerPath).
			WithDetail(err.Error())
	}
	toolexec := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(ToolexecPath)))
	toolexecSHA, err := hashFile(toolexec)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.no-toolexec",
			"无法读取编译型工具包装 %s；先运行 ./tools/toolchain/build-fork（或 ./bridge/go/build）", ToolexecPath).
			WithDetail(err.Error())
	}
	stamp, err := checkStamp(root, sdkDir, srcDir, compilerSHA, toolexecSHA)
	if err != nil {
		return nil, err
	}
	goSHA, err := hashFile(goTool)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.no-go",
			"无法读取工具链里的 go：%s", goTool).WithDetail(err.Error())
	}
	runtimeSHA, err := toolchain.RuntimeHash(root)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.no-support",
			"无法读取固定支持与运行时目录（%s / %s）", SupportDir, RuntimeDir).WithDetail(err.Error())
	}

	routes := backend.ToolRoutes{
		Go:       goTool,
		Compile:  compiler,
		Link:     linkTool,
		Asm:      asmTool,
		Toolexec: toolexec,
	}
	tcVersion := stamp.ToolchainVersion
	if tcVersion == "" {
		tcVersion = toolchain.ToolchainVersion
	}
	return &backend.Prepared{
		Backend: Name,
		Config: backend.Config{
			Target:     report.Target,
			SupportDir: SupportDir,
			CGOEnabled: CGOEnabled,
		},
		Toolchain: backend.ToolchainIdentity{
			ToolchainVersion: tcVersion,
			BuildMode:        stamp.BuildMode,
			UpstreamGo:       report.LockedVersion,
			UpstreamCommit:   stamp.UpstreamCommit,
			PatchSetSHA256:   stamp.PatchSetSHA256,
			RuntimeSHA256:    runtimeSHA,
			GoSHA256:         goSHA,
			CompilerSHA256:   compilerSHA,
			ToolexecSHA256:   toolexecSHA,
			SupportSHA256:    runtimeSHA,
		},
		Routes:           routes,
		AvailableTargets: Capabilities().Targets,
		State: &preparedState{
			root:        root,
			sdkDir:      sdkDir,
			target:      report.Target,
			routes:      routes,
			goSHA:       goSHA,
			compilerSHA: compilerSHA,
			toolexecSHA: toolexecSHA,
			runtimeSHA:  runtimeSHA,
		},
	}, nil
}

// Build 调用隔离 Go 工具链与编译型 toolexec，把已验证的 NIR 快照编成原生二进制。
func (b *Backend) Build(ctx context.Context, prepared *backend.Prepared, req backend.Request) (*backend.Result, error) {
	if prepared == nil {
		return nil, diagnostic.New(diagnostic.Internal, "build.bad-backend-state", "缺少已准备的后端上下文")
	}
	state, ok := prepared.State.(*preparedState)
	if !ok || state == nil {
		return nil, diagnostic.New(diagnostic.Internal, "build.bad-backend-state", "后端上下文不是 gofork 类型")
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := backend.ValidateProfile(req.Profile); err != nil {
		return nil, err
	}

	target := req.Target
	if target == "" {
		target = state.target
	}
	if err := backend.ValidateTarget(Name, target, Capabilities().Targets); err != nil {
		return nil, err
	}
	tag := "tynel_" + req.ArtifactSHA256
	env, err := goBuildEnv(state.sdkDir, target)
	if err != nil {
		return nil, err
	}
	env = append(env,
		"TYNEL_NIR="+req.SnapshotPath,
		"TYNEL_COMPILE="+state.routes.Compile,
		"TYNEL_TOOL_ROOT="+state.root,
		"TYNEL_TOOL_SDK="+state.sdkDir,
	)
	toolexecValue, err := toolexecArgument(state.routes.Toolexec)
	if err != nil {
		return nil, err
	}
	buildTags := []string{"tynelapp"}
	if req.Debug {
		buildTags = append(buildTags, "tyneldebug")
	}
	if req.Profile != "" {
		buildTags = append(buildTags, "tynelprof", "tynelprof_"+req.Profile)
	}
	buildTags = append(buildTags, tag)

	args := []string{
		"-C", req.Root,
		"build",
		"-toolexec=" + toolexecValue,
	}
	if req.Debug {
		args = append(args, "-gcflags=all=-N -l")
	}
	args = append(args,
		"-tags", strings.Join(buildTags, " "),
		"-o", req.OutputPath,
		"./"+SupportDir,
	)
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	out, err := runTool(ctx, b.runner, env, state.routes.Go, args...)
	if err != nil {
		if canceled := checkContext(ctx); canceled != nil {
			return nil, canceled
		}
		return nil, diagnostic.New(diagnostic.Environment, "build.tool-missing",
			"无法启动 %s", state.routes.Go).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		if canceled := checkContext(ctx); canceled != nil {
			return nil, canceled
		}
		return nil, out.Failure("go", args)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return &backend.Result{
		BuildTag: tag,
		Routes:   state.routes,
	}, nil
}

// VerifyPostBuild 在产物发布前再次核对 Go 工具、修改版编译器、编译型工具包装与
// 固定支持/分层运行时目录没有在构建期间被替换。
func (b *Backend) VerifyPostBuild(prepared *backend.Prepared) error {
	if prepared == nil {
		return diagnostic.New(diagnostic.Internal, "build.bad-backend-state", "缺少已准备的后端上下文")
	}
	state, ok := prepared.State.(*preparedState)
	if !ok || state == nil {
		return diagnostic.New(diagnostic.Internal, "build.bad-backend-state", "后端上下文不是 gofork 类型")
	}
	checks := []struct {
		name string
		path string
		want string
	}{
		{"Go 工具", state.routes.Go, state.goSHA},
		{"修改版编译器", state.routes.Compile, state.compilerSHA},
		{"工具包装", state.routes.Toolexec, state.toolexecSHA},
	}
	for _, check := range checks {
		got, err := hashFile(check.path)
		if err != nil || got != check.want {
			return diagnostic.New(diagnostic.Environment, "build.input-changed",
				"构建期间%s被替换，产物不发布", check.name)
		}
	}
	got, err := toolchain.RuntimeHash(state.root)
	if err != nil || got != state.runtimeSHA {
		return diagnostic.New(diagnostic.Environment, "build.input-changed",
			"构建期间固定支持或运行时目录被替换，产物不发布")
	}
	return nil
}

func resolveToolRoute(root string, report *toolchain.Report, name, fallback string) (string, error) {
	if recorded, ok := report.Tool(name); ok && strings.TrimSpace(recorded) != "" {
		return toolchain.ResolvePath(root, recorded)
	}
	return toolchain.ResolvePath(root, fallback)
}

func splitTarget(target string) (string, string, error) {
	goos, goarch, ok := strings.Cut(target, "/")
	if !ok || goos == "" || goarch == "" || strings.ContainsAny(goarch, "/ ") {
		return "", "", diagnostic.New(diagnostic.Internal, "build.bad-target",
			"锁定目标 %q 不是 GOOS/GOARCH 形式", target)
	}
	return goos, goarch, nil
}

// goBuildEnv 构造隔离 SDK 的 go build 环境。构建身份只记录 NIR、配置与工具链
// 内容，实际传给 go 的环境必须由这些输入决定，不能继承宿主里会改变构建的
// 变量：GOROOT 可能指向另一套标准库，GOOS/GOARCH 可能交叉编译出别的平台，
// GOFLAGS/GOEXPERIMENT/GCFLAGS 可能注入额外参数。这里移除所有 GO* 与 CGO*
// 变量以及 CC/CXX/GCFLAGS，再按锁定目标与隔离 SDK 显式设置受控值；GOFLAGS
// 清空，GOTOOLCHAIN 固定 local，避免外部参数或自动换工具链绕过项目约束。
func goBuildEnv(sdkDir, target string) ([]string, error) {
	goos, goarch, err := splitTarget(target)
	if err != nil {
		return nil, err
	}
	env := make([]string, 0, len(os.Environ())+8)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "GO") || strings.HasPrefix(key, "CGO") || key == "GCFLAGS" || key == "CC" || key == "CXX" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GOROOT="+sdkDir,
		"GOOS="+goos,
		"GOARCH="+goarch,
		"CGO_ENABLED="+CGOEnabled,
		"GOFLAGS=",
		"GOTOOLCHAIN=local",
	), nil
}

// toolexecArgument 把工具包装路径编码成 go build 的 -toolexec 值。
//
// go 命令用 quoted.Split 解析这个值；含空格的路径如果不加引号，会在第一个
// 空格处被拆成程序名和额外参数。Go 的引号内没有转义，所以路径同时含单引号
// 和双引号时无法安全表达，直接拒绝而不是悄悄生成错误命令。
func toolexecArgument(path string) (string, error) {
	if !strings.ContainsAny(path, " \t\n\r") {
		return path, nil
	}
	if !strings.ContainsRune(path, '\'') {
		return "'" + path + "'", nil
	}
	if !strings.ContainsRune(path, '"') {
		return `"` + path + `"`, nil
	}
	return "", diagnostic.New(diagnostic.Environment, "build.toolexec-unquotable",
		"工具包装路径同时含单引号和双引号，无法安全传给 Go：%s", path)
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return diagnostic.New(diagnostic.Environment, "build.canceled", "构建已取消").
			WithStage(diagnostic.StageBuild).
			WithDetail(err.Error())
	}
	return nil
}

func runTool(ctx context.Context, runner toolchain.Runner, env []string, name string, args ...string) (toolchain.Output, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cancellable, ok := runner.(toolchain.ContextRunner); ok {
		return cancellable.RunEnvContext(ctx, env, name, args...)
	}
	return runner.RunEnv(env, name, args...)
}

// checkStamp 确认修改版编译器与编译型工具包装都与当前 Go Fork 补丁清单、补丁、
// overlay 源码和上游源码一致。过期编译器或旧版戳记直接拒绝，避免用旧 bridge 生成产物。
func checkStamp(root, sdkDir, srcDir, compilerSHA, toolexecSHA string) (*toolchain.ForkStamp, error) {
	path := filepath.Join(root, filepath.FromSlash(StampPath))
	st, err := toolchain.LoadForkStamp(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, diagnostic.New(diagnostic.Environment, "build.no-stamp",
				"找不到编译器戳记 %s；先运行 ./tools/toolchain/build-fork（或 ./bridge/go/build）", StampPath).
				WithDetail(err.Error())
		}
		return nil, diagnostic.New(diagnostic.Environment, "build.bad-stamp", "编译器戳记无法解析").
			WithDetail(err.Error())
	}
	if st.SchemaVersion != toolchain.ForkStampSchemaVersion {
		return nil, staleCompiler(fmt.Sprintf("戳记版本为 %d，期望 %d", st.SchemaVersion, toolchain.ForkStampSchemaVersion))
	}
	if st.BuildMode == "" {
		return nil, staleCompiler("戳记缺少 buildMode")
	}
	if st.CompilerSHA256 != compilerSHA {
		return nil, staleCompiler("编译器二进制与戳记不符")
	}
	if st.ToolexecSHA256 != toolexecSHA {
		return nil, staleCompiler("工具包装二进制与戳记不符")
	}
	if _, ok := st.Sources[toolchain.ForkManifestPath]; !ok {
		return nil, staleCompiler("戳记缺少补丁清单摘要")
	}
	hasPatched := false
	for rel, want := range st.Sources {
		var got string
		var err error
		switch {
		case strings.HasPrefix(rel, "upstream/"):
			sub := strings.TrimPrefix(rel, "upstream/")
			if srcDir != "" {
				got, err = hashFile(filepath.Join(srcDir, filepath.FromSlash(sub)))
			} else if st.BuildMode == toolchain.ForkBuildModeOverlay {
				// overlay 模式的密封发行包不随包分发上游源码树，回退核对随包密封的官方 SDK 对应文件。
				got, err = hashFile(filepath.Join(sdkDir, filepath.FromSlash(sub)))
			} else {
				// source-bootstrap 模式的密封发行包含补丁后的自举树，由下方的 patched/ 条目核对。
				continue
			}
		case strings.HasPrefix(rel, "patched/"):
			hasPatched = true
			sub := strings.TrimPrefix(rel, "patched/")
			got, err = hashFile(filepath.Join(sdkDir, filepath.FromSlash(sub)))
		default:
			got, err = hashFile(filepath.Join(root, filepath.FromSlash(rel)))
		}
		if err != nil {
			return nil, staleCompiler(fmt.Sprintf("无法读取 %s", rel))
		}
		if got != want {
			return nil, staleCompiler(fmt.Sprintf("%s 已变化", rel))
		}
	}
	if st.BuildMode == toolchain.ForkBuildModeBootstrap && !hasPatched {
		return nil, staleCompiler("source-bootstrap 戳记缺少 patched/ 补丁后源码摘要")
	}
	return st, nil
}

func staleCompiler(reason string) error {
	return diagnostic.New(diagnostic.Environment, "build.stale-compiler",
		"修改版编译器已过期（%s）；重新运行 ./tools/toolchain/build-fork（或 ./bridge/go/build）", reason)
}

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
