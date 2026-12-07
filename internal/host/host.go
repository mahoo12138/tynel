// Package host 管理 TypeScript 前端宿主进程。
//
// 主命令行不能导入 tsgo：前端在另一个模块里，仓库根模块不依赖它。所以前端以
// 子进程方式使用，本包负责三件事：确认宿主二进制与当前源码一致、必要时用隔离
// 工具链重建它、把一次检查的结果取回来。
//
// 宿主二进制带一份戳记，记录它自己与全部源码文件的哈希。源码变了而二进制没
// 重建时，命令行会先重建再运行——用旧宿主检查新代码，结论不可信。
package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/format"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/internal/release"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// 仓库内的固定位置。
const (
	ConsumerDir = "bridge/tsgo/consumer"
	AdapterDir  = "bridge/tsgo/_adapter"
	TreeDir     = ".work/frontend/typescript-go"
	BinaryPath  = ".work/frontend/bin/consumer"
	StampPath   = ".work/frontend/bin/consumer.stamp.json"
	LockPath    = ".work/frontend/bin/consumer.build.lock"
)

// Host 是一个已经就绪的前端宿主。
type Host struct {
	Path string
}

type stamp struct {
	SchemaVersion int               `json:"schemaVersion"`
	BinarySHA256  string            `json:"binarySha256"`
	BuiltAt       string            `json:"builtAt"`
	Sources       map[string]string `json:"sources"`
}

// Ensure 返回可用的前端宿主。二进制缺失、过期或与源码不一致时先重建。
//
// progress 接收进度行（通常是命令行的 stderr）；结果本身永远不写进去。
func Ensure(root string, runner toolchain.Runner, progress io.Writer) (*Host, error) {
	sealed, err := release.IsSealed(root)
	if err != nil {
		return nil, err
	}
	if sealed {
		// 发行包只带预构建宿主，不带前端源码、适配包副本或模块缓存。
		// 完整性由 release.json 负责，这里只确认宿主与戳记自洽。
		return sealedHost(root)
	}

	tree := filepath.Join(root, filepath.FromSlash(TreeDir))
	if info, err := os.Stat(tree); err != nil || !info.IsDir() {
		return nil, diagnostic.New(diagnostic.Environment, "host.no-tree",
			"找不到前端源码 %s；先运行 ./tools/toolchain/prep --frontend-only", TreeDir)
	}
	if err := verifyAdapter(tree, filepath.Join(root, filepath.FromSlash(AdapterDir))); err != nil {
		return nil, err
	}

	sources, err := hashSources(root)
	if err != nil {
		return nil, err
	}
	binary := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(BinaryPath)))
	stampPath := filepath.Join(root, filepath.FromSlash(StampPath))
	if ok, err := stampMatches(binary, stampPath, sources); err == nil && ok {
		return &Host{Path: binary}, nil
	}

	unlock, err := acquireBuildLock(filepath.Join(root, filepath.FromSlash(LockPath)))
	if err != nil {
		return nil, err
	}
	defer unlock()

	// 拿锁后二次核对戳记：并发构建方可能已经完成重建与原子替换。
	sources, err = hashSources(root)
	if err != nil {
		return nil, err
	}
	if ok, err := stampMatches(binary, stampPath, sources); err == nil && ok {
		return &Host{Path: binary}, nil
	}

	if progress != nil {
		fmt.Fprintf(progress, "前端宿主需要重建（源码有变化或尚未构建）\n")
	}
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.build-failed", "无法创建前端宿主目录 %s", filepath.Dir(binary)).WithDetail(err.Error())
	}
	tmpBinary := filepath.Join(filepath.Dir(binary), toolchain.HostBinaryRelPath(fmt.Sprintf(".consumer.tmp-%d-%d", os.Getpid(), time.Now().UnixNano())))
	defer func() { _ = os.Remove(tmpBinary) }()

	if err := build(root, tmpBinary, runner); err != nil {
		return nil, err
	}
	info, err := os.Stat(tmpBinary)
	if err != nil || info.IsDir() {
		return nil, diagnostic.New(diagnostic.Internal, "host.no-binary", "构建报告成功但没有产出 %s", BinaryPath)
	}
	sum, err := hashFile(tmpBinary)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.binary-unreadable", "无法读取前端宿主").WithDetail(err.Error())
	}
	if err := os.Rename(tmpBinary, binary); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.replace-failed", "无法原子替换前端宿主 %s", BinaryPath).WithDetail(err.Error())
	}
	if err := writeStamp(stampPath, &stamp{
		SchemaVersion: 1,
		BinarySHA256:  sum,
		BuiltAt:       time.Now().Format(time.RFC3339),
		Sources:       sources,
	}); err != nil {
		return nil, err
	}
	return &Host{Path: binary}, nil
}

