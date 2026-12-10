package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RequiredCategories 是生产前 P0 语言级一致性测试必须覆盖的全部 13 个领域目录。
var RequiredCategories = []string{
	"lexical",
	"expressions",
	"control-flow",
	"types",
	"generics",
	"classes",
	"exceptions",
	"async",
	"concurrency",
	"memory",
	"modules",
	"stdlib",
	"backends",
}

// NodeRefSpec 描述一条用例与 Node.js 参考实现的关系。
// Node.js 仅在适用语义下作参考，有意不同的行为由 Tynel 规范决定（mode="diverges"）。
type NodeRefSpec struct {
	Mode   string `json:"mode"`   // "exact" | "spelling" | "diverges"
	Reason string `json:"reason"` // 说明一致或有意偏离的规范依据
}

// CaseSpec 是单条语言级一致性测试用例的完整机器可读契约。
type CaseSpec struct {
	ID                string            `json:"id"`
	Category          string            `json:"category"`
	Entry             string            `json:"entry"`
	Description       string            `json:"description"`
	SpecRef           string            `json:"specRef"`
	Compile           string            `json:"compile"` // "ok" | "source-error" | "capability-error" | "sema-error"
	ExpectedDiagCode  string            `json:"expectedDiagCode,omitempty"`
	ExpectedExitCode  int               `json:"expectedExitCode"`
	ExpectedStdout    string            `json:"expectedStdout,omitempty"`
	ExpectedEffects   []string          `json:"expectedEffects,omitempty"`
	Backends          map[string]string `json:"backends"`                    // "gofork", "c99" -> "supported" | "unsupported"
	BackendRejectDiag map[string]string `json:"backendRejectDiag,omitempty"` // 当某后端为 unsupported 时的预期构建诊断码前缀
	NodeReference     NodeRefSpec       `json:"nodeReference"`
	CheckerModes      []string          `json:"checkerModes"` // "default", "sema"
	Env               []string          `json:"env,omitempty"`

	// 运行时解析出的绝对目录路径，不序列化。
	Dir string `json:"-"`
}

func discoverCases(suiteRoot string) ([]CaseSpec, error) {
	var files []string
	err := filepath.WalkDir(suiteRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && d.Name() == "case.json" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)

	cases := make([]CaseSpec, 0, len(files))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("读取 %s 失败: %w", f, err)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var c CaseSpec
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", f, err)
		}
		c.Dir = filepath.Dir(f)
		cases = append(cases, c)
	}
	return cases, nil
}

func validateCase(repoRoot string, c CaseSpec) error {
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("%s: 缺少 id", c.Dir)
	}
	if strings.TrimSpace(c.Category) == "" {
		return fmt.Errorf("%s: 缺少 category", c.ID)
	}
	if strings.TrimSpace(c.Entry) == "" {
		return fmt.Errorf("%s: 缺少 entry", c.ID)
	}
	entryPath := filepath.Join(c.Dir, filepath.FromSlash(c.Entry))
	if _, err := os.Stat(entryPath); err != nil {
		return fmt.Errorf("%s: 入口文件 %s 不存在: %w", c.ID, c.Entry, err)
	}
	if strings.TrimSpace(c.Description) == "" {
		return fmt.Errorf("%s: 缺少 description", c.ID)
	}
	if strings.TrimSpace(c.SpecRef) == "" {
		return fmt.Errorf("%s: 缺少 specRef（必须引用语义规范文档）", c.ID)
	}
	specFile := strings.SplitN(c.SpecRef, "#", 2)[0]
	if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(specFile))); err != nil {
		return fmt.Errorf("%s: specRef 引用的规范文件 %s 不存在: %w", c.ID, specFile, err)
	}

	switch c.Compile {
	case "ok":
		if c.ExpectedExitCode == 0 && c.ExpectedStdout == "" && len(c.ExpectedEffects) == 0 {
			return fmt.Errorf("%s: compile=ok 且 exit=0 的用例必须声明 expectedStdout 或 expectedEffects", c.ID)
		}
	case "source-error", "capability-error", "sema-error":
		if strings.TrimSpace(c.ExpectedDiagCode) == "" {
			return fmt.Errorf("%s: 编译失败用例必须声明 expectedDiagCode", c.ID)
		}
		if c.ExpectedExitCode == 0 {
			return fmt.Errorf("%s: 编译失败用例的 expectedExitCode 不能为 0", c.ID)
		}
	default:
		return fmt.Errorf("%s: 未知 compile 值 %q", c.ID, c.Compile)
	}

	for _, bName := range []string{"gofork", "c99"} {
		lvl, ok := c.Backends[bName]
		if !ok || (lvl != "supported" && lvl != "unsupported") {
			return fmt.Errorf("%s: backends[%q] 必须为 supported 或 unsupported，收到 %q", c.ID, bName, lvl)
		}
		if c.Compile == "ok" && lvl == "unsupported" && strings.TrimSpace(c.BackendRejectDiag[bName]) == "" {
			return fmt.Errorf("%s: compile=ok 且 backends[%q]=unsupported 时必须声明 backendRejectDiag[%q]", c.ID, bName, bName)
		}
	}

	switch c.NodeReference.Mode {
	case "exact", "spelling", "diverges":
		if strings.TrimSpace(c.NodeReference.Reason) == "" {
			return fmt.Errorf("%s: nodeReference.reason 不能为空", c.ID)
		}
	default:
		return fmt.Errorf("%s: 未知 nodeReference.mode %q", c.ID, c.NodeReference.Mode)
	}

	if len(c.CheckerModes) == 0 {
		return fmt.Errorf("%s: checkerModes 不能为空", c.ID)
	}
	seenMode := make(map[string]bool, len(c.CheckerModes))
	for _, mode := range c.CheckerModes {
		if mode != "default" && mode != "sema" {
			return fmt.Errorf("%s: 未知 checkerMode %q", c.ID, mode)
		}
		if seenMode[mode] {
			return fmt.Errorf("%s: checkerModes 包含重复项 %q", c.ID, mode)
		}
		seenMode[mode] = true
	}
	if !seenMode["default"] || !seenMode["sema"] {
		return fmt.Errorf("%s: 完整 2×2 Conformance 要求 checkerModes 同时包含 default 与 sema，收到 %v", c.ID, c.CheckerModes)
	}
	return nil
}

// verifyEffectsOrder 验证 expectedEffects 按严格顺序出现在 stdout 行序列中。
func verifyEffectsOrder(stdout string, expectedEffects []string) error {
	if len(expectedEffects) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	cursor := 0
	for _, line := range lines {
		if cursor < len(expectedEffects) && strings.TrimSpace(line) == expectedEffects[cursor] {
			cursor++
		}
	}
	if cursor != len(expectedEffects) {
		return fmt.Errorf("副作用顺序不匹配：期望按序出现 %v，仅匹配到前 %d 项；实际 stdout:\n%s",
			expectedEffects, cursor, stdout)
	}
	return nil
}
