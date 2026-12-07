// Package toolchain 读取工具链锁文件与准备报告，并封装可替换的外部工具调用。
//
// 它只描述「锁定的是什么」和「怎么调用外部进程」，不决定编译器怎么用这些
// 工具。路径来自 01.01 的 .work/toolchain/toolchain.json，本包不重复推导
// 目录命名，避免与准备入口各自维护一套规则。
package toolchain

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// HostBinaryRelPath 在 Windows 宿主上为无后缀可执行路径补齐 .exe，Unix 上原样返回。
func HostBinaryRelPath(rel string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(rel), ".exe") {
		return rel + ".exe"
	}
	return rel
}

// HostTarget 返回当前运行宿主的 GOOS/GOARCH 标识。
func HostTarget() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// 仓库内的固定位置与工具链版本契约。
const (
	LockPath          = "tools/toolchain/go.lock.json"
	ReportPath        = ".work/toolchain/toolchain.json"
	ForkManifestPath  = "toolchain/go/patches/manifest.json"
	ForkPatchesDir    = "toolchain/go/patches"
	ToolchainVersion  = "tynel-toolchain/1"
	LockSchemaVersion = 2
)

// ToolNames 是当前锁定的外部工具名，顺序用于展示。
var ToolNames = []string{"go", "compile", "link", "asm"}

// LockPatch 是锁文件中登记的一条上游 Go 补丁记录。
type LockPatch struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// LockTarget 描述锁文件中登记的单个分级目标平台契约。
type LockTarget struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	BinaryFormat string `json:"binaryFormat"`
	CGOEnabled   string `json:"cgoEnabled"`
	Note         string `json:"note,omitempty"`
}

// LockFork 是锁文件中固定的 Go Fork 补丁集身份。
type LockFork struct {
	ToolchainVersion string      `json:"toolchainVersion"`
	Manifest         string      `json:"manifest"`
	PatchSetSHA256   string      `json:"patchSetSha256"`
	Patches          []LockPatch `json:"patches"`
}

// Lock 是锁文件中与命令行和 Fork 校验相关的部分。其余下载归档字段由准备入口
// 严格校验，这里只保留核心身份与 Fork 补丁集契约。
type Lock struct {
	SchemaVersion int `json:"schemaVersion"`
	Go            struct {
		Version      string `json:"version"`
		SourceTag    string `json:"sourceTag"`
		SourceCommit string `json:"sourceCommit"`
		License      string `json:"license"`
	} `json:"go"`
	Targets struct {
		Host     string       `json:"host"`
		Primary  string       `json:"primary"`
		Tier1    []LockTarget `json:"tier1,omitempty"`
		Tier2    []LockTarget `json:"tier2,omitempty"`
		Deferred []string     `json:"deferred"`
	} `json:"targets"`
	Bootstrap struct {
		MinimumGoVersion string `json:"minimumGoVersion"`
	} `json:"bootstrap"`
	Fork     LockFork `json:"fork"`
	Frontend struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Commit  string `json:"commit"`
		License string `json:"license"`
	} `json:"frontend"`
}

// Install 是一次已完成的准备。
type Install struct {
	Kind  string            `json:"kind"`
	Name  string            `json:"name"`
	Dir   string            `json:"dir"`
	Tools map[string]string `json:"tools"`
}

// Report 是准备入口写出的报告。
type Report struct {
	SchemaVersion int       `json:"schemaVersion"`
	LockedVersion string    `json:"lockedVersion"`
	Target        string    `json:"target"`
	Installs      []Install `json:"installs"`
}