// Import 是前端发现的一条导入声明。Resolved 是 tsgo 给出的绝对文件名，
// 依赖文件没有进入程序时为空。
type Import struct {
	Specifier string `json:"specifier"`
	Start     int    `json:"start"`
	Length    int    `json:"length"`
	TypeOnly  bool   `json:"typeOnly"`
	Resolved  string `json:"resolved,omitempty"`
}

// Imports 让宿主用 tsgo 的语法树列出一个文件的导入声明。
func (h *Host) Imports(file string, runner toolchain.Runner) ([]Import, error) {
	return h.ImportsWithPaths(file, nil, runner)
}

// ImportsWithPaths 让宿主带着可选的包说明符映射列出一个文件的导入声明。
func (h *Host) ImportsWithPaths(file string, paths map[string]string, runner toolchain.Runner) ([]Import, error) {
	pathFile, cleanup, err := writeTempPaths(paths)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	args := []string{"-imports"}
	if pathFile != "" {
		args = append(args, "-paths", pathFile)
	}
	args = append(args, file)
	out, err := runner.Run(h.Path, args...)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.start-failed", "无法启动前端宿主 %s", h.Path).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		d := diagnostic.New(childCategory(out.ExitCode), "host.imports-failed", "前端宿主读取导入失败（退出状态 %d）", out.ExitCode)
		if detail := strings.TrimSpace(out.Stderr); detail != "" {
			d = d.WithDetail(detail)
		}
		return nil, d
	}
	var imports []Import
	if err := json.Unmarshal([]byte(out.Stdout), &imports); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.bad-imports", "前端宿主返回的导入列表无法解析").WithDetail(err.Error())
	}
	return imports, nil
}

// Facts 让宿主输出一个文件的事实，依赖一起放进程序用于跨模块解析。
func (h *Host) Facts(file string, deps []string, runner toolchain.Runner) (*frontend.Facts, error) {
	return h.FactsWithPaths(file, deps, nil, runner)
}

// FactsWithPaths 让宿主带着可选的包说明符映射输出一个文件的事实。
func (h *Host) FactsWithPaths(file string, deps []string, paths map[string]string, runner toolchain.Runner) (*frontend.Facts, error) {
	pathFile, cleanup, err := writeTempPaths(paths)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	args := []string{"-facts"}
	if pathFile != "" {
		args = append(args, "-paths", pathFile)
	}
	args = append(args, file)
	args = append(args, deps...)
	out, err := runner.Run(h.Path, args...)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.start-failed", "无法启动前端宿主 %s", h.Path).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		d := diagnostic.New(childCategory(out.ExitCode), "host.facts-failed", "前端宿主读取事实失败（退出状态 %d）", out.ExitCode)
		if detail := strings.TrimSpace(out.Stderr); detail != "" {
			d = d.WithDetail(detail)
		}
		return nil, d
	}
	facts, err := frontend.Decode([]byte(out.Stdout))
	if err != nil {
		return nil, err
	}
	return facts, nil
}

// Analyze 让宿主检查一个文件，返回协议结果。want 决定附带事实还是 NIR。
func (h *Host) Analyze(file, want string, runner toolchain.Runner) (*pipeline.Result, error) {
	return h.AnalyzeFilesWithPaths(file, nil, want, nil, runner)
}

// AnalyzeFiles 让宿主把入口和依赖一起放进程序。依赖只用于类型解析；
// 诊断、事实和降低仍以入口为准。
func (h *Host) AnalyzeFiles(file string, deps []string, want string, runner toolchain.Runner) (*pipeline.Result, error) {
	return h.AnalyzeFilesWithPaths(file, deps, want, nil, runner)
}

