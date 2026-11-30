import {
  type List,
  type Map,
  type Set,
  listNew,
  listFromArray,
  listLen,
  listGet,
  listPush,
  listToArray,
  listReverse,
  listSlice,
  listExtend,
  listSort,
  arraySort,
  mapNew,
  mapSet,
  mapGet,
  mapHas,
  mapDelete,
  mapSize,
  mapClear,
  mapKeys,
  mapValues,
  setNew,
  setAdd,
  setHas,
  setDelete,
  setSize,
  setClear,
  setValues,
} from "@tynel/collections";
import { fromCharCode } from "@tynel/text";

interface Item {
  key: number;
  tag: string;
}

function joinStrings(xs: string[]): string {
  let out = "";
  for (let i = 0; i < xs.length; i++) {
    if (i > 0) {
      out += ",";
    }
    out += xs[i];
  }
  return out;
}

function joinNumbers(xs: number[]): string {
  let out = "";
  for (let i = 0; i < xs.length; i++) {
    if (i > 0) {
      out += ",";
    }
    out += `${xs[i]}`;
  }
  return out;
}

function joinBools(xs: boolean[]): string {
  let out = "";
  for (let i = 0; i < xs.length; i++) {
    if (i > 0) {
      out += ",";
    }
    out += `${xs[i]}`;
  }
  return out;
}

function runMapBasic(): void {
  const m = mapNew<string, number>();
  const alias: Map<string, number> = m;
  const other = mapNew<string, number>();
  console.log(m === alias);
  console.log(m === other);
  console.log(mapSize(m));
  console.log(mapHas(m, "a"));
  console.log(mapGet(m, "a") ?? -1);

  mapSet(m, "a", 10);
  mapSet(m, "b", 20);
  mapSet(m, "c", 30);
  // 更新已有键应保持原插入位置
  mapSet(m, "b", 25);
  console.log(mapSize(m));
  console.log(joinStrings(mapKeys(m)));
  console.log(joinNumbers(mapValues(m)));
  console.log(mapGet(m, "b") ?? -1);

  // 删除后重插应移至末尾
  console.log(mapDelete(m, "a"));
  console.log(mapDelete(m, "a"));
  mapSet(m, "a", 100);
  console.log(joinStrings(mapKeys(m)));
  console.log(joinNumbers(mapValues(m)));

  // 返回的数组是独立副本
  const ks = mapKeys(m);
  ks[0] = "mutated";
  console.log(joinStrings(mapKeys(m)));

  mapClear(m);
  console.log(mapSize(m));
  console.log(mapHas(m, "b"));
  console.log(mapKeys(m).length);
  console.log(mapValues(m).length);

  // 清空后继续使用
  mapSet(m, "z", 9);
  console.log(mapSize(m));
  console.log(mapGet(m, "z") ?? -1);
}

function runMapSameValueZeroAndUTF16(): void {
  const nm = mapNew<number, string>();
  const negZero = -0;
  const nan1 = 0 / 0;
  const nan2 = 0 / 0;
  mapSet(nm, negZero, "zero");
  console.log(mapHas(nm, 0));
  console.log(mapGet(nm, 0) ?? "none");
  mapSet(nm, 0, "zero2");
  console.log(mapSize(nm));
  // -0 存入键数组时规范化为 +0
  const nkeys = mapKeys(nm);
  console.log(1 / nkeys[0] > 0);

  mapSet(nm, nan1, "nanA");
  console.log(mapHas(nm, nan2));
  mapSet(nm, nan2, "nanB");
  console.log(mapSize(nm));
  console.log(mapGet(nm, nan1) ?? "none");

  const pinf = 1 / 0;
  const ninf = -1 / 0;
  mapSet(nm, pinf, "pos");
  mapSet(nm, ninf, "neg");
  console.log(mapSize(nm));
  console.log(mapGet(nm, pinf) ?? "none");
  console.log(mapGet(nm, ninf) ?? "none");

  // UTF-16 中文、emoji 与孤立代理项键
  const sm = mapNew<string, number>();
  const hi1 = fromCharCode(0xd800);
  const hi2 = fromCharCode(0xd801);
  mapSet(sm, "中文😀", 1);
  mapSet(sm, hi1, 2);
  mapSet(sm, hi2, 3);
  console.log(mapSize(sm));
  console.log(mapGet(sm, "中文😀") ?? -1);
  console.log(mapGet(sm, hi1) ?? -1);
  console.log(mapGet(sm, hi2) ?? -1);

  // 布尔键与对象/可空值
  const bm = mapNew<boolean, number | undefined>();
  mapSet(bm, true, undefined);
  mapSet(bm, false, 7);
  console.log(mapHas(bm, true));
  console.log(mapGet(bm, true) ?? -99);
  console.log(mapGet(bm, false) ?? -99);
  console.log(joinBools(mapKeys(bm)));
}

