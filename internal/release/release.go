// Package release 定义 Tynel 发行目录的清单与完整性检查。
//
// 发行目录不是仓库副本：它只带运行编译器所需的 CLI、前端宿主、修改版
// 编译器、编译型工具包装、固定支持与分层运行时、Go SDK、锁文件、补丁清单、
// 示例和许可证。清单记录工具链与标准库身份以及每个文件的内容哈希与权限；
// 移动目录后，路径仍相对发行根解释。
package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// ManifestName 是发行根下的清单文件名。
const ManifestName = "release.json"

// CurrentSchemaVersion 是当前发行清单结构版本。
// v2 新增必填的 stdlib 身份节；v3 新增必填的 toolchain 身份节（tynel-toolchain/1、
// buildMode、patchSetSha256、runtimeSha256、compilerSha256、toolexecSha256）并改用
// 编译型工具包装 .work/bridge/toolexec。
const CurrentSchemaVersion = 3

// RequiredFiles 是发行目录必须带的文件。清单缺任何一项都不能启动构建。
var RequiredFiles = []string{
	"bin/tynel",
	"go.mod",
	"tools/toolchain/go.lock.json",
	".work/toolchain/toolchain.json",
	".work/bridge/compile",
	".work/bridge/toolexec",
	".work/bridge/stamp.json",
	".work/frontend/bin/consumer",
	".work/frontend/bin/consumer.stamp.json",
	"bridge/go/support/support.go",
	"runtime/tynelrt/string.go",
	"runtime/tynelrt/format.go",
	"runtime/tynelrt/error.go",
	"toolchain/go/patches/manifest.json",
	"toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go",
	"toolchain/go/overlay/cmd/compile/internal/tynel/inject.go",
	"toolchain/go/overlay/cmd/compile/internal/tynel/pos.go",
}

// Identity 是一份上游组件在发行时的身份。
type Identity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	License string `json:"license"`
}

// ToolchainIdentity 是发行包绑定的工具链版本、构筑模式、补丁集与运行时身份。
type ToolchainIdentity struct {
	Version        string `json:"version"`
	BuildMode      string `json:"buildMode"`
	UpstreamGo     string `json:"upstreamGo"`
	UpstreamCommit string `json:"upstreamCommit"`
	PatchSetSHA256 string `json:"patchSetSha256"`
	RuntimeSHA256  string `json:"runtimeSha256"`
	CompilerSHA256 string `json:"compilerSha256"`
	ToolexecSHA256 string `json:"toolexecSha256"`
}

// StdlibModule 是发行清单中登记的单个内置标准库模块摘要。
type StdlibModule struct {
	Specifier string `json:"specifier"`
	SHA256    string `json:"sha256"`
}

// StdlibIdentity 是发行包绑定的标准库与 ABI 身份。
type StdlibIdentity struct {
	Version      string         `json:"version"`
	Digest       string         `json:"digest"`
	RuntimeABI   string         `json:"runtimeABI"`
	NativeABI    string         `json:"nativeABI"`
	NativeDigest string         `json:"nativeDigest"`
	Modules      []StdlibModule `json:"modules"`
}

// CurrentStdlib 返回当前编译器内置标准库与 ABI 的规范身份。
func CurrentStdlib() StdlibIdentity {
	mods := stdlib.Modules()
	items := make([]StdlibModule, 0, len(mods))
	for _, mod := range mods {
		items = append(items, StdlibModule{
			Specifier: mod.Specifier,
			SHA256:    mod.SHA256,
		})
	}
	return StdlibIdentity{
		Version:      stdlib.VersionString(),
		Digest:       stdlib.Digest(),
		RuntimeABI:   abi.VersionString(),
		NativeABI:    natives.VersionString(),
		NativeDigest: natives.Digest(),
		Modules:      items,
	}
}

