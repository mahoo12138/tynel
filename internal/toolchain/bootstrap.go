package toolchain

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// ForkBootstrapOptions 是全源码自举（source-bootstrap）模式的参数。
type ForkBootstrapOptions struct {
	Root            string
	BootstrapGOROOT string // 可选：显式指定 GOROOT_BOOTSTRAP；默认使用锁定隔离 SDK
	Quiet           bool
	Runner          Runner
}

// ForkBootstrapResult 汇总一次成功的 source-bootstrap 自举产出与身份摘要。
type ForkBootstrapResult struct {
	BootstrapDir       string `json:"bootstrapDir"`
	GoBin              string `json:"goBin"`
	CompilerPath       string `json:"compilerPath"`
	ToolexecPath       string `json:"toolexecPath"`
	StampPath          string `json:"stampPath"`
	BuildMode          string `json:"buildMode"`
	ToolchainVersion   string `json:"toolchainVersion"`
	UpstreamVersion    string `json:"upstreamVersion"`
	BootstrapGoVersion string `json:"bootstrapGoVersion"`
	CompilerSHA256     string `json:"compilerSha256"`
	ToolexecSHA256     string `json:"toolexecSha256"`
	PatchSetSHA256     string `json:"patchSetSha256"`
	DurationMillis     int64  `json:"durationMillis"`
}

