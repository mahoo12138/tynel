import {
  type JsonValue,
  jsonNumber,
  jsonString,
  jsonArray,
  jsonObject,
  parseJson,
  stringifyJson,
  stringifyJsonPretty,
} from "@tynel/json";
import { readTextFile } from "@tynel/fs";
import { argAt } from "@tynel/process";
import {
  listNew,
  listPush,
  listLen,
  listGet,
  mapNew,
  mapSet,
  mapKeys,
  mapGet,
} from "@tynel/collections";

function countNodes(v: JsonValue): number {
  switch (v.kind) {
    case "null":
    case "boolean":
    case "number":
    case "string":
      return 1;
    case "array": {
      let sum = 1;
      const n = listLen(v.items);
      for (let i = 0; i < n; i++) {
        sum += countNodes(listGet(v.items, i));
      }
      return sum;
    }
    case "object": {
      let sum = 1;
      const ks = mapKeys(v.entries);
      for (let i = 0; i < ks.length; i++) {
        const child = mapGet(v.entries, ks[i]);
        if (child !== undefined) {
          sum += countNodes(child);
        }
      }
      return sum;
    }
  }
}

function run(): void {
  const filePath = argAt(0);
  const txtRes = readTextFile(filePath);
  if (!txtRes.ok) {
    console.log(-1);
    return;
  }
  let acc = 0;
  for (let round = 0; round < 12; round++) {
    const p1 = parseJson(txtRes.value);
    if (!p1.ok) {
      acc -= 10000;
    }
    const c1 = countNodes(p1.value);
    const s1 = stringifyJson(p1.value);
    const p2 = parseJson(s1.value);
    const s2 = stringifyJson(p2.value);
    const sp = stringifyJsonPretty(p2.value, 2);
    if (s1.ok && s2.ok && sp.ok && s1.value === s2.value) {
      acc += c1;
    }

    // 额外分配一批临时 JsonValue 图施压 GC
    const m = mapNew<string, JsonValue>();
    const xs = listNew<JsonValue>();
    for (let j = 0; j < 8; j++) {
      listPush(xs, jsonNumber(round * 10 + j));
      listPush(xs, jsonString(`item-${round}-${j}`));
    }
    mapSet(m, "round", jsonNumber(round));
    mapSet(m, "items", jsonArray(xs));
    const built = jsonObject(m);
    const bs = stringifyJson(built);
    if (bs.ok) {
      acc += countNodes(built);
    }
  }
  console.log(acc);
}

run();
