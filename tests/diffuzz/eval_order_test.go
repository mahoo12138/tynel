package diffuzz

import (
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestDeterministicEvaluationOrder2x2 验证 Stage 26.1 确定性求值语义：
// 同一组包含副作用的表达式在 Default/SEMA × GoFork/C99 四路构建下必须产出完全一致的从左到右求值轨迹。
func TestDeterministicEvaluationOrder2x2(t *testing.T) {
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}

	src := `
export {};

const state = { g: 10 };

function traceNum(tag: string, value: number): number {
  console.log(tag);
  return value;
}

function traceStr(tag: string, value: string): string {
  console.log(tag);
  return value;
}

function bump(): number {
  state.g = state.g + 5;
  console.log("bump");
  return state.g;
}

function sum3(a: number, b: number, c: number): number {
  return a + b + c;
}

function makeAdder(base: number): (a: number, b: number) => number {
  console.log("get-callee");
  return (a: number, b: number): number => base + a + b;
}

class Box {
  v: number;
  constructor(a: number, b: number) {
    this.v = a * 10 + b;
  }
  add(x: number, y: number): number {
    return this.v + x + y;
  }
  static combine(x: number, y: number): number {
    return x * 100 + y;
  }
}

function getBox(b: Box): Box {
  console.log("get-box");
  return b;
}

function getArr(xs: number[]): number[] {
  console.log("get-arr");
  return xs;
}

async function asyncTrace(tag: string, v: number): Promise<number> {
  console.log(tag);
  return v;
}

async function runAsync(): Promise<number> {
  return sum3(
    await asyncTrace("aw1", 10),
    await asyncTrace("aw2", 20),
    await asyncTrace("aw3", 30),
  );
}

async function runAll(): Promise<void> {
  // 1. 普通函数调用实参从左到右
  console.log(sum3(traceNum("arg1", 1), traceNum("arg2", 2), traceNum("arg3", 3)));

  // 2. 间接函数/闭包调用：先 callee 再实参从左到右
  console.log(makeAdder(100)(traceNum("c1", 2), traceNum("c2", 3)));

  // 3. 构造器、实例方法、静态方法调用
  const box = new Box(traceNum("ctor1", 4), traceNum("ctor2", 5));
  console.log(getBox(box).add(traceNum("m1", 6), traceNum("m2", 7)));
  console.log(Box.combine(traceNum("st1", 8), traceNum("st2", 9)));

  // 4. 嵌套副作用表达式
  console.log(
    sum3(
      traceNum("n1", 1) + traceNum("n2", 2),
      traceNum("n3", 3) * traceNum("n4", 4),
      traceNum("n5", 5) - traceNum("n6", 6),
    ),
  );

  // 5. 状态读与右侧副作用修改（左操作数必须先于右操作数快照）
  state.g = 10;
  console.log(state.g + bump());
  state.g = 10;
  console.log(state.g === bump());
  state.g = 10;
  console.log(sum3(state.g, bump(), state.g));
  console.log(traceStr("s1", "A") + traceStr("s2", "B"));

  // 6. 属性赋值与索引赋值求值顺序
  getBox(box).v = traceNum("set-prop", 77);
  console.log(box.v);
  const xs = [1, 2, 3];
  getArr(xs)[traceNum("set-idx", 1)] = traceNum("set-val", 88);
  console.log(xs[1]);

  // 7. 多个 await 参与实参计算
  console.log(await runAsync());
}

await runAll();
`

	res := RunDifferential(root, h, src)
	if !res.OK {
		t.Fatalf("2×2 确定性求值语义差分失败 [stage=%s]: %s\ngofork:\n%s\nc99:\n%s",
			res.Stage, res.Reason, res.GoForkStdout, res.C99Stdout)
	}

	wantLines := []string{
		"arg1", "arg2", "arg3", "6",
		"get-callee", "c1", "c2", "105",
		"ctor1", "ctor2", "get-box", "m1", "m2", "58",
		"st1", "st2", "809",
		"n1", "n2", "n3", "n4", "n5", "n6", "14",
		"bump", "25",
		"bump", "false",
		"bump", "40",
		"s1", "s2", "AB",
		"get-box", "set-prop", "77",
		"get-arr", "set-idx", "set-val", "88",
		"aw1", "aw2", "aw3", "60",
	}
	want := strings.Join(wantLines, "\n") + "\n"
	if res.GoForkStdout != want {
		t.Fatalf("输出轨迹与规范不符:\ngot:\n%s\nwant:\n%s", res.GoForkStdout, want)
	}
}
