// Command release-manifest 生成并校验 Tynel 统一 Release Manifest（docs/release-manifest.json），
// 并直接从该机器可读真源同步 README.md、LANGUAGE.md、ROADMAP.md、compatibility.md 与
// release-v1-freeze.md 中的版本状态区块，彻底消除人工维护造成的文档基线漂移。
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	checkOnly := flag.Bool("check", false, "校验 docs/release-manifest.json 与全部受管文档是否与当前源码零漂移")
	stampHead := flag.Bool("stamp-head", false, "将 compiler.gitSha 更新为当前仓库 HEAD 提交 SHA")
	gitSHA := flag.String("git-sha", "", "显式指定 40 位 compiler.gitSha（用于发布流水线）")
	printJSON := flag.Bool("json", false, "仅将采集到的 Release Manifest JSON 输出到标准输出，不写盘")
	rootFlag := flag.String("root", ".", "仓库根目录")
	flag.Parse()

	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}

	manifest, err := BuildManifest(root, BuildOptions{
		StampHead: *stampHead,
		GitSHA:    *gitSHA,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}
	if err := VerifyGitSHA(root, manifest); err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}

	jsonBytes, err := FormatJSON(manifest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}

	if *printJSON {
		os.Stdout.Write(jsonBytes)
		return
	}

	outPath := filepath.Join(root, filepath.FromSlash(manifestOutRelPath))

	if *checkOnly {
		got, err := os.ReadFile(outPath)
		if err != nil || !bytes.Equal(got, jsonBytes) {
			fmt.Fprintf(os.Stderr, "release-manifest --check: %s 存在漂移，请运行 `go run ./tools/release-manifest` 同步\n", manifestOutRelPath)
			os.Exit(1)
		}
		if err := SyncDocs(root, manifest, true); err != nil {
			fmt.Fprintf(os.Stderr, "release-manifest --check: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("OK: %s（%s %s / %s / %s / %s / %d stdlib modules / %d backends）及 5 份受管文档全部零漂移\n",
			manifestOutRelPath,
			manifest.Compiler.Name, manifest.Compiler.Version, manifest.Compiler.Stage,
			manifest.NIR.ContractVersion, manifest.RuntimeABI.Latest,
			manifest.StandardLibrary.ModuleCount, len(manifest.Backends))
		return
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, jsonBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}
	if err := SyncDocs(root, manifest, false); err != nil {
		fmt.Fprintf(os.Stderr, "release-manifest: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s 并同步 5 份受管文档（%s %s / %s / %s / %s / git=%s）\n",
		manifestOutRelPath,
		manifest.Compiler.Name, manifest.Compiler.Version, manifest.Compiler.Stage,
		manifest.NIR.ContractVersion, manifest.RuntimeABI.Latest, manifest.Compiler.GitShortSHA)
}
