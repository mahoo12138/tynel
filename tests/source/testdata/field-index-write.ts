// S6B.1 正向覆盖：对象字段写入、数组元素写入、可选属性写入、复合赋值、自增自减、
// 共享引用观测、原地冒泡排序、for 更新子句以及严格从左到右单次求值顺序。

interface Counter {
  value: number;
  label: string;
}

interface NodeBox {
  inner: Counter;
  opt?: number;
}

function bumpCounter(c: Counter, delta: number): void {
  c.value += delta;
  c.label += "!";
}

function swap(xs: number[], i: number, j: number): void {
  const tmp: number = xs[i];
  xs[i] = xs[j];
  xs[j] = tmp;
}

function bubbleSort(xs: number[]): void {
  const n: number = xs.length;
  for (let i: number = 0; i < n; i++) {
    for (let j: number = 0; j < n - 1 - i; j++) {
      if (xs[j] > xs[j + 1]) {
        swap(xs, j, j + 1);
      }
    }
  }
}

function pickObj(c: Counter, tag: string): Counter {
  console.log(tag);
  return c;
}

function pickArr(xs: number[], tag: string): number[] {
  console.log(tag);
  return xs;
}

function pickIdx(idx: number, tag: string): number {
  console.log(tag);
  return idx;
}

function sideVal(v: number, tag: string): number {
  console.log(tag);
  return v;
}

function mutateAndReturn(c: Counter, next: number, ret: number): number {
  c.value = next;
  return ret;
}

function runAll(): void {
  // 1. 基本对象字段写入与共享引用
  const c: Counter = { value: 1, label: "a" };
  const aliasC: Counter = c;
  c.value = 10;
  console.log(aliasC.value); // 10
  bumpCounter(c, 5);
  console.log(c.value); // 15
  console.log(c.label); // a!

  // 2. 嵌套对象字段写入与可选属性写入（实体值与 undefined）
  const box: NodeBox = { inner: c };
  console.log(box.opt ?? -1); // -1
  box.opt = 99;
  console.log(box.opt ?? -1); // 99
  box.opt = undefined;
  console.log(box.opt ?? -1); // -1
  box.inner.value -= 3;
  box.inner.value *= 2;
  box.inner.value /= 4;
  console.log(c.value); // 6

  // 3. 对象字段自增自减与 for 更新
  c.value++;
  ++c.value;
  c.value--;
  console.log(c.value); // 7
  for (let i: number = 0; i < 3; c.value += 2) {
    i++;
  }
  console.log(c.value); // 13

  // 4. 数组元素写入、共享引用与原地冒泡排序
  const nums: number[] = [4, 1, 3, 2];
  const aliasNums: number[] = nums;
  nums[0] = 5;
  console.log(aliasNums[0]); // 5
  bubbleSort(nums);
  console.log(nums[0]); // 1
  console.log(nums[1]); // 2
  console.log(nums[2]); // 3
  console.log(nums[3]); // 5

  // 5. 数组元素复合赋值、自增自减、字符串数组与嵌套数组
  nums[1] += 10;
  nums[1] -= 2;
  nums[1] *= 3;
  nums[1] /= 5;
  console.log(nums[1]); // 6
  nums[0]++;
  ++nums[0];
  nums[0]--;
  --nums[0];
  console.log(nums[0]); // 1

  const words: string[] = ["hi", "tynel"];
  words[0] += "!";
  console.log(words[0]); // hi!

  const grid: number[][] = [[1, 2], [3, 4]];
  grid[1][0] = 42;
  console.log(grid[1][0]); // 42

  // 6. 严格从左到右求值顺序与单次求值
  pickObj(c, "obj-1").value = sideVal(100, "rhs-1");
  console.log(c.value); // 100

  pickArr(nums, "arr-1")[pickIdx(2, "idx-1")] = sideVal(77, "rhs-2");
  console.log(nums[2]); // 77

  // 复合赋值：先读旧值再求值 rhs（ECMA-262 顺序），且基址只求值一次
  pickObj(c, "obj-2").value += mutateAndReturn(c, 500, 23);
  console.log(c.value); // 123 (100 + 23，而非 500 + 23)

  pickArr(nums, "arr-2")[pickIdx(3, "idx-2")] += sideVal(10, "rhs-3");
  console.log(nums[3]); // 15

  pickArr(nums, "arr-3")[pickIdx(3, "idx-3")]++;
  console.log(nums[3]); // 16
}

runAll();
