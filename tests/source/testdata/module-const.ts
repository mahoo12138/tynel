type Config = {
  base: number;
  label: string;
};

// 1. 标量、字符串、布尔模块常量在函数体与箭头函数中读取
const BASE = 100;
const PREFIX = "item:";
const ENABLED = true;

function formatValue(n: number): string {
  if (!ENABLED) {
    return "off";
  }
  return PREFIX + "ok";
}

function addBase(n: number): number {
  return n + BASE;
}

const doubleWithBase = (x: number): number => x * 2 + BASE;

// 2. 静态对象与数组模块常量：跨函数共享同一引用身份，且初始化函数仅执行一次
function buildConfig(): Config {
  console.log("init-config");
  return { base: BASE + 5, label: "v1" };
}

const CONFIG: Config = buildConfig();

function readConfigBase(): number {
  return CONFIG.base;
}

function bumpConfigBase(delta: number): void {
  CONFIG.base += delta;
}

function sameConfig(c: Config): boolean {
  return c === CONFIG;
}

const TABLE: number[] = [10, 20, 30];

function sumTable(): number {
  let total = 0;
  for (let i = 0; i < TABLE.length; i++) {
    total += TABLE[i];
  }
  return total;
}

function setTable(idx: number, val: number): void {
  TABLE[idx] = val;
}

// 3. 联合类型模块常量在函数内缩窄读取
const MAYBE: number | null = 42;

function unwrapMaybe(): number {
  if (MAYBE === null) {
    return -1;
  }
  return MAYBE;
}

// 4. 函数值模块常量与同名局部遮蔽
function inc(x: number): number {
  return x + 1;
}

const OP: (x: number) => number = inc;

function applyOp(x: number): number {
  return OP(x);
}

function shadowBase(BASE: number): number {
  return BASE + 1;
}

function localShadowBase(): number {
  const BASE = 7;
  return BASE;
}

console.log(formatValue(1));
console.log(addBase(23));
console.log(doubleWithBase(5));
console.log(readConfigBase());
bumpConfigBase(15);
console.log(readConfigBase());
console.log(CONFIG.base);
console.log(sameConfig(CONFIG));
console.log(sumTable());
setTable(1, 200);
console.log(sumTable());
console.log(unwrapMaybe());
console.log(applyOp(41));
console.log(shadowBase(9));
console.log(localShadowBase());
console.log(BASE);