// LoadLock 读取锁文件。找不到、格式非法或版本不支持都按环境缺失处理。
func LoadLock(path string) (*Lock, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, diagnostic.New(diagnostic.Environment, "lock.missing", "找不到锁文件 %s", path).
				WithStage(diagnostic.StageToolchain)
		}
		return nil, diagnostic.New(diagnostic.Environment, "lock.unreadable", "无法读取锁文件 %s", path).WithDetail(err.Error()).
			WithStage(diagnostic.StageToolchain)
	}
	var lock Lock
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "lock.invalid", "锁文件 %s 不是预期的 JSON 结构", path).WithDetail(err.Error()).
			WithStage(diagnostic.StageToolchain)
	}
	if lock.SchemaVersion != LockSchemaVersion {
		return nil, diagnostic.New(diagnostic.Environment, "lock.invalid",
			"锁文件 %s 的 schemaVersion 是 %d，本版本只认识 %d", path, lock.SchemaVersion, LockSchemaVersion).
			WithStage(diagnostic.StageToolchain)
	}
	if lock.Go.Version == "" || lock.Targets.Host == "" {
		return nil, diagnostic.New(diagnostic.Environment, "lock.incomplete", "锁文件 %s 缺少 go.version 或 targets.host", path).
			WithStage(diagnostic.StageToolchain)
	}
	if lock.Fork.ToolchainVersion == "" || lock.Fork.Manifest == "" || !isSHA256Hex(lock.Fork.PatchSetSHA256) || len(lock.Fork.Patches) == 0 {
		return nil, diagnostic.New(diagnostic.Environment, "lock.incomplete", "锁文件 %s 缺少合法的 fork 补丁集身份", path).
			WithStage(diagnostic.StageToolchain)
	}
	for _, p := range lock.Fork.Patches {
		if p.ID == "" || p.Path == "" || !isSHA256Hex(p.SHA256) {
			return nil, diagnostic.New(diagnostic.Environment, "lock.incomplete", "锁文件 %s 中的 fork.patches 条目 %q 缺少路径或合法 sha256", path, p.ID).
				WithStage(diagnostic.StageToolchain)
		}
	}
	return &lock, nil
}

// ResolveGoBin 按项目根下的准备报告定位隔离 Go 可执行文件，拒绝越出项目根的路径。
func ResolveGoBin(root string) (string, error) {
	report, err := LoadReport(filepath.Join(root, filepath.FromSlash(ReportPath)))
	if err != nil {
		return "", err
	}
	goPath, ok := report.Tool("go")
	if !ok {
		return "", diagnostic.New(diagnostic.Environment, "tool.not-recorded", "准备报告里没有工具 go；重新运行 ./tools/toolchain/prep").
			WithStage(diagnostic.StageToolchain)
	}
	resolved, err := ResolvePath(root, goPath)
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

// LoadReport 读取准备报告。报告不存在意味着还没运行准备入口。
func LoadReport(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, diagnostic.New(diagnostic.Environment, "toolchain.not-prepared", "工具链尚未准备：找不到 %s", path)
		}
		return nil, diagnostic.New(diagnostic.Environment, "toolchain.unreadable", "无法读取准备报告 %s", path).WithDetail(err.Error())
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "toolchain.invalid", "准备报告 %s 不是预期的 JSON 结构", path).WithDetail(err.Error())
	}
	if len(report.Installs) == 0 {
		return nil, diagnostic.New(diagnostic.Environment, "toolchain.incomplete", "准备报告 %s 没有安装记录", path)
	}
	return &report, nil
}

// SDK 返回当前激活的 SDK 安装记录（overlay 模式下为官方隔离 SDK，source-bootstrap 模式下为自举树）。
func (r *Report) SDK() (Install, bool) {
	for _, inst := range r.Installs {
		if inst.Kind == "sdk" {
			return inst, true
		}
	}
	return Install{}, false
}

// SeedSDK 返回自举前保留的原始锁定 SDK 记录（仅在 source-bootstrap 激活期间存在）。
func (r *Report) SeedSDK() (Install, bool) {
	for _, inst := range r.Installs {
		if inst.Kind == "seed-sdk" {
			return inst, true
		}
	}
	return Install{}, false
}

// Source 返回源码安装记录。
func (r *Report) Source() (Install, bool) {
	for _, inst := range r.Installs {
		if inst.Kind == "src" {
			return inst, true
		}
	}
	return Install{}, false
}

// Tool 返回某个工具在报告中的路径。
func (r *Report) Tool(name string) (string, bool) {
	for _, inst := range r.Installs {
		if path, ok := inst.Tools[name]; ok {
			return path, true
		}
	}
	return "", false
}

// FindRoot 从 start 向上查找项目根：含锁文件的目录。
func FindRoot(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(LockPath))); err == nil && !info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