// BuildForkBootstrap 从锁定上游 Go 源码树（go1.27.3-src）与仓库内补丁集、overlay 源码
// 经受控 src/make.bash 完整自举 Tynel Go 工具链（go / compile / link / asm / runtime），
// 并同步构筑编译型 .work/bridge/toolexec、写入 source-bootstrap 戳记且保留原 seed-sdk。
func BuildForkBootstrap(opts ForkBootstrapOptions) (*ForkBootstrapResult, error) {
	started := time.Now()
	if opts.Root == "" {
		return nil, forkDiag("fork.bad-root", "自举需要项目根目录")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, forkDiag("fork.bad-root", "无法解析项目根目录 %s", opts.Root).WithDetail(err.Error())
	}

	lock, err := LoadLock(filepath.Join(root, filepath.FromSlash(LockPath)))
	if err != nil {
		return nil, err
	}
	manifest, err := LoadForkManifest(root)
	if err != nil {
		return nil, err
	}
	if err := VerifyForkAgainstLock(lock, manifest); err != nil {
		return nil, err
	}
	patchSetSHA, err := manifest.PatchSetDigest()
	if err != nil {
		return nil, err
	}

	reportPath := filepath.Join(root, filepath.FromSlash(ReportPath))
	report, err := LoadReport(reportPath)
	if err != nil {
		return nil, err
	}
	hostTarget := report.Target
	if strings.TrimSpace(hostTarget) == "" {
		hostTarget = lock.Targets.Host
	}
	goos, goarch, ok := strings.Cut(hostTarget, "/")
	if !ok || goos == "" || goarch == "" || strings.ContainsAny(goarch, "/ ") {
		return nil, forkDiag("fork.bad-target", "锁定目标 %q 不是 GOOS/GOARCH 形式", hostTarget)
	}
	srcInst, ok := report.Source()
	if !ok {
		return nil, forkDiag("fork.no-source", "准备报告里没有上游 Go 源码记录；先运行 ./tools/toolchain/prep")
	}
	srcDir, err := ResolvePath(root, srcInst.Dir)
	if err != nil {
		return nil, err
	}
	srcVer, err := readGoVersion(filepath.Join(srcDir, "VERSION"))
	if err != nil {
		return nil, forkDiag("fork.upstream-invalid", "无法读取锁定源码树 VERSION").WithDetail(err.Error())
	}
	if srcVer != lock.Go.Version {
		return nil, forkDiag("fork.upstream-mismatch",
			"源码树 %s 的版本为 %q，与锁文件 %q 不符", srcDir, srcVer, lock.Go.Version)
	}

	// 优先取 seed-sdk（避免重复自举时误用上一次自举树作为种子），否则取当前 sdk。
	seedInst, hasSeed := report.SeedSDK()
	if !hasSeed {
		seedInst, ok = report.SDK()
		if !ok {
			return nil, forkDiag("fork.no-sdk", "准备报告里没有 SDK 记录；先运行 ./tools/toolchain/prep")
		}
	}
	seedDir, err := ResolvePath(root, seedInst.Dir)
	if err != nil {
		return nil, err
	}

	// 解析并校验 GOROOT_BOOTSTRAP（默认使用锁定隔离 SDK，不依赖未声明的宿主 Go）。
	bootGOROOT := seedDir
	if strings.TrimSpace(opts.BootstrapGOROOT) != "" {
		bootGOROOT, err = filepath.Abs(opts.BootstrapGOROOT)
		if err != nil {
			return nil, forkDiag("fork.bootstrap-invalid", "无法解析 --bootstrap-goroot %q", opts.BootstrapGOROOT).WithDetail(err.Error())
		}
	}
	minBootVer := lock.Bootstrap.MinimumGoVersion
	if strings.TrimSpace(minBootVer) == "" {
		minBootVer = "go1.24"
	}
	bootVer, err := validateBootstrapGOROOT(bootGOROOT, minBootVer)
	if err != nil {
		return nil, err
	}

	toolchainDir := filepath.Join(root, ".work", "toolchain")
	bootstrapName := fmt.Sprintf("%s-bootstrap-%s-%s", lock.Go.Version, goos, goarch)
	bootstrapDir := filepath.Join(toolchainDir, bootstrapName)
	if bootGOROOT == bootstrapDir {
		return nil, forkDiag("fork.bootstrap-invalid", "GOROOT_BOOTSTRAP 不能指向自举输出目录本身：%s", bootstrapDir)
	}

	workDir := filepath.Join(root, filepath.FromSlash(ForkWorkDir))
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, forkDiag("fork.work-unwritable", "无法创建构筑目录 %s", workDir).WithDetail(err.Error())
	}
	cacheRoot := filepath.Join(workDir, "bootstrap-cache")
	for _, sub := range []string{"gocache", "gopath", "gomodcache"} {
		if err := os.MkdirAll(filepath.Join(cacheRoot, sub), 0o755); err != nil {
			return nil, forkDiag("fork.work-unwritable", "无法创建自举缓存目录 %s", sub).WithDetail(err.Error())
		}
	}

	// 1. 在独立暂存目录物化完整的上游 Go 源码树（逐文件复制，保证锁定 srcDir 与 seedDir 只读不动）。
	stageDir, err := os.MkdirTemp(toolchainDir, ".bootstrap-stage-*")
	if err != nil {
		return nil, forkDiag("fork.stage-failed", "无法创建源码自举暂存目录").WithDetail(err.Error())
	}
	publishedStage := false
	defer func() {
		if !publishedStage {
			os.RemoveAll(stageDir)
		}
	}()
	if err := os.Chmod(stageDir, 0o755); err != nil {
		return nil, forkDiag("fork.stage-failed", "无法设置自举暂存目录权限").WithDetail(err.Error())
	}
	if err := copyRegularTree(srcDir, stageDir); err != nil {
		return nil, forkDiag("fork.stage-failed", "复制锁定上游源码树失败").WithDetail(err.Error())
	}

	// 2. 在物化树内按 -F 0 应用全部补丁，记录补丁前后目标文件摘要。
	upstreamHashes, patchedHashes, err := applyPatchesInPlace(root, stageDir, manifest)
	if err != nil {
		return nil, err
	}

	// 3. 置入全部 overlay 源码及同目录 *_test.go，并激活 manifest.BuildTags（供 make.bash 原生编译）。
	if err := installOverlaysForBootstrap(root, stageDir, manifest); err != nil {
		return nil, err
	}

	// 4. 在受控环境中运行 src/make.bash 完成全源码自举。
	runner := opts.Runner
	if runner == nil {
		runner = Exec{}
	}
	makeEnv, err := bootstrapMakeEnv(bootGOROOT, hostTarget, cacheRoot)
	if err != nil {
		return nil, err
	}
	stageSrc := filepath.Join(stageDir, "src")
	makeOut, err := runner.RunEnv(makeEnv, "/bin/bash", "-c", `cd "$1" && exec /bin/bash ./make.bash`, "_", stageSrc)
	if err != nil {
		return nil, forkDiag("fork.bootstrap-launch-failed", "无法启动 src/make.bash 执行全源码自举").WithDetail(err.Error())
	}
	if makeOut.ExitCode != 0 {
		detail := strings.TrimSpace(makeOut.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(makeOut.Stdout)
		}
		return nil, diagnostic.New(diagnostic.Internal, "fork.bootstrap-failed",
			"Go 全源码自举 src/make.bash 失败（退出状态 %d）", makeOut.ExitCode).
			WithStage(diagnostic.StageToolchain).
			WithDetail(detail)
	}

	// 5. 核对自举产出的 go / compile / link / asm，并校验自举 go version。
	toolSubdir := filepath.Join("pkg", "tool", goos+"_"+goarch)
	stageTools := map[string]string{
		"go":      filepath.Join(stageDir, "bin", "go"),
		"compile": filepath.Join(stageDir, toolSubdir, "compile"),
		"link":    filepath.Join(stageDir, toolSubdir, "link"),
		"asm":     filepath.Join(stageDir, toolSubdir, "asm"),
	}
	for name, p := range stageTools {
		if err := verifyExecutableFile(name, p); err != nil {
			return nil, forkDiag("fork.bootstrap-incomplete", "全源码自举后缺少可执行工具 %s（%s）", name, p).WithDetail(err.Error())
		}
	}

	stageEnv, err := controlledGoEnvWithCache(stageDir, hostTarget, cacheRoot)
	if err != nil {
		return nil, err
	}
	verOut, err := runner.RunEnv(stageEnv, stageTools["go"], "version")
	if err != nil || verOut.ExitCode != 0 {
		detail := ""
		if err != nil {
			detail = err.Error()
		} else {
			detail = strings.TrimSpace(verOut.Stderr + "\n" + verOut.Stdout)
		}
		return nil, forkDiag("fork.bootstrap-verify-failed", "自举产出的 go version 执行失败").WithDetail(detail)
	}
	if !strings.Contains(verOut.Stdout, lock.Go.Version) {
		return nil, forkDiag("fork.bootstrap-verify-failed",
			"自举产出的 go version 为 %q，未包含锁定版本 %s", strings.TrimSpace(verOut.Stdout), lock.Go.Version)
	}

	// 6. 复核锁定源码树与原隔离 SDK 在自举期间未被改动。
	for k, want := range upstreamHashes {
		target := strings.TrimPrefix(k, "upstream/")
		gotSrc, err := sha256File(filepath.Join(srcDir, filepath.FromSlash(target)))
		if err != nil || gotSrc != want {
			return nil, forkDiag("fork.upstream-mutated", "锁定源码树中的 %s 在自举期间发生变化", target)
		}
		gotSeed, err := sha256File(filepath.Join(seedDir, filepath.FromSlash(target)))
		if err != nil || gotSeed != want {
			return nil, forkDiag("fork.upstream-mutated", "原隔离 SDK 中的 %s 在自举期间发生变化", target)
		}
	}

	// 7. 原子发布自举树到 .work/toolchain/<version>-bootstrap-<goos>-<goarch>。
	if err := os.RemoveAll(bootstrapDir); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法清理旧的自举工具链目录 %s", bootstrapDir).WithDetail(err.Error())
	}
	if err := os.Rename(stageDir, bootstrapDir); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法发布自举工具链目录 %s", bootstrapDir).WithDetail(err.Error())
	}
	publishedStage = true

	bootTools := map[string]string{
		"go":      filepath.Join(bootstrapDir, "bin", "go"),
		"compile": filepath.Join(bootstrapDir, toolSubdir, "compile"),
		"link":    filepath.Join(bootstrapDir, toolSubdir, "link"),
		"asm":     filepath.Join(bootstrapDir, toolSubdir, "asm"),
	}

	// 8. 发布修改版编译器（直接取自自举树 compile）并用自举 go 构筑编译型 .work/bridge/toolexec。
	tmpCompile, err := os.CreateTemp(workDir, ".compile-bootstrap-*")
	if err != nil {
		return nil, forkDiag("fork.output-unwritable", "无法在 %s 创建临时编译器文件", workDir).WithDetail(err.Error())
	}
	tmpCompilePath := tmpCompile.Name()
	tmpCompile.Close()
	os.Remove(tmpCompilePath)
	defer os.Remove(tmpCompilePath)
	if err := copyRegularFile(bootTools["compile"], tmpCompilePath); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法复制自举编译器").WithDetail(err.Error())
	}

	bootEnv, err := controlledGoEnvWithCache(bootstrapDir, hostTarget, cacheRoot)
	if err != nil {
		return nil, err
	}
	tmpToolexec, err := os.CreateTemp(workDir, ".toolexec-bootstrap-*")
	if err != nil {
		return nil, forkDiag("fork.output-unwritable", "无法在 %s 创建临时工具包装文件", workDir).WithDetail(err.Error())
	}
	tmpToolexecPath := tmpToolexec.Name()
	tmpToolexec.Close()
	os.Remove(tmpToolexecPath)
	defer os.Remove(tmpToolexecPath)

	toolexecOut, err := runner.RunEnv(bootEnv, bootTools["go"], "-C", root, "build", "-trimpath", "-o", tmpToolexecPath, "./cmd/tynel-toolexec")
	if err != nil {
		return nil, forkDiag("fork.toolexec-launch-failed", "无法使用自举 go 构筑工具包装器").WithDetail(err.Error())
	}
	if toolexecOut.ExitCode != 0 {
		detail := strings.TrimSpace(toolexecOut.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(toolexecOut.Stdout)
		}
		return nil, diagnostic.New(diagnostic.Internal, "fork.toolexec-build-failed",
			"使用自举 go 构筑工具包装器失败（退出状态 %d）", toolexecOut.ExitCode).
			WithStage(diagnostic.StageToolchain).
			WithDetail(detail)
	}

	compilerSHA, err := sha256File(tmpCompilePath)
	if err != nil {
		return nil, forkDiag("fork.output-unreadable", "无法读取自举编译器摘要").WithDetail(err.Error())
	}
	toolexecSHA, err := sha256File(tmpToolexecPath)
	if err != nil {
		return nil, forkDiag("fork.output-unreadable", "无法读取自举工具包装摘要").WithDetail(err.Error())
	}

	compilerPath := filepath.Join(root, filepath.FromSlash(HostBinaryRelPath(ForkCompilerPath)))
	if err := os.Rename(tmpCompilePath, compilerPath); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法发布编译器 %s", compilerPath).WithDetail(err.Error())
	}
	toolexecPath := filepath.Join(root, filepath.FromSlash(HostBinaryRelPath(ForkToolexecPath)))
	if err := os.Rename(tmpToolexecPath, toolexecPath); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法发布工具包装器 %s", toolexecPath).WithDetail(err.Error())
	}

	// 9. 写出 schema v2 戳记（buildMode: source-bootstrap，含 upstream/ 与 patched/ 双源摘要）。
	sources := make(map[string]string, 1+len(manifest.Patches)+len(manifest.Overlays)+len(upstreamHashes)+len(patchedHashes))
	manifestSHA, err := sha256File(filepath.Join(root, filepath.FromSlash(ForkManifestPath)))
	if err != nil {
		return nil, forkDiag("fork.manifest-unreadable", "无法读取补丁清单摘要").WithDetail(err.Error())
	}
	sources[ForkManifestPath] = manifestSHA
	for _, p := range manifest.Patches {
		sources[p.File] = p.SHA256
	}
	for _, ov := range manifest.Overlays {
		sum, err := sha256File(filepath.Join(root, filepath.FromSlash(ov.Source)))
		if err != nil {
			return nil, forkDiag("fork.overlay-unreadable", "无法读取 overlay 源文件 %s", ov.Source).WithDetail(err.Error())
		}
		sources[ov.Source] = sum
	}
	for k, v := range upstreamHashes {
		sources[k] = v
	}
	for k, v := range patchedHashes {
		sources[k] = v
	}

	stampPath := filepath.Join(root, filepath.FromSlash(ForkStampPath))
	st := ForkStamp{
		SchemaVersion:    ForkStampSchemaVersion,
		BuildMode:        ForkBuildModeBootstrap,
		ToolchainVersion: manifest.ToolchainVersion,
		UpstreamVersion:  manifest.UpstreamGo.Version,
		UpstreamCommit:   manifest.UpstreamGo.SourceCommit,
		CompilerSHA256:   compilerSHA,
		ToolexecSHA256:   toolexecSHA,
		PatchSetSHA256:   patchSetSHA,
		BuiltAt:          time.Now().Format(time.RFC3339),
		Sources:          sources,
	}
	if err := writeJSONFile(stampPath, st); err != nil {
		return nil, forkDiag("fork.stamp-write-failed", "无法写入自举戳记 %s", stampPath).WithDetail(err.Error())
	}

	// 10. 更新 .work/toolchain/toolchain.json：激活自举工具链为 sdk，原锁定 SDK 保留为 seed-sdk。
	preservedSeed := seedInst
	preservedSeed.Kind = "seed-sdk"
	nextInstalls := []Install{
		{
			Kind:  "sdk",
			Name:  bootstrapName,
			Dir:   bootstrapDir,
			Tools: bootTools,
		},
		preservedSeed,
	}
	for _, inst := range report.Installs {
		if inst.Kind == "sdk" || inst.Kind == "seed-sdk" {
			continue
		}
		nextInstalls = append(nextInstalls, inst)
	}
	report.Installs = nextInstalls
	if err := writeJSONFile(reportPath, report); err != nil {
		return nil, forkDiag("fork.report-write-failed", "无法更新准备报告 %s 至 source-bootstrap 模式", reportPath).WithDetail(err.Error())
	}

	return &ForkBootstrapResult{
		BootstrapDir:       bootstrapDir,
		GoBin:              bootTools["go"],
		CompilerPath:       compilerPath,
		ToolexecPath:       toolexecPath,
		StampPath:          stampPath,
		BuildMode:          ForkBuildModeBootstrap,
		ToolchainVersion:   manifest.ToolchainVersion,
		UpstreamVersion:    manifest.UpstreamGo.Version,
		BootstrapGoVersion: bootVer,
		CompilerSHA256:     compilerSHA,
		ToolexecSHA256:     toolexecSHA,
		PatchSetSHA256:     patchSetSHA,
		DurationMillis:     time.Since(started).Milliseconds(),
	}, nil
}

