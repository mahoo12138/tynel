package toolchain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// 工具链快照与运行时目录契约常量。
const (
	SnapshotSchemaVersion = 1
	DefaultBackendName    = "gofork"
	BuildModeUnbuilt      = "unbuilt"
	SupportDir            = "bridge/go/support"
	RuntimeDir            = "runtime"
)

// SnapshotUpstreamGo 是快照中记录的上游 Go 基线身份。
type SnapshotUpstreamGo struct {
	Version      string `json:"version"`
	SourceTag    string `json:"sourceTag"`
	SourceCommit string `json:"sourceCommit"`
	License      string `json:"license"`
}

// SnapshotFrontend 是快照中记录的前端基线身份。
type SnapshotFrontend struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	License string `json:"license"`
}

// SnapshotPatch 是快照中记录的单条补丁元信息。
type SnapshotPatch struct {
	ID               string   `json:"id"`
	File             string   `json:"file"`
	Subsystem        string   `json:"subsystem"`
	TargetFiles      []string `json:"targetFiles"`
	UpstreamStrategy string   `json:"upstreamStrategy"`
	SHA256           string   `json:"sha256"`
}

// SnapshotOverlay 是快照中记录的单条 overlay 映射。
type SnapshotOverlay struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Subsystem string `json:"subsystem"`
}

// SnapshotFork 汇总补丁清单、规范摘要与映射列表。
type SnapshotFork struct {
	Manifest       string            `json:"manifest"`
	PatchSetSHA256 string            `json:"patchSetSha256"`
	BuildTags      []string          `json:"buildTags"`
	Patches        []SnapshotPatch   `json:"patches"`
	Overlays       []SnapshotOverlay `json:"overlays"`
}

// SnapshotRuntime 汇总固定支持入口与分层运行时目录的契约身份。
type SnapshotRuntime struct {
	SupportDir string `json:"supportDir"`
	RuntimeDir string `json:"runtimeDir"`
	SHA256     string `json:"sha256"`
	ABI        string `json:"abi"`
}

// SnapshotStdlib 汇总与当前工具链绑定的标准库与 Native ABI 契约。
type SnapshotStdlib struct {
	Version      string `json:"version"`
	Digest       string `json:"digest"`
	NativeABI    string `json:"nativeABI"`
	NativeDigest string `json:"nativeDigest"`
}

// SnapshotTools 列出逻辑工具路由角色与项目内相对位置，不含机器绝对路径。
type SnapshotTools struct {
	Go       string `json:"go"`
	Compile  string `json:"compile"`
	Link     string `json:"link"`
	Asm      string `json:"asm"`
	Toolexec string `json:"toolexec"`
}

// SnapshotTarget 描述工具链快照内登记的目标平台条目。
type SnapshotTarget struct {
	Name         string `json:"name"`
	Tier         int    `json:"tier"`
	Status       string `json:"status"`
	BinaryFormat string `json:"binaryFormat"`
	HostRunnable bool   `json:"hostRunnable"`
}

// Snapshot 是 tynel dump toolchain 输出的确定性工具链契约快照（tynel-toolchain/1）。
// 它刻意不包含机器绝对路径和构建时间戳，以便跨目录与黄金快照逐字节复核。
type Snapshot struct {
	SchemaVersion    int                `json:"schemaVersion"`
	Version          string             `json:"version"`
	Target           string             `json:"target"`
	SupportedTargets []SnapshotTarget   `json:"supportedTargets,omitempty"`
	DeferredTargets  []string           `json:"deferredTargets"`
	Backend          string             `json:"backend"`
	BuildMode        string             `json:"buildMode"`
	UpstreamGo      SnapshotUpstreamGo `json:"upstreamGo"`
	Frontend        SnapshotFrontend   `json:"frontend"`
	Fork            SnapshotFork       `json:"fork"`
	Runtime         SnapshotRuntime    `json:"runtime"`
	Stdlib          SnapshotStdlib     `json:"stdlib"`
	Tools           SnapshotTools      `json:"tools"`
}

