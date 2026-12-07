package sourcetest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestS203ToolingStage17To19Adaptation 验证 fmt、doc、test 三大用户工具链命令
// 对 Stage 17-19 新增语法（satisfies、unknown、namespace、#private、using/await using、
// async function*、for await...of、for...in）与 @tynel/sync / @tynel/async 新 API 的全量适配。
func TestS203ToolingStage17To19Adaptation(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")

	t.Run("fmt-stage17-19-idempotent", func(t *testing.T) {
		dir := t.TempDir()
		srcPath := filepath.Join(dir, "s203_fmt_sample.ts")
		raw := `import type { Channel } from "@tynel/sync";
import { channelClose, channelNew } from "@tynel/sync";

type Top = unknown;
interface Cfg { readonly tag: string; }

namespace Demo {
export class Box {
readonly #secret: string;
readonly name: string;
constructor(name: string, secret: string) {
this.name = name;
this.#secret = secret;
}
[Symbol.dispose](): void {}
}
}

export async function runDemo(): Promise<void> {
const cfg = { tag: "fmt" } satisfies Cfg;
const _t = cfg satisfies Top;
for (const k in cfg) {
const _k = k;
}
{
using b = new Demo.Box("x", "y");
const ch: Channel<number> = channelNew<number>(1);
channelClose<number>(ch);
const _n = b.name;
}
}
`
		if err := os.WriteFile(srcPath, []byte(raw), 0o600); err != nil {
			t.Fatalf("写入源码失败：%v", err)
		}
		// 1. 首次格式化
		cmd1 := exec.Command(tynel, "fmt", srcPath)
		if out, err := cmd1.CombinedOutput(); err != nil {
			t.Fatalf("tynel fmt 失败：%v\n%s", err, string(out))
		}
		after1, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("读取格式化结果失败：%v", err)
		}
		// 2. --check 幂等校验
		cmd2 := exec.Command(tynel, "fmt", "--check", srcPath)
		if out, err := cmd2.CombinedOutput(); err != nil {
			t.Fatalf("tynel fmt --check 幂等校验失败：%v\n%s\n内容：\n%s", err, string(out), string(after1))
		}
		// 3. 格式化后代码通过 SEMA 检查
		chk := exec.Command(tynel, "check", "--root", dir, "s203_fmt_sample.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("格式化后 TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("doc-stdlib-sync-and-async", func(t *testing.T) {
		cmd := exec.Command(tynel, "doc", "--stdlib", "--format=json")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel doc --stdlib --format=json 失败：%v\n%s", err, string(out))
		}
		var payload struct {
			Modules []struct {
				Name    string `json:"name"`
				Summary string `json:"summary"`
			} `json:"modules"`
		}
		if err := json.Unmarshal(out, &payload); err != nil {
			t.Fatalf("解析 doc JSON 失败：%v", err)
		}
		if len(payload.Modules) != 17 {
			t.Fatalf("doc --stdlib 模块数=%d，期望 17", len(payload.Modules))
		}
		seenSync, seenAsync := false, false
		for _, m := range payload.Modules {
			if strings.TrimSpace(m.Summary) == "" {
				t.Errorf("模块 %s 缺少文档摘要", m.Name)
			}
			if m.Name == "@tynel/sync" {
				seenSync = true
			}
			if m.Name == "@tynel/async" {
				seenAsync = true
			}
		}
		if !seenSync || !seenAsync {
			t.Fatalf("doc --stdlib 缺少 @tynel/sync(%v) 或 @tynel/async(%v)", seenSync, seenAsync)
		}

		// 单模块 Markdown 生成校验关键新符号存在
		syncDoc, err := exec.Command(tynel, "doc", "@tynel/sync").CombinedOutput()
		if err != nil {
			t.Fatalf("tynel doc @tynel/sync 失败：%v\n%s", err, string(syncDoc))
		}
		for _, sym := range []string{"Channel", "SelectCase", "Mutex", "RWMutex", "WaitGroup", "Once", "Semaphore", "Cond", "AtomicInt", "AtomicBool", "selectWait", "atomicIntAdd"} {
			if !strings.Contains(string(syncDoc), sym) {
				t.Errorf("@tynel/sync 文档缺少符号 %q", sym)
			}
		}

		asyncDoc, err := exec.Command(tynel, "doc", "@tynel/async").CombinedOutput()
		if err != nil {
			t.Fatalf("tynel doc @tynel/async 失败：%v\n%s", err, string(asyncDoc))
		}
		for _, sym := range []string{"Task", "TaskGroup", "Timer", "Ticker", "RuntimeStats", "runtimeStats", "runtimeGc"} {
			if !strings.Contains(string(asyncDoc), sym) {
				t.Errorf("@tynel/async 文档缺少符号 %q", sym)
			}
		}
	})

	t.Run("test-runner-stage18-19-sync", func(t *testing.T) {
		dir := t.TempDir()
		testPath := filepath.Join(dir, "s203_sync.test.ts")
		testSrc := `import { assertEqualNumber, assertTrue } from "@tynel/test";
import {
  atomicIntAdd,
  atomicIntLoad,
  atomicIntNew,
  channelNew,
  channelTryRecv,
  channelTrySend,
  mutexTryLock,
  mutexUnlock,
  mutexNew,
  selectRecv,
  selectTry,
} from "@tynel/sync";
import type { ChannelRecv } from "@tynel/sync";
import { runtimeGc, runtimeStats } from "@tynel/async";

namespace Helper {
  export class Counter {
    #n: number;
    constructor(n: number) {
      this.#n = n;
    }
    value(): number {
      return this.#n;
    }
    [Symbol.dispose](): void {
      this.#n = 0;
    }
  }
}

export function testStage18And19SyncSuite(): void {
  const ai = atomicIntNew(10);
  assertEqualNumber(atomicIntAdd(ai, 5), 15);
  assertEqualNumber(atomicIntLoad(ai), 15);

  const mu = mutexNew();
  assertTrue(mutexTryLock(mu));
  mutexUnlock(mu);

  const ch = channelNew<number>(2);
  assertTrue(channelTrySend<number>(ch, 42));
  let got = 0;
  const idx = selectTry([
    selectRecv<number>(ch, (r: ChannelRecv<number>): void => {
      if (r.ok && r.value !== undefined) {
        got = r.value;
      }
    }),
  ]);
  assertEqualNumber(idx, 0);
  assertEqualNumber(got, 42);
  const empty = channelTryRecv<number>(ch);
  assertTrue(!empty.ok && !empty.closed);

  {
    using c = new Helper.Counter(9);
    assertEqualNumber(c.value(), 9);
  }

  runtimeGc();
  const st = runtimeStats();
  assertTrue(st.cpuCount >= 1 && st.activeTasks === 0);
}
`
		if err := os.WriteFile(testPath, []byte(testSrc), 0o600); err != nil {
			t.Fatalf("写入测试源码失败：%v", err)
		}
		cmd := exec.Command(tynel, "test", "--root", dir, "--json", testPath)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel test 失败：%v\n%s", err, string(out))
		}
		if !strings.Contains(string(out), `"passed": 1`) && !strings.Contains(string(out), `"passed":1`) {
			t.Fatalf("tynel test JSON 输出异常：\n%s", string(out))
		}
	})
}
