package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestS283Wave3Expressiveness(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runDualFiles := func(t *testing.T, files map[string]string, entry, want string) {
		t.Helper()
		dir := t.TempDir()
		for rel, content := range files {
			full := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatalf("创建临时目录失败: %v", err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatalf("写入临时源码 %s 失败: %v", rel, err)
			}
		}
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
		runC99 := exec.Command(tynel, "run", "--root", dir, entry)
		runC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		outC99, err := runC99.CombinedOutput()
		if err != nil {
			t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
		}
		if string(outC99) != want {
			t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
		}
	}

	t.Run("generic-optional-default-rest", func(t *testing.T) {
		src := `
function pickOr<T>(primary: T, fallback?: T): T {
  return fallback ?? primary;
}

function pairWithDefault<T>(first: T, second: T = first): [T, T] {
  return [first, second];
}

function collect<T>(head: T, ...tail: T[]): T[] {
  return [head, ...tail];
}

function countAll<T>(...items: T[]): number {
  return items.length;
}

class Box<T> {
  constructor(public value: T) {}
  replace(next: T = this.value, ...extras: T[]): number {
    this.value = next;
    return 1 + extras.length;
  }
}

function run(): void {
  console.log(pickOr(10));
  console.log(pickOr(10, 25));
  console.log(pickOr("hi", undefined));

  const p1 = pairWithDefault(7);
  const p2 = pairWithDefault("a", "b");
  console.log(p1[0] + p1[1]);
  console.log(p2[0] + ":" + p2[1]);

  const nums = collect(1, 2, 3, 4);
  console.log(nums.length);
  console.log(nums[0] + nums[3]);
  console.log(countAll<number>());
  console.log(countAll("x", "y"));

  const b = new Box<number>(5);
  console.log(b.replace());
  console.log(b.value);
  console.log(b.replace(9, 10, 11));
  console.log(b.value);
}

run();
`
		want := "10\n25\nhi\n14\na:b\n4\n5\n0\n2\n1\n5\n3\n9\n"
		runDualFiles(t, map[string]string{"main.ts": src}, "main.ts", want)
	})

	t.Run("generic-spread-call", func(t *testing.T) {
		src := `
function packPair<A, B>(a: A, b: B, sep: string = "="): [A, B, string] {
  return [a, b, sep];
}

function collect<T>(head: T, ...tail: T[]): T[] {
  return [head, ...tail];
}

function sumLen<T>(...items: T[]): number {
  return items.length;
}

function run(): void {
  const pair: [string, number] = ["age", 42];
  const r1 = packPair(...pair);
  console.log(r1[0] + r1[2]);
  console.log(r1[1]);
  const full: [string, number, string] = ["k", 7, ":"];
  const r2 = packPair(...full);
  console.log(r2[0] + r2[2]);
  console.log(r2[1]);

  const rest: number[] = [20, 30, 40];
  const merged = collect(10, ...rest, 50);
  console.log(merged.length);
  console.log(merged[0] + merged[4]);

  const tags: string[] = ["a", "b", "c"];
  console.log(sumLen(...tags));
}

run();
`
		want := "age=\n42\nk:\n7\n5\n60\n3\n"
		runDualFiles(t, map[string]string{"main.ts": src}, "main.ts", want)
	})

	t.Run("receiver-type-predicates", func(t *testing.T) {
		src := `
class Animal {
  constructor(public kind: string, public ready: boolean = true) {}

  isDog(): this is Dog {
    return this.kind === "dog";
  }

  assertDog(): asserts this is Dog {
    if (this.kind !== "dog") {
      throw new Error("not-a-dog");
    }
  }

  assertReady(): asserts this {
    if (!this.ready) {
      throw new Error("not-ready");
    }
  }
}

class Dog extends Animal {
  constructor(public name: string) {
    super("dog", true);
  }

  bark(): string {
    return "woof:" + this.name;
  }
}

function inspect(a: Animal): string {
  if (a.isDog()) {
    return a.bark();
  }
  return "other:" + a.kind;
}

function forceBark(a: Animal): string {
  a.assertReady();
  a.assertDog();
  return a.bark();
}

function run(): void {
  const d: Animal = new Dog("rex");
  const c: Animal = new Animal("cat", true);
  const bad: Animal = new Animal("dog", false);

  console.log(inspect(d));
  console.log(inspect(c));
  console.log(forceBark(d));

  try {
    console.log(forceBark(c));
  } catch (e) {
    console.log(e.message);
  }

  try {
    console.log(forceBark(bad));
  } catch (e) {
    console.log(e.message);
  }
}

run();
`
		want := "woof:rex\nother:cat\nwoof:rex\nnot-a-dog\nnot-ready\n"
		runDualFiles(t, map[string]string{"main.ts": src}, "main.ts", want)
	})

	t.Run("call-signature-and-import-type", func(t *testing.T) {
		typesTS := `
export interface Point {
  x: number;
  y: number;
}

export interface Box<T> {
  item: T;
}
`
		mainTS := `
interface Adder {
  (a: number, b: number): number;
}

type Mapper<T, R> = {
  (x: T): R;
};

function applyMapper<T, R>(fn: Mapper<T, R>, v: T): R {
  return fn(v);
}

function manhattan(p: import("./types.ts").Point): number {
  return p.x + p.y;
}

function unwrapBox(b: import("./types.ts").Box<number>): number {
  return b.item * 2;
}

function run(): void {
  const add: Adder = (a: number, b: number): number => a + b;
  console.log(add(15, 27));

  const toLen: Mapper<string, number> = (s: string): number => s.length;
  console.log(applyMapper(toLen, "tynel"));

  const p: import("./types.ts").Point = { x: 11, y: 19 };
  console.log(manhattan(p));

  const b: import("./types.ts").Box<number> = { item: 21 };
  console.log(unwrapBox(b));
}

run();
`
		want := "42\n5\n30\n42\n"
		runDualFiles(t, map[string]string{
			"types.ts": typesTS,
			"main.ts":  mainTS,
		}, "main.ts", want)
	})
}
