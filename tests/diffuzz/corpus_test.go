package diffuzz

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type corpusSeed struct {
	ID          string `json:"id"`
	Seed        int64  `json:"seed"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

type corpusExpected struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
}

// TestDifferentialCorpusReplay 自动回放 tests/diffuzz/corpus/ 中的所有历史失败/回归语料，
// 确保每一次在 2×2 差分中发现并最小化沉淀的问题都不会再次退化。
func TestDifferentialCorpusReplay(t *testing.T) {
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}

	corpusDir := filepath.Join(root, "tests", "diffuzz", "corpus")
	entries, err := os.ReadDir(corpusDir)
	if err != nil {
		t.Fatalf("读取 corpus 目录失败: %v", err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	if len(dirs) == 0 {
		t.Fatalf("corpus 目录 %s 为空，至少需要 1 个回归语料", corpusDir)
	}

	for _, name := range dirs {
		name := name
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(corpusDir, name)
			seedRaw, err := os.ReadFile(filepath.Join(dir, "seed.json"))
			if err != nil {
				t.Fatalf("读取 seed.json 失败: %v", err)
			}
			var meta corpusSeed
			if err := json.Unmarshal(seedRaw, &meta); err != nil {
				t.Fatalf("解析 seed.json 失败: %v", err)
			}
			srcRaw, err := os.ReadFile(filepath.Join(dir, "main.ts"))
			if err != nil {
				t.Fatalf("读取 main.ts 失败: %v", err)
			}
			expRaw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
			if err != nil {
				t.Fatalf("读取 expected.json 失败: %v", err)
			}
			var exp corpusExpected
			if err := json.Unmarshal(expRaw, &exp); err != nil {
				t.Fatalf("解析 expected.json 失败: %v", err)
			}

			res := RunDifferential(root, h, string(srcRaw))
			if !res.OK {
				t.Fatalf("语料 %s (%s) 2×2 差分失败 [stage=%s]: %s\ngofork:\n%s\nc99:\n%s",
					meta.ID, meta.Category, res.Stage, res.Reason, res.GoForkStdout, res.C99Stdout)
			}
			if res.GoForkStdout != exp.Stdout {
				t.Fatalf("语料 %s 输出与 expected.json 不符:\ngot:\n%s\nwant:\n%s",
					meta.ID, res.GoForkStdout, exp.Stdout)
			}
		})
	}
}
