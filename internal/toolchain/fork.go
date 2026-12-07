package toolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// Fork 清单与戳记的固定路径和协议版本。
const (
	ForkManifestSchemaVersion = 1
	ForkStampSchemaVersion    = 2
	ForkBuildModeOverlay      = "overlay"
	ForkBuildModeBootstrap    = "source-bootstrap"
	ForkCompilerPath          = ".work/bridge/compile"
	ForkToolexecPath          = ".work/bridge/toolexec"
	ForkStampPath             = ".work/bridge/stamp.json"
	ForkWorkDir               = ".work/bridge"
)

// ForkUpstreamGo 记录补丁集针对的上游 Go 版本身份。
type ForkUpstreamGo struct {
	Version      string `json:"version"`
	SourceTag    string `json:"sourceTag"`
	SourceCommit string `json:"sourceCommit"`
}

// ForkPatch 描述一条针对上游 Go 源码树的统一补丁。
type ForkPatch struct {
	ID               string   `json:"id"`
	File             string   `json:"file"`
	Subsystem        string   `json:"subsystem"`
	TargetFiles      []string `json:"targetFiles"`
	Strip            int      `json:"strip"`
	BaseDir          string   `json:"baseDir"`
	Reason           string   `json:"reason"`
	Tests            []string `json:"tests"`
	UpstreamStrategy string   `json:"upstreamStrategy"`
	SHA256           string   `json:"sha256"`
}

// ForkOverlay 描述一条映射进上游 Go 源码树的仓库自有源码文件。
type ForkOverlay struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Subsystem string `json:"subsystem"`
	Reason    string `json:"reason"`
}

// ForkManifest 是 toolchain/go/patches/manifest.json 的权威结构。
type ForkManifest struct {
	SchemaVersion    int            `json:"schemaVersion"`
	ToolchainVersion string         `json:"toolchainVersion"`
	UpstreamGo       ForkUpstreamGo `json:"upstreamGo"`
	BuildTags        []string       `json:"buildTags"`
	Patches          []ForkPatch    `json:"patches"`
	Overlays         []ForkOverlay  `json:"overlays"`
}

// ForkStamp 是 .work/bridge/stamp.json（schema v2）的构筑戳记。
type ForkStamp struct {
	SchemaVersion    int               `json:"schemaVersion"`
	BuildMode        string            `json:"buildMode"`
	ToolchainVersion string            `json:"toolchainVersion"`
	UpstreamVersion  string            `json:"upstreamVersion"`
	UpstreamCommit   string            `json:"upstreamCommit"`
	CompilerSHA256   string            `json:"compilerSHA256"`
	ToolexecSHA256   string            `json:"toolexecSHA256"`
	PatchSetSHA256   string            `json:"patchSetSHA256"`
	BuiltAt          string            `json:"builtAt"`
	Sources          map[string]string `json:"sources"`
}

// ForkBuildOptions 是 overlay 模式构筑修改版 Go 编译器的参数。
type ForkBuildOptions struct {
	Root   string
	Quiet  bool
	Runner Runner
}

// ForkBuildResult 汇总一次成功的 Fork 构筑产物与摘要。
type ForkBuildResult struct {
	CompilerPath     string
	ToolexecPath     string
	StampPath        string
	OverlayPath      string
	BuildMode        string
	ToolchainVersion string
	UpstreamVersion  string
	CompilerSHA256   string
	ToolexecSHA256   string
	PatchSetSHA256   string
}

