package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS301Wave1MetaAndDebugger(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runChecksAndBackends := func(t *testing.T, dir, entry, want string) {
		t.Helper()
		// 1. 默认检查器（tsgo + sema）
		chkDefault := exec.Command(tynel, "check", "--root", dir, entry)
		if out, err := chkDefault.CombinedOutput(); err != nil {
			t.Fatalf("默认 check 失败: %v\n%s", err, string(out))
		}
		// 2. 纯 sema 检查器
		chkSema := exec.Command(tynel, "check", "--root", dir, entry)
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败: %v\n%s", err, string(out))
		}
		// 3. GoFork 后端运行
		runGo := exec.Command(tynel, "run", "--root", dir, entry)
		outGo, err := runGo.CombinedOutput()
		if err != nil {
			t.Fatalf("GoFork 后端 run 失败: %v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}
		// 4. C99 后端差分运行
		cmdC99 := exec.Command(tynel, "run", "--root", dir, entry)
		cmdC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		outC99, err := cmdC99.CombinedOutput()
		if err != nil {
			t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
		}
		if string(outC99) != want {
			t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
		}
	}

	t.Run("import-meta-and-new-target-outside-ctor", func(t *testing.T) {
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		subDir := filepath.Join(dir, "sub")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatalf("创建子目录失败: %v", err)
		}

		helperPath := filepath.Join(subDir, "helper.ts")
		mainPath := filepath.Join(dir, "main.ts")

		helperSrc := `
export function helperUrl(): string {
  return import.meta.url;
}
export function helperDir(): string {
  return import.meta.dirname;
}
`
		mainSrc := `
import { helperUrl, helperDir } from "./sub/helper.ts";

function regularFn(): boolean {
  return new.target === undefined;
}

const exprFn: () => boolean = function (): boolean {
  return new.target === undefined;
};

class Sample {
  label: string;
  constructor() {
    this.label = new.target === Sample ? "ctor-ok" : "ctor-bad";
  }
}

console.log(import.meta.url);
console.log(import.meta.filename);
console.log(import.meta.dirname);
console.log(helperUrl());
console.log(helperDir());
console.log(regularFn());
const s: Sample = new Sample();
console.log(s.label);
console.log(exprFn());
`
		if err := os.WriteFile(helperPath, []byte(helperSrc), 0o644); err != nil {
			t.Fatalf("写入 helper.ts 失败: %v", err)
		}
		if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
			t.Fatalf("写入 main.ts 失败: %v", err)
		}

		toURL := func(p string) string {
			slash := filepath.ToSlash(p)
			if strings.HasPrefix(slash, "/") {
				return "file://" + slash
			}
			return "file:///" + slash
		}
		want := strings.Join([]string{
			toURL(mainPath),
			mainPath,
			dir,
			toURL(helperPath),
			subDir,
			"true",
			"ctor-ok",
			"true",
		}, "\n") + "\n"

		runChecksAndBackends(t, dir, "main.ts", want)
	})

	t.Run("debugger-statement-top-level-and-local", func(t *testing.T) {
		dir := t.TempDir()
		src := `
debugger;

function compute(n: number): number {
  debugger;
  let sum: number = 0;
  for (let i: number = 1; i <= n; i += 1) {
    if (i === 2) {
      debugger;
    }
    sum += i;
  }
  return sum;
}

console.log(compute(4));
`
		if err := os.WriteFile(filepath.Join(dir, "dbg.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入 dbg.ts 失败: %v", err)
		}
		runChecksAndBackends(t, dir, "dbg.ts", "10\n")
	})

	t.Run("reject-bare-import-meta", func(t *testing.T) {
		dir := t.TempDir()
		src := `
const m = import.meta;
console.log(m.url);
`
		if err := os.WriteFile(filepath.Join(dir, "bad_meta.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入 bad_meta.ts 失败: %v", err)
		}
		cmd := exec.Command(tynel, "check", "--root", dir, "bad_meta.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望裸 import.meta 被拒绝，实际通过：\n%s", string(out))
		}
		if !strings.Contains(string(out), "cap.unsupported-syntax") {
			t.Fatalf("期望 cap.unsupported-syntax，实际输出：\n%s", string(out))
		}
	})
}