// CollectToolchain 从发行目录内的锁文件、补丁清单、构筑戳记、修改版编译器、
// 编译型工具包装与运行时目录计算工具链身份，并核对它们之间的一致性。
func CollectToolchain(root string) (ToolchainIdentity, error) {
	fail := func(format string, args ...any) (ToolchainIdentity, error) {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch", format, args...).
			WithStage(diagnostic.StageToolchain)
	}
	lock, err := toolchain.LoadLock(filepath.Join(root, filepath.FromSlash(toolchain.LockPath)))
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"发行目录工具链锁文件校验失败").WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	forkManifest, err := toolchain.LoadForkManifest(root)
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"发行目录 Go Fork 补丁清单校验失败").WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	if err := toolchain.VerifyForkAgainstLock(lock, forkManifest); err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"发行目录补丁清单与锁文件不一致").WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	patchSetSHA, err := forkManifest.PatchSetDigest()
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"无法计算发行目录补丁集摘要").WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	stamp, err := toolchain.LoadForkStamp(filepath.Join(root, filepath.FromSlash(toolchain.ForkStampPath)))
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"无法读取发行目录编译器戳记 %s", toolchain.ForkStampPath).WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	if stamp.SchemaVersion != toolchain.ForkStampSchemaVersion {
		return fail("发行目录戳记版本为 %d，期望 %d", stamp.SchemaVersion, toolchain.ForkStampSchemaVersion)
	}
	if stamp.BuildMode != toolchain.ForkBuildModeOverlay && stamp.BuildMode != "source-bootstrap" {
		return fail("发行目录戳记 buildMode %q 非法", stamp.BuildMode)
	}
	if stamp.ToolchainVersion != lock.Fork.ToolchainVersion {
		return fail("发行目录戳记 toolchainVersion 为 %s，与锁文件 %s 不符", stamp.ToolchainVersion, lock.Fork.ToolchainVersion)
	}
	if stamp.PatchSetSHA256 != patchSetSHA {
		return fail("发行目录戳记 patchSetSha256 为 %s，与补丁清单 %s 不符", short(stamp.PatchSetSHA256), short(patchSetSHA))
	}
	compilerSHA, err := hashFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkCompilerPath)))
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"无法读取发行目录修改版编译器 %s", toolchain.ForkCompilerPath).WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	if stamp.CompilerSHA256 != compilerSHA {
		return fail("发行目录修改版编译器摘要 %s 与戳记 %s 不符", short(compilerSHA), short(stamp.CompilerSHA256))
	}
	toolexecSHA, err := hashFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkToolexecPath)))
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"无法读取发行目录工具包装 %s", toolchain.ForkToolexecPath).WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	if stamp.ToolexecSHA256 != toolexecSHA {
		return fail("发行目录工具包装摘要 %s 与戳记 %s 不符", short(toolexecSHA), short(stamp.ToolexecSHA256))
	}
	runtimeSHA, err := toolchain.RuntimeHash(root)
	if err != nil {
		return ToolchainIdentity{}, diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"无法计算发行目录运行时摘要").WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}

	return ToolchainIdentity{
		Version:        lock.Fork.ToolchainVersion,
		BuildMode:      stamp.BuildMode,
		UpstreamGo:     lock.Go.Version,
		UpstreamCommit: lock.Go.SourceCommit,
		PatchSetSHA256: patchSetSHA,
		RuntimeSHA256:  runtimeSHA,
		CompilerSHA256: compilerSHA,
		ToolexecSHA256: toolexecSHA,
	}, nil
}

// Manifest 是发行目录的完整文件清单。
//
// Files 不含 release.json 自身，避免清单记录自己的哈希。目录里的运行时
// 状态（例如 .work/build/snapshots）不属于发行内容，可以额外存在。
type Manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	Commit        string            `json:"commit"`
	Target        string            `json:"target"`
	GeneratedAt   string            `json:"generatedAt"`
	Go            Identity          `json:"go"`
	Frontend      Identity          `json:"frontend"`
	Toolchain     ToolchainIdentity `json:"toolchain"`
	Stdlib        StdlibIdentity    `json:"stdlib"`
	Files         []FileSpec        `json:"files"`
}

