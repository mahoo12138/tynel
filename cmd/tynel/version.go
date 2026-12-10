package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// version 与 commit 由 tools/build 用 -ldflags 注入；直接 go build 时保留默认值。
var (
	version = "dev"
	commit  = "none"
)

type versionJSON struct {
	Version          string   `json:"version"`
	Commit           string   `json:"commit"`
	Target           string   `json:"target,omitempty"`
	CrossTargets     []string `json:"crossTargets,omitempty"`
	ToolchainVersion string   `json:"toolchainVersion,omitempty"`
	BuildMode        string   `json:"buildMode,omitempty"`
	NIRSchema        int      `json:"nirSchema"`
	NIRContract      string   `json:"nirContract"`
	RuntimeABI       string   `json:"runtimeABI"`
	RuntimeABIV2     string   `json:"runtimeABIV2"`
	RuntimeABIV3     string   `json:"runtimeABIV3"`
	RuntimeABIV4     string   `json:"runtimeABIV4"`
	NativeABI        string   `json:"nativeABI"`
	StdlibVersion    string   `json:"stdlibVersion"`
	StdlibModules    int      `json:"stdlibModules"`
	StdlibDigest     string   `json:"stdlibDigest"`
	Prepared         bool     `json:"prepared"`
}

// version 显示程序版本、目标平台和锁定的工具链身份。支持 --json 机器可读输出。
func (a *app) version(args []string) error {
	asJSON := false
	for _, arg := range args {
		if arg == "--json" {
			asJSON = true
			continue
		}
		return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "version 不接受参数：%q", arg)
	}
	if asJSON {
		out := versionJSON{
			Version:       version,
			Commit:        commit,
			NIRSchema:     nir.SchemaVersion,
			NIRContract:   nir.ContractVersion,
			RuntimeABI:    abi.VersionString(),
			RuntimeABIV2:  abi.VersionV2String(),
			RuntimeABIV3:  abi.VersionV3String(),
			RuntimeABIV4:  abi.VersionV4String(),
			NativeABI:     natives.VersionString(),
			StdlibVersion: stdlib.VersionString(),
			StdlibModules: len(stdlib.Modules()),
			StdlibDigest:  stdlib.Digest(),
		}
		if a.hasRoot {
			lockPath := filepath.Join(a.root, filepath.FromSlash(toolchain.LockPath))
			if lock, err := toolchain.LoadLock(lockPath); err == nil {
				out.Target = lock.Targets.Host
				out.ToolchainVersion = lock.Fork.ToolchainVersion
				for _, item := range lock.Targets.Tier2 {
					out.CrossTargets = append(out.CrossTargets, item.Name)
				}
			}
			out.BuildMode = toolchain.BuildModeUnbuilt
			if st, err := toolchain.LoadForkStamp(filepath.Join(a.root, filepath.FromSlash(toolchain.ForkStampPath))); err == nil &&
				st.SchemaVersion == toolchain.ForkStampSchemaVersion && st.BuildMode != "" {
				out.BuildMode = st.BuildMode
			}
			if report, err := toolchain.LoadReport(filepath.Join(a.root, filepath.FromSlash(toolchain.ReportPath))); err == nil {
				if _, ok := report.SDK(); ok {
					out.Prepared = true
				}
			}
		}
		enc := json.NewEncoder(a.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	fmt.Fprintf(a.stdout, "tynel %s (commit %s)\n", version, commit)
	if !a.hasRoot {
		fmt.Fprintln(a.stdout, "  目标平台    未知（不在项目目录内，找不到 tools/toolchain/go.lock.json）")
		return nil
	}
	lockPath := filepath.Join(a.root, filepath.FromSlash(toolchain.LockPath))
	lock, err := toolchain.LoadLock(lockPath)
	if err != nil {
		return err
	}
	buildMode := toolchain.BuildModeUnbuilt
	if st, err := toolchain.LoadForkStamp(filepath.Join(a.root, filepath.FromSlash(toolchain.ForkStampPath))); err == nil &&
		st.SchemaVersion == toolchain.ForkStampSchemaVersion && st.BuildMode != "" {
		buildMode = st.BuildMode
	}
	runtimePart := ""
	if runtimeSHA, err := toolchain.RuntimeHash(a.root); err == nil {
		runtimePart = fmt.Sprintf("，运行时 %s", shortSHA(runtimeSHA))
	}
	fmt.Fprintf(a.stdout, "  目标平台    %s\n", lock.Targets.Host)
	if len(lock.Targets.Tier2) > 0 {
		tier2Names := make([]string, 0, len(lock.Targets.Tier2))
		for _, item := range lock.Targets.Tier2 {
			tier2Names = append(tier2Names, item.Name)
		}
		fmt.Fprintf(a.stdout, "  交叉目标    %s（Tier 2，仅交叉编译验证）\n", strings.Join(tier2Names, "、"))
	}
	fmt.Fprintf(a.stdout, "  工具链版本  %s（模式 %s，补丁集 %s%s）\n",
		lock.Fork.ToolchainVersion, buildMode, shortSHA(lock.Fork.PatchSetSHA256), runtimePart)
	fmt.Fprintf(a.stdout, "  工具链      %s（提交 %s，%s）\n", lock.Go.Version, shortSHA(lock.Go.SourceCommit), lock.Go.License)
	if lock.Frontend.Name != "" {
		fmt.Fprintf(a.stdout, "  前端        %s %s（提交 %s，%s）\n", lock.Frontend.Name, lock.Frontend.Version, shortSHA(lock.Frontend.Commit), lock.Frontend.License)
	} else {
		fmt.Fprintln(a.stdout, "  前端        未记录")
	}
	fmt.Fprintf(a.stdout, "  标准库      %s（%d 个模块，摘要 %s，%s / %s）\n",
		stdlib.VersionString(), len(stdlib.Modules()), shortSHA(stdlib.Digest()), abi.VersionString(), natives.VersionString())
	fmt.Fprintf(a.stdout, "  锁文件      %s\n", toolchain.LockPath)
	if report, err := toolchain.LoadReport(filepath.Join(a.root, filepath.FromSlash(toolchain.ReportPath))); err == nil {
		if sdk, ok := report.SDK(); ok {
			fmt.Fprintf(a.stdout, "  准备状态    已准备（%s）\n", sdk.Name)
			return nil
		}
	}
	fmt.Fprintf(a.stdout, "  准备状态    未准备（运行 ./tools/toolchain/prep）\n")
	return nil
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	if sha == "" {
		return "未知"
	}
	return sha
}
