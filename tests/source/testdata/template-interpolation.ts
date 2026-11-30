function logNum(n: number): number {
  console.log(n);
  return n;
}

function logStr(s: string): string {
  console.log(s);
  return s;
}

function logBool(b: boolean): boolean {
  console.log(b);
  return b;
}

// 1. 基本插值与严格从左到右求值顺序
const s1 = `a=${logNum(1)}, b=${logStr("hi")}, c=${logBool(true)}`;
console.log(s1);

// 2. 数字特殊值按 ECMA-262 ToString 语义：-0 -> "0", ±Infinity, NaN, 0.1+0.2
const negZero = -0;
const posInf = 1 / 0;
const negInf = -1 / 0;
const nanVal = 0 / 0;
console.log(`nz=${negZero} pinf=${posInf} ninf=${negInf} nan=${nanVal}`);
console.log(`sum=${0.1 + 0.2} bool=${false}`);

// 3. 嵌套模板字符串与无前后缀插值
function label(kind: string, line: number): string {
  return `[${`${kind}:${line}`}]`;
}
console.log(label("ident", 42));
console.log(`${100}`);
