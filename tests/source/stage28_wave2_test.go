package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestS282Wave2Expressiveness(t *testing.T) {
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

	t.Run("nested-function-decl", func(t *testing.T) {
		src := `
async function run(base: number): Promise<void> {
  // 词法提升：先调用，后声明
  const hoisted: number = double(21);
  function double(x: number): number {
    return x * 2;
  }

  // 捕获外层 const 与可变 let
  let acc: number = base;
  function bump(step: number = 1): number {
    acc += step;
    return acc;
  }

  // 直接自递归
  function fact(n: number): number {
    if (n <= 1) {
      return 1;
    }
    return n * fact(n - 1);
  }

  // 相互递归
  function isEven(n: number): boolean {
    if (n === 0) {
      return true;
    }
    return isOdd(n - 1);
  }
  function isOdd(n: number): boolean {
    if (n === 0) {
      return false;
    }
    return isEven(n - 1);
  }

  // 嵌套 async function
  async function computeAsync(v: number): Promise<number> {
    return v + acc;
  }

  console.log(hoisted);
  console.log(bump());
  console.log(bump(4));
  console.log(fact(5));
  console.log(isEven(6));
  console.log(isOdd(6));
  console.log(await computeAsync(10));
}
await run(10);
export {};
`
		runDual(t, "nested_fn", src, "42\n11\n15\n120\ntrue\nfalse\n25\n")
	})

	t.Run("local-block-class-decl", func(t *testing.T) {
		src := `
function run(scale: number): void {
  let created: number = 0;
  class Box {
    static tag: string = "local-box";
    value: number;
    constructor(init: number) {
      this.value = init * scale;
      created++;
    }
    add(delta: number): number {
      this.value += delta;
      return this.value;
    }
    get doubled(): number {
      return this.value * 2;
    }
  }

  const b1 = new Box(3);
  const make = (n: number): Box => new Box(n);
  const b2 = make(5);
  console.log(Box.tag);
  console.log(b1.add(4));
  console.log(b1.doubled);
  console.log(b2.value);
  console.log(b1 instanceof Box);
  console.log(created);
}
run(10);
`
		runDual(t, "local_class", src, "local-box\n34\n68\n50\ntrue\n2\n")
	})

	t.Run("object-literal-methods-and-accessors", func(t *testing.T) {
		src := `
async function run(factor: number): Promise<void> {
  const counter = {
    _n: 5,
    get value(): number {
      return this._n * factor;
    },
    set value(v: number) {
      this._n = v;
    },
    inc(step: number = 1): number {
      this._n += step;
      return this.value;
    },
    async fetchNext(): Promise<number> {
      return this.value + 1;
    },
  };

  console.log(counter.value);
  counter.value = 10;
  console.log(counter.value);
  console.log(counter.inc());
  console.log(counter.inc(3));
  console.log(await counter.fetchNext());

  // 带目标类型标注的对象字面量方法
  const svc: { calc(a: number, b: number): number } = {
    calc(a: number, b: number): number {
      return (a + b) * factor;
    },
  };
  console.log(svc.calc(2, 3));
}
await run(2);
export {};
`
		// counter: _n=5 -> value=10; set value=10 -> _n=10, value=20; inc(1) -> _n=11, value=22; inc(3) -> _n=14, value=28; fetchNext -> 29; svc.calc(2,3) -> 10
		runDual(t, "obj_method_accessor", src, "10\n20\n22\n28\n29\n10\n")
	})
}
