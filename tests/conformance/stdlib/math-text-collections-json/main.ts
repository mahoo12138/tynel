import { pow } from "@tynel/math";
import { trim, toUpperCase } from "@tynel/text";
import { listNew, listPush, listLen, mapNew, mapSet } from "@tynel/collections";
import { jsonNumber, jsonString, jsonObject, stringifyJson } from "@tynel/json";
import type { JsonValue } from "@tynel/json";

const p = pow(2, 3);
console.log("math=" + (p === 8 ? "8" : "bad"));

const cleaned = toUpperCase(trim("  tynel  "));
console.log("text=" + cleaned);

const xs = listNew<number>();
listPush(xs, 10);
listPush(xs, 20);
console.log("list=" + (listLen(xs) === 2 ? "2" : "bad"));

const entries = mapNew<string, JsonValue>();
mapSet(entries, "b", jsonString("ok"));
mapSet(entries, "a", jsonNumber(1));
const out = stringifyJson(jsonObject(entries));
console.log("json=" + out.value);
