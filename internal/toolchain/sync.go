package toolchain

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ForkSyncOptions 是上游同步干跑检查（sync-check）的参数。
type ForkSyncOptions struct {
	Root        string
	UpstreamSrc string // 可选：指定候选或模拟漂移的上游 Go 源码树；为空时使用锁定的 .work/toolchain/go*-src
}

// SyncPatchStatus 记录单条补丁在候选上游源码树上的干跑结果。
type SyncPatchStatus struct {
	ID          string   `json:"id"`
	File        string   `json:"file"`
	Subsystem   string   `json:"subsystem"`
	TargetFiles []string `json:"targetFiles"`
	Status      string   `json:"status"` // "ok" | "missing-target" | "conflict"
	Conflict    string   `json:"conflict,omitempty"`
}

// SyncReport 是 ./tools/toolchain/sync-check 输出的上游同步演练报告。
type SyncReport struct {
	SchemaVersion    int               `json:"schemaVersion"`
	Status           string            `json:"status"` // "ok" | "failed"
	ToolchainVersion string            `json:"toolchainVersion"`
	LockedVersion    string            `json:"lockedVersion"`
	CandidateVersion string            `json:"candidateVersion"`
	UpstreamDir      string            `json:"upstreamDir"`
	PatchSetSHA256   string            `json:"patchSetSha256"`
	OverlayCount     int               `json:"overlayCount"`
	Patches          []SyncPatchStatus `json:"patches"`
}

// RunSyncCheck 校验补丁清单与锁文件一致性，并在独立临时目录对锁定或候选上游 Go 源码树
// 以零模糊上下文（-F 0）逐条干跑全部补丁，返回结构化报告；发现缺失目标或 hunk 冲突时
// 明确返回 fork.upstream-missing 或 fork.sync-conflict 诊断，不改动上游目录。
func RunSyncCheck(opts ForkSyncOptions) (*SyncReport, error) {
	if opts.Root == "" {
		return nil, forkDiag("fork.bad-root", "同步检查需要项目根目录")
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

	upstreamDir := ""
	usingLockedSrc := false
	if strings.TrimSpace(opts.UpstreamSrc) != "" {
		upstreamDir, err = filepath.Abs(opts.UpstreamSrc)
		if err != nil {
			return nil, forkDiag("fork.upstream-invalid", "无法解析候选上游源码路径 %q", opts.UpstreamSrc).WithDetail(err.Error())
		}
		info, err := os.Stat(upstreamDir)
		if err != nil || !info.IsDir() {
			return nil, forkDiag("fork.upstream-invalid", "候选上游源码目录 %s 不存在或不是目录", upstreamDir)
		}
	} else {
		usingLockedSrc = true
		report, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
		if err != nil {
			return nil, err
		}
		srcInst, ok := report.Source()
		if !ok {
			return nil, forkDiag("fork.no-source", "准备报告里没有上游 Go 源码记录；先运行 ./tools/toolchain/prep")
		}
		upstreamDir, err = ResolvePath(root, srcInst.Dir)
		if err != nil {
			return nil, err
		}
	}

	candidateVer := "unknown"
	if v, err := readGoVersion(filepath.Join(upstreamDir, "VERSION")); err == nil {
		candidateVer = v
	} else if usingLockedSrc {
		return nil, forkDiag("fork.upstream-invalid", "无法读取锁定源码树 VERSION").WithDetail(err.Error())
	}
	if usingLockedSrc && candidateVer != lock.Go.Version {
		return nil, forkDiag("fork.upstream-mismatch",
			"锁定源码树 %s 的版本为 %q，与锁文件 %q 不符", upstreamDir, candidateVer, lock.Go.Version)
	}

	patchBin, err := exec.LookPath("patch")
	if err != nil {
		return nil, forkDiag("fork.patch-tool-missing", "找不到系统 patch 工具").WithDetail(err.Error())
	}

	stageDir, err := os.MkdirTemp("", "tynel-sync-check-")
	if err != nil {
		return nil, forkDiag("fork.stage-failed", "无法创建同步检查临时目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(stageDir)

	rejDir, err := os.MkdirTemp("", "tynel-sync-rej-")
	if err != nil {
		return nil, forkDiag("fork.stage-failed", "无法创建同步检查拒绝日志目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(rejDir)

	rep := &SyncReport{
		SchemaVersion:    1,
		Status:           "ok",
		ToolchainVersion: manifest.ToolchainVersion,
		LockedVersion:    lock.Go.Version,
		CandidateVersion: candidateVer,
		UpstreamDir:      upstreamDir,
		PatchSetSHA256:   patchSetSHA,
		OverlayCount:     len(manifest.Overlays),
		Patches:          make([]SyncPatchStatus, 0, len(manifest.Patches)),
	}

	// 预先复制所有补丁声明的目标文件到临时目录，逐条报告缺失或冲突。
	targetSet := make(map[string]bool)
	stagedTargets := make(map[string]bool)
	var firstErr error

	for _, p := range manifest.Patches {
		ps := SyncPatchStatus{
			ID:          p.ID,
			File:        p.File,
			Subsystem:   p.Subsystem,
			TargetFiles: append([]string(nil), p.TargetFiles...),
			Status:      "ok",
		}
		missing := make([]string, 0)
		for _, target := range p.TargetFiles {
			targetSet[target] = true
			if stagedTargets[target] {
				continue
			}
			srcPath := filepath.Join(upstreamDir, filepath.FromSlash(target))
			data, rerr := os.ReadFile(srcPath)
			if rerr != nil {
				missing = append(missing, target)
				continue
			}
			dstPath := filepath.Join(stageDir, filepath.FromSlash(target))
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return nil, forkDiag("fork.stage-failed", "无法创建暂存目录 %s", filepath.Dir(dstPath)).WithDetail(err.Error())
			}
			if err := os.WriteFile(dstPath, data, 0o644); err != nil {
				return nil, forkDiag("fork.stage-failed", "无法写入暂存文件 %s", dstPath).WithDetail(err.Error())
			}
			stagedTargets[target] = true
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			ps.Status = "missing-target"
			ps.Conflict = "候选上游源码树缺少目标文件：" + strings.Join(missing, ", ")
			rep.Status = "failed"
			rep.Patches = append(rep.Patches, ps)
			if firstErr == nil {
				firstErr = forkDiag("fork.upstream-missing",
					"补丁 %s（%s）的目标文件在 %s 中不存在：%s", p.ID, p.File, upstreamDir, strings.Join(missing, ", "))
			}
			continue
		}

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
		out, perr := cmd.CombinedOutput()
		if perr != nil {
			detail := strings.TrimSpace(string(out))
			if rej, rerr := os.ReadFile(rejPath); rerr == nil && len(rej) > 0 {
				if detail != "" {
					detail += "\n"
				}
				detail += strings.TrimSpace(string(rej))
			}
			if detail == "" {
				detail = perr.Error()
			}
			ps.Status = "conflict"
			ps.Conflict = detail
			rep.Status = "failed"
			rep.Patches = append(rep.Patches, ps)
			if firstErr == nil {
				firstErr = forkDiag("fork.sync-conflict",
					"补丁 %s（%s，目标 %s）在候选上游源码树 %s 上发生冲突",
					p.ID, p.File, strings.Join(p.TargetFiles, ", "), upstreamDir).
					WithDetail(detail)
			}
			continue
		}
		rep.Patches = append(rep.Patches, ps)
	}

	if firstErr != nil {
		return rep, firstErr
	}

	// 确认补丁没有生成未在 targetFiles 中声明的额外文件。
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
		rep.Status = "failed"
		return rep, err
	}

	return rep, nil
}