// FileSpec 是一个发行文件的内容和权限身份。
type FileSpec struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Mode   string `json:"mode"`
}

// IsSealed 判断目录是否带发行清单。
func IsSealed(root string) (bool, error) {
	info, err := os.Stat(filepath.Join(root, ManifestName))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, diagnostic.New(diagnostic.Environment, "release.unreadable",
			"无法读取发行清单 %s", filepath.Join(root, ManifestName)).WithDetail(err.Error())
	}
	if info.IsDir() {
		return false, diagnostic.New(diagnostic.Environment, "release.invalid",
			"发行清单 %s 是目录", filepath.Join(root, ManifestName))
	}
	return true, nil
}

// Load 读取并校验清单结构，但不读取清单列出的文件。
func Load(root string) (*Manifest, error) {
	path := filepath.Join(root, ManifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "release.missing",
			"发行目录缺少清单 %s", ManifestName).WithDetail(err.Error()).
			WithStage(diagnostic.StageToolchain)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "release.invalid",
			"发行清单 %s 不是预期的 JSON 结构", ManifestName).WithDetail(err.Error()).
			WithStage(diagnostic.StageToolchain)
	}
	if err := validateManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func validateManifest(m *Manifest) error {
	bad := func(format string, args ...any) error {
		return diagnostic.New(diagnostic.Environment, "release.invalid", format, args...).
			WithStage(diagnostic.StageToolchain)
	}
	if m.SchemaVersion != CurrentSchemaVersion {
		return bad("发行清单的 schemaVersion 是 %d，本版本只认识 %d", m.SchemaVersion, CurrentSchemaVersion)
	}
	if m.Name == "" || m.Version == "" || m.Commit == "" || m.Target == "" {
		return bad("发行清单缺少 name、version、commit 或 target")
	}
	if err := validateToolchainIdentity(m.Toolchain); err != nil {
		return err
	}
	if err := validateStdlibIdentity(m.Stdlib); err != nil {
		return err
	}
	seen := make(map[string]bool, len(m.Files))
	for _, f := range m.Files {
		if err := checkPath(f.Path); err != nil {
			return bad("发行清单里的路径 %q 不安全：%v", f.Path, err)
		}
		if f.Path == ManifestName {
			return bad("发行清单不能登记自身")
		}
		if seen[f.Path] {
			return bad("发行清单重复登记 %s", f.Path)
		}
		seen[f.Path] = true
		if len(f.SHA256) != 64 || !isHex(f.SHA256) {
			return bad("发行清单里 %s 的 sha256 非法", f.Path)
		}
		if f.Bytes < 0 {
			return bad("发行清单里 %s 的字节数为负数", f.Path)
		}
		if len(f.Mode) != 4 || !isOctal(f.Mode) {
			return bad("发行清单里 %s 的 mode 不是四位八进制", f.Path)
		}
	}
	for _, path := range RequiredFiles {
		if !seen[path] {
			return bad("发行清单没有登记必需文件 %s", path)
		}
	}
	return nil
}

func validateToolchainIdentity(tc ToolchainIdentity) error {
	bad := func(format string, args ...any) error {
		return diagnostic.New(diagnostic.Environment, "release.invalid", format, args...).
			WithStage(diagnostic.StageToolchain)
	}
	if tc.Version == "" || tc.BuildMode == "" || tc.UpstreamGo == "" || tc.UpstreamCommit == "" {
		return bad("发行清单缺少 toolchain.version、buildMode、upstreamGo 或 upstreamCommit")
	}
	if tc.BuildMode != toolchain.ForkBuildModeOverlay && tc.BuildMode != "source-bootstrap" {
		return bad("发行清单的 toolchain.buildMode %q 不受支持", tc.BuildMode)
	}
	if len(tc.UpstreamCommit) != 40 || !isHex(tc.UpstreamCommit) {
		return bad("发行清单的 toolchain.upstreamCommit %q 非法", tc.UpstreamCommit)
	}
	for name, val := range map[string]string{
		"patchSetSha256": tc.PatchSetSHA256,
		"runtimeSha256":  tc.RuntimeSHA256,
		"compilerSha256": tc.CompilerSHA256,
		"toolexecSha256": tc.ToolexecSHA256,
	} {
		if len(val) != 64 || !isHex(val) {
			return bad("发行清单的 toolchain.%s 非法", name)
		}
	}
	return nil
}

