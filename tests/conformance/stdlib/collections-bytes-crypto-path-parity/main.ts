import {
  listNew,
  listPush,
  listSort,
  listToArray,
  mapGet,
  mapNew,
  mapSet,
  setAdd,
  setHas,
  setNew,
  setSize,
} from "@tynel/collections";
import { sbAppend, sbAppendChar, sbNew, sbToString } from "@tynel/text";
import { bytesNew, bytesReadU32BE, bytesToHex, bytesWriteU32BE } from "@tynel/bytes";
import { sha256StringHex } from "@tynel/crypto";
import { basenameWithoutExt, extname, join } from "@tynel/path";

function run(): void {
  const xs = listNew<number>();
  listPush(xs, 3);
  listPush(xs, 1);
  listPush(xs, 2);
  listSort(xs, (a: number, b: number): number => a - b);
  const arr = listToArray(xs);
  console.log(`list=${arr[0]},${arr[1]},${arr[2]}`);

  const m = mapNew<string, number>();
  mapSet(m, "a", 10);
  mapSet(m, "a", 20);
  const v1 = mapGet(m, "a");
  const v2 = mapGet(m, "missing");
  const s1 = v1 !== undefined ? `${v1}` : "none";
  const s2 = v2 !== undefined ? `${v2}` : "none";
  console.log(`map=${s1},${s2}`);

  const s = setNew<string>();
  setAdd(s, "x");
  setAdd(s, "y");
  setAdd(s, "x");
  console.log(`set=${setSize(s)},${setHas(s, "y")}`);

  const sb = sbNew();
  sbAppend(sb, "hi");
  sbAppendChar(sb, 33);
  console.log(`sb=${sbToString(sb)}`);

  const buf = bytesNew(4);
  bytesWriteU32BE(buf, 0, 3735928559);
  console.log(`bytes=${bytesToHex(buf)},${bytesReadU32BE(buf, 0)}`);

  console.log(`sha256=${sha256StringHex("hello")}`);

  const p = join("/a/b/../c", "file.ts");
  console.log(`path=${p}|${basenameWithoutExt(p, ".ts")}|${extname(p)}`);
}

run();
