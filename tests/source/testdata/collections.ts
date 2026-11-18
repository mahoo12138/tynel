import {
  type List,
  listNew,
  listWithCapacity as withCap,
  listFromArray,
  listLen,
  listCap,
  listGet,
  listSet,
  listPush,
  listPop,
  listClear,
  listToArray,
  arrayFilled,
  arrayRange,
  arrayAppend,
  arrayConcat,
  arraySlice,
  arraySliceFrom,
} from "@tynel/collections";

interface Box {
  label: string;
  score?: number;
}

function wrapPair<T>(first: T, second: T): List<T> {
  const out: List<T> = listNew();
  listPush(out, first);
  listPush(out, second);
  return out;
}

function appendCopy<T>(xs: T[], tail: T): T[] {
  return arrayAppend(xs, tail);
}

function logNum(tag: string, v: number): number {
  console.log(tag);
  return v;
}

function logArr(tag: string, v: number[]): number[] {
  console.log(tag);
  return v;
}

function logList(tag: string, v: List<number>): List<number> {
  console.log(tag);
  return v;
}

function dumpNumArray(xs: number[]): void {
  console.log(xs.length);
  for (let i = 0; i < xs.length; i++) {
    console.log(xs[i]);
  }
}

function runAll(): void {
// 1. 预分配与动态扩容、set/get/pop/clear、引用身份与副本隔离
const pre = withCap<number>(16);
console.log(listLen(pre));
console.log(listCap(pre) >= 16);

const dyn: List<number> = listNew();
const c0 = listCap(dyn);
console.log(c0);
for (let i = 1; i <= 20; i++) {
  const newLen = listPush(dyn, i * 10);
  if (i === 1 || i === 20) {
    console.log(newLen);
  }
}
console.log(listCap(dyn) > c0);
console.log(listCap(dyn) >= 20);
console.log(listGet(dyn, 0));
console.log(listGet(dyn, 19));
listSet(dyn, 1, 999);
console.log(listGet(dyn, 1));
console.log(listPop(dyn));
console.log(listLen(dyn));

const snapArr = listToArray(dyn);
const snapList = listFromArray(snapArr);
listPush(dyn, 777);
listSet(snapList, 0, -5);
console.log(listLen(dyn));
console.log(listLen(snapList));
console.log(snapArr[0]);
console.log(listGet(snapList, 0));
console.log(listGet(dyn, 0));

const dynAlias = dyn;
console.log(dyn === dynAlias);
console.log(dyn !== snapList);

listClear(dyn);
console.log(listLen(dyn));
console.log(listCap(dyn) >= 20);
console.log(listPush(dyn, 42));
console.log(listGet(dyn, 0));

// 2. 多态元素类型：UTF-16 字符串、可选属性对象、可空联合、元组、函数值与嵌套 List
const strs: List<string> = listNew();
listPush(strs, "alpha");
listPush(strs, "中文😀");
listPush(strs, "");
console.log(listLen(strs));
console.log(listGet(strs, 1));
console.log(listGet(strs, 2).length);
console.log(listPop(strs));
console.log(listPop(strs));

const boxes: List<Box> = listNew();
listPush(boxes, { label: "omitted" });
listPush(boxes, { label: "present", score: 88 });
const b0 = listGet(boxes, 0);
const b1 = listGet(boxes, 1);
console.log(b0.label);
console.log(b0.score ?? -1);
console.log(b1.label);
console.log(b1.score ?? -1);

const maybeNums: List<number | null> = listNew();
listPush(maybeNums, null);
listPush(maybeNums, 15);
console.log(listGet(maybeNums, 0) ?? -99);
console.log(listGet(maybeNums, 1) ?? -99);

const pairs: List<[string, number]> = listNew();
listPush(pairs, ["p", 7]);
const p0 = listGet(pairs, 0);
console.log(p0[0]);
console.log(p0[1]);

const fns: List<(x: number) => number> = listNew();
listPush(fns, (x: number): number => x + 1);
listPush(fns, (x: number): number => {
  return x * 3;
});
const f0 = listGet(fns, 0);
const f1 = listGet(fns, 1);
console.log(f0(10));
console.log(f1(10));

const matrix: List<List<number>> = listNew();
listPush(matrix, snapList);
console.log(listGet(matrix, 0) === snapList);
listSet(snapList, 0, 1234);
console.log(listGet(listGet(matrix, 0), 0));

// 3. 用户泛型函数内构造与操作 List<T> 与 T[]
const genNums = wrapPair(3, 4);
console.log(listGet(genNums, 0));
console.log(listGet(genNums, 1));
const genStrs = wrapPair("left", "right");
console.log(listPop(genStrs));
console.log(listPop(genStrs));

const boxArr = arrayFilled<Box>(2, { label: "fill" });
const boxArr2 = arrayAppend(boxArr, { label: "tail", score: 5 });
console.log(boxArr.length);
console.log(boxArr2[0].score ?? -1);
console.log(boxArr2[2].label);
console.log(boxArr2[2].score ?? -1);

// 4. T[] 不可变值语义辅助函数与 ECMA-262 切片边界
const r1 = arrayRange(1, 5);
dumpNumArray(r1);
dumpNumArray(arrayRange(5, 2));
dumpNumArray(arrayRange(-2, 1));

const rApp = appendCopy(r1, 99);
dumpNumArray(r1);
dumpNumArray(rApp);

const filledStr = arrayFilled(3, "hi");
console.log(filledStr.length);
console.log(filledStr[2]);
console.log(arrayFilled(0, 1).length);

const cat = arrayConcat(arrayRange(10, 12), arrayFilled(2, 20));
dumpNumArray(cat);

const base = [10, 20, 30, 40, 50];
const nanNum = 0 / 0;
const posInf = 1 / 0;
const negInf = -1 / 0;
dumpNumArray(arraySlice(base, 1, 4));
dumpNumArray(arraySlice(base, -3, -1));
dumpNumArray(arraySlice(base, -100, 100));
dumpNumArray(arraySlice(base, nanNum, 2));
dumpNumArray(arraySlice(base, negInf, 2));
dumpNumArray(arraySlice(base, 3, posInf));
dumpNumArray(arraySlice(base, 4, 2));
dumpNumArray(arraySliceFrom(base, -2));
dumpNumArray(arraySliceFrom(base, nanNum));
dumpNumArray(arraySliceFrom(base, 99));
dumpNumArray(base);

// 5. 实参从左到右求值顺序
listSet(logList("eval-list", dyn), logNum("eval-idx", 0), logNum("eval-val", 555));
console.log(listGet(dyn, 0));
const ordSlice = arraySlice(logArr("eval-arr", base), logNum("eval-s", 1), logNum("eval-e", 3));
dumpNumArray(ordSlice);
const ordCat = arrayConcat(logArr("eval-left", [1]), logArr("eval-right", [2]));
dumpNumArray(ordCat);
}

runAll();