func verifyToolchainIdentity(root string, got ToolchainIdentity) error {
	fail := func(reason string) error {
		return diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"发行清单的工具链身份与当前目录或编译器不符：%s", reason).
			WithStage(diagnostic.StageToolchain)
	}
	if got.Version != toolchain.ToolchainVersion {
		return fail(fmt.Sprintf("toolchain.version 是 %s，编译器期望 %s", got.Version, toolchain.ToolchainVersion))
	}
	actual, err := CollectToolchain(root)
	if err != nil {
		return err
	}
	if got.Version != actual.Version {
		return fail(fmt.Sprintf("toolchain.version 是 %s，目录内工具链是 %s", got.Version, actual.Version))
	}
	if got.BuildMode != actual.BuildMode {
		return fail(fmt.Sprintf("toolchain.buildMode 是 %s，目录内戳记是 %s", got.BuildMode, actual.BuildMode))
	}
	if got.UpstreamGo != actual.UpstreamGo {
		return fail(fmt.Sprintf("toolchain.upstreamGo 是 %s，锁文件是 %s", got.UpstreamGo, actual.UpstreamGo))
	}
	if got.UpstreamCommit != actual.UpstreamCommit {
		return fail(fmt.Sprintf("toolchain.upstreamCommit 是 %s，锁文件是 %s", short(got.UpstreamCommit), short(actual.UpstreamCommit)))
	}
	if got.PatchSetSHA256 != actual.PatchSetSHA256 {
		return fail(fmt.Sprintf("toolchain.patchSetSha256 是 %s，目录内补丁集是 %s", short(got.PatchSetSHA256), short(actual.PatchSetSHA256)))
	}
	if got.RuntimeSHA256 != actual.RuntimeSHA256 {
		return fail(fmt.Sprintf("toolchain.runtimeSha256 是 %s，目录内运行时是 %s", short(got.RuntimeSHA256), short(actual.RuntimeSHA256)))
	}
	if got.CompilerSHA256 != actual.CompilerSHA256 {
		return fail(fmt.Sprintf("toolchain.compilerSha256 是 %s，目录内编译器是 %s", short(got.CompilerSHA256), short(actual.CompilerSHA256)))
	}
	if got.ToolexecSHA256 != actual.ToolexecSHA256 {
		return fail(fmt.Sprintf("toolchain.toolexecSha256 是 %s，目录内工具包装是 %s", short(got.ToolexecSHA256), short(actual.ToolexecSHA256)))
	}
	return nil
}

func validateStdlibIdentity(s StdlibIdentity) error {
	bad := func(format string, args ...any) error {
		return diagnostic.New(diagnostic.Environment, "release.invalid", format, args...).
			WithStage(diagnostic.StageToolchain)
	}
	if s.Version == "" || s.RuntimeABI == "" || s.NativeABI == "" {
		return bad("发行清单缺少 stdlib.version、runtimeABI 或 nativeABI")
	}
	if len(s.Digest) != 64 || !isHex(s.Digest) {
		return bad("发行清单里的 stdlib.digest 非法")
	}
	if len(s.NativeDigest) != 64 || !isHex(s.NativeDigest) {
		return bad("发行清单里的 stdlib.nativeDigest 非法")
	}
	if len(s.Modules) == 0 {
		return bad("发行清单缺少 stdlib.modules")
	}
	prev := ""
	for _, mod := range s.Modules {
		if !stdlib.IsSpecifier(mod.Specifier) {
			return bad("发行清单里的标准库模块名 %q 非法", mod.Specifier)
		}
		if prev != "" && mod.Specifier <= prev {
			return bad("发行清单里的 stdlib.modules 未按模块名严格升序排列：%s", mod.Specifier)
		}
		if len(mod.SHA256) != 64 || !isHex(mod.SHA256) {
			return bad("发行清单里标准库模块 %s 的 sha256 非法", mod.Specifier)
		}
		prev = mod.Specifier
	}
	return nil
}

