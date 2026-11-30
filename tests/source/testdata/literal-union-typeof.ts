type Dir = "north" | "south" | "east" | "west";
type Level = 1 | 2 | 3;
type AlwaysTrue = true;
type Prim = string | number | boolean;
type MaybePrim = Prim | undefined;
type NumOrStr = number | string;

function dirCode(d: Dir): number {
  if (d === "north") {
    return 1;
  }
  if (d === "south") {
    return 2;
  }
  if (d === "east") {
    return 3;
  }
  return 4;
}

function levelWeight(l: Level): number {
  if (l === 1) {
    return 10;
  }
  if (l === 2) {
    return 20;
  }
  return 30;
}

function checkFlag(f: AlwaysTrue): number {
  if (f === true) {
    return 99;
  }
  return 0;
}

function describePrim(v: MaybePrim): string {
  if (typeof v === "string") {
    return "str:" + v;
  }
  if (typeof v === "number") {
    if (v === 42) {
      return "num:42";
    }
    return "num:other";
  }
  if (typeof v === "boolean") {
    return v ? "bool:true" : "bool:false";
  }
  return "undef";
}

function typeofSwitch(v: MaybePrim): string {
  switch (typeof v) {
    case "string":
      return "sw-str:" + v;
    case "number":
      return v === 7 ? "sw-num:7" : "sw-num";
    case "boolean":
      return v ? "sw-bool:T" : "sw-bool:F";
    case "undefined":
      return "sw-undef";
  }
}

function widenAndNarrow(x: NumOrStr): string {
  const wide: Prim = x;
  if (typeof wide !== "boolean") {
    const back: NumOrStr = wide;
    if (typeof back === "string") {
      return "s=" + back;
    }
    return back === 5 ? "n=5" : "n=other";
  }
  return "never-bool";
}

function scalarCompare(v: Prim | null): string {
  if (v === null) {
    return "null";
  }
  if (v === "ok") {
    return "eq-ok";
  }
  if (v === 10) {
    return "eq-10";
  }
  if (v === false) {
    return "eq-false";
  }
  if (v !== "no") {
    return "not-no";
  }
  return "is-no";
}

function ternaryUnion(flag: boolean): NumOrStr {
  return flag ? 123 : "abc";
}

console.log(dirCode("north"));
console.log(dirCode("west"));
console.log(levelWeight(2));
console.log(checkFlag(true));

console.log(describePrim("hi"));
console.log(describePrim(42));
console.log(describePrim(3));
console.log(describePrim(true));
console.log(describePrim(false));
console.log(describePrim(undefined));

console.log(typeofSwitch("go"));
console.log(typeofSwitch(7));
console.log(typeofSwitch(false));
console.log(typeofSwitch(undefined));

console.log(widenAndNarrow("hello"));
console.log(widenAndNarrow(5));
console.log(widenAndNarrow(9));

console.log(scalarCompare(null));
console.log(scalarCompare("ok"));
console.log(scalarCompare(10));
console.log(scalarCompare(false));
console.log(scalarCompare("no"));
console.log(scalarCompare(true));

const t1 = ternaryUnion(true);
const t2 = ternaryUnion(false);
console.log(describePrim(t1));
console.log(describePrim(t2));
