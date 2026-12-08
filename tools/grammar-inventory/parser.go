package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type toolchainLockFile struct {
	Frontend struct {
		Repository string `json:"repository"`
		Version    string `json:"version"`
		Commit     string `json:"commit"`
	} `json:"frontend"`
}

type preparedFrontendStamp struct {
	Frontend struct {
		Version      string `json:"version"`
		VersionStamp string `json:"versionStamp"`
	} `json:"frontend"`
}

// loadLockProvenance 从仓库锁文件 tools/toolchain/go.lock.json 读取上游基线定义。
func loadLockProvenance(root string) (UpstreamProvenance, error) {
	lockPath := filepath.Join(root, filepath.FromSlash(lockFileRelPath))
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return UpstreamProvenance{}, fmt.Errorf("无法读取工具链锁文件 %s: %w", lockFileRelPath, err)
	}
	var lf toolchainLockFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return UpstreamProvenance{}, fmt.Errorf("解析锁文件 %s 失败: %w", lockFileRelPath, err)
	}
	if lf.Frontend.Repository == "" || lf.Frontend.Version == "" || lf.Frontend.Commit == "" {
		return UpstreamProvenance{}, fmt.Errorf("锁文件 %s 缺少 frontend repository/version/commit 字段", lockFileRelPath)
	}
	return UpstreamProvenance{
		Repo:   lf.Frontend.Repository,
		Tag:    lf.Frontend.Version,
		Commit: lf.Frontend.Commit,
	}, nil
}

// loadUpstreamKinds 加载上游 TypeScript ast.Kind 列表并校验来源溯源。
//
// 默认严格模式（BaselineOnly=false）强制要求 .work/frontend/typescript-go/internal/ast/kind_generated.go
// 存在，并校验其 SHA-256 与上游提交戳（frontend.json 或 .git HEAD），绝不静默回退到输出 JSON。
// 仅在显式开启 BaselineOnly=true（--baseline-only）时允许离线读取已提交基线。
func loadUpstreamKinds(root string, opts BuildOptions) ([]UpstreamKind, UpstreamProvenance, error) {
	prov, err := loadLockProvenance(root)
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}

	if opts.BaselineOnly {
		return loadBaselineOnlyKinds(root, prov)
	}

	upstreamDir := filepath.Join(root, ".work", "frontend", "typescript-go")
	kindPath := filepath.Join(upstreamDir, "internal", "ast", "kind_generated.go")
	data, err := os.ReadFile(kindPath)
	if err != nil {
		return nil, UpstreamProvenance{}, fmt.Errorf(
			"严格审计模式缺少上游源码 %s（请先运行 ./tools/toolchain/prep --frontend-only，或在离线场景显式使用 --baseline-only）: %w",
			kindPath, err,
		)
	}

	if err := verifyUpstreamCommit(root, upstreamDir, prov.Commit); err != nil {
		return nil, UpstreamProvenance{}, err
	}

	sum := sha256.Sum256(data)
	gotSHA := hex.EncodeToString(sum[:])
	if gotSHA != expectedKindGeneratedSHA256 {
		return nil, UpstreamProvenance{}, fmt.Errorf(
			"上游 kind_generated.go SHA-256 漂移：实测 %s，期望 %s（若已升级 typescript-go 版本，请先审计变更并更新 expectedKindGeneratedSHA256）",
			gotSHA, expectedKindGeneratedSHA256,
		)
	}

	kinds, err := parseKindGeneratedGo(string(data))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	prov.KindSHA256 = gotSHA
	prov.SourceMode = "live-upstream"
	return kinds, prov, nil
}

// verifyUpstreamCommit 核验本地准备好的上游 typescript-go 提交与 go.lock.json 一致：
//   - 若 .work/frontend/typescript-go/.git 存在，核验其 Git HEAD；
//   - 若 .work/frontend/frontend.json 存在（tarball 解压准备路径），核验其 frontend.versionStamp。
func verifyUpstreamCommit(root, upstreamDir, wantCommit string) error {
	if _, err := os.Stat(filepath.Join(upstreamDir, ".git")); err == nil {
		cmd := exec.Command("git", "-C", upstreamDir, "rev-parse", "HEAD")
		out, gerr := cmd.Output()
		if gerr != nil {
			return fmt.Errorf("无法读取上游 Git HEAD (%s): %w", upstreamDir, gerr)
		}
		got := strings.TrimSpace(string(out))
		if got != wantCommit && !strings.HasPrefix(got, wantCommit) && !strings.HasPrefix(wantCommit, got) {
			return fmt.Errorf("上游 Git HEAD 不匹配：实测 %s，锁文件期望 %s", got, wantCommit)
		}
		return nil
	}

	stampPath := filepath.Join(root, ".work", "frontend", "frontend.json")
	if data, err := os.ReadFile(stampPath); err == nil {
		var st preparedFrontendStamp
		if uerr := json.Unmarshal(data, &st); uerr != nil {
			return fmt.Errorf("解析前端准备记录 %s 失败: %w", stampPath, uerr)
		}
		if st.Frontend.VersionStamp == "" {
			return fmt.Errorf("前端准备记录 %s 缺少 frontend.versionStamp", stampPath)
		}
		if st.Frontend.VersionStamp != wantCommit {
			return fmt.Errorf("前端准备记录提交戳不匹配：实测 %s，锁文件期望 %s", st.Frontend.VersionStamp, wantCommit)
		}
	}
	return nil
}