function runSetAll(): void {
  const s = setNew<string>();
  const alias: Set<string> = s;
  const other = setNew<string>();
  console.log(s === alias);
  console.log(s === other);

  console.log(setAdd(s, "x"));
  console.log(setAdd(s, "y"));
  console.log(setAdd(s, "x"));
  console.log(setAdd(s, "z"));
  console.log(setSize(s));
  console.log(setHas(s, "y"));
  console.log(setHas(s, "w"));
  console.log(joinStrings(setValues(s)));

  console.log(setDelete(s, "y"));
  console.log(setDelete(s, "y"));
  console.log(setAdd(s, "y"));
  console.log(joinStrings(setValues(s)));

  setClear(s);
  console.log(setSize(s));
  console.log(setValues(s).length);

  // Number Set SameValueZero
  const ns = setNew<number>();
  console.log(setAdd(ns, -0));
  console.log(setAdd(ns, 0));
  console.log(setAdd(ns, 0 / 0));
  console.log(setAdd(ns, 0 / 0));
  console.log(setSize(ns));
  const nv = setValues(ns);
  console.log(1 / nv[0] > 0);
}

function runListAndSort(): void {
  const lst: List<number> = listFromArray([1, 2, 3, 4, 5]);
  listReverse(lst);
  console.log(joinNumbers(listToArray(lst)));

  const sub = listSlice(lst, 1, 4);
  console.log(joinNumbers(listToArray(sub)));
  listPush(sub, 99);
  console.log(listLen(lst));
  console.log(listLen(sub));

  const negSub = listSlice(lst, -2, 5);
  console.log(joinNumbers(listToArray(negSub)));

  const extra = [10, 20];
  console.log(listExtend(lst, extra));
  extra[0] = 999;
  console.log(joinNumbers(listToArray(lst)));

  // listSort 原地稳定排序 + 闭包捕获升降序
  const items = listNew<Item>();
  listPush(items, { key: 2, tag: "a" });
  listPush(items, { key: 1, tag: "b" });
  listPush(items, { key: 2, tag: "c" });
  listPush(items, { key: 1, tag: "d" });
  listPush(items, { key: 2, tag: "e" });

  let dir = 1;
  listSort(items, (x: Item, y: Item): number => (x.key - y.key) * dir);
  let tags = "";
  for (let i = 0; i < listLen(items); i++) {
    tags += listGet(items, i).tag;
  }
  console.log(tags);

  dir = -1;
  listSort(items, (x: Item, y: Item): number => (x.key - y.key) * dir);
  let revTags = "";
  for (let i = 0; i < listLen(items); i++) {
    revTags += listGet(items, i).tag;
  }
  console.log(revTags);

  // arraySort 复制稳定排序，不修改原数组
  const orig: Item[] = [
    { key: 3, tag: "p" },
    { key: 1, tag: "q" },
    { key: 3, tag: "r" },
    { key: 1, tag: "s" },
  ];
  const sorted = arraySort(orig, (x: Item, y: Item): number => x.key - y.key);
  let origTags = "";
  let sortedTags = "";
  for (let i = 0; i < orig.length; i++) {
    origTags += orig[i].tag;
    sortedTags += sorted[i].tag;
  }
  console.log(origTags);
  console.log(sortedTags);
}

runMapBasic();
runMapSameValueZeroAndUTF16();
runSetAll();
runListAndSort();
