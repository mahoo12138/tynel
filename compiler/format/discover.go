package format

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// DiscoverTargets 把一组文件或目录路径解析为按字典序去重排序的普通 .ts 文件路径列表。
// 显式文件路径要求以 .ts 结尾（不含 .d.ts）；目录递归自动跳过构建、缓存、版本控制与 node_modules 目录。
func DiscoverTargets(targets []string) ([]string, error) {
	if len(targets) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "cli.missing-argument", "fmt 需要至少一个 .ts 文件、目录或 --stdin")
	}
	seen := make(map[string]bool)
	var out []string

	for _, raw := range targets {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, diagnostic.New(diagnostic.Usage, "fmt.invalid-target", "目标路径不能为空")
		}
		info, err := os.Stat(trimmed)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, diagnostic.New(diagnostic.Environment, "fmt.target-missing", "找不到目标路径 %s", raw)
			}
			return nil, diagnostic.New(diagnostic.Environment, "fmt.io", "无法访问目标路径 %s", raw).WithDetail(err.Error())
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "fmt.io", "无法解析路径 %s", raw).WithDetail(err.Error())
		}
		abs = filepath.Clean(abs)

		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return nil, diagnostic.New(diagnostic.Usage, "fmt.invalid-target", "%s 不是普通文件", raw)
			}
			if !isFormatSourceFile(info.Name()) {
				return nil, diagnostic.New(diagnostic.Usage, "fmt.invalid-target", "%s 不是可格式化的 .ts 源文件（不接受 .d.ts 或其他扩展名）", raw)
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
			if !isFormatSourceFile(d.Name()) {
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
			return nil, diagnostic.New(diagnostic.Environment, "fmt.io", "遍历目录 %s 失败", raw).WithDetail(walkErr.Error())
		}
	}

	sort.Strings(out)
	return out, nil
}

func isFormatSourceFile(name string) bool {
	if strings.HasSuffix(name, ".d.ts") {
		return false
	}
	return strings.HasSuffix(name, ".ts")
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
