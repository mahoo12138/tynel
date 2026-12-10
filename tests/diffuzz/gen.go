package diffuzz

import (
	"fmt"
	"math/rand"
	"strings"
)

// TopDecl 表示可独立裁剪的顶层声明（类型、辅助函数、类等）。
type TopDecl struct {
	Name string
	Code string
}

// Program 表示一个结构化的合法 Tynel 测试程序，支持确定性渲染与最小化裁剪。
type Program struct {
	Seed      int64
	TopDecls  []TopDecl
	Prelude   []string // 不可裁剪的状态变量初始化（如 acc、tag、log）
	MainStmts []string // 可通过 ddmin 裁剪的语句块
	Epilogue  []string // 最终状态校验和输出
}

// Render 将结构化程序渲染为完整的 Tynel TypeScript 源码。
func (p Program) Render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// diffuzz seed=%d\n", p.Seed)
	for _, d := range p.TopDecls {
		b.WriteString(d.Code)
		b.WriteString("\n\n")
	}
	b.WriteString("async function run(): Promise<void> {\n")
	for _, s := range p.Prelude {
		b.WriteString("  " + s + "\n")
	}
	for _, s := range p.MainStmts {
		for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
			b.WriteString("  " + line + "\n")
		}
	}
	for _, s := range p.Epilogue {
		b.WriteString("  " + s + "\n")
	}
	b.WriteString("}\n\nexport {};\nawait run();\n")
	return b.String()
}

// Generate 基于给定种子确定性地生成一个静态类型合法、必然终止的随机 Tynel 程序，
// 覆盖数值/位运算、字符串与模板字面量、静态对象展开、数组与元组解构、判别联合缩窄、
// 泛型/条件类型/infer/交叉类型、递归类型、类继承与多态、可变闭包装箱、
// 副作用参数求值顺序、async/await 异常栈展开与 using/await using LIFO 资源释放。
func Generate(seed int64) Program {
	rng := rand.New(rand.NewSource(seed))
	prog := Program{
		Seed: seed,
		TopDecls: []TopDecl{
			{
				Name: "Rec",
				Code: `interface Rec {
  a: number;
  b: string;
  flag: boolean;
}`,
			},
			{
				Name: "Tagged",
				Code: `type Tagged =
  | { kind: "num"; v: number }
  | { kind: "str"; s: string };`,
			},
			{
				Name: "evalTagged",
				Code: `function evalTagged(u: Tagged): number {
  switch (u.kind) {
    case "num":
      return u.v;
    case "str":
      return u.s.length;
  }
}`,
			},
			{
				Name: "UnwrapAndMerge",
				Code: `type Wrapped<T> = { item: T };
type Unwrap<T> = T extends Wrapped<infer U> ? U : T;
type TaggedNum = { n: number } & { tag: string };
function identity<T>(x: T): T {
  return x;
}`,
			},
			{
				Name: "NumTree",
				Code: `type NumTree =
  | { kind: "leaf"; v: number }
  | { kind: "node"; left: NumTree; right: NumTree };
function sumTree(t: NumTree): number {
  if (t.kind === "leaf") {
    return t.v;
  }
  return sumTree(t.left) + sumTree(t.right);
}`,
			},
			{
				Name: "makeCounter",
				Code: `function makeCounter(start: number, step: number): (delta: number) => number {
  let cur: number = start;
  return (delta: number): number => {
    cur = cur + step + delta;
    return cur;
  };
}`,
			},
			{
				Name: "Box",
				Code: `class Box {
  value: number;
  label: string;
  constructor(v: number, l: string) {
    this.value = v;
    this.label = l;
  }
  bump(k: number): number {
    this.value = this.value + k;
    return this.value;
  }
}`,
			},
			{
				Name: "ScaledBox",
				Code: `class ScaledBox extends Box {
  factor: number;
  constructor(v: number, l: string, f: number) {
    super(v, l);
    this.factor = f;
  }
  bump(k: number): number {
    return super.bump(k * this.factor);
  }
}`,
			},
			{
				Name: "ScopeGuard",
				Code: `class ScopeGuard {
  id: number;
  out: string[];
  constructor(id: number, out: string[]) {
    this.id = id;
    this.out = out;
  }
  [Symbol.dispose](): void {
    this.out[this.id] = ` + "`d${this.id}`" + `;
  }
}`,
			},
			{
				Name: "AsyncHelpers",
				Code: `async function asyncStep(v: number, delta: number): Promise<number> {
  return v + delta;
}
function combineOrdered(a: number, b: number, c: number): number {
  return a * 100 + b * 10 + c;
}`,
			},
		},
		Prelude: []string{
			fmt.Sprintf("let acc: number = %d;", rng.Intn(37)-18),
			fmt.Sprintf("let flag: boolean = %v;", rng.Intn(2) == 1),
			fmt.Sprintf("let text: string = %q;", pickWord(rng)),
		},
		Epilogue: []string{
			"console.log(acc);",
			"console.log(flag);",
			"console.log(text);",
		},
	}

	numStmts := 7 + rng.Intn(6) // 7..12 条复合语义语句
	for i := 0; i < numStmts; i++ {
		prog.MainStmts = append(prog.MainStmts, genStmt(rng, i))
	}
	return prog
}

