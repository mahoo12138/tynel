package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type sourceFile struct {
	rel  string
	body string
}

func loadGoSources(root, relDir string) ([]sourceFile, error) {
	dir := filepath.Join(root, filepath.FromSlash(relDir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取目录 %s 失败: %w", relDir, err)
	}
	var out []sourceFile
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, ent.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, sourceFile{
			rel:  filepath.ToSlash(filepath.Join(relDir, ent.Name())),
			body: string(data),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

func scanAdapterRefs(files []sourceFile, kindConst, shortName string) []string {
	needles := []string{
		"ast." + kindConst,
		"ast.Is" + shortName + "(",
		".As" + shortName + "(",
		".As" + shortName + "Node(",
		`"` + shortName + `"`,
	}
	var matched []string
	for _, f := range files {
		for _, nd := range needles {
			if strings.Contains(f.body, nd) {
				matched = append(matched, f.rel)
				break
			}
		}
	}
	return matched
}

func scanQuotedRefs(files []sourceFile, shortName string) []string {
	needle := `"` + shortName + `"`
	var matched []string
	for _, f := range files {
		if strings.Contains(f.body, needle) {
			matched = append(matched, f.rel)
		}
	}
	return matched
}
