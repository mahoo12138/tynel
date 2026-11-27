package docgen

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// DiscoverSourceFiles 将显式文件与目录目标解析为按字典序去重的规范 .ts 源文件列表。
// 目录递归自动跳过隐藏目录、构建与缓存目录（.git、.work、out、bin、dist、node_modules、vendor），
// 同时跳过 .d.ts 声明文件与 *.test.ts 测试文件。
func DiscoverSourceFiles(targets []string) ([]string, error) {
	if len(targets) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "cli.missing-argument",
			"doc 需要源文件、目录参数，或 --stdlib / @tynel/<模块>")
	}
	seen := make(map[string]bool)
	var out []string

	for _, raw := range targets {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, diagnostic.New(diagnostic.Usage, "doc.invalid-target", "文档目标路径不能为空")
		}
		info, err := os.Stat(trimmed)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, diagnostic.New(diagnostic.Environment, "doc.target-missing", "找不到文档目标路径 %s", raw)
			}
			return nil, diagnostic.New(diagnostic.Environment, "doc.io", "无法访问文档目标路径 %s", raw).WithDetail(err.Error())
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "doc.io", "无法解析路径 %s", raw).WithDetail(err.Error())
		}
		if real, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			abs = real
		}
		abs = filepath.Clean(abs)

		if !info.IsDir() {
			if !info.Mode().IsRegular() || !isExplicitSourceFile(info.Name()) {
				return nil, diagnostic.New(diagnostic.Usage, "doc.invalid-target",
					"%s 不是可生成文档的 .ts 源文件（不接受 .d.ts 或其他扩展名）", raw)
			}
			if !seen[abs] {
				seen[abs] = true
				out = append(out, abs)
			}
			continue
		}

		walkErr := filepath.WalkDir(abs, func(current string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if current != abs && d.IsDir() && shouldSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if !isDiscoveredSourceFile(d.Name()) {
				return nil
			}
			fInfo, statErr := d.Info()
			if statErr != nil || !fInfo.Mode().IsRegular() {
				return nil
			}
			clean := filepath.Clean(current)
			if !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
			return nil
		})
		if walkErr != nil {
			return nil, diagnostic.New(diagnostic.Environment, "doc.io", "遍历目录 %s 失败", raw).WithDetail(walkErr.Error())
		}
	}

	sort.Strings(out)
	if len(out) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "doc.no-files", "未发现任何可生成文档的 .ts 源文件")
	}
	return out, nil
}

func isExplicitSourceFile(name string) bool {
	if strings.HasSuffix(name, ".d.ts") {
		return false
	}
	return strings.HasSuffix(name, ".ts")
}

func isDiscoveredSourceFile(name string) bool {
	if !isExplicitSourceFile(name) || strings.HasSuffix(name, ".test.ts") {
		return false
	}
	return true
}

func shouldSkipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "out", "bin", "dist", "node_modules", "vendor":
		return true
	}
	return false
}

// WriteAtomic 使用同目录临时文件与原子重命名写出文档文件，避免写入半成品；
// 仅在全部文档内容生成完成后调用，确保源码错误时不会触碰目标文件。
func WriteAtomic(path string, content []byte) error {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "输出路径 %s 是目录", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "无法创建输出目录 %s", dir).WithDetail(err.Error())
	}
	tmp, err := os.CreateTemp(dir, ".tynel-doc-*")
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "无法在 %s 创建临时文件", dir).WithDetail(err.Error())
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "写入文档失败：%s", path).WithDetail(err.Error())
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "刷新文档失败：%s", path).WithDetail(err.Error())
	}
	if err := tmp.Close(); err != nil {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "关闭临时文件失败：%s", path).WithDetail(err.Error())
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "设置输出权限失败：%s", path).WithDetail(err.Error())
	}
	if err := os.Rename(tmpName, path); err != nil {
		return diagnostic.New(diagnostic.Environment, "doc.write-failed", "写入文档失败：%s", path).WithDetail(err.Error())
	}
	cleanup = false
	return nil
}
