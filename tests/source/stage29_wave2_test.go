package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestS292Wave2Expressiveness(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runChecksAndBackends := func(t *testing.T, name, src, want string, runC99 bool) {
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
		if runC99 {
			cmdC99 := exec.Command(tynel, "run", "--root", dir, name+".ts")
			cmdC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
			outC99, err := cmdC99.CombinedOutput()
			if err != nil {
				t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
			}
			if string(outC99) != want {
				t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
			}
		}
	}

	t.Run("auto-accessor-instance-static-private", func(t *testing.T) {
		src := `
class Counter {
  accessor value: number = 10;
  static accessor total: number = 1;
  accessor #tag: string = "init";

  constructor(start: number) {
    this.value = start;
    Counter.total += start;
  }

  rename(next: string): string {
    const prev: string = this.#tag;
    this.#tag = next;
    return prev + "->" + this.#tag;
  }
}

const a: Counter = new Counter(5);
const b: Counter = new Counter(20);
a.value += 3;
console.log(a.value);
console.log(b.value);
console.log(Counter.total);
Counter.total = 99;
console.log(Counter.total);
console.log(a.rename("ok"));
`
		runChecksAndBackends(t, "auto_accessor_basic", src, "8\n20\n26\n99\ninit->ok\n", true)
	})

	t.Run("auto-accessor-abstract-override-and-class-expr", func(t *testing.T) {
		src := `
abstract class Base {
  abstract accessor label: string;
  describe(): string {
    return "label=" + this.label;
  }
}

class Child extends Base {
  override accessor label: string = "child";
}

class CustomOverride extends Child {
  private _inner: string = "custom";
  override get label(): string {
    return "[" + this._inner + "]";
  }
  override set label(v: string) {
    this._inner = v + "!";
  }
}

const b1: Base = new Child();
console.log(b1.describe());
b1.label = "updated";
console.log(b1.describe());

const b2: Base = new CustomOverride();
console.log(b2.describe());
b2.label = "hi";
console.log(b2.describe());

const Box = class {
  accessor n: number = 7;
};
const box = new Box();
box.n = box.n * 2;
console.log(box.n);
`
		runChecksAndBackends(t, "auto_accessor_override", src, "label=child\nlabel=updated\nlabel=[custom]\nlabel=[hi!]\n14\n", true)
	})

	t.Run("generator-function-expression-sync", func(t *testing.T) {
		src := `
const step: number = 2;
const makeRange = function*(start: number, count: number): Generator<number> {
  for (let i: number = 0; i < count; i++) {
    yield start + i * step;
  }
};

function runSync(): void {
  const g = makeRange(10, 3);
  const r1 = g.next();
  if (!r1.done) {
    console.log(r1.value);
  }
  console.log(r1.done);

  let sum: number = 0;
  for (const x of makeRange(1, 4)) {
    sum += x;
  }
  console.log(sum);

  // 具名生成器函数表达式 + yield*
  const delegator = function* seq(prefix: number): Generator<number> {
    yield prefix;
    yield* makeRange(100, 2);
  };
  for (const v of delegator(0)) {
    console.log(v);
  }
}

runSync();
`
		// r1: 10, false; sum: 1+3+5+7 = 16; delegator: 0, 100, 102
		runChecksAndBackends(t, "gen_func_expr_sync", src, "10\nfalse\n16\n0\n100\n102\n", true)
	})

	t.Run("generator-function-expression-async", func(t *testing.T) {
		src := `
export {};

async function doubleAsync(n: number): Promise<number> {
  return n * 2;
}

async function runAsync(): Promise<void> {
  const bias: number = 1;
  const stream = async function*(count: number): AsyncGenerator<number> {
    for (let i: number = 1; i <= count; i++) {
      const v: number = await doubleAsync(i);
      yield v + bias;
    }
  };

  for await (const x of stream(3)) {
    console.log(x);
  }
}

await runAsync();
`
		// 2+1=3, 4+1=5, 6+1=7
		runChecksAndBackends(t, "gen_func_expr_async", src, "3\n5\n7\n", false)
	})
}