func verifyStdlibIdentity(got StdlibIdentity) error {
	want := CurrentStdlib()
	fail := func(reason string) error {
		return diagnostic.New(diagnostic.Environment, "release.stdlib-mismatch",
			"发行清单的标准库身份与当前编译器不符：%s", reason).
			WithStage(diagnostic.StageToolchain)
	}
	if got.Version != want.Version {
		return fail(fmt.Sprintf("stdlib.version 是 %s，编译器内置 %s", got.Version, want.Version))
	}
	if got.RuntimeABI != want.RuntimeABI {
		return fail(fmt.Sprintf("runtimeABI 是 %s，编译器内置 %s", got.RuntimeABI, want.RuntimeABI))
	}
	if got.NativeABI != want.NativeABI {
		return fail(fmt.Sprintf("nativeABI 是 %s，编译器内置 %s", got.NativeABI, want.NativeABI))
	}
	if got.NativeDigest != want.NativeDigest {
		return fail(fmt.Sprintf("nativeDigest 是 %s，编译器内置 %s", short(got.NativeDigest), short(want.NativeDigest)))
	}
	if got.Digest != want.Digest {
		return fail(fmt.Sprintf("stdlib.digest 是 %s，编译器内置 %s", short(got.Digest), short(want.Digest)))
	}
	if len(got.Modules) != len(want.Modules) {
		return fail(fmt.Sprintf("stdlib.modules 共 %d 个，编译器内置 %d 个", len(got.Modules), len(want.Modules)))
	}
	for i := range want.Modules {
		if got.Modules[i].Specifier != want.Modules[i].Specifier {
			return fail(fmt.Sprintf("stdlib.modules[%d] 是 %s，期望 %s", i, got.Modules[i].Specifier, want.Modules[i].Specifier))
		}
		if got.Modules[i].SHA256 != want.Modules[i].SHA256 {
			return fail(fmt.Sprintf("标准库模块 %s 摘要是 %s，编译器内置 %s",
				want.Modules[i].Specifier, short(got.Modules[i].SHA256), short(want.Modules[i].SHA256)))
		}
	}
	return nil
}