// AnalyzeFilesWithPaths 让宿主带着可选的包说明符映射检查入口与依赖。
func (h *Host) AnalyzeFilesWithPaths(file string, deps []string, want string, paths map[string]string, runner toolchain.Runner) (*pipeline.Result, error) {
	pathFile, cleanup, err := writeTempPaths(paths)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	args := []string{"-pipeline", "-want=" + want}
	if pathFile != "" {
		args = append(args, "-paths", pathFile)
	}
	args = append(args, file)
	args = append(args, deps...)
	out, err := runner.Run(h.Path, args...)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.start-failed", "无法启动前端宿主 %s", h.Path).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		d := diagnostic.New(childCategory(out.ExitCode), "host.failed", "前端宿主执行失败（退出状态 %d）", out.ExitCode)
		if detail := strings.TrimSpace(out.Stderr); detail != "" {
			d = d.WithDetail(detail)
		}
		return nil, d
	}
	result, err := pipeline.Decode([]byte(out.Stdout))
	if err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.bad-result", "前端宿主返回的结果无法解析").WithDetail(err.Error())
	}
	return result, nil
}

// FormatBatch 让前端宿主一次批量格式化多份源码。
func (h *Host) FormatBatch(inputs []format.Input, runner toolchain.Runner) ([]format.Output, error) {
	if len(inputs) == 0 {
		return []format.Output{}, nil
	}
	data, err := json.Marshal(inputs)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.encode-format", "无法序列化格式化请求").WithDetail(err.Error())
	}
	reqFile, err := os.CreateTemp("", "tynel-format-*.json")
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.temp-format", "无法创建临时格式化请求文件").WithDetail(err.Error())
	}
	reqName := reqFile.Name()
	defer os.Remove(reqName)
	if _, err := reqFile.Write(data); err != nil {
		_ = reqFile.Close()
		return nil, diagnostic.New(diagnostic.Environment, "host.temp-format", "无法写入临时格式化请求文件").WithDetail(err.Error())
	}
	if err := reqFile.Close(); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.temp-format", "无法关闭临时格式化请求文件").WithDetail(err.Error())
	}

	out, err := runner.Run(h.Path, "-format", reqName)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.start-failed", "无法启动前端宿主 %s", h.Path).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		d := diagnostic.New(childCategory(out.ExitCode), "host.format-failed", "前端宿主格式化失败（退出状态 %d）", out.ExitCode)
		if detail := strings.TrimSpace(out.Stderr); detail != "" {
			d = d.WithDetail(detail)
		}
		return nil, d
	}
	var outputs []format.Output
	if err := json.Unmarshal([]byte(out.Stdout), &outputs); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "host.bad-format-result", "前端宿主返回的格式化结果无法解析").WithDetail(err.Error())
	}
	return outputs, nil
}

func writeTempPaths(paths map[string]string) (string, func(), error) {
	if len(paths) == 0 {
		return "", func() {}, nil
	}
	data, err := json.Marshal(paths)
	if err != nil {
		return "", func() {}, diagnostic.New(diagnostic.Internal, "host.encode-paths", "无法序列化包路径映射").WithDetail(err.Error())
	}
	f, err := os.CreateTemp("", "tynel-paths-*.json")
	if err != nil {
		return "", func() {}, diagnostic.New(diagnostic.Environment, "host.temp-paths", "无法创建临时包路径映射文件").WithDetail(err.Error())
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(name)
		return "", func() {}, diagnostic.New(diagnostic.Environment, "host.temp-paths", "无法写入临时包路径映射文件").WithDetail(err.Error())
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", func() {}, diagnostic.New(diagnostic.Environment, "host.temp-paths", "无法关闭临时包路径映射文件").WithDetail(err.Error())
	}
	return name, func() { _ = os.Remove(name) }, nil
}

// childCategory 保留子进程的退出类别。宿主在管道模式下成功产出结果时退出 0；
// 非零退出是真正的启动、环境或内部失败，不能一律改写成环境缺失。
func childCategory(code int) diagnostic.Category {
	switch code {
	case diagnostic.ExitSource:
		return diagnostic.Source
	case diagnostic.ExitUsage:
		return diagnostic.Usage
	case diagnostic.ExitCapability:
		return diagnostic.Capability
	case diagnostic.ExitEnvironment:
		return diagnostic.Environment
	default:
		return diagnostic.Internal
	}
}

