package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestS293Wave3Expressiveness(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runChecksAndBackends := func(t *testing.T, name, src, want string) {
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

	t.Run("const-enum-and-constant-folding", func(t *testing.T) {
		src := `
const enum Perm {
  None = 0,
  Read = 1 << 0,
  Write = 1 << 1,
  Exec = 1 << 2,
  RW = Read | Write,
  All = RW | Exec,
  Next,
}

const enum Base {
  Offset = 10,
}

enum Derived {
  Start = Base.Offset * 2 + 5,
  Neg = -3,
  Inverted = ~0,
  Tag = "v" + "_1",
}

function hasWrite(p: number): boolean {
  return (p & Perm.Write) !== 0;
}

console.log(Perm.None);
console.log(Perm.Read);
console.log(Perm.RW);
console.log(Perm.All);
console.log(Perm.Next);
console.log(hasWrite(Perm.RW));
console.log(hasWrite(Perm.Read));
console.log(Derived.Start);
console.log(Derived.Neg);
console.log(Derived.Inverted);
console.log(Derived.Tag);
`
		runChecksAndBackends(t, "const_enum_folding", src, "0\n1\n3\n7\n8\ntrue\nfalse\n25\n-3\n-1\nv_1\n")
	})

	t.Run("computed-enum-members-top-level", func(t *testing.T) {
		src := `
class Seed {
  static counter: number = 0;
}
function nextSeed(step: number): number {
  Seed.counter += step;
  return Seed.counter * 10;
}

enum Runtime {
  First = nextSeed(1),
  Second = First + nextSeed(2),
  Tag = "ok",
}

function readAll(): number {
  return Runtime.First + Runtime.Second;
}

console.log(readAll());
console.log(Runtime.First);
console.log(Runtime.Tag);
console.log(Seed.counter);
`
		runChecksAndBackends(t, "computed_enum_top", src, "50\n10\nok\n3\n")
	})

	t.Run("local-block-scoped-enums", func(t *testing.T) {
		src := `
function classify(n: number): void {
  const enum Mode {
    Zero = 0,
    Double = 1 << 1,
  }

  enum Dynamic {
    Scaled = n * 3,
    Next = Scaled + 1,
    Label = "ok",
  }

  let m: Mode = Mode.Zero;
  if (n > 0) {
    m = Mode.Double;
  }

  let tag: string = "";
  switch (m) {
    case Mode.Zero:
      tag = "zero";
      break;
    case Mode.Double:
      tag = "double";
      break;
  }

  {
    const enum Inner {
      Flag = 42,
    }
    console.log(tag);
    console.log(Dynamic.Scaled);
    console.log(Dynamic.Next);
    console.log(Dynamic.Label);
    console.log(Inner.Flag);
  }
}

classify(0);
classify(4);
`
		runChecksAndBackends(t, "local_block_enums", src, "zero\n0\n1\nok\n42\ndouble\n12\n13\nok\n42\n")
	})

	t.Run("namespace-and-exported-const-enum", func(t *testing.T) {
		dir := t.TempDir()
		lib := `
export const enum Http {
  Ok = 200,
  Created = Ok + 1,
  NotFound = 400 + 4,
}

export namespace Net {
  export const enum Proto {
    Tcp = 1,
    Udp = 1 << 1,
  }
}
`
		main := `
import { Http, Net } from "./lib.ts";

console.log(Http.Ok);
console.log(Http.Created);
console.log(Http.NotFound);
console.log(Net.Proto.Tcp);
console.log(Net.Proto.Udp);
`
		if err := os.WriteFile(filepath.Join(dir, "lib.ts"), []byte(lib), 0o644); err != nil {
			t.Fatalf("写入 lib.ts 失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.ts"), []byte(main), 0o644); err != nil {
			t.Fatalf("写入 main.ts 失败: %v", err)
		}
		want := "200\n201\n404\n1\n2\n"

		chkDefault := exec.Command(tynel, "check", "--root", dir, "main.ts")
		if out, err := chkDefault.CombinedOutput(); err != nil {
			t.Fatalf("默认 check 失败: %v\n%s", err, string(out))
		}
		chkSema := exec.Command(tynel, "check", "--root", dir, "main.ts")
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败: %v\n%s", err, string(out))
		}
		runGo := exec.Command(tynel, "run", "--root", dir, "main.ts")
		if out, err := runGo.CombinedOutput(); err != nil || string(out) != want {
			t.Fatalf("GoFork run 失败或输出不匹配: err=%v out=%s", err, string(out))
		}
		runC99 := exec.Command(tynel, "run", "--root", dir, "main.ts")
		runC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		if out, err := runC99.CombinedOutput(); err != nil || string(out) != want {
			t.Fatalf("C99 run 失败或输出不匹配: err=%v out=%s", err, string(out))
		}
	})
}