func genStmt(rng *rand.Rand, idx int) string {
	switch rng.Intn(12) {
	case 0:
		// 数值算术、取余与 32 位位运算组合
		a := rng.Intn(25) - 12
		b := rng.Intn(7) + 1 // 避开 0 作为除数/模数
		shift := rng.Intn(4)
		ops := []string{"+", "-", "*"}
		op := ops[rng.Intn(len(ops))]
		return fmt.Sprintf(`{
  const x_%d: number = ((acc %s %d) | 0) ^ (%d << %d);
  const r_%d: number = (x_%d %% %d) + ((x_%d & 15) >>> 1);
  acc = acc + r_%d;
}`, idx, op, a, b, shift, idx, idx, b, idx, idx)

	case 1:
		// 模板字符串插值、字符串拼接与比较
		w := pickWord(rng)
		k := rng.Intn(9) + 1
		return fmt.Sprintf(`{
  const s_%d: string = `+"`%s:${acc}:${flag}`"+`;
  if (s_%d.length > %d && text.length < 48) {
    text = text + "-" + %q;
    acc = acc + s_%d.length;
  } else {
    flag = !flag;
  }
}`, idx, w, idx, k, w, idx)

	case 2:
		// 静态对象展开与字段修改
		w := pickWord(rng)
		n := rng.Intn(19) - 9
		return fmt.Sprintf(`{
  const base_%d: Rec = { a: acc + %d, b: %q, flag: flag };
  const next_%d: Rec = { ...base_%d, a: base_%d.a + 3 };
  next_%d.flag = !next_%d.flag;
  acc = acc + next_%d.a + next_%d.b.length;
  flag = next_%d.flag;
}`, idx, n, w, idx, idx, idx, idx, idx, idx, idx, idx)

	case 3:
		// 判别联合构造与 switch 穷尽缩窄
		n := rng.Intn(31) - 15
		w := pickWord(rng)
		return fmt.Sprintf(`{
  const u_%d: Tagged = flag ? { kind: "num", v: %d } : { kind: "str", s: %q };
  acc = acc + evalTagged(u_%d);
}`, idx, n, w, idx)

	case 4:
		// 可变 let 闭包捕获 + 高阶调用
		start := rng.Intn(11) - 5
		step := rng.Intn(5) + 1
		d1 := rng.Intn(7) - 3
		d2 := rng.Intn(7) - 3
		return fmt.Sprintf(`{
  const fn_%d = makeCounter(%d, %d);
  acc = acc + fn_%d(%d) + fn_%d(%d);
}`, idx, start, step, idx, d1, idx, d2)

	case 5:
		// 数组 + 元组 + for...of 解构循环（有限步数保证终止）
		v0 := rng.Intn(9) + 1
		v1 := rng.Intn(9) + 1
		v2 := rng.Intn(9) + 1
		return fmt.Sprintf(`{
  const pairs_%d: [number, string][] = [[%d, %q], [%d, %q], [%d, %q]];
  let sum_%d: number = 0;
  for (const [n_%d, lbl_%d] of pairs_%d) {
    sum_%d = sum_%d + n_%d + lbl_%d.length;
  }
  acc = acc + sum_%d;
}`, idx, v0, pickWord(rng), v1, pickWord(rng), v2, pickWord(rng), idx, idx, idx, idx, idx, idx, idx, idx, idx)

	case 6:
		// 类实例 + try/catch/finally 异常栈展开
		initV := rng.Intn(13) + 1
		bumpV := rng.Intn(7) + 1
		shouldThrow := rng.Intn(2) == 1
		return fmt.Sprintf(`{
  const box_%d = new Box(%d, %q);
  try {
    acc = acc + box_%d.bump(%d);
    if (%v) {
      throw new RangeError("e_%d");
    }
  } catch (err) {
    acc = acc + err.message.length;
  } finally {
    acc = acc + box_%d.label.length;
  }
}`, idx, initV, pickWord(rng), idx, bumpV, shouldThrow, idx, idx)

	case 7:
		// 泛型 + 条件类型 infer + 交叉类型
		v := rng.Intn(17) + 1
		w := pickWord(rng)
		return fmt.Sprintf(`{
  const unwrapped_%d: Unwrap<Wrapped<number>> = identity<number>(%d);
  const tagged_%d: TaggedNum = { n: unwrapped_%d, tag: %q };
  acc = acc + tagged_%d.n + tagged_%d.tag.length;
}`, idx, v, idx, idx, w, idx, idx)

	case 8:
		// 递归判别联合类型求值
		v1 := rng.Intn(9) + 1
		v2 := rng.Intn(9) + 1
		v3 := rng.Intn(9) + 1
		return fmt.Sprintf(`{
  const tree_%d: NumTree = {
    kind: "node",
    left: { kind: "leaf", v: %d },
    right: {
      kind: "node",
      left: { kind: "leaf", v: %d },
      right: { kind: "leaf", v: %d },
    },
  };
  acc = acc + sumTree(tree_%d);
}`, idx, v1, v2, v3, idx)

	case 9:
		// 类继承 + super 方法重写多态分发
		v := rng.Intn(10) + 1
		f := rng.Intn(3) + 2
		k := rng.Intn(5) + 1
		return fmt.Sprintf(`{
  const sb_%d: Box = new ScaledBox(%d, %q, %d);
  acc = acc + sb_%d.bump(%d);
}`, idx, v, pickWord(rng), f, idx, k)

	case 10:
		// 确定性实参求值顺序 + 异步 await 组合
		d1 := rng.Intn(5) + 1
		d2 := rng.Intn(5) + 1
		return fmt.Sprintf(`{
  const ctr_%d = makeCounter(1, 1);
  const ord_%d: number = combineOrdered(ctr_%d(0), ctr_%d(0), ctr_%d(0));
  const aw_%d: number = await asyncStep(%d, %d);
  acc = acc + (ord_%d %% 97) + aw_%d;
}`, idx, idx, idx, idx, idx, idx, d1, d2, idx, idx)

	default:
		// using LIFO 释放 + 有限 while 循环
		limit := 2 + rng.Intn(3)
		return fmt.Sprintf(`{
  const marks_%d: string[] = ["x", "y"];
  {
    using g0_%d = new ScopeGuard(0, marks_%d);
    using g1_%d = new ScopeGuard(1, marks_%d);
    let i_%d: number = 0;
    while (i_%d < %d) {
      acc = acc + i_%d;
      i_%d++;
    }
  }
  if (marks_%d[0] === "d0" && marks_%d[1] === "d1") {
    acc = acc + 7;
  }
}`, idx, idx, idx, idx, idx, idx, idx, limit, idx, idx, idx, idx)
	}
}

var wordBank = []string{"alpha", "beta", "gamma", "delta", "tynel", "nir", "c99", "go"}

func pickWord(rng *rand.Rand) string {
	return wordBank[rng.Intn(len(wordBank))]
}