// build 用隔离工具链编译宿主。模块缓存留在 .work 内，编译缓存用默认位置。
func build(root, binary string, runner toolchain.Runner) error {
	report, err := toolchain.LoadReport(filepath.Join(root, filepath.FromSlash(toolchain.ReportPath)))
	if err != nil {
		return err
	}
	sdk, ok := report.SDK()
	if !ok {
		return diagnostic.New(diagnostic.Environment, "host.no-sdk", "准备报告里没有 SDK 记录；重新运行 ./tools/toolchain/prep")
	}
	sdkDir, err := toolchain.ResolvePath(root, sdk.Dir)
	if err != nil {
		return err
	}
	goTool := filepath.Join(sdkDir, "bin", toolchain.HostBinaryRelPath("go"))
	proxy := os.Getenv("TYNEL_GOPROXY")
	if proxy == "" {
		proxy = "https://goproxy.cn"
	}
	env := append(os.Environ(),
		"GOMODCACHE="+filepath.Join(root, filepath.FromSlash(".work/frontend/gomodcache")),
		"GOPROXY="+proxy,
		"GOSUMDB=off",
	)
	args := []string{"-C", filepath.Join(root, filepath.FromSlash(ConsumerDir)), "build", "-o", binary, "."}
	out, err := runner.RunEnv(env, goTool, args...)
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "host.build-failed", "无法启动 %s", goTool).WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		d := diagnostic.New(diagnostic.Environment, "host.build-failed", "前端宿主构建失败（退出状态 %d）", out.ExitCode)
		if detail := strings.TrimSpace(out.Stderr); detail != "" {
			d = d.WithDetail(detail)
		}
		return d
	}
	return nil
}

// hashSources 汇总宿主编译真正用到的源码：消费者模块的 .go 与 go.mod/go.sum、
// 适配包源码、宿主通过 replace 链接的 compiler 包，以及 replace 指向的整棵
// 前端源码树。
//
// compiler 目录必须一起算：宿主不是只编译 consumer 和适配包，它还链接
// capability、lower、nir 等包。少算这些文件，改了它们之后宿主不会重建，命令行
// 就会继续用旧的能力规则。
//
// 前端源码树同理，而且更隐蔽：consumer/go.mod 用 replace 把上游模块指向
// .work/frontend/typescript-go，宿主实际编译的是那棵目录里的代码。只算仓库
// 内三个目录时，改了上游实现既不触发重建，也不会写进戳记。
func hashSources(root string) (map[string]string, error) {
	out := make(map[string]string)
	sets := []sourceSet{
		{dir: ConsumerDir, include: goSourceFile},
		{dir: AdapterDir, include: goSourceFile},
		{dir: "compiler", include: compilerSourceFile},
		{dir: TreeDir, include: frontendSourceFile},
	}
	for _, set := range sets {
		if err := hashSourceSet(root, set, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sourceSet 是一组要纳入宿主身份的目录与文件过滤规则。include 收到相对该
// 目录的斜杠路径与文件名。
type sourceSet struct {
	dir     string
	include func(rel, name string) bool
}

func hashSourceSet(root string, set sourceSet, out map[string]string) error {
	full := filepath.Join(root, filepath.FromSlash(set.dir))
	err := filepath.Walk(full, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(full, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !set.include(rel, info.Name()) {
			return nil
		}
		repoRel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		sum, err := hashFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(repoRel)] = sum
		return nil
	})
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "host.no-source", "无法读取 %s", set.dir).WithDetail(err.Error())
	}
	return nil
}

// goSourceFile 是仓库内参与宿主编译的 Go 源码与模块文件。测试文件不参与
// 宿主编译，改它们不该触发重建。
func goSourceFile(_, name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum"
}

// compilerSourceFile 除了 .go 之外还纳入标准库内置的 .d.ts 声明，避免改了
// 公共声明却不触发前端宿主重建。
func compilerSourceFile(rel, name string) bool {
	if ignoredPath(rel) || strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".d.ts")
}

// frontendSourceFile 是上游模块参与宿主编译的文件：非测试 Go 源码、通过
// go:embed 编进二进制的声明库（.d.ts）和模块文件。go 工具不发现 testdata
// 以及以 _ 或 . 开头的目录，这些目录里的源码与声明库不会进入产物；整棵树有
// 五万多个文件，逐字节哈希会让每次命令多花数秒，因此身份只覆盖编译输入。
func frontendSourceFile(rel, name string) bool {
	if ignoredPath(rel) || strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".d.ts") ||
		name == "go.mod" || name == "go.sum"
}

