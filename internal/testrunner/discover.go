// Package testrunner 实现 Tynel 原生测试文件发现、测试函数签名校验、合成 NIR 分派入口、
// 基于内容身份的测试二进制缓存以及逐用例独立子进程执行与超时隔离。
package testrunner

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// DiscoverFiles 解析文件或目录参数，返回按字典序去重的测试源文件路径列表。
// 目录递归查找普通 *.test.ts 文件，自动跳过隐藏目录与构建/缓存目录；显式文件路径接受任意普通 .ts 文件（不含 .d.ts）。
func DiscoverFiles(targets []string) ([]string, error) {
	if len(targets) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "cli.missing-argument", "test 需要测试文件、目录或在含 tynel.json 的项目内运行")
	}
	seen := make(map[string]bool)
	var out []string

	for _, raw := range targets {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, diagnostic.New(diagnostic.Usage, "test.invalid-target", "测试目标路径不能为空")
		}
		info, err := os.Stat(trimmed)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, diagnostic.New(diagnostic.Environment, "test.target-missing", "找不到测试路径 %s", raw)
			}
			return nil, diagnostic.New(diagnostic.Environment, "test.io", "无法访问测试路径 %s", raw).WithDetail(err.Error())
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "test.io", "无法解析路径 %s", raw).WithDetail(err.Error())
		}
		if real, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			abs = real
		}
		abs = filepath.Clean(abs)

		if !info.IsDir() {
			if !info.Mode().IsRegular() || strings.HasSuffix(info.Name(), ".d.ts") || !strings.HasSuffix(info.Name(), ".ts") {
				return nil, diagnostic.New(diagnostic.Usage, "test.invalid-target", "%s 不是可执行的 .ts 测试文件", raw)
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
			if current != abs && d.IsDir() && skipTestDir(d.Name()) {
				return filepath.SkipDir
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".test.ts") || strings.HasSuffix(name, ".d.ts") {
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
			return nil, diagnostic.New(diagnostic.Environment, "test.io", "遍历目录 %s 失败", raw).WithDetail(walkErr.Error())
		}
	}

	sort.Strings(out)
	if len(out) == 0 {
		return nil, diagnostic.New(diagnostic.Usage, "test.no-files", "未发现任何 *.test.ts 测试文件")
	}
	return out, nil
}

func skipTestDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "out", "bin", "dist", "node_modules":
		return true
	}
	return false
}

// ExtractCases 从入口模块前端事实中提取并校验全部导出的 test* 测试函数，保持源码声明顺序。
func ExtractCases(filePath string, facts *frontend.Facts) ([]string, error) {
	if facts == nil {
		return nil, diagnostic.New(diagnostic.Internal, "test.no-facts", "缺少测试文件前端事实：%s", filePath)
	}
	type candidate struct {
		name  string
		start int
	}
	var found []candidate
	for _, exp := range facts.Exports {
		if exp.TypeOnly || !strings.HasPrefix(exp.Name, "test") {
			continue
		}
		decl, ok := facts.Declaration(exp.ID)
		if !ok {
			continue
		}
		if decl.Kind != frontend.DeclFunction {
			continue
		}
		isValidVoid := decl.Result != nil && decl.Result.Kind == frontend.KindVoid
		isValidAsyncVoid := decl.Result != nil && decl.Result.Kind == frontend.KindPromise && decl.Result.Element != nil && decl.Result.Element.Kind == frontend.KindVoid
		if len(decl.Parameters) != 0 || (!isValidVoid && !isValidAsyncVoid) {
			return nil, diagnostic.New(diagnostic.Source, "test.bad-signature",
				"导出测试函数 %q 必须无参数且返回 void 或 Promise<void>（位于 %s）", exp.Name, filePath)
		}
		found = append(found, candidate{name: exp.Name, start: decl.Start})
	}
	if len(found) == 0 {
		return nil, diagnostic.New(diagnostic.Source, "test.no-cases",
			"测试文件 %s 未导出任何以 test 开头的无参 void 测试函数", filePath)
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}
		return found[i].name < found[j].name
	})
	names := make([]string, len(found))
	for i, c := range found {
		names[i] = c.name
	}
	return names, nil
}

// FilterCases 按子串过滤测试用例名（支持匹配 `<相对路径>::<用例名>`、`<用例名>` 或 `<相对路径>`）。
func FilterCases(relFile string, cases []string, filter string) []string {
	if filter == "" {
		return append([]string(nil), cases...)
	}
	slash := filepath.ToSlash(relFile)
	var out []string
	for _, name := range cases {
		full := slash + "::" + name
		if strings.Contains(full, filter) || strings.Contains(name, filter) || strings.Contains(slash, filter) {
			out = append(out, name)
		}
	}
	return out
}
