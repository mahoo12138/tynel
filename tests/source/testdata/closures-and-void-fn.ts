import { listNew, listPush, listGet, listLen } from "@tynel/collections";

// 1. void 块体与表达式体箭头函数 + void 匿名函数表达式
function runVoidCallbacks(): void {
  let sum = 0;
  const addBlock = (x: number): void => {
    sum += x;
  };
  const logExpr = (msg: string): void => console.log(msg);
  const addFnExpr = function (x: number): void {
    sum += x * 2;
  };
  const discardExpr = (x: number): void => {
    const tmp = x + 1;
    sum += tmp;
  };

  addBlock(10);
  addFnExpr(5);
  discardExpr(3);
  logExpr(`sum=${sum}`);

  // 作为高阶函数参数传入 void 回调
  const forEachNum = (xs: number[], cb: (v: number) => void): void => {
    for (const x of xs) {
      cb(x);
    }
  };
  let prod = 1;
  forEachNum([2, 3, 4], (v: number): void => {
    prod *= v;
  });
  console.log(prod);
}

// 2. 捕获外层 const、函数形参、共享可变 let（双闭包读写同一堆单元）
interface Counter {
  inc: (step: number) => number;
  get: () => number;
  reset: () => void;
}

function makeCounter(start: number): Counter {
  const tag = "cnt";
  let value = start;
  const inc = (step: number): number => {
    value += step;
    return value;
  };
  const get = (): number => value;
  const reset = (): void => {
    value = start;
    console.log(`${tag}:reset`);
  };
  return { inc: inc, get: get, reset: reset };
}

// 3. 多层嵌套闭包（闭包返回闭包，捕获外层箭头参数与外层 let）
function makeAdderChain(a: number): (b: number) => (c: number) => number {
  let calls = 0;
  return (b: number): ((c: number) => number) => {
    return (c: number): number => {
      calls++;
      return a + b + c + calls;
    };
  };
}

// 4. 经典 for (let i = 0; ...) 与 continue / 循环体内修改的每轮独立捕获
function testClassicForCapture(): void {
  const fns = listNew<() => number>();
  for (let i = 0; i < 5; i++) {
    if (i === 2) {
      continue;
    }
    listPush(fns, (): number => i * 10);
    if (i === 3) {
      i += 100;
      listPush(fns, (): number => i);
      i -= 100;
    }
  }
  let out = "";
  for (let k = 0; k < listLen(fns); k++) {
    const f = listGet(fns, k);
    out += `${f()},`;
  }
  console.log(out);
}

// 5. for...of (const / let) 每轮独立捕获
function testForOfCapture(): void {
  const getters = listNew<() => string>();
  const words: string[] = ["a", "b", "c"];
  for (const w of words) {
    listPush(getters, (): string => `[${w}]`);
  }
  const mutGetters = listNew<() => number>();
  const nums: number[] = [1, 2, 3];
  for (let n of nums) {
    listPush(mutGetters, (): number => n);
    n += 10;
  }
  let s = "";
  for (let i = 0; i < listLen(getters); i++) {
    s += listGet(getters, i)();
  }
  console.log(s);
  let total = 0;
  for (let i = 0; i < listLen(mutGetters); i++) {
    total += listGet(mutGetters, i)();
  }
  console.log(total);
}

// 6. 解构绑定 + 默认/剩余参数与闭包组合 + 泛型函数内的闭包
function wrapWithPrefix<T>(items: T[], fmt: (x: T) => string): () => string {
  let idx = 0;
  return (): string => {
    if (idx >= items.length) {
      return "done";
    }
    const res = fmt(items[idx]);
    idx++;
    return res;
  };
}

function testDestructureAndDefaultClosure(): void {
  let { x, y } = { x: 10, y: 20 };
  const bump = (dx: number = 1, ...extra: number[]): number => {
    x += dx;
    for (const e of extra) {
      y += e;
    }
    return x + y;
  };
  console.log(bump());
  console.log(bump(5, 2, 3));

  const next = wrapWithPrefix<number>([7, 8], (n: number): string => `#${n}`);
  console.log(next());
  console.log(next());
  console.log(next());
}

function runAll(): void {
  runVoidCallbacks();

  const { inc: inc1, get: get1, reset: reset1 } = makeCounter(10);
  const { inc: inc2, get: get2 } = makeCounter(100);
  console.log(inc1(3));
  console.log(inc2(5));
  console.log(get1());
  reset1();
  console.log(get1());
  console.log(get2());

  const step1 = makeAdderChain(10);
  const step2a = step1(20);
  const step2b = step1(30);
  console.log(step2a(1));
  console.log(step2b(2));
  console.log(step2a(3));

  testClassicForCapture();
  testForOfCapture();
  testDestructureAndDefaultClosure();
}

runAll();