var (
	goVersionPattern = regexp.MustCompile(`^go[0-9]+\.[0-9]+(\.[0-9]+)?$`)
	patchIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	buildTagPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func isHexLower(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return s != ""
}

func isSHA256Hex(s string) bool {
	return len(s) == 64 && isHexLower(s)
}

func isCommitHex(s string) bool {
	return len(s) == 40 && isHexLower(s)
}

func validSubsystem(s string) bool {
	switch s {
	case "compile", "link", "runtime", "cmd":
		return true
	}
	return false
}

func validUpstreamStrategy(s string) bool {
	switch s {
	case "carry", "drop-when":
		return true
	}
	return false
}

func checkCleanRelPath(p string) error {
	if p == "" {
		return errors.New("路径不能为空")
	}
	if strings.Contains(p, `\`) || strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return errors.New("必须使用正斜杠相对路径")
	}
	cleaned := path.Clean(p)
	if cleaned != p || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return errors.New("路径不能包含未规范段或越出仓库根")
	}
	return nil
}

func forkDiag(code, format string, args ...any) *diagnostic.Diagnostic {
	return diagnostic.New(diagnostic.Environment, code, format, args...).
		WithStage(diagnostic.StageToolchain)
}

// LoadForkManifest 读取并严格校验 toolchain/go/patches/manifest.json 及补丁目录。
func LoadForkManifest(root string) (*ForkManifest, error) {
	manifestPath := filepath.Join(root, filepath.FromSlash(ForkManifestPath))
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, forkDiag("fork.manifest-missing", "找不到 Go Fork 补丁清单 %s", ForkManifestPath)
		}
		return nil, forkDiag("fork.manifest-unreadable", "无法读取 Go Fork 补丁清单 %s", ForkManifestPath).WithDetail(err.Error())
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m ForkManifest
	if err := dec.Decode(&m); err != nil {
		return nil, forkDiag("fork.manifest-invalid", "补丁清单 %s 不是预期的 JSON 结构", ForkManifestPath).WithDetail(err.Error())
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, forkDiag("fork.manifest-invalid", "补丁清单 %s 包含多余的 JSON 内容", ForkManifestPath)
	}
	if err := validateForkManifest(root, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func validateForkManifest(root string, m *ForkManifest) error {
	if m.SchemaVersion != ForkManifestSchemaVersion {
		return forkDiag("fork.manifest-invalid", "补丁清单 schemaVersion 为 %d，本版本只认识 %d", m.SchemaVersion, ForkManifestSchemaVersion)
	}
	if strings.TrimSpace(m.ToolchainVersion) == "" {
		return forkDiag("fork.manifest-invalid", "补丁清单缺少 toolchainVersion")
	}
	if !goVersionPattern.MatchString(m.UpstreamGo.Version) {
		return forkDiag("fork.manifest-invalid", "补丁清单 upstreamGo.version %q 非法", m.UpstreamGo.Version)
	}
	if !goVersionPattern.MatchString(m.UpstreamGo.SourceTag) {
		return forkDiag("fork.manifest-invalid", "补丁清单 upstreamGo.sourceTag %q 非法", m.UpstreamGo.SourceTag)
	}
	if !isCommitHex(m.UpstreamGo.SourceCommit) {
		return forkDiag("fork.manifest-invalid", "补丁清单 upstreamGo.sourceCommit %q 不是 40 位十六进制提交", m.UpstreamGo.SourceCommit)
	}
	if len(m.BuildTags) == 0 {
		return forkDiag("fork.manifest-invalid", "补丁清单缺少 buildTags")
	}
	seenTags := make(map[string]bool, len(m.BuildTags))
	for _, tag := range m.BuildTags {
		if !buildTagPattern.MatchString(tag) || seenTags[tag] {
			return forkDiag("fork.manifest-invalid", "补丁清单 buildTags 条目 %q 非法或重复", tag)
		}
		seenTags[tag] = true
	}
	if len(m.Patches) == 0 {
		return forkDiag("fork.manifest-invalid", "补丁清单 patches 不能为空")
	}

	seenIDs := make(map[string]bool, len(m.Patches))
	registeredFiles := make(map[string]bool, len(m.Patches))
	patchedTargets := make(map[string]bool)

	for _, p := range m.Patches {
		if !patchIDPattern.MatchString(p.ID) {
			return forkDiag("fork.manifest-invalid", "补丁 id %q 非法，只能包含小写字母、数字和连字符", p.ID)
		}
		if seenIDs[p.ID] {
			return forkDiag("fork.manifest-invalid", "补丁 id %q 重复", p.ID)
		}
		seenIDs[p.ID] = true

		if err := checkCleanRelPath(p.File); err != nil {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的路径 %q 非法：%v", p.ID, p.File, err)
		}
		if !strings.HasPrefix(p.File, ForkPatchesDir+"/") || !strings.HasSuffix(p.File, ".patch") {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的路径 %q 必须位于 %s/ 下并以 .patch 结尾", p.ID, p.File, ForkPatchesDir)
		}
		if registeredFiles[p.File] {
			return forkDiag("fork.manifest-invalid", "补丁文件 %s 被重复登记", p.File)
		}
		registeredFiles[p.File] = true

		if !validSubsystem(p.Subsystem) {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的 subsystem %q 不受支持", p.ID, p.Subsystem)
		}
		if p.Strip < 0 {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的 strip %d 不能为负", p.ID, p.Strip)
		}
		if p.BaseDir != "." {
			if err := checkCleanRelPath(p.BaseDir); err != nil {
				return forkDiag("fork.manifest-invalid", "补丁 %s 的 baseDir %q 非法：%v", p.ID, p.BaseDir, err)
			}
		}
		if len(p.TargetFiles) == 0 {
			return forkDiag("fork.manifest-invalid", "补丁 %s 缺少 targetFiles", p.ID)
		}
		seenTargets := make(map[string]bool, len(p.TargetFiles))
		for _, target := range p.TargetFiles {
			if err := checkCleanRelPath(target); err != nil {
				return forkDiag("fork.manifest-invalid", "补丁 %s 的目标文件 %q 非法：%v", p.ID, target, err)
			}
			if !strings.HasPrefix(target, "src/") {
				return forkDiag("fork.manifest-invalid", "补丁 %s 的目标文件 %q 必须以 src/ 开头", p.ID, target)
			}
			if p.BaseDir != "." && !strings.HasPrefix(target, p.BaseDir+"/") {
				return forkDiag("fork.manifest-invalid", "补丁 %s 的目标文件 %q 不在 baseDir %q 下", p.ID, target, p.BaseDir)
			}
			if seenTargets[target] {
				return forkDiag("fork.manifest-invalid", "补丁 %s 重复声明目标文件 %s", p.ID, target)
			}
			seenTargets[target] = true
			patchedTargets[target] = true
		}
		if strings.TrimSpace(p.Reason) == "" {
			return forkDiag("fork.manifest-invalid", "补丁 %s 缺少修改原因 reason", p.ID)
		}
		if len(p.Tests) == 0 {
			return forkDiag("fork.manifest-invalid", "补丁 %s 缺少回归测试列表 tests", p.ID)
		}
		for _, test := range p.Tests {
			if strings.TrimSpace(test) == "" {
				return forkDiag("fork.manifest-invalid", "补丁 %s 的 tests 中存在空项", p.ID)
			}
		}
		if !validUpstreamStrategy(p.UpstreamStrategy) {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的 upstreamStrategy %q 不受支持", p.ID, p.UpstreamStrategy)
		}
		if !isSHA256Hex(p.SHA256) {
			return forkDiag("fork.manifest-invalid", "补丁 %s 的 sha256 %q 非法", p.ID, p.SHA256)
		}

		absPatch := filepath.Join(root, filepath.FromSlash(p.File))
		info, err := os.Lstat(absPatch)
		if err != nil {
			return forkDiag("fork.patch-missing", "找不到补丁文件 %s", p.File).WithDetail(err.Error())
		}
		if !info.Mode().IsRegular() {
			return forkDiag("fork.patch-invalid", "补丁路径 %s 不是普通文件", p.File)
		}
		gotSHA, err := sha256File(absPatch)
		if err != nil {
			return forkDiag("fork.patch-unreadable", "无法读取补丁文件 %s", p.File).WithDetail(err.Error())
		}
		if gotSHA != p.SHA256 {
			return forkDiag("fork.patch-mismatch",
				"补丁 %s（%s）内容 sha256 为 %s，与清单记录 %s 不符",
				p.ID, p.File, shortHash(gotSHA), shortHash(p.SHA256))
		}
	}

	// 检查补丁目录中是否存在未在清单里登记的游离 .patch 文件。
	patchesDir := filepath.Join(root, filepath.FromSlash(ForkPatchesDir))
	entries, err := os.ReadDir(patchesDir)
	if err != nil {
		return forkDiag("fork.manifest-unreadable", "无法扫描补丁目录 %s", ForkPatchesDir).WithDetail(err.Error())
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".patch") {
			rel := ForkPatchesDir + "/" + entry.Name()
			if !registeredFiles[rel] {
				return forkDiag("fork.unregistered-patch",
					"补丁目录存在未在 %s 登记的补丁文件 %s", ForkManifestPath, rel)
			}
		}
	}

	seenOverlayTargets := make(map[string]bool, len(m.Overlays))
	for _, ov := range m.Overlays {
		if err := checkCleanRelPath(ov.Source); err != nil {
			return forkDiag("fork.manifest-invalid", "overlay 源路径 %q 非法：%v", ov.Source, err)
		}
		if err := checkCleanRelPath(ov.Target); err != nil {
			return forkDiag("fork.manifest-invalid", "overlay 目标路径 %q 非法：%v", ov.Target, err)
		}
		if !strings.HasPrefix(ov.Target, "src/") {
			return forkDiag("fork.manifest-invalid", "overlay 目标路径 %q 必须以 src/ 开头", ov.Target)
		}
		if !validSubsystem(ov.Subsystem) {
			return forkDiag("fork.manifest-invalid", "overlay %s 的 subsystem %q 不受支持", ov.Source, ov.Subsystem)
		}
		if strings.TrimSpace(ov.Reason) == "" {
			return forkDiag("fork.manifest-invalid", "overlay %s 缺少说明 reason", ov.Source)
		}
		if seenOverlayTargets[ov.Target] {
			return forkDiag("fork.manifest-invalid", "overlay 目标路径 %s 重复", ov.Target)
		}
		if patchedTargets[ov.Target] {
			return forkDiag("fork.manifest-invalid", "overlay 目标路径 %s 与补丁目标文件冲突", ov.Target)
		}
		seenOverlayTargets[ov.Target] = true

		absSource := filepath.Join(root, filepath.FromSlash(ov.Source))
		info, err := os.Lstat(absSource)
		if err != nil {
			return forkDiag("fork.overlay-missing", "找不到 overlay 源文件 %s", ov.Source).WithDetail(err.Error())
		}
		if !info.Mode().IsRegular() {
			return forkDiag("fork.overlay-invalid", "overlay 源路径 %s 不是普通文件", ov.Source)
		}
	}

	return nil
}

type patchSetDigestPatch struct {
	ID               string   `json:"id"`
	File             string   `json:"file"`
	Subsystem        string   `json:"subsystem"`
	TargetFiles      []string `json:"targetFiles"`
	Strip            int      `json:"strip"`
	BaseDir          string   `json:"baseDir"`
	UpstreamStrategy string   `json:"upstreamStrategy"`
	SHA256           string   `json:"sha256"`
}

type patchSetDigestOverlay struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Subsystem string `json:"subsystem"`
}

type patchSetDigestDoc struct {
	SchemaVersion    int                     `json:"schemaVersion"`
	ToolchainVersion string                  `json:"toolchainVersion"`
	UpstreamGo       ForkUpstreamGo          `json:"upstreamGo"`
	BuildTags        []string                `json:"buildTags"`
	Patches          []patchSetDigestPatch   `json:"patches"`
	Overlays         []patchSetDigestOverlay `json:"overlays"`
}

// PatchSetDigest 计算补丁集的规范 SHA256 摘要，写入锁文件与构筑戳记。
func (m *ForkManifest) PatchSetDigest() (string, error) {
	doc := patchSetDigestDoc{
		SchemaVersion:    m.SchemaVersion,
		ToolchainVersion: m.ToolchainVersion,
		UpstreamGo:       m.UpstreamGo,
		BuildTags:        m.BuildTags,
		Patches:          make([]patchSetDigestPatch, 0, len(m.Patches)),
		Overlays:         make([]patchSetDigestOverlay, 0, len(m.Overlays)),
	}
	for _, p := range m.Patches {
		doc.Patches = append(doc.Patches, patchSetDigestPatch{
			ID:               p.ID,
			File:             p.File,
			Subsystem:        p.Subsystem,
			TargetFiles:      p.TargetFiles,
			Strip:            p.Strip,
			BaseDir:          p.BaseDir,
			UpstreamStrategy: p.UpstreamStrategy,
			SHA256:           p.SHA256,
		})
	}
	for _, ov := range m.Overlays {
		doc.Overlays = append(doc.Overlays, patchSetDigestOverlay{
			Source:    ov.Source,
			Target:    ov.Target,
			Subsystem: ov.Subsystem,
		})
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return "", diagnostic.New(diagnostic.Internal, "fork.digest-failed", "无法序列化补丁集摘要").WithDetail(err.Error())
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyForkAgainstLock 交叉核对补丁清单与锁文件 v2 的上游 Go 与补丁集身份。
func VerifyForkAgainstLock(lock *Lock, m *ForkManifest) error {
	if lock.Fork.Manifest != ForkManifestPath {
		return forkDiag("fork.lock-mismatch",
			"锁文件 fork.manifest 为 %q，期望 %q", lock.Fork.Manifest, ForkManifestPath)
	}
	if lock.Fork.ToolchainVersion != m.ToolchainVersion {
		return forkDiag("fork.lock-mismatch",
			"锁文件 fork.toolchainVersion 为 %q，与清单 %q 不符", lock.Fork.ToolchainVersion, m.ToolchainVersion)
	}
	if m.UpstreamGo.Version != lock.Go.Version ||
		m.UpstreamGo.SourceTag != lock.Go.SourceTag ||
		m.UpstreamGo.SourceCommit != lock.Go.SourceCommit {
		return forkDiag("fork.lock-mismatch",
			"补丁清单上游 Go（%s / %s / %s）与锁文件（%s / %s / %s）不一致",
			m.UpstreamGo.Version, m.UpstreamGo.SourceTag, shortHash(m.UpstreamGo.SourceCommit),
			lock.Go.Version, lock.Go.SourceTag, shortHash(lock.Go.SourceCommit))
	}
	digest, err := m.PatchSetDigest()
	if err != nil {
		return err
	}
	if digest != lock.Fork.PatchSetSHA256 {
		return forkDiag("fork.lock-mismatch",
			"补丁集规范摘要为 %s，与锁文件记录 %s 不符", shortHash(digest), shortHash(lock.Fork.PatchSetSHA256))
	}
	if len(lock.Fork.Patches) != len(m.Patches) {
		return forkDiag("fork.lock-mismatch",
			"锁文件登记了 %d 条补丁，补丁清单有 %d 条", len(lock.Fork.Patches), len(m.Patches))
	}
	for i := range m.Patches {
		lp := lock.Fork.Patches[i]
		mp := m.Patches[i]
		if lp.ID != mp.ID || lp.Path != mp.File || lp.SHA256 != mp.SHA256 {
			return forkDiag("fork.lock-mismatch",
				"锁文件第 %d 条补丁（%s / %s / %s）与清单（%s / %s / %s）不符",
				i+1, lp.ID, lp.Path, shortHash(lp.SHA256), mp.ID, mp.File, shortHash(mp.SHA256))
		}
	}
	return nil
}

// VerifyForkPatches 在独立临时目录对锁定上游源码树干跑应用全部补丁，不改动源码树与 SDK。
func VerifyForkPatches(root, srcDir string, m *ForkManifest) error {
	stageDir, err := os.MkdirTemp("", "tynel-fork-verify-")
	if err != nil {
		return forkDiag("fork.stage-failed", "无法创建补丁校验临时目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(stageDir)

	_, _, err = applyPatchesToStage(root, srcDir, stageDir, m)
	return err
}

// applyPatchesToStage 将补丁声明的全部上游目标文件从 srcDir 复制到干净 stageDir，
// 按顺序以零模糊上下文（-F 0）应用每个补丁，并返回目标文件映射与上游源文件哈希。
func applyPatchesToStage(root, srcDir, stageDir string, m *ForkManifest) (patched map[string]string, upstreamHashes map[string]string, err error) {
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
	patched = make(map[string]string, len(targets))
	for _, target := range targets {
		srcPath := filepath.Join(srcDir, filepath.FromSlash(target))
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return nil, nil, forkDiag("fork.upstream-missing", "锁定上游源码树缺少补丁目标文件 %s", target).WithDetail(err.Error())
		}
		sum := sha256.Sum256(data)
		upstreamHashes["upstream/"+target] = hex.EncodeToString(sum[:])

		dstPath := filepath.Join(stageDir, filepath.FromSlash(target))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return nil, nil, forkDiag("fork.stage-failed", "无法创建暂存目录 %s", filepath.Dir(dstPath)).WithDetail(err.Error())
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			return nil, nil, forkDiag("fork.stage-failed", "无法写入暂存文件 %s", dstPath).WithDetail(err.Error())
		}
		patched[target] = dstPath
	}

	rejDir, err := os.MkdirTemp("", "tynel-patch-rej-")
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
				"补丁 %s（%s）无法应用到锁定上游源码树", p.ID, p.File).WithDetail(detail)
		}
	}

	// 确认补丁没有在暂存树内生成或改动未在 targetFiles 声明的文件。
	err = filepath.WalkDir(stageDir, func(filePath string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(stageDir, filePath)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !targetSet[rel] {
			return forkDiag("fork.patch-unexpected-file",
				"补丁产生了未在 targetFiles 中声明的文件 %s", rel)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return patched, upstreamHashes, nil
}

// BuildForkOverlay 按锁文件 v2 与补丁清单，基于锁定的上游 Go 源码树与隔离 SDK
// 通过 -overlay 构筑修改版 Go 编译器并写出 schema v2 戳记。
func BuildForkOverlay(opts ForkBuildOptions) (*ForkBuildResult, error) {
	if opts.Root == "" {
		return nil, forkDiag("fork.bad-root", "构建需要项目根目录")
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
	// 若当前处于 source-bootstrap 模式，toolchain.json 中保留了 seed-sdk（原官方隔离 SDK）；
	// 执行 overlay 构筑（或从自举回滚）时使用 seed-sdk 并在成功后恢复 toolchain.json。
	sdkInst, hasSeed := report.SeedSDK()
	if !hasSeed {
		var ok bool
		sdkInst, ok = report.SDK()
		if !ok {
			return nil, forkDiag("fork.no-sdk", "准备报告里没有 SDK 记录；先运行 ./tools/toolchain/prep")
		}
	}
	srcInst, ok := report.Source()
	if !ok {
		return nil, forkDiag("fork.no-source", "准备报告里没有上游 Go 源码记录；先运行 ./tools/toolchain/prep")
	}
	sdkDir, err := ResolvePath(root, sdkInst.Dir)
	if err != nil {
		return nil, err
	}
	srcDir, err := ResolvePath(root, srcInst.Dir)
	if err != nil {
		return nil, err
	}

	// 校验上游源码树 VERSION 与锁文件一致。
	srcVer, err := readGoVersion(filepath.Join(srcDir, "VERSION"))
	if err != nil {
		return nil, forkDiag("fork.upstream-invalid", "无法读取锁定源码树 VERSION").WithDetail(err.Error())
	}
	if srcVer != lock.Go.Version {
		return nil, forkDiag("fork.upstream-mismatch",
			"源码树 %s 的版本为 %q，与锁文件 %q 不符", srcDir, srcVer, lock.Go.Version)
	}
	sdkVer, err := readGoVersion(filepath.Join(sdkDir, "VERSION"))
	if err != nil {
		return nil, forkDiag("fork.sdk-invalid", "无法读取隔离 SDK VERSION").WithDetail(err.Error())
	}
	if sdkVer != lock.Go.Version {
		return nil, forkDiag("fork.sdk-mismatch",
			"隔离 SDK %s 的版本为 %q，与锁文件 %q 不符", sdkDir, sdkVer, lock.Go.Version)
	}

	workDir := filepath.Join(root, filepath.FromSlash(ForkWorkDir))
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, forkDiag("fork.work-unwritable", "无法创建构筑目录 %s", workDir).WithDetail(err.Error())
	}

	// 先在独立临时目录应用全部补丁，成功后再替换 .work/bridge/gen，避免半成品污染。
	tmpStage, err := os.MkdirTemp(workDir, ".gen-stage-")
	if err != nil {
		return nil, forkDiag("fork.stage-failed", "无法创建补丁暂存目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(tmpStage)

	patchedMap, upstreamHashes, err := applyPatchesToStage(root, srcDir, tmpStage, manifest)
	if err != nil {
		return nil, err
	}

	// 核对隔离 SDK 中被补丁替换的目标文件与锁定 go1.27.3-src 逐字节一致，
	// 防止 SDK 与上游源码树发生静默分叉。
	for target := range patchedMap {
		want := upstreamHashes["upstream/"+target]
		sdkTarget := filepath.Join(sdkDir, filepath.FromSlash(target))
		got, err := sha256File(sdkTarget)
		if err != nil {
			return nil, forkDiag("fork.sdk-mismatch", "隔离 SDK 缺少补丁目标文件 %s", target).WithDetail(err.Error())
		}
		if got != want {
			return nil, forkDiag("fork.sdk-mismatch",
				"隔离 SDK 的 %s（%s）与锁定源码树（%s）不一致", target, shortHash(got), shortHash(want))
		}
	}

	genDir := filepath.Join(workDir, "gen")
	if err := os.RemoveAll(genDir); err != nil {
		return nil, forkDiag("fork.stage-failed", "无法清理旧的补丁生成目录 %s", genDir).WithDetail(err.Error())
	}
	if err := os.Rename(tmpStage, genDir); err != nil {
		return nil, forkDiag("fork.stage-failed", "无法发布补丁生成目录 %s", genDir).WithDetail(err.Error())
	}

	// 构造 overlay.json：把打过补丁的目标文件与仓库内 overlay 文件映射到 $sdkDir/<target>。
	replace := make(map[string]string, len(patchedMap)+len(manifest.Overlays))
	for target := range patchedMap {
		replace[filepath.Join(sdkDir, filepath.FromSlash(target))] = filepath.Join(genDir, filepath.FromSlash(target))
	}
	for _, ov := range manifest.Overlays {
		replace[filepath.Join(sdkDir, filepath.FromSlash(ov.Target))] = filepath.Join(root, filepath.FromSlash(ov.Source))
	}
	overlayDoc := struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: replace}
	overlayPath := filepath.Join(workDir, "overlay.json")
	if err := writeJSONFile(overlayPath, overlayDoc); err != nil {
		return nil, forkDiag("fork.overlay-write-failed", "无法写入 overlay 文件 %s", overlayPath).WithDetail(err.Error())
	}

	// 使用隔离 SDK 的 go，在受控环境中构建 cmd/compile 到临时文件。
	// 宿主构建目标取自准备报告（对应当前 Runner/本机），不再硬编码 lock.Targets.Host。
	hostTarget := report.Target
	if strings.TrimSpace(hostTarget) == "" {
		hostTarget = lock.Targets.Host
	}
	goBin, err := resolveInstallGoBin(root, sdkInst, sdkDir)
	if err != nil {
		return nil, err
	}
	env, err := controlledGoEnv(sdkDir, hostTarget)
	if err != nil {
		return nil, err
	}

	tmpOutFile, err := os.CreateTemp(workDir, ".compile-build-*")
	if err != nil {
		return nil, forkDiag("fork.output-unwritable", "无法在 %s 创建临时编译器文件", workDir).WithDetail(err.Error())
	}
	tmpOut := tmpOutFile.Name()
	tmpOutFile.Close()
	os.Remove(tmpOut)
	defer os.Remove(tmpOut)

	tags := strings.Join(manifest.BuildTags, ",")
	args := []string{
		"-C", filepath.Join(sdkDir, "src"),
		"build",
		"-tags", tags,
		"-overlay=" + overlayPath,
		"-o", tmpOut,
		"cmd/compile",
	}
	runner := opts.Runner
	if runner == nil {
		runner = Exec{}
	}
	out, err := runner.RunEnv(env, goBin, args...)
	if err != nil {
		return nil, forkDiag("fork.build-launch-failed", "无法启动隔离 go 构筑修改版编译器").WithDetail(err.Error())
	}
	if out.ExitCode != 0 {
		detail := strings.TrimSpace(out.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(out.Stdout)
		}
		return nil, diagnostic.New(diagnostic.Internal, "fork.build-failed",
			"构筑修改版编译器失败（退出状态 %d）", out.ExitCode).
			WithStage(diagnostic.StageToolchain).
			WithDetail(detail)
	}

	// 同步构筑编译型 Go 工具包装器（.work/bridge/toolexec），替代旧 /bin/sh 包装脚本。
	tmpToolexecFile, err := os.CreateTemp(workDir, ".toolexec-build-*")
	if err != nil {
		return nil, forkDiag("fork.output-unwritable", "无法在 %s 创建临时工具包装文件", workDir).WithDetail(err.Error())
	}
	tmpToolexec := tmpToolexecFile.Name()
	tmpToolexecFile.Close()
	os.Remove(tmpToolexec)
	defer os.Remove(tmpToolexec)

	toolexecArgs := []string{
		"-C", root,
		"build",
		"-trimpath",
		"-o", tmpToolexec,
		"./cmd/tynel-toolexec",
	}
	toolexecOut, err := runner.RunEnv(env, goBin, toolexecArgs...)
	if err != nil {
		return nil, forkDiag("fork.toolexec-launch-failed", "无法启动隔离 go 构筑工具包装器").WithDetail(err.Error())
	}
	if toolexecOut.ExitCode != 0 {
		detail := strings.TrimSpace(toolexecOut.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(toolexecOut.Stdout)
		}
		return nil, diagnostic.New(diagnostic.Internal, "fork.toolexec-build-failed",
			"构筑工具包装器失败（退出状态 %d）", toolexecOut.ExitCode).
			WithStage(diagnostic.StageToolchain).
			WithDetail(detail)
	}

	// 构建完成后复核锁定源码树与 SDK 未被修改。
	for target := range patchedMap {
		want := upstreamHashes["upstream/"+target]
		for label, base := range map[string]string{"锁定源码树": srcDir, "隔离 SDK": sdkDir} {
			got, err := sha256File(filepath.Join(base, filepath.FromSlash(target)))
			if err != nil || got != want {
				return nil, forkDiag("fork.upstream-mutated", "%s 中的 %s 在构筑期间发生变化", label, target)
			}
		}
	}

	// 计算戳记 sources：清单 + 补丁 + overlay 源 + 上游目标文件。
	sources := make(map[string]string, 1+len(manifest.Patches)+len(manifest.Overlays)+len(upstreamHashes))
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

	compilerSHA, err := sha256File(tmpOut)
	if err != nil {
		return nil, forkDiag("fork.output-unreadable", "无法读取构筑生成的编译器").WithDetail(err.Error())
	}
	toolexecSHA, err := sha256File(tmpToolexec)
	if err != nil {
		return nil, forkDiag("fork.output-unreadable", "无法读取构筑生成的工具包装器").WithDetail(err.Error())
	}
	compilerPath := filepath.Join(root, filepath.FromSlash(HostBinaryRelPath(ForkCompilerPath)))
	if err := os.Rename(tmpOut, compilerPath); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法发布编译器 %s", compilerPath).WithDetail(err.Error())
	}
	toolexecPath := filepath.Join(root, filepath.FromSlash(HostBinaryRelPath(ForkToolexecPath)))
	if err := os.Rename(tmpToolexec, toolexecPath); err != nil {
		return nil, forkDiag("fork.publish-failed", "无法发布工具包装器 %s", toolexecPath).WithDetail(err.Error())
	}

	stampPath := filepath.Join(root, filepath.FromSlash(ForkStampPath))
	st := ForkStamp{
		SchemaVersion:    ForkStampSchemaVersion,
		BuildMode:        ForkBuildModeOverlay,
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
		return nil, forkDiag("fork.stamp-write-failed", "无法写入编译器戳记 %s", stampPath).WithDetail(err.Error())
	}
	// 若此前处于 source-bootstrap 模式，恢复 toolchain.json 的 sdk 指向原官方隔离 SDK 并移除 seed-sdk。
	if hasSeed {
		restored := sdkInst
		restored.Kind = "sdk"
		nextInstalls := make([]Install, 0, len(report.Installs))
		nextInstalls = append(nextInstalls, restored)
		for _, inst := range report.Installs {
			if inst.Kind == "sdk" || inst.Kind == "seed-sdk" {
				continue
			}
			nextInstalls = append(nextInstalls, inst)
		}
		report.Installs = nextInstalls
		if err := writeJSONFile(reportPath, report); err != nil {
			return nil, forkDiag("fork.report-write-failed", "无法恢复准备报告 %s 至 overlay 模式", reportPath).WithDetail(err.Error())
		}
	}

	return &ForkBuildResult{
		CompilerPath:     compilerPath,
		ToolexecPath:     toolexecPath,
		StampPath:        stampPath,
		OverlayPath:      overlayPath,
		BuildMode:        ForkBuildModeOverlay,
		ToolchainVersion: manifest.ToolchainVersion,
		UpstreamVersion:  manifest.UpstreamGo.Version,
		CompilerSHA256:   compilerSHA,
		ToolexecSHA256:   toolexecSHA,
		PatchSetSHA256:   patchSetSHA,
	}, nil
}

// ForkTestOptions 是运行仓库内 Go Fork overlay 内部包单元测试的参数。
type ForkTestOptions struct {
	Root    string
	Verbose bool
	Stdout  io.Writer
	Stderr  io.Writer
	Runner  Runner
}

// TestForkPackages 通过 -overlay 与 go test -c 编译并执行所有带 *_test.go 的
// Fork overlay 内部包单元测试，不修改隔离 SDK 或锁定上游源码树。
func TestForkPackages(opts ForkTestOptions) ([]string, error) {
	if opts.Root == "" {
		return nil, forkDiag("fork.bad-root", "测试需要项目根目录")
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

	report, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
	if err != nil {
		return nil, err
	}
	sdkInst, ok := report.SDK()
	if !ok {
		return nil, forkDiag("fork.no-sdk", "准备报告里没有 SDK 记录；先运行 ./tools/toolchain/prep")
	}
	sdkDir, err := ResolvePath(root, sdkInst.Dir)
	if err != nil {
		return nil, err
	}
	hostTarget := report.Target
	if strings.TrimSpace(hostTarget) == "" {
		hostTarget = lock.Targets.Host
	}
	goBin, err := ResolveGoBin(root)
	if err != nil {
		return nil, err
	}
	env, err := controlledGoEnv(sdkDir, hostTarget)
	if err != nil {
		return nil, err
	}

	// 收集所有 overlay 文件以及同源目录中的 *_test.go 文件，并按目标包分组。
	replace := make(map[string]string, len(manifest.Overlays)+4)
	testPkgSet := make(map[string]bool)
	scannedDirs := make(map[string]bool)

	for _, ov := range manifest.Overlays {
		replace[filepath.Join(sdkDir, filepath.FromSlash(ov.Target))] = filepath.Join(root, filepath.FromSlash(ov.Source))

		srcDirRel := path.Dir(ov.Source)
		targetDirRel := path.Dir(ov.Target)
		key := srcDirRel + "->" + targetDirRel
		if scannedDirs[key] {
			continue
		}
		scannedDirs[key] = true

		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(srcDirRel)))
		if err != nil {
			return nil, forkDiag("fork.overlay-unreadable", "无法读取 overlay 目录 %s", srcDirRel).WithDetail(err.Error())
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			targetFile := path.Join(targetDirRel, entry.Name())
			replace[filepath.Join(sdkDir, filepath.FromSlash(targetFile))] = filepath.Join(root, filepath.FromSlash(srcDirRel), entry.Name())
			if strings.HasPrefix(targetDirRel, "src/") {
				testPkgSet[strings.TrimPrefix(targetDirRel, "src/")] = true
			}
		}
	}

	if len(testPkgSet) == 0 {
		return nil, forkDiag("fork.no-tests", "补丁清单对应的 overlay 目录中没有可执行的 *_test.go 文件")
	}

	pkgs := make([]string, 0, len(testPkgSet))
	for pkg := range testPkgSet {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	tmpDir, err := os.MkdirTemp("", "tynel-fork-test-")
	if err != nil {
		return nil, forkDiag("fork.stage-failed", "无法创建 Fork 测试临时目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(tmpDir)

	overlayPath := filepath.Join(tmpDir, "test-overlay.json")
	if err := writeJSONFile(overlayPath, struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: replace}); err != nil {
		return nil, forkDiag("fork.overlay-write-failed", "无法写入测试 overlay 文件").WithDetail(err.Error())
	}

	runner := opts.Runner
	if runner == nil {
		runner = Exec{}
	}
	tags := strings.Join(manifest.BuildTags, ",")

	for i, pkg := range pkgs {
		moduleDir := filepath.Join(sdkDir, "src")
		if strings.HasPrefix(pkg, "cmd/") {
			moduleDir = filepath.Join(sdkDir, "src", "cmd")
		}
		testBin := filepath.Join(tmpDir, HostBinaryRelPath(fmt.Sprintf("pkg-%d.test", i)))
		buildArgs := []string{
			"-C", moduleDir,
			"test",
			"-c",
			"-vet=off",
			"-tags", tags,
			"-overlay=" + overlayPath,
			"-o", testBin,
			pkg,
		}
		buildOut, err := runner.RunEnv(env, goBin, buildArgs...)
		if err != nil {
			return nil, forkDiag("fork.test-launch-failed", "无法启动隔离 go 编译 %s 单元测试", pkg).WithDetail(err.Error())
		}
		if buildOut.ExitCode != 0 {
			detail := strings.TrimSpace(buildOut.Stderr)
			if detail == "" {
				detail = strings.TrimSpace(buildOut.Stdout)
			}
			return nil, diagnostic.New(diagnostic.Internal, "fork.test-build-failed",
				"编译 Fork 内部包 %s 单元测试失败（退出状态 %d）", pkg, buildOut.ExitCode).
				WithStage(diagnostic.StageToolchain).
				WithDetail(detail)
		}

		runArgs := []string{}
		if opts.Verbose {
			runArgs = append(runArgs, "-test.v")
		}
		runOut, err := runner.RunEnv(env, testBin, runArgs...)
		if err != nil {
			return nil, forkDiag("fork.test-launch-failed", "无法执行 %s 单元测试二进制", pkg).WithDetail(err.Error())
		}
		if opts.Stdout != nil && runOut.Stdout != "" {
			io.WriteString(opts.Stdout, runOut.Stdout)
		}
		if opts.Stderr != nil && runOut.Stderr != "" {
			io.WriteString(opts.Stderr, runOut.Stderr)
		}
		if runOut.ExitCode != 0 {
			detail := strings.TrimSpace(runOut.Stderr)
			if detail == "" {
				detail = strings.TrimSpace(runOut.Stdout)
			}
			return nil, diagnostic.New(diagnostic.Internal, "fork.test-failed",
				"Fork 内部包 %s 单元测试失败（退出状态 %d）", pkg, runOut.ExitCode).
				WithStage(diagnostic.StageToolchain).
				WithDetail(detail)
		}
	}

	return pkgs, nil
}

// LoadForkStamp 读取并解析 .work/bridge/stamp.json。
func LoadForkStamp(path string) (*ForkStamp, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st ForkStamp
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func controlledGoEnv(sdkDir, target string) ([]string, error) {
	goos, goarch, ok := strings.Cut(target, "/")
	if !ok || goos == "" || goarch == "" || strings.ContainsAny(goarch, "/ ") {
		return nil, forkDiag("fork.bad-target", "锁定目标 %q 不是 GOOS/GOARCH 形式", target)
	}
	env := make([]string, 0, len(os.Environ())+8)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if key == "GOCACHE" {
			env = append(env, kv)
			continue
		}
		if strings.HasPrefix(key, "GO") || strings.HasPrefix(key, "CGO") || key == "GCFLAGS" || key == "CC" || key == "CXX" {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GOROOT="+sdkDir,
		"GOOS="+goos,
		"GOARCH="+goarch,
		"CGO_ENABLED=0",
		"GOFLAGS=",
		"GOTOOLCHAIN=local",
	), nil
}

func readGoVersion(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", fmt.Errorf("%s 为空", path)
	}
	return strings.TrimSpace(lines[0]), nil
}

func sha256File(path string) (string, error) {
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

func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func shortHash(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