func loadBaselineOnlyKinds(root string, prov UpstreamProvenance) ([]UpstreamKind, UpstreamProvenance, error) {
	jsonPath := filepath.Join(root, filepath.FromSlash(jsonOutRelPath))
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, UpstreamProvenance{}, fmt.Errorf("--baseline-only 无法读取基线 %s: %w", jsonOutRelPath, err)
	}
	var existing Inventory
	if err := json.Unmarshal(data, &existing); err != nil {
		return nil, UpstreamProvenance{}, fmt.Errorf("--baseline-only 解析基线 %s 失败: %w", jsonOutRelPath, err)
	}
	if existing.UpstreamKindSHA256 != "" && existing.UpstreamKindSHA256 != expectedKindGeneratedSHA256 {
		return nil, UpstreamProvenance{}, fmt.Errorf(
			"--baseline-only 基线 SHA-256 不匹配：基线 %s，期望 %s",
			existing.UpstreamKindSHA256, expectedKindGeneratedSHA256,
		)
	}
	out := make([]UpstreamKind, 0, len(existing.Nodes))
	for _, n := range existing.Nodes {
		out = append(out, UpstreamKind{
			ID:      n.ID,
			Kind:    n.Kind,
			Name:    n.Name,
			Group:   n.Group,
			Section: n.Section,
		})
	}
	prov.KindSHA256 = expectedKindGeneratedSHA256
	prov.SourceMode = "baseline-only"
	return out, prov, nil
}

func parseKindGeneratedGo(src string) ([]UpstreamKind, error) {
	constStart := strings.Index(src, "const (")
	if constStart < 0 {
		return nil, fmt.Errorf("无法在 kind_generated.go 中找到 const 块")
	}
	restSrc := src[constStart+len("const ("):]
	constEnd := strings.Index(restSrc, "\n)")
	if constEnd < 0 {
		return nil, fmt.Errorf("无法在 kind_generated.go 中找到 const 块结束")
	}
	lines := strings.Split(restSrc[:constEnd], "\n")
	section := "Core"
	var raw []UpstreamKind
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "//") {
			comment := strings.TrimSpace(strings.TrimPrefix(s, "//"))
			if strings.HasPrefix(comment, "Only the JSDoc scanner") {
				section = "Punctuation"
			} else if comment != "Parse tree nodes" {
				section = comment
			}
			continue
		}
		fields := strings.Fields(s)
		if len(fields) == 0 || !strings.HasPrefix(fields[0], "Kind") {
			continue
		}
		kindName := fields[0]
		if kindName == "KindCount" {
			break
		}
		if strings.Contains(s, "=") && !strings.Contains(s, "iota") {
			continue
		}
		raw = append(raw, UpstreamKind{
			ID:      len(raw),
			Kind:    kindName,
			Name:    strings.TrimPrefix(kindName, "Kind"),
			Section: section,
		})
	}

	firstNode, lastParseNode := -1, -1
	firstJSDoc, lastJSDoc := -1, -1
	for i, k := range raw {
		switch k.Kind {
		case "KindQualifiedName":
			firstNode = i
		case "KindSourceFile":
			lastParseNode = i
		case "KindJSDocTypeExpression":
			firstJSDoc = i
		case "KindJSDocImportTag":
			lastJSDoc = i
		}
	}
	if firstNode < 0 || lastParseNode < 0 || firstJSDoc < 0 || lastJSDoc < 0 {
		return nil, fmt.Errorf("kind_generated.go 缺少预期边界节点")
	}
	for i := range raw {
		switch {
		case i < firstNode:
			raw[i].Group = "token"
		case i <= lastParseNode:
			raw[i].Group = "parse-tree"
		case i >= firstJSDoc && i <= lastJSDoc:
			raw[i].Group = "jsdoc"
		default:
			raw[i].Group = "internal"
		}
	}
	return raw, nil
}
