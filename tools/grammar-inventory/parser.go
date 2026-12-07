package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func loadUpstreamKinds(root string) ([]UpstreamKind, error) {
	kindPath := filepath.Join(root, ".work", "frontend", "typescript-go", "internal", "ast", "kind_generated.go")
	if data, err := os.ReadFile(kindPath); err == nil {
		return parseKindGeneratedGo(string(data))
	}
	jsonPath := filepath.Join(root, filepath.FromSlash(jsonOutRelPath))
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, fmt.Errorf("找不到上游 kind_generated.go 且无法读取基线 %s: %w", jsonOutRelPath, err)
	}
	var existing Inventory
	if err := json.Unmarshal(data, &existing); err != nil {
		return nil, fmt.Errorf("解析基线 %s 失败: %w", jsonOutRelPath, err)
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
	return out, nil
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
