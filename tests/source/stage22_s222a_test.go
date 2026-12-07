package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestS222LogicalCompoundAssignment 验证 S22.2a 短路逻辑复合赋值（||=、&&=、??=）：
// - 局部 let、闭包捕获装箱 let、静态对象字段、数组元素、类静态字段、实例/静态 getter+setter 访问器
// - 验证左值接收者与下标只求值一次，短路未触发时不求值右操作数且不调用 setter
// - 验证 ??= 覆盖 T | null、T | undefined、T | null | undefined 及非空具体类型
// - 验证 for 更新位置支持 ||= / &&= / ??=
// - GoFork / C99 双后端一致 + TYNEL_CHECKER=sema 通过
func TestS222LogicalCompoundAssignment(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	t.Run("dual-backend-and-sema", func(t *testing.T) {
		proj := t.TempDir()
		src := `
interface Box {
  flag: boolean;
  val: number | null;
  opt: string | undefined;
  both: number | null | undefined;
}

class Holder {
  static sflag: boolean = false;
  static sval: number | null = null;
  static setCount: number = 0;

  private _flag: boolean;
  private _val: number | null;
  writes: number;

  constructor(flag: boolean, val: number | null) {
    this._flag = flag;
    this._val = val;
    this.writes = 0;
  }

  get flag(): boolean {
    return this._flag;
  }
  set flag(v: boolean) {
    this.writes++;
    this._flag = v;
  }

  get val(): number | null {
    return this._val;
  }
  set val(v: number | null) {
    this.writes++;
    this._val = v;
  }

  static get cached(): number | null {
    return Holder.sval;
  }
  static set cached(v: number | null) {
    Holder.setCount++;
    Holder.sval = v;
  }
}

function run(): void {
  let rhsCalls = 0;
  const tickBool = (v: boolean): boolean => {
    rhsCalls++;
    return v;
  };
  const tickNum = (v: number): number => {
    rhsCalls++;
    return v;
  };
  const tickStr = (v: string): string => {
    rhsCalls++;
    return v;
  };

  // 1. 局部 let: ||= / &&=
  let a = false;
  a ||= tickBool(true);
  a ||= tickBool(false); // 短路：不求值右侧
  console.log(a);
  console.log(rhsCalls); // 1

  let b = true;
  b &&= tickBool(false);
  b &&= tickBool(true); // 短路：不求值右侧
  console.log(b);
  console.log(rhsCalls); // 2

  // 2. 局部 let: ??= (T | null, T | undefined, T | null | undefined, 非空具体类型)
  let n1: number | null = null;
  n1 ??= tickNum(42);
  n1 ??= tickNum(99); // 短路
  console.log(n1 ?? -1);
  console.log(rhsCalls); // 3

  let s1: string | undefined = undefined;
  s1 ??= tickStr("hello");
  s1 ??= tickStr("world"); // 短路
  console.log(s1 ?? "none");
  console.log(rhsCalls); // 4

  let m1: number | null | undefined = null;
  m1 ??= tickNum(7);
  m1 ??= tickNum(8); // 短路
  let m2: number | null | undefined = undefined;
  m2 ??= tickNum(11);
  m2 ??= tickNum(12); // 短路
  console.log((m1 === null || m1 === undefined ? -1 : m1) + (m2 === null || m2 === undefined ? -1 : m2));
  console.log(rhsCalls); // 6

  let solid = 10;
  solid ??= tickNum(20); // 非空具体类型：永不求值右侧
  console.log(solid);
  console.log(rhsCalls); // 6

  // 3. 闭包捕获装箱 let
  let cap: number | null = null;
  const fillCap = (): void => {
    cap ??= tickNum(55);
  };
  fillCap();
  fillCap(); // 第二次短路
  console.log(cap ?? -1);
  console.log(rhsCalls); // 7

  // 4. 对象字段：接收者表达式只求值一次
  const mkNullNum = (): number | null => null;
  const mkUndefStr = (): string | undefined => undefined;
  const mkNullishNum = (): number | null | undefined => undefined;
  const box: Box = { flag: false, val: mkNullNum(), opt: mkUndefStr(), both: mkNullishNum() };
  let recvCalls = 0;
  const getBox = (): Box => {
    recvCalls++;
    return box;
  };
  getBox().flag ||= tickBool(true);
  getBox().flag ||= tickBool(false); // 接收者求值 1 次，右侧不求值
  getBox().val ??= tickNum(123);
  getBox().val ??= tickNum(456);
  getBox().opt ??= tickStr("ok");
  getBox().both ??= tickNum(9);
  console.log(recvCalls); // 6
  console.log(rhsCalls);  // 11
  console.log(box.flag);
  console.log(box.val ?? -1);
  console.log(box.opt ?? "bad");
  const bv = box.both;
  console.log(bv === null || bv === undefined ? -1 : bv);

  // 5. 数组元素：接收者与下标各只求值一次
  const arr: (number | null)[] = [null, 5];
  let idxCalls = 0;
  const pickIdx = (i: number): number => {
    idxCalls++;
    return i;
  };
  arr[pickIdx(0)] ??= tickNum(88);
  arr[pickIdx(1)] ??= tickNum(99); // 短路，但下标仍只求值 1 次
  console.log(idxCalls); // 2
  console.log(rhsCalls); // 12
  console.log((arr[0] ?? -1) + (arr[1] ?? -1)); // 93

  // 6. 类静态字段与实例/静态访问器（短路时不调用 setter）
  Holder.sflag ||= tickBool(true);
  Holder.sflag ||= tickBool(false);
  Holder.cached ??= tickNum(300);
  Holder.cached ??= tickNum(400); // 不调用 setter
  console.log(Holder.sflag);
  console.log(Holder.cached ?? -1);
  console.log(Holder.setCount); // 1
  console.log(rhsCalls);        // 14

  const h = new Holder(true, null);
  h.flag ||= tickBool(false); // 短路：不调用 setter
  h.flag &&= tickBool(false); // 触发：调用 setter (writes=1)
  h.flag &&= tickBool(true);  // 短路：不调用 setter
  h.val ??= tickNum(77);      // 触发：调用 setter (writes=2)
  h.val ??= tickNum(88);      // 短路：不调用 setter
  console.log(h.flag);
  console.log(h.val ?? -1);
  console.log(h.writes); // 2
  console.log(rhsCalls); // 16

  // 7. for 更新位置
  let loops = 0;
  for (let done = false; !done; done ||= true) {
    loops++;
  }
  console.log(loops); // 1
}

run();
`
		if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入 main.ts 失败：%v", err)
		}

		want := strings.Join([]string{
			"true",
			"1",
			"false",
			"2",
			"42",
			"3",
			"hello",
			"4",
			"18",
			"6",
			"10",
			"6",
			"55",
			"7",
			"6",
			"11",
			"true",
			"123",
			"ok",
			"9",
			"2",
			"12",
			"93",
			"true",
			"300",
			"1",
			"14",
			"false",
			"77",
			"2",
			"16",
			"1",
		}, "\n") + "\n"

		runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
	})

	t.Run("rejected-non-boolean-and-value-position", func(t *testing.T) {
		cases := []struct {
			name     string
			src      string
			wantCode string
		}{
			{
				name:     "or-assign-number-rejected",
				src:      "function f(): void {\n  let x = 0;\n  x ||= 1;\n}\nf();\n",
				wantCode: "cap.bad-type",
			},
			{
				name:     "and-assign-string-rejected",
				src:      "function f(): void {\n  let s = \"a\";\n  s &&= \"b\";\n}\nf();\n",
				wantCode: "cap.bad-type",
			},
			{
				name:     "logical-assign-in-value-position-rejected",
				src:      "function f(): boolean {\n  let b = false;\n  return (b ||= true);\n}\nconsole.log(f());\n",
				wantCode: "cap.assignment-value",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				proj := t.TempDir()
				if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(tc.src), 0o600); err != nil {
					t.Fatalf("写入 main.ts 失败：%v", err)
				}
				cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
				out, err := cmd.CombinedOutput()
				if err == nil {
					t.Fatalf("期望拒绝，实际通过：%s", string(out))
				}
				exitErr, ok := err.(*exec.ExitError)
				if !ok || exitErr.ExitCode() != 3 {
					t.Fatalf("期望退出码 3 (Capability)，实际 %v，输出：%s", err, string(out))
				}
				if !strings.Contains(string(out), tc.wantCode) {
					t.Fatalf("期望诊断码 %s，实际：%s", tc.wantCode, string(out))
				}
			})
		}
	})
}