// RuntimeHash 汇总固定支持入口（bridge/go/support）与分层运行时目录（runtime，
// 跳过 *_test.go）的稳定内容哈希。跳过测试文件确保开发树与密封发行目录得到
// 一致的 runtimeSha256，且修改单测不扰动构建身份或工具链快照。
func RuntimeHash(root string) (string, error) {
	supportDir := filepath.Join(root, filepath.FromSlash(SupportDir))
	runtimeDir := filepath.Join(root, filepath.FromSlash(RuntimeDir))
	var lines []string
	walk := func(prefix, dir string, skipTests bool) error {
		return filepath.WalkDir(dir, func(filePath string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if skipTests && strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(dir, filePath)
			if err != nil {
				return err
			}
			sum, err := sha256File(filePath)
			if err != nil {
				return err
			}
			lines = append(lines, prefix+"/"+filepath.ToSlash(rel)+"\x00"+sum)
			return nil
		})
	}
	if err := walk(SupportDir, supportDir, false); err != nil {
		return "", err
	}
	if err := walk(RuntimeDir, runtimeDir, true); err != nil {
		return "", err
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, line := range lines {
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BuildSnapshot 基于项目根下的锁文件 v2、补丁清单、运行时源码与可选构筑戳记
// 构造规范化的 tynel-toolchain/1 快照。
func BuildSnapshot(root string) (*Snapshot, error) {
	if strings.TrimSpace(root) == "" {
		return nil, forkDiag("toolchain.bad-root", "工具链快照需要项目根目录")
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
	runtimeSHA, err := RuntimeHash(root)
	if err != nil {
		return nil, forkDiag("toolchain.no-runtime", "无法计算固定支持与运行时目录（%s / %s）摘要", SupportDir, RuntimeDir).
			WithDetail(err.Error())
	}

	buildMode := BuildModeUnbuilt
	if st, err := LoadForkStamp(filepath.Join(root, filepath.FromSlash(ForkStampPath))); err == nil {
		if st.SchemaVersion == ForkStampSchemaVersion && strings.TrimSpace(st.BuildMode) != "" {
			buildMode = st.BuildMode
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, forkDiag("toolchain.bad-stamp", "无法解析构筑戳记 %s", ForkStampPath).WithDetail(err.Error())
	}

	patches := make([]SnapshotPatch, 0, len(manifest.Patches))
	for _, p := range manifest.Patches {
		patches = append(patches, SnapshotPatch{
			ID:               p.ID,
			File:             p.File,
			Subsystem:        p.Subsystem,
			TargetFiles:      append([]string(nil), p.TargetFiles...),
			UpstreamStrategy: p.UpstreamStrategy,
			SHA256:           p.SHA256,
		})
	}
	overlays := make([]SnapshotOverlay, 0, len(manifest.Overlays))
	for _, ov := range manifest.Overlays {
		overlays = append(overlays, SnapshotOverlay{
			Source:    ov.Source,
			Target:    ov.Target,
			Subsystem: ov.Subsystem,
		})
	}
	deferred := append([]string(nil), lock.Targets.Deferred...)
	if deferred == nil {
		deferred = []string{}
	}
	matrix := lock.TargetMatrix()
	supportedTargets := make([]SnapshotTarget, 0, len(matrix))
	for _, item := range matrix {
		supportedTargets = append(supportedTargets, SnapshotTarget{
			Name:         item.Name,
			Tier:         item.Tier,
			Status:       item.Status,
			BinaryFormat: item.BinaryFormat,
			HostRunnable: item.HostRunnable,
		})
	}

	return &Snapshot{
		SchemaVersion:    SnapshotSchemaVersion,
		Version:          lock.Fork.ToolchainVersion,
		Target:           lock.Targets.Host,
		SupportedTargets: supportedTargets,
		DeferredTargets:  deferred,
		Backend:          DefaultBackendName,
		BuildMode:        buildMode,
		UpstreamGo: SnapshotUpstreamGo{
			Version:      lock.Go.Version,
			SourceTag:    lock.Go.SourceTag,
			SourceCommit: lock.Go.SourceCommit,
			License:      lock.Go.License,
		},
		Frontend: SnapshotFrontend{
			Name:    lock.Frontend.Name,
			Version: lock.Frontend.Version,
			Commit:  lock.Frontend.Commit,
			License: lock.Frontend.License,
		},
		Fork: SnapshotFork{
			Manifest:       lock.Fork.Manifest,
			PatchSetSHA256: lock.Fork.PatchSetSHA256,
			BuildTags:      append([]string(nil), manifest.BuildTags...),
			Patches:        patches,
			Overlays:       overlays,
		},
		Runtime: SnapshotRuntime{
			SupportDir: SupportDir,
			RuntimeDir: RuntimeDir,
			SHA256:     runtimeSHA,
			ABI:        abi.VersionString(),
		},
		Stdlib: SnapshotStdlib{
			Version:      stdlib.VersionString(),
			Digest:       stdlib.Digest(),
			NativeABI:    natives.VersionString(),
			NativeDigest: natives.Digest(),
		},
		Tools: SnapshotTools{
			Go:       "sdk/bin/go",
			Compile:  ForkCompilerPath,
			Link:     "sdk/pkg/tool/link",
			Asm:      "sdk/pkg/tool/asm",
			Toolexec: ForkToolexecPath,
		},
	}, nil
}

// EncodeSnapshot 将 tynel-toolchain/1 快照编码为带末尾换行的缩进 JSON。
func EncodeSnapshot(root string) ([]byte, error) {
	snap, err := BuildSnapshot(root)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "toolchain.encode-failed", "无法序列化工具链快照").
			WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	return append(data, '\n'), nil
}
