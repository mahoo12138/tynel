import type { Score } from "./types.ts";
import { fromB } from "./b.ts";
import { fromA } from "./a.ts";

console.log("init:main");
const total: Score = fromB() + fromA();
console.log(total);
