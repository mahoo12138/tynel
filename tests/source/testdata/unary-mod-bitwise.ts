// S6B.2 正向覆盖：变量取负 -x / +x、按位取反 ~x、取余 %、32 位位运算
// （& | ^ << >> >>>）以及 %= &= |= ^= <<= >>= >>>= 复合赋值。

interface State {
  flags: number;
  rem: number;
}

function neg(x: number): number {
  return -x;
}

function pos(x: number): number {
  return +x;
}

function bnot(x: number): number {
  return ~x;
}

function runAll(): void {
  // 1. 变量取负与一元 +（含 -0、NaN、±Infinity 语义）
  const zero: number = 0;
  const negZero: number = -0;
  const nanVal: number = 0 / 0;
  const infVal: number = 1 / 0;

  console.log(neg(5));       // -5
  console.log(neg(-7));      // 7
  console.log(neg(zero));    // -0
  console.log(neg(negZero)); // 0
  console.log(neg(nanVal));  // NaN
  console.log(neg(infVal));  // -Inf
  console.log(neg(-infVal)); // +Inf
  console.log(pos(negZero)); // -0
  console.log(pos(42));      // 42

  // 2. 取余 %（ECMA-262 IEEE 754 语义）
  console.log(7 % 2);        // 1
  console.log(-5 % 3);       // -2
  console.log(5 % -3);       // 2
  console.log(-4 % 2);       // -0
  console.log(4 % -2);       // 0
  console.log(negZero % 1);  // -0
  console.log(1 % 0);        // NaN
  console.log(infVal % 2);   // NaN
  console.log(3.5 % infVal); // 3.5

  // 3. 按位取反 ~ 与 32 位位运算（ToInt32 / ToUint32）
  console.log(bnot(0));             // -1
  console.log(bnot(-1));            // 0
  console.log(bnot(nanVal));        // -1
  console.log(bnot(infVal));        // -1
  console.log(bnot(negZero));       // -1
  console.log((2147483648 | 0) === -2147483648);  // true
  console.log(4294967297 | 0);                    // 1
  console.log(nanVal | 0);                        // 0
  console.log(negZero | 0);                       // 0
  console.log(0xff & 0x0f);                       // 15
  console.log(0xaa ^ 0x55);                       // 255
  console.log((1 << 31) === -2147483648);         // true
  console.log(1 << 32);                           // 1
  console.log((1 << -1) === -2147483648);         // true
  console.log(-8 >> 1);                           // -4
  console.log((0x80000000 >>> 1) === 1073741824); // true
  console.log((-1 >>> 0) === 4294967295);         // true

  // 4. 复合赋值：局部 let、对象字段、数组元素与 for 更新
  let x: number = 17;
  x %= 5;
  console.log(x); // 2
  x <<= 3;
  console.log(x); // 16
  x |= 5;
  console.log(x); // 21
  x &= 0x0f;
  console.log(x); // 5
  x ^= 0x03;
  console.log(x); // 6
  x >>= 1;
  console.log(x); // 3
  let u: number = -1;
  u >>>= 24;
  console.log(u); // 255

  const st: State = { flags: 0, rem: 23 };
  st.rem %= 7;
  st.flags |= 1 << 2;
  st.flags |= 1 << 4;
  st.flags ^= 1 << 2;
  console.log(st.rem);   // 2
  console.log(st.flags); // 16

  const slots: number[] = [25, 0xf0];
  slots[0] %= 6;
  slots[1] >>>= 4;
  console.log(slots[0]); // 1
  console.log(slots[1]); // 15

  let acc: number = 0;
  for (let m: number = 1; m < 16; m <<= 1) {
    acc |= m;
  }
  console.log(acc); // 15
}

runAll();
