package toolchain

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
)

// TargetsSnapshotSchemaVersion 是 tynel dump targets 的 JSON 契约版本。
const TargetsSnapshotSchemaVersion = 1

// TargetInfo 描述单个受支持目标平台的验证等级、格式与可运行性。
type TargetInfo struct {
	Name         string `json:"name"`
	GOOS         string `json:"goos"`
	GOARCH       string `json:"goarch"`
	Tier         int    `json:"tier"`
	Status       string `json:"status"`
	BinaryFormat string `json:"binaryFormat"`
	CGOEnabled   string `json:"cgoEnabled"`
	HostRunnable bool   `json:"hostRunnable"`
	Note         string `json:"note,omitempty"`
}

// TargetsSnapshot 是 tynel dump targets 输出的确定性跨平台目标矩阵快照。
type TargetsSnapshot struct {
	SchemaVersion    int          `json:"schemaVersion"`
	ToolchainVersion string       `json:"toolchainVersion"`
	Host             string       `json:"host"`
	Primary          string       `json:"primary"`
	Targets          []TargetInfo `json:"targets"`
	Deferred         []string     `json:"deferred"`
}

// TargetMatrix 返回锁文件中声明的分级目标平台列表；若旧版测试锁文件未填写
// tier1/tier2，则退回仅包含 primary 主目标的单条 Tier 1 矩阵。
func (l *Lock) TargetMatrix() []TargetInfo {
	if l == nil {
		return nil
	}
	makeInfo := func(raw LockTarget, tier int) TargetInfo {
		goos, goarch, _ := strings.Cut(raw.Name, "/")
		spec, hasSpec := natives.LookupTarget(raw.Name)
		format := raw.BinaryFormat
		if format == "" && hasSpec {
			format = spec.BinaryFormat
		}
		cgo := raw.CGOEnabled
		if cgo == "" {
			cgo = "0"
		}
		status := raw.Status
		if status == "" {
			if tier == natives.TargetTier1 {
				status = natives.StatusCompileAndRunVerified
			} else {
				status = natives.StatusCrossCompileVerified
			}
		}
		hostRunnable := tier == natives.TargetTier1 && raw.Name == l.Targets.Host
		note := raw.Note
		if note == "" && hasSpec {
			note = spec.Note
		}
		return TargetInfo{
			Name:         raw.Name,
			GOOS:         goos,
			GOARCH:       goarch,
			Tier:         tier,
			Status:       status,
			BinaryFormat: format,
			CGOEnabled:   cgo,
			HostRunnable: hostRunnable,
			Note:         note,
		}
	}

	if len(l.Targets.Tier1) > 0 || len(l.Targets.Tier2) > 0 {
		out := make([]TargetInfo, 0, len(l.Targets.Tier1)+len(l.Targets.Tier2))
		for _, item := range l.Targets.Tier1 {
			out = append(out, makeInfo(item, natives.TargetTier1))
		}
		for _, item := range l.Targets.Tier2 {
			// Tier 2 目标按契约绝不允许被标为可宿主实机运行或实机通过。
			info := makeInfo(item, natives.TargetTier2)
			info.HostRunnable = false
			info.Status = natives.StatusCrossCompileVerified
			out = append(out, info)
		}
		return out
	}

	primary := l.Targets.Primary
	if primary == "" {
		primary = l.Targets.Host
	}
	if primary == "" {
		return nil
	}
	return []TargetInfo{makeInfo(LockTarget{Name: primary}, natives.TargetTier1)}
}

// LookupTarget 按规范名查询目标平台信息。
func (l *Lock) LookupTarget(name string) (TargetInfo, bool) {
	trimmed := strings.TrimSpace(name)
	for _, item := range l.TargetMatrix() {
		if item.Name == trimmed {
			return item, true
		}
	}
	return TargetInfo{}, false
}

// TargetNames 返回矩阵中所有目标名称列表。
func (l *Lock) TargetNames() []string {
	matrix := l.TargetMatrix()
	out := make([]string, len(matrix))
	for i, item := range matrix {
		out[i] = item.Name
	}
	return out
}

// BuildTargetsSnapshot 基于项目根下锁文件与 compiler/natives 单一真相源构造目标矩阵快照。
func BuildTargetsSnapshot(root string) (*TargetsSnapshot, error) {
	if strings.TrimSpace(root) == "" {
		return nil, forkDiag("toolchain.bad-root", "目标矩阵快照需要项目根目录")
	}
	lock, err := LoadLock(filepath.Join(root, filepath.FromSlash(LockPath)))
	if err != nil {
		return nil, err
	}
	matrix := lock.TargetMatrix()
	if err := verifyTargetMatrixMatchesNatives(lock, matrix); err != nil {
		return nil, err
	}
	deferred := append([]string(nil), lock.Targets.Deferred...)
	if deferred == nil {
		deferred = []string{}
	}
	primary := lock.Targets.Primary
	if primary == "" {
		primary = lock.Targets.Host
	}
	return &TargetsSnapshot{
		SchemaVersion:    TargetsSnapshotSchemaVersion,
		ToolchainVersion: lock.Fork.ToolchainVersion,
		Host:             lock.Targets.Host,
		Primary:          primary,
		Targets:          matrix,
		Deferred:         deferred,
	}, nil
}

func verifyTargetMatrixMatchesNatives(lock *Lock, matrix []TargetInfo) error {
	if len(lock.Targets.Tier1) == 0 && len(lock.Targets.Tier2) == 0 {
		return nil
	}
	specs := natives.SupportedTargets()
	if len(matrix) != len(specs) {
		return forkDiag("toolchain.target-mismatch",
			"锁文件登记了 %d 个分级目标，与 compiler/natives 契约 %d 个不一致", len(matrix), len(specs))
	}
	for _, info := range matrix {
		spec, ok := natives.LookupTarget(info.Name)
		if !ok {
			return forkDiag("toolchain.target-mismatch",
				"锁文件目标 %s 未在 compiler/natives 注册", info.Name)
		}
		if info.Tier != spec.Tier || info.Status != spec.Status ||
			info.BinaryFormat != spec.BinaryFormat || info.CGOEnabled != spec.CGOEnabled {
			return forkDiag("toolchain.target-mismatch",
				"锁文件目标 %s（tier=%d status=%s format=%s cgo=%s）与 compiler/natives 契约（%d/%s/%s/%s）不一致",
				info.Name, info.Tier, info.Status, info.BinaryFormat, info.CGOEnabled,
				spec.Tier, spec.Status, spec.BinaryFormat, spec.CGOEnabled)
		}
	}
	return nil
}

// EncodeTargetsSnapshot 将目标平台矩阵快照序列化为确定性缩进 JSON（带末尾换行）。
func EncodeTargetsSnapshot(root string) ([]byte, error) {
	snap, err := BuildTargetsSnapshot(root)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "toolchain.encode-failed", "无法序列化目标矩阵快照").
			WithStage(diagnostic.StageToolchain).WithDetail(err.Error())
	}
	return append(data, '\n'), nil
}