func resolveInstallGoBin(root string, inst Install, sdkDir string) (string, error) {
	candidate := filepath.Join(sdkDir, "bin", "go")
	if recorded, ok := inst.Tools["go"]; ok && strings.TrimSpace(recorded) != "" {
		candidate = recorded
	}
	resolved, err := ResolvePath(root, candidate)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", Missing("go", err)
	}
	if info.IsDir() {
		return "", diagnostic.New(diagnostic.Environment, "tool.missing", "隔离 go 路径 %s 是目录", resolved).
			WithStage(diagnostic.StageToolchain)
	}
	return resolved, nil
}

func validateBootstrapGOROOT(goroot, minVersion string) (string, error) {
	goBin := filepath.Join(goroot, "bin", "go")
	if err := verifyExecutableFile("bootstrap-go", goBin); err != nil {
		return "", forkDiag("fork.bootstrap-invalid", "引导工具链 %s 缺少可执行 bin/go", goroot).WithDetail(err.Error())
	}
	ver, err := readGoVersion(filepath.Join(goroot, "VERSION"))
	if err != nil {
		return "", forkDiag("fork.bootstrap-invalid", "引导工具链 %s 缺少有效 VERSION 文件", goroot).WithDetail(err.Error())
	}
	cmp, err := compareGoVersions(ver, minVersion)
	if err != nil {
		return "", forkDiag("fork.bootstrap-invalid", "引导工具链版本 %q 无法与最低要求 %q 比较", ver, minVersion).WithDetail(err.Error())
	}
	if cmp < 0 {
		return "", forkDiag("fork.bootstrap-invalid", "引导工具链版本 %s 低于锁文件最低要求 %s", ver, minVersion)
	}
	return ver, nil
}

