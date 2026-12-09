export {};

class Box<T> {
  value: T;
  tag: string;

  constructor(value: T, tag: string) {
    this.value = value;
    this.tag = tag;
  }

  // 泛型类 × 闭包（捕获词法 this 与可变装箱变量）
  makeReader(prefix: string): () => string {
    let calls = 0;
    return () => {
      calls += 1;
      return `${prefix}:${this.tag}#${calls}`;
    };
  }

  // 泛型类 × 泛型方法
  map<U>(fn: (v: T) => U): U {
    return fn(this.value);
  }
}

// 具体类 × 异步方法 × 闭包回调 × try/catch/finally
class AsyncPipeline {
  label: string;
  base: number;

  constructor(label: string, base: number) {
    this.label = label;
    this.base = base;
  }

  async runStep(
    fn: (v: number) => Promise<number>,
    onDone: (label: string) => void
  ): Promise<number> {
    try {
      const out = await fn(this.base);
      return out;
    } finally {
      onDone(this.label);
    }
  }
}

// 泛型函数 × 一等构造器
class Token {
  id: number;
  constructor(id: number) {
    this.id = id;
  }
}

function buildWithCtor<T>(Ctor: new (n: number) => T, n: number): T {
  return new Ctor(n);
}

async function delayDouble(n: number): Promise<number> {
  const base = await Promise.resolve(n);
  return base * 2;
}

async function delayFail(n: number): Promise<number> {
  await Promise.resolve(n);
  throw new Error(`bad:${n}`);
}

function makeEntryClass(label: string, baseSeq: number) {
  let localOffset = 0;
  return class {
    label: string;
    seq: number;
    constructor() {
      localOffset += 1;
      this.label = label;
      this.seq = baseSeq + localOffset;
    }
  };
}

async function run(): Promise<void> {
  const box = new Box<number>(21, "alpha");
  const read = box.makeReader("r");
  console.log(read());
  console.log(read());

  const mapped = box.map<string>((v: number): string => `mapped:${v * 2}`);
  console.log(mapped);

  const pipe = new AsyncPipeline("alpha", box.value);
  let doneCount = 0;
  const markDone = (label: string): void => {
    doneCount += 1;
    console.log(`done:${label}:${doneCount}`);
  };

  const doubled = await pipe.runStep(delayDouble, markDone);
  console.log(`doubled:${doubled}`);

  // 异常路径：async 方法抛错经 finally 后转为拒绝的 Promise
  let caught = "none";
  try {
    await pipe.runStep(delayFail, markDone);
  } catch (e) {
    if (e instanceof Error) {
      caught = e.message;
    }
  }
  console.log(`caught:${caught}`);

  // 泛型工厂 + 一等构造器值
  const tok = buildWithCtor<Token>(Token, 77);
  console.log(`tok:${tok.id}:${tok instanceof Token}`);

  // 闭包捕获外层可变装箱变量 + ClassExpression + 独立运行时身份 + await
  const EntryA = makeEntryClass("A", 100);
  const EntryB = makeEntryClass("B", 200);
  const ea1 = new EntryA();
  const ea2 = new EntryA();
  const eb = new EntryB();
  const eaLabel = await Promise.resolve(`${ea1.label}@${ea1.seq},${ea2.seq}`);
  const ebLabel = await Promise.resolve(`${eb.label}@${eb.seq}`);
  console.log(eaLabel);
  console.log(ebLabel);
  console.log(`id:${ea1 instanceof EntryA},${ea1 instanceof EntryB},${eb instanceof EntryB}`);
}

await run();
