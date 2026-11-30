import {
  type JsonValue,
  jsonNull,
  jsonBool,
  jsonNumber,
  jsonString,
  jsonArray,
  jsonObject,
  parseJson,
  stringifyJson,
  stringifyJsonPretty,
} from "@tynel/json";
import {
  listNew,
  listPush,
  listLen,
  listGet,
  mapNew,
  mapSet,
  mapSize,
  mapGet,
} from "@tynel/collections";

function describe(v: JsonValue): string {
  switch (v.kind) {
    case "null":
      return "null";
    case "boolean":
      return v.value ? "bool:T" : "bool:F";
    case "number":
      return `num:${v.value}`;
    case "string":
      return `str:${v.value}`;
    case "array":
      return `arr:${listLen(v.items)}`;
    case "object":
      return `obj:${mapSize(v.entries)}`;
  }
}

function run(): void {
  // 1. 构造工厂与 switch(v.kind) 判别缩窄
  const arrItems = listNew<JsonValue>();
  listPush(arrItems, jsonNull());
  listPush(arrItems, jsonBool(true));
  listPush(arrItems, jsonNumber(-0));
  listPush(arrItems, jsonString("a<b&c>\"d\""));
  const arr = jsonArray(arrItems);

  const objMap = mapNew<string, JsonValue>();
  mapSet(objMap, "z", jsonNumber(1));
  mapSet(objMap, "a", arr);
  mapSet(objMap, "m", jsonBool(false));
  const obj = jsonObject(objMap);

  console.log(describe(jsonNull()));
  console.log(describe(jsonBool(true)));
  console.log(describe(jsonNumber(42.5)));
  console.log(describe(jsonString("中文🚀")));
  console.log(describe(arr));
  console.log(describe(obj));

  // 2. 确定性序列化（键按 UTF-16 升序、不转义 <>&、-0 -> 0）
  const s1 = stringifyJson(obj);
  console.log(s1.ok);
  console.log(s1.value);

  // 3. 缩进序列化与非法缩进拒绝
  const p2 = stringifyJsonPretty(obj, 2);
  console.log(p2.ok);
  console.log(p2.value);
  const p0 = stringifyJsonPretty(obj, 0);
  console.log(p0.ok && p0.value === s1.value);
  console.log(stringifyJsonPretty(obj, -1).ok);
  console.log(stringifyJsonPretty(obj, 1.5).ok);
  console.log(stringifyJsonPretty(obj, 17).ok);

  // 4. 严格解析、重复键后写覆盖与往返一致
  const parsed = parseJson("  { \"z\": 1, \"a\": [null, true, -0, \"a<b&c>\\\"d\\\"\"], \"z\": 9, \"m\": false } \r\n");
  console.log(parsed.ok);
  if (parsed.value.kind === "object") {
    const zVal = mapGet(parsed.value.entries, "z");
    if (zVal !== undefined) {
      console.log(describe(zVal));
    }
  }
  const reStr = stringifyJson(parsed.value);
  console.log(reStr.ok);
  console.log(reStr.value);

  // 5. 严格拒绝畸形 JSON 并返回精确行列偏移
  const badTrail = parseJson("{\"a\":1} x");
  console.log(!badTrail.ok && badTrail.offset === 8 && badTrail.line === 1 && badTrail.column === 9);
  const badZero = parseJson("01");
  console.log(!badZero.ok && badZero.offset === 1 && badZero.line === 1 && badZero.column === 2);
  const badMulti = parseJson("{\n  \"a\": [\n    1,\n    ?\n  ]\n}");
  console.log(!badMulti.ok && badMulti.offset === 22 && badMulti.line === 4 && badMulti.column === 5);

  // 6. 非有限数值与循环引用保护（不 panic，返回 ok: false）
  const nanRes = stringifyJson(jsonNumber(0 / 0));
  const infRes = stringifyJson(jsonNumber(1 / 0));
  console.log(!nanRes.ok && nanRes.errorMessage.length > 0);
  console.log(!infRes.ok && infRes.errorMessage.length > 0);

  const cycItems = listNew<JsonValue>();
  const cyc = jsonArray(cycItems);
  listPush(cycItems, cyc);
  const cycRes = stringifyJson(cyc);
  console.log(!cycRes.ok && cycRes.errorMessage.length > 0);

  // 7. 读取已解析数组元素
  const arrParsed = parseJson("[10, \"hi\", {\"k\": true}]");
  if (arrParsed.ok && arrParsed.value.kind === "array") {
    console.log(describe(listGet(arrParsed.value.items, 0)));
    console.log(describe(listGet(arrParsed.value.items, 1)));
    console.log(describe(listGet(arrParsed.value.items, 2)));
  }
}

run();
