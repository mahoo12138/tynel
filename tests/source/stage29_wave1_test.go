package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS291Wave1Expressiveness(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runDual := func(t *testing.T, name, src, want string) {
		t.Helper()
		dir := t.TempDir()
		file := filepath.Join(dir, name+".ts")
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatalf("写入临时源码失败: %v", err)
		}
		// 1. 默认检查器（tsgo + sema）
		chkDefault := exec.Command(tynel, "check", "--root", dir, name+".ts")
		if out, err := chkDefault.CombinedOutput(); err != nil {
			t.Fatalf("默认 check 失败: %v\n%s", err, string(out))
		}
		// 2. 纯 sema 检查器
		chkSema := exec.Command(tynel, "check", "--root", dir, name+".ts")
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败: %v\n%s", err, string(out))
		}
		// 3. GoFork 后端运行
		runGo := exec.Command(tynel, "run", "--root", dir, name+".ts")
		outGo, err := runGo.CombinedOutput()
		if err != nil {
			t.Fatalf("GoFork 后端 run 失败: %v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}
		// 4. C99 后端差分运行
		runC99 := exec.Command(tynel, "run", "--root", dir, name+".ts")
		runC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		outC99, err := runC99.CombinedOutput()
		if err != nil {
			t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
		}
		if string(outC99) != want {
			t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
		}
	}

	t.Run("module-top-level-control-flow", func(t *testing.T) {
		src := `
const base: number = 10;

// 1. 模块顶层 if / else + 块内 let/const
if (base > 5) {
  let tmp: number = base + 1;
  console.log(tmp);
} else {
  console.log(0);
}

// 2. 模块顶层 for
for (let i: number = 0; i < 3; i++) {
  if (i === 1) {
    continue;
  }
  console.log(i);
}

// 3. 模块顶层 while（借助块级 let）
{
  let w: number = 2;
  while (w > 0) {
    console.log(w);
    w--;
  }
}

// 4. 模块顶层 do...while
{
  let d: number = 0;
  do {
    d += 5;
  } while (d < 10);
  console.log(d);
}

// 5. 模块顶层 for...of
const items: number[] = [7, 8];
for (const x of items) {
  console.log(x);
}

// 6. 模块顶层 for...in
const cfg: { a: number; b: number } = { a: 1, b: 2 };
for (const k in cfg) {
  console.log(k);
}

// 7. 模块顶层带标签循环
outer: for (let r: number = 0; r < 3; r++) {
  for (let c: number = 0; c < 3; c++) {
    if (r === 1 && c === 1) {
      break outer;
    }
  }
  console.log(r + 100);
}
`
		// 11, 0, 2, 2, 1, 10, 7, 8, a, b, 100
		runDual(t, "module_top_cf", src, "11\n0\n2\n2\n1\n10\n7\n8\na\nb\n100\n")
	})

	t.Run("labeled-block-and-if", func(t *testing.T) {
		src := `
function run(flag: boolean): void {
  // 1. 块级标签 + break label（且之后代码仍保持可达）
  let out: number = 0;
  blk: {
    out += 1;
    if (flag) {
      break blk;
    }
    out += 10;
  }
  out += 100;
  console.log(out);

  // 2. if 标签 + break label
  let tag: string = "init";
  guard: if (flag) {
    tag = "enter";
    break guard;
    tag = "unreachable";
  }
  console.log(tag);

  // 3. 堆叠块标签（break 外层标签）
  let stacked: number = 0;
  outer: inner: {
    stacked = 1;
    break outer;
    stacked = 99;
  }
  console.log(stacked);

  // 4. 循环内嵌带标签块：无标签 break 必须跳出外层循环，而非仅跳出标签块
  let hits: number = 0;
  for (let i: number = 0; i < 5; i++) {
    step: {
      hits++;
      if (i === 1) {
        break;
      }
      if (i === 0) {
        break step;
      }
    }
    hits += 10;
  }
  console.log(hits);
}
run(true);
run(false);

// 模块顶层块标签
topBlk: {
  console.log("top-a");
  break topBlk;
  console.log("top-b");
}
console.log("top-done");
`
		// run(true): out=101, tag="enter", stacked=1, hits=(i=0: +1, break step, +10 => 11; i=1: +1, break loop => 12)
		// run(false): out=111, tag="init", stacked=1, hits=12
		// top: top-a, top-done
		runDual(t, "labeled_block_if", src, "101\nenter\n1\n12\n111\ninit\n1\n12\ntop-a\ntop-done\n")
	})

	t.Run("negative-module-tdz-in-top-level-control-flow", func(t *testing.T) {
		dir := t.TempDir()
		src := `
if (true) {
  console.log(later);
}
const later: number = 42;
`
		if err := os.WriteFile(filepath.Join(dir, "tdz_if.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
		chk := exec.Command(tynel, "check", "--root", dir, "tdz_if.ts")
		out, err := chk.CombinedOutput()
		if err == nil {
			t.Fatalf("期望拒绝模块顶层 if 中的 const TDZ 读取，但通过了")
		}
		if !strings.Contains(string(out), "cap.const-tdz") && !strings.Contains(string(out), "2448") {
			t.Fatalf("期望 cap.const-tdz 或 TS2448，实际输出:\n%s", string(out))
		}
	})

	t.Run("negative-continue-non-loop-label", func(t *testing.T) {
		dir := t.TempDir()
		src := `
function bad(): void {
  blk: {
    continue blk;
  }
}
bad();
`
		if err := os.WriteFile(filepath.Join(dir, "bad_continue.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
		for _, env := range [][]string{nil, {"TYNEL_CHECKER=sema"}} {
			chk := exec.Command(tynel, "check", "--root", dir, "bad_continue.ts")
			if len(env) > 0 {
				chk.Env = append(os.Environ(), env...)
			}
			out, err := chk.CombinedOutput()
			if err == nil {
				t.Fatalf("期望拒绝指向非循环标签的 continue（env=%v），但通过了", env)
			}
			if !strings.Contains(string(out), "cap.bad-label") && !strings.Contains(string(out), "1107") && !strings.Contains(string(out), "1115") {
				t.Fatalf("期望 cap.bad-label 或 TS1107/TS1115（env=%v），实际输出:\n%s", env, string(out))
			}
		}
	})

	t.Run("negative-module-let-still-rejected", func(t *testing.T) {
		dir := t.TempDir()
		src := `
let x: number = 1;
if (x > 0) {
  console.log(x);
}
`
		if err := os.WriteFile(filepath.Join(dir, "mod_let.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
		chk := exec.Command(tynel, "check", "--root", dir, "mod_let.ts")
		out, err := chk.CombinedOutput()
		if err == nil {
			t.Fatalf("期望继续拒绝模块级 let，但通过了")
		}
		if !strings.Contains(string(out), "cap.module-let") {
			t.Fatalf("期望 cap.module-let，实际输出:\n%s", string(out))
		}
	})
}