func checkPath(path string) error {
	if path == "" {
		return errors.New("空路径")
	}
	if filepath.IsAbs(path) || strings.Contains(path, `\`) {
		return errors.New("必须是使用正斜杠的相对路径")
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	if clean != path || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.New("不能离开发行根")
	}
	return nil
}

func isHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func isOctal(s string) bool {
	for _, r := range s {
		if r < '0' || r > '7' {
			return false
		}
	}
	return true
}

// Collect 按目录当前内容生成清单。它不写文件，也不修改目录。
func Collect(root string, m Manifest) (*Manifest, error) {
	m.SchemaVersion = CurrentSchemaVersion
	if m.Stdlib.Version == "" {
		m.Stdlib = CurrentStdlib()
	}
	m.Files = nil
	for _, path := range RequiredFiles {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "release.missing",
				"发行目录缺少必需文件 %s", path).WithDetail(err.Error()).
				WithStage(diagnostic.StageToolchain)
		}
	}
	if m.Toolchain.Version == "" {
		tc, err := CollectToolchain(root)
		if err != nil {
			return nil, err
		}
		m.Toolchain = tc
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ManifestName {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("发行目录不能包含符号链接：%s", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("发行目录只能包含普通文件：%s", rel)
		}
		sum, err := hashFile(path)
		if err != nil {
			return err
		}
		m.Files = append(m.Files, FileSpec{
			Path:   rel,
			SHA256: sum,
			Bytes:  info.Size(),
			Mode:   fmt.Sprintf("%04o", info.Mode().Perm()),
		})
		return nil
	})
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "release.collect-failed",
			"无法生成发行清单").WithDetail(err.Error())
	}
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	if err := validateManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Write 把清单写进发行根。清单本身不在 Files 中。
func Write(root string, m *Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return diagnostic.New(diagnostic.Internal, "release.write-failed", "无法序列化发行清单").WithDetail(err.Error())
	}
	data = append(data, '\n')
	path := filepath.Join(root, ManifestName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return diagnostic.New(diagnostic.Environment, "release.write-failed", "无法写入发行清单 %s", path).WithDetail(err.Error())
	}
	return nil
}

// Verify 读取清单并复核标准库/ABI 身份、全部文件的大小/哈希/权限以及工具链身份。
func Verify(root string) error {
	m, err := Load(root)
	if err != nil {
		return err
	}
	if err := verifyStdlibIdentity(m.Stdlib); err != nil {
		return err
	}
	if m.Toolchain.Version != toolchain.ToolchainVersion {
		return diagnostic.New(diagnostic.Environment, "release.toolchain-mismatch",
			"发行清单的工具链版本是 %s，编译器期望 %s", m.Toolchain.Version, toolchain.ToolchainVersion).
			WithStage(diagnostic.StageToolchain)
	}
	for _, f := range m.Files {
		path := filepath.Join(root, filepath.FromSlash(f.Path))
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return diagnostic.New(diagnostic.Environment, "release.missing",
				"发行包缺少 %s；目录不完整，请重新打包", f.Path).
				WithStage(diagnostic.StageToolchain)
		}
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "release.unreadable",
				"无法读取发行文件 %s", f.Path).WithDetail(err.Error()).
				WithStage(diagnostic.StageToolchain)
		}
		if !info.Mode().IsRegular() {
			return mismatch(f.Path, "不是普通文件")
		}
		if info.Size() != f.Bytes {
			return mismatch(f.Path, fmt.Sprintf("大小是 %d，清单记录 %d", info.Size(), f.Bytes))
		}
		if mode := fmt.Sprintf("%04o", info.Mode().Perm()); mode != f.Mode {
			return mismatch(f.Path, fmt.Sprintf("权限是 %s，清单记录 %s", mode, f.Mode))
		}
		sum, err := hashFile(path)
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "release.unreadable",
				"无法读取发行文件 %s", f.Path).WithDetail(err.Error()).
				WithStage(diagnostic.StageToolchain)
		}
		if sum != f.SHA256 {
			return mismatch(f.Path, fmt.Sprintf("sha256 是 %s，清单记录 %s", short(sum), short(f.SHA256)))
		}
	}
	if err := verifyToolchainIdentity(root, m.Toolchain); err != nil {
		return err
	}
	return nil
}

func mismatch(path, reason string) error {
	return diagnostic.New(diagnostic.Environment, "release.mismatch",
		"发行文件 %s 与清单不符：%s", path, reason).
		WithStage(diagnostic.StageToolchain)
}

var (
	verified sync.Map // map[string]bool
	verifyMu sync.Mutex
)

// VerifyOnce 在进程内缓存同一发行根的校验成功结果。构建会多次经过这里，
// 不必对同一个几百 MB 的目录重复哈希；失败不缓存，修正后可以立即重试。
func VerifyOnce(root string) error {
	abs, err := filepath.Abs(root)
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "release.invalid", "无法解析发行根 %s", root).WithDetail(err.Error())
	}
	if v, ok := verified.Load(abs); ok && v.(bool) {
		return nil
	}
	verifyMu.Lock()
	defer verifyMu.Unlock()
	if v, ok := verified.Load(abs); ok && v.(bool) {
		return nil
	}
	if err := Verify(abs); err != nil {
		return err
	}
	verified.Store(abs, true)
	return nil
}

// VerifyIfSealed 对发行目录做完整性检查；普通开发目录没有清单，直接通过。
func VerifyIfSealed(root string) error {
	sealed, err := IsSealed(root)
	if err != nil || !sealed {
		return err
	}
	return VerifyOnce(root)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func short(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}
