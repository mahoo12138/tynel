package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS281Wave1Expressiveness(t *testing.T) {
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

	t.Run("for-omitted-clauses-and-multi-var", func(t *testing.T) {
		src := `
function run(): void {
  let n: number = 0;
  for (;;) {
    n++;
    if (n === 3) {
      break;
    }
  }
  console.log(n);

  let k: number = 0;
  for (; k < 2;) {
    k++;
  }
  console.log(k);

  let sum: number = 0;
  for (let i: number = 0, j: number = 10; i < 4; i++, j -= 2) {
    sum += i + j;
  }
  console.log(sum);

  let idx: number = 0;
  let exprSum: number = 0;
  for (idx = 1; idx <= 3; idx++) {
    exprSum += idx;
  }
  console.log(exprSum);

  // 多循环变量闭包捕获：每轮迭代应拥有独立堆单元
  const fns: Array<() => number> = [() => 0, () => 0, () => 0];
  for (let a: number = 1, b: number = 10; a <= 3; a++, b += 10) {
    fns[a - 1] = () => a + b;
  }
  console.log(fns[0]() + fns[1]() + fns[2]());
}
run();
`
		// n=3, k=2, sum=(0+10)+(1+8)+(2+6)+(3+4)=34, exprSum=6, fns=(1+10)+(2+20)+(3+30)=66
		runDual(t, "for_variants", src, "3\n2\n34\n6\n66\n")
	})

	t.Run("uninitialized-let-all-types", func(t *testing.T) {
		src := `
function choose(flag: boolean): void {
  let num: number;
  let str: string;
  let arr: number[];
  let obj: { v: number };
  let tup: [number, string];
  let opt: number | undefined;
  let fn: (x: number) => number;
  let box: number;

  if (flag) {
    num = 42;
    str = "yes";
    arr = [1, 2];
    obj = { v: 7 };
    tup = [3, "ok"];
    opt = 9;
    fn = (x: number): number => x * 2;
    box = 100;
  } else {
    num = 1;
    str = "no";
    arr = [0];
    obj = { v: 0 };
    tup = [0, "no"];
    opt = undefined;
    fn = (x: number): number => x + 1;
    box = 5;
  }
  const readBox = (): number => box;
  console.log(num);
  console.log(str);
  console.log(arr.length + obj.v + tup[0]);
  console.log(opt ?? -1);
  console.log(fn(5) + readBox());
}
choose(true);
choose(false);
`
		runDual(t, "uninit_let", src, "42\nyes\n12\n9\n110\n1\nno\n1\n-1\n11\n")
	})

	t.Run("multi-declarator-statements", func(t *testing.T) {
		src := `
function run(): void {
  const a: number = 10, b: number = 20, c: number = a + b;
  let x: number = 1, y: number;
  y = x + c;
  const [p, q]: [number, number] = [5, 6], total: number = p + q + y;
  console.log(c);
  console.log(y);
  console.log(total);
}
run();
`
		runDual(t, "multi_decl", src, "30\n31\n42\n")
	})

	t.Run("string-index-and-optional-index", func(t *testing.T) {
		src := `
function run(): void {
  const s: string = "hello";
  console.log(s[0]);
  console.log(s[4]);
  console.log(s[99] === "");
  let idx: number = 1;
  console.log(s[idx]);

  let sideEffect: number = 0;
  const nextIdx = (): number => {
    sideEffect++;
    return 1;
  };
  const pick = (target: string | undefined): string => {
    return target?.[nextIdx()] ?? "none";
  };
  console.log(pick("abc"));
  console.log(pick(undefined));
  console.log(sideEffect);
}
run();
`
		runDual(t, "string_index", src, "h\no\ntrue\ne\nb\nnone\n1\n")
	})

	t.Run("negative-definite-assignment-sema", func(t *testing.T) {
		dir := t.TempDir()
		src := `
function bad(): number {
  let x: number;
  return x;
}
console.log(bad());
`
		if err := os.WriteFile(filepath.Join(dir, "bad_uninit.ts"), []byte(src), 0o644); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
		chkSema := exec.Command(tynel, "check", "--root", dir, "bad_uninit.ts")
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		out, err := chkSema.CombinedOutput()
		if err == nil {
			t.Fatalf("期望 TYNEL_CHECKER=sema 拒绝未赋值前读取，但通过了")
		}
		if !strings.Contains(string(out), "sema.definite-assignment") {
			t.Fatalf("期望诊断码 sema.definite-assignment，实际输出:\n%s", string(out))
		}
	})
}
