import {
  PI,
  E,
  LN2,
  LN10,
  LOG2E,
  LOG10E,
  SQRT1_2,
  SQRT2,
  abs,
  floor,
  ceil,
  trunc,
  round,
  sign,
  sqrt,
  sin as mSin,
  cos,
  tan,
  asin,
  acos,
  atan,
  exp,
  log,
  log2,
  log10,
  min,
  max,
  pow,
  atan2,
  hypot,
} from "@tynel/math";

function trace(tag: number, value: number): number {
  console.log(tag);
  return value;
}

function circleArea(r: number): number {
  return PI * r * r;
}

function shadowAbs(abs: number): number {
  return abs + 1;
}

function genericWithMath<T>(x: T): T {
  const _a = abs(-3);
  const _p = PI;
  return x;
}

const sqrtWrap = (x: number): number => {
  return sqrt(x);
};

function applyNum(fn: (x: number) => number, x: number): number {
  return fn(x);
}

// 1. 常量与函数内外读取
console.log(PI);
console.log(E);
console.log(LN2);
console.log(LN10);
console.log(LOG2E);
console.log(LOG10E);
console.log(SQRT1_2);
console.log(SQRT2);
console.log(circleArea(2));

// 2. 一元基础数学与特殊值边界
console.log(abs(-42));
console.log(abs(-0));
console.log(floor(3.9));
console.log(floor(-3.1));
console.log(ceil(3.1));
console.log(ceil(-0.5));
console.log(trunc(-3.9));
console.log(trunc(-0.5));

// 3. ECMA-262 round 边界
console.log(round(2.5));
console.log(round(-2.5));
console.log(round(-0.5));
console.log(round(-0.25));
console.log(round(0.49999999999999994));
console.log(round(-0));
console.log(round(0 / 0));
console.log(round(1 / 0));
console.log(round(4503599627370496) - 4503599627370496);
console.log(round(4503599627370497) - 4503599627370496);
console.log(round(-4503599627370497) + 4503599627370496);

// 4. sign 与 sqrt
console.log(sign(-9));
console.log(sign(9));
console.log(sign(0));
console.log(sign(-0));
console.log(sign(0 / 0));
console.log(sqrt(9));
console.log(sqrt(-0));
console.log(sqrt(-1));

// 5. 三角与指数/对数（选取精确不动点避免 1 ULP 差异）
console.log(mSin(0));
console.log(cos(PI));
console.log(tan(0));
console.log(asin(0));
console.log(acos(1));
console.log(atan(0));
console.log(exp(0));
console.log(log(E));
console.log(log2(8));
console.log(log10(1000));

// 6. 二元函数、ECMA-262 pow 边界与 ±0 / NaN
console.log(min(3, -4));
console.log(min(0, -0));
console.log(min(0 / 0, 1));
console.log(max(3, -4));
console.log(max(0, -0));
console.log(max(1, 0 / 0));
console.log(pow(2, 10));
console.log(pow(1, 0 / 0));
console.log(pow(1, 1 / 0));
console.log(pow(-1, -1 / 0));
console.log(pow(0 / 0, 0));
console.log(pow(-0, 3));
console.log(atan2(0, -0));
console.log(hypot(3, 4));
console.log(hypot(1 / 0, 0 / 0));

// 7. 从左到右求值顺序、同名遮蔽、泛型组合与箭头包装
console.log(pow(trace(101, 2), trace(102, 3)));
console.log(shadowAbs(9));
console.log(genericWithMath(77));
console.log(applyNum(sqrtWrap, 25));