func compareGoVersions(a, b string) (int, error) {
	pa, err := parseGoVersionTuple(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseGoVersionTuple(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1, nil
		}
		if pa[i] > pb[i] {
			return 1, nil
		}
	}
	return 0, nil
}

func parseGoVersionTuple(v string) ([3]int, error) {
	var out [3]int
	if !goVersionPattern.MatchString(v) {
		return out, fmt.Errorf("非法 Go 版本号 %q", v)
	}
	parts := strings.Split(strings.TrimPrefix(v, "go"), ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return out, err
		}
		out[i] = n
	}
	return out, nil
}

func bootstrapMakeEnv(bootGOROOT, target, cacheRoot string) ([]string, error) {
	goos, goarch, ok := strings.Cut(target, "/")
	if !ok || goos == "" || goarch == "" || strings.ContainsAny(goarch, "/ ") {
		return nil, forkDiag("fork.bad-target", "锁定目标 %q 不是 GOOS/GOARCH 形式", target)
	}
	env := make([]string, 0, len(os.Environ())+12)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "GO") || strings.HasPrefix(key, "CGO") || key == "GCFLAGS" || key == "CC" || key == "CXX" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GOROOT_BOOTSTRAP="+bootGOROOT,
		"GOOS="+goos,
		"GOARCH="+goarch,
		"GOHOSTOS="+goos,
		"GOHOSTARCH="+goarch,
		"CGO_ENABLED=0",
		"GOFLAGS=",
		"GOTOOLCHAIN=local",
		"GOCACHE="+filepath.Join(cacheRoot, "gocache"),
		"GOPATH="+filepath.Join(cacheRoot, "gopath"),
		"GOMODCACHE="+filepath.Join(cacheRoot, "gomodcache"),
	), nil
}