// ignoredPath 报告路径是否落在 go 工具忽略的位置：任何一层叫 testdata，或以
// _ / . 开头，都不会被包发现或嵌入。
func ignoredPath(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == "testdata" || strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// verifyAdapter 确认源码树里的适配包副本与仓库源一致。副本被改过时不能继续：
// 宿主会编译那份副本，结论就不再对应仓库里的代码。
func verifyAdapter(tree, adapter string) error {
	entries, err := os.ReadDir(adapter)
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "host.no-adapter", "无法读取适配包源码 %s", AdapterDir).WithDetail(err.Error())
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		count++
		want, err := os.ReadFile(filepath.Join(adapter, e.Name()))
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "host.no-adapter", "无法读取 %s/%s", AdapterDir, e.Name()).WithDetail(err.Error())
		}
		got, err := os.ReadFile(filepath.Join(tree, "tyneladapter", e.Name()))
		if err != nil {
			return adapterStale(e.Name())
		}
		if string(want) != string(got) {
			return adapterStale(e.Name())
		}
	}
	if count == 0 {
		return diagnostic.New(diagnostic.Environment, "host.no-adapter", "适配包源码目录 %s 里没有 .go 文件", AdapterDir)
	}
	return nil
}

func adapterStale(name string) error {
	return diagnostic.New(diagnostic.Environment, "host.stale-adapter",
		"源码树里的适配包副本与 %s 不一致（%s）；运行 ./tools/toolchain/prep --frontend-only 重新同步", AdapterDir, name)
}

// sealedHost 只验证发行包里的宿主二进制与戳记。发行清单已覆盖文件和
// 权限；这里再确认戳记确实指向这份二进制，避免两者被单独替换。
func sealedHost(root string) (*Host, error) {
	if err := release.VerifyOnce(root); err != nil {
		return nil, err
	}
	binary := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(BinaryPath)))
	info, err := os.Stat(binary)
	if err != nil || info.IsDir() {
		return nil, diagnostic.New(diagnostic.Environment, "release.host-missing",
			"发行包缺少前端宿主 %s", BinaryPath).WithDetail(errorText(err))
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(StampPath)))
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "release.host-stamp",
			"发行包缺少前端宿主戳记 %s", StampPath).WithDetail(err.Error())
	}
	var st stamp
	if err := json.Unmarshal(data, &st); err != nil || st.SchemaVersion != 1 || st.BinarySHA256 == "" || len(st.Sources) == 0 {
		return nil, diagnostic.New(diagnostic.Environment, "release.host-stamp",
			"发行包的前端宿主戳记 %s 不完整", StampPath)
	}
	sum, err := hashFile(binary)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "release.host-stamp",
			"无法读取发行包的前端宿主").WithDetail(err.Error())
	}
	if sum != st.BinarySHA256 {
		return nil, diagnostic.New(diagnostic.Environment, "release.host-stamp",
			"发行包的前端宿主与戳记不符；重新打包或恢复原文件")
	}
	return &Host{Path: binary}, nil
}

func errorText(err error) string {
	if err == nil {
		return "文件不存在"
	}
	return err.Error()
}

func stampMatches(binary, stampPath string, sources map[string]string) (bool, error) {
	info, err := os.Stat(binary)
	if err != nil || info.IsDir() {
		return false, err
	}
	data, err := os.ReadFile(stampPath)
	if err != nil {
		return false, err
	}
	var st stamp
	if err := json.Unmarshal(data, &st); err != nil {
		return false, err
	}
	if st.SchemaVersion != 1 || len(st.Sources) != len(sources) {
		return false, nil
	}
	for k, v := range sources {
		if st.Sources[k] != v {
			return false, nil
		}
	}
	sum, err := hashFile(binary)
	if err != nil {
		return false, err
	}
	return st.BinarySHA256 == sum, nil
}

func writeStamp(path string, st *stamp) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return diagnostic.New(diagnostic.Internal, "host.stamp-failed", "无法序列化宿主戳记").WithDetail(err.Error())
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法创建目录 %s", dir).WithDetail(err.Error())
	}
	tmpFile, err := os.CreateTemp(dir, ".consumer.stamp.tmp-*")
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法创建临时宿主戳记").WithDetail(err.Error())
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法写入临时宿主戳记").WithDetail(err.Error())
	}
	if err := tmpFile.Close(); err != nil {
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法关闭临时宿主戳记").WithDetail(err.Error())
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法设置宿主戳记权限").WithDetail(err.Error())
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return diagnostic.New(diagnostic.Environment, "host.stamp-failed", "无法原子替换宿主戳记").WithDetail(err.Error())
	}
	return nil
}

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// SortedSourceKeys 只给测试与诊断用：把源码键按字典序排好，方便比较。
func SortedSourceKeys(sources map[string]string) []string {
	keys := make([]string, 0, len(sources))
	for k := range sources {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
