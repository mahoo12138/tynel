function side(tag: string, val: number): number {
  console.log(tag);
  return val;
}

// 1. 惰性默认参数：给实参时不求值；省略或传 undefined 时求值；可引用前置参数
function calc(a: number, b: number = side("def-b", a * 2), c: number = side("def-c", b + 1)): number {
  return a + b + c;
}

console.log(calc(3, 10, 20));
console.log(calc(3));
console.log(calc(3, undefined, 100));
console.log(calc(4, 5, undefined));

// 2. 剩余参数：0、1、多个实参，且按从左到右求值
function sumAll(prefix: string, ...xs: number[]): string {
  let total = 0;
  for (const x of xs) {
    total += x;
  }
  return `${prefix}:${xs.length}:${total}`;
}

console.log(sumAll("zero"));
console.log(sumAll("one", 7));
console.log(sumAll("many", side("arg1", 10), side("arg2", 20), side("arg3", 30)));

// 3. 箭头函数与函数表达式的默认参数与剩余参数
const inc = (x: number, step: number = 2): number => x + step;
console.log(inc(5));
console.log(inc(5, 10));
console.log(inc(5, undefined));

const joinNums = (...nums: number[]): number => {
  let s = 0;
  for (const n of nums) {
    s += n;
  }
  return s;
};
console.log(joinNums());
console.log(joinNums(1, 2, 3, 4));