func controlledGoEnvWithCache(goroot, target, cacheRoot string) ([]string, error) {
	base, err := controlledGoEnv(goroot, target)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(base)+3)
	for _, kv := range base {
		key, _, _ := strings.Cut(kv, "=")
		if key == "GOCACHE" || key == "GOPATH" || key == "GOMODCACHE" {
			continue
		}
		out = append(out, kv)
	}
	return append(out,
		"GOCACHE="+filepath.Join(cacheRoot, "gocache"),
		"GOPATH="+filepath.Join(cacheRoot, "gopath"),
		"GOMODCACHE="+filepath.Join(cacheRoot, "gomodcache"),
	), nil
}

func applyPatchesInPlace(root, stageDir string, m *ForkManifest) (upstreamHashes, patchedHashes map[string]string, err error) {
	patchBin, err := exec.LookPath("patch")
	if err != nil {
		return nil, nil, forkDiag("fork.patch-tool-missing", "找不到系统 patch 工具").WithDetail(err.Error())
	}

	targetSet := make(map[string]bool)
	for _, p := range m.Patches {
		for _, target := range p.TargetFiles {
			targetSet[target] = true
		}
	}
	targets := make([]string, 0, len(targetSet))
	for target := range targetSet {
		targets = append(targets, target)
	}
	sort.Strings(targets)

	upstreamHashes = make(map[string]string, len(targets))
	for _, target := range targets {
		p := filepath.Join(stageDir, filepath.FromSlash(target))
		sum, err := sha256File(p)
		if err != nil {
			return nil, nil, forkDiag("fork.upstream-missing", "锁定上游源码树缺少补丁目标文件 %s", target).WithDetail(err.Error())
		}
		upstreamHashes["upstream/"+target] = sum
	}

	rejDir, err := os.MkdirTemp("", "tynel-bootstrap-rej-")
	if err != nil {
		return nil, nil, forkDiag("fork.stage-failed", "无法创建补丁拒绝日志目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(rejDir)

	for _, p := range m.Patches {
		baseDir := stageDir
		if p.BaseDir != "." {
			baseDir = filepath.Join(stageDir, filepath.FromSlash(p.BaseDir))
		}
		absPatch := filepath.Join(root, filepath.FromSlash(p.File))
		rejPath := filepath.Join(rejDir, p.ID+".rej")
		cmd := exec.Command(
			patchBin,
			"-s", "-f", "-N",
			"-F", "0",
			"-V", "none",
			"-r", rejPath,
			"-p"+strconv.Itoa(p.Strip),
			"-d", baseDir,
			"-i", absPatch,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			detail := strings.TrimSpace(string(out))
			if rej, rerr := os.ReadFile(rejPath); rerr == nil && len(rej) > 0 {
				if detail != "" {
					detail += "\n"
				}
				detail += strings.TrimSpace(string(rej))
			}
			if detail == "" {
				detail = err.Error()
			}
			return nil, nil, forkDiag("fork.patch-apply-failed",
				"补丁 %s（%s）无法应用到自举源码树", p.ID, p.File).WithDetail(detail)
		}
	}

	patchedHashes = make(map[string]string, len(targets))
	for _, target := range targets {
		p := filepath.Join(stageDir, filepath.FromSlash(target))
		sum, err := sha256File(p)
		if err != nil {
			return nil, nil, forkDiag("fork.stage-failed", "无法读取补丁后的目标文件 %s", target).WithDetail(err.Error())
		}
		patchedHashes["patched/"+target] = sum
	}
	return upstreamHashes, patchedHashes, nil
}

// installOverlaysForBootstrap 将 manifest.Overlays 与同目录 *_test.go 复制到自举源码树，
// 并剥离仅用于隔离外层 Go 模块的 //go:build <tag> 守卫，使 cmd/dist 在 make.bash 中原生编译。
func installOverlaysForBootstrap(root, stageDir string, m *ForkManifest) error {
	tagSet := make(map[string]bool, len(m.BuildTags))
	for _, tag := range m.BuildTags {
		tagSet[tag] = true
	}
	writeTransformed := func(srcAbs, dstAbs string) error {
		data, err := os.ReadFile(srcAbs)
		if err != nil {
			return err
		}
		transformed := enableBootstrapBuildTags(string(data), tagSet)
		if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dstAbs, []byte(transformed), 0o644)
	}

	scannedDirs := make(map[string]bool)
	for _, ov := range m.Overlays {
		srcAbs := filepath.Join(root, filepath.FromSlash(ov.Source))
		dstAbs := filepath.Join(stageDir, filepath.FromSlash(ov.Target))
		if err := writeTransformed(srcAbs, dstAbs); err != nil {
			return forkDiag("fork.overlay-unreadable", "无法写入自举 overlay 文件 %s", ov.Source).WithDetail(err.Error())
		}
		srcDirRel := path.Dir(ov.Source)
		targetDirRel := path.Dir(ov.Target)
		key := srcDirRel + "->" + targetDirRel
		if scannedDirs[key] {
			continue
		}
		scannedDirs[key] = true
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(srcDirRel)))
		if err != nil {
			return forkDiag("fork.overlay-unreadable", "无法读取 overlay 目录 %s", srcDirRel).WithDetail(err.Error())
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			srcTest := filepath.Join(root, filepath.FromSlash(srcDirRel), entry.Name())
			dstTest := filepath.Join(stageDir, filepath.FromSlash(targetDirRel), entry.Name())
			if err := writeTransformed(srcTest, dstTest); err != nil {
				return forkDiag("fork.overlay-unreadable", "无法写入自举测试文件 %s", entry.Name()).WithDetail(err.Error())
			}
		}
	}
	return nil
}

func enableBootstrapBuildTags(content string, tagSet map[string]bool) string {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return content
	}
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "//go:build ") {
		tag := strings.TrimSpace(strings.TrimPrefix(first, "//go:build "))
		if tagSet[tag] {
			lines[0] = "// tynel source-bootstrap: tag " + tag + " enabled"
		}
	}
	return strings.Join(lines, "\n")
}

func copyRegularTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("上游源码树包含非预期符号链接：%s", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("上游源码树包含非常规文件：%s", rel)
		}
		return copyRegularFile(p, target)
	})
}

func copyRegularFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, info.Mode().Perm())
}
