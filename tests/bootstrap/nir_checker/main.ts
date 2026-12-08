import {
  type JsonValue,
  jsonBool,
  jsonNumber,
  jsonString,
  jsonArray,
  jsonObject,
  parseJson,
  stringifyJson,
} from "@tynel/json";
import {
  type List,
  type Map,
  type Set,
  listNew,
  listPush,
  listLen,
  listGet,
  listSort,
  mapNew,
  mapSet,
  mapGet,
  setNew,
  setAdd,
  setHas,
} from "@tynel/collections";
import { readTextFile } from "@tynel/fs";
import { readStdinAll, writeStdoutLine } from "@tynel/io";
import { sha256StringHex } from "@tynel/crypto";
import { args } from "@tynel/process";
import { charCodeAt } from "@tynel/text";

const VALID_TYPE_KINDS: string[] = [
  "object",
  "array",
  "list",
  "map",
  "set",
  "stringBuilder",
  "bytes",
  "tuple",
  "union",
  "intersection",
  "function",
  "error",
  "promise",
  "constructor",
];

function strCmp(a: string, b: string): number {
  const n = a.length < b.length ? a.length : b.length;
  for (let i = 0; i < n; i++) {
    const ca = charCodeAt(a, i);
    const cb = charCodeAt(b, i);
    if (ca !== cb) {
      return ca - cb;
    }
  }
  return a.length - b.length;
}

function getField(obj: Map<string, JsonValue>, key: string): JsonValue | undefined {
  return mapGet(obj, key);
}

function getStr(obj: Map<string, JsonValue>, key: string): string | undefined {
  const v = getField(obj, key);
  if (v !== undefined && v.kind === "string") {
    return v.value;
  }
  return undefined;
}

function getNum(obj: Map<string, JsonValue>, key: string): number | undefined {
  const v = getField(obj, key);
  if (v !== undefined && v.kind === "number") {
    return v.value;
  }
  return undefined;
}

function isValidTypeRef(id: number, typeIds: Set<number>, allowVoid: boolean): boolean {
  if (id >= 1 && id <= 7) {
    return id !== 3 || allowVoid;
  }
  if (id < 8) {
    return false;
  }
  return setHas(typeIds, id);
}

function buildValidKindSet(): Set<string> {
  const s = setNew<string>();
  for (let i = 0; i < VALID_TYPE_KINDS.length; i++) {
    setAdd(s, VALID_TYPE_KINDS[i]);
  }
  return s;
}

function countExprsAndCheck(
  v: JsonValue,
  funcNames: Set<string>,
  globalNames: Set<string>,
  addErr: (msg: string) => void
): void {
  if (v.kind !== "object") {
    return;
  }
  const op = getStr(v.entries, "op");
  if (op === undefined) {
    return;
  }
  switch (op) {
    case "call":
    case "func": {
      const fn = getStr(v.entries, "function");
      if (fn !== undefined && !setHas(funcNames, fn)) {
        addErr(`unknown-func:${fn}`);
      }
      break;
    }
    case "global": {
      const g = getStr(v.entries, "name");
      if (g !== undefined && !setHas(globalNames, g)) {
        addErr(`unknown-global:${g}`);
      }
      break;
    }
    default:
      break;
  }
  const left = getField(v.entries, "left");
  if (left !== undefined) {
    countExprsAndCheck(left, funcNames, globalNames, addErr);
  }
  const right = getField(v.entries, "right");
  if (right !== undefined) {
    countExprsAndCheck(right, funcNames, globalNames, addErr);
  }
  const operand = getField(v.entries, "operand");
  if (operand !== undefined) {
    countExprsAndCheck(operand, funcNames, globalNames, addErr);
  }
  const callee = getField(v.entries, "callee");
  if (callee !== undefined) {
    countExprsAndCheck(callee, funcNames, globalNames, addErr);
  }
  const callArgs = getField(v.entries, "args");
  if (callArgs !== undefined && callArgs.kind === "array") {
    const n = listLen(callArgs.items);
    for (let i = 0; i < n; i++) {
      countExprsAndCheck(listGet(callArgs.items, i), funcNames, globalNames, addErr);
    }
  }
}

function walkStmts(
  list: List<JsonValue>,
  funcNames: Set<string>,
  globalNames: Set<string>,
  addErr: (msg: string) => void
): number {
  let count = 0;
  const n = listLen(list);
  for (let i = 0; i < n; i++) {
    const item = listGet(list, i);
    if (item.kind !== "object") {
      addErr("stmt-not-object");
      continue;
    }
    count += 1;
    const op = getStr(item.entries, "op");
    if (op === undefined || op === "") {
      addErr("stmt-missing-op");
      continue;
    }
    if (op === "setGlobal") {
      const g = getStr(item.entries, "name");
      if (g !== undefined && !setHas(globalNames, g)) {
        addErr(`unknown-global:${g}`);
      }
    }
    if (op === "class" || op === "closure") {
      const fn = getStr(item.entries, "function");
      if (fn !== undefined && fn !== "" && !setHas(funcNames, fn)) {
        addErr(`unknown-func:${fn}`);
      }
      const initFn = getStr(item.entries, "staticInit");
      if (initFn !== undefined && initFn !== "" && !setHas(funcNames, initFn)) {
        addErr(`unknown-func:${initFn}`);
      }
      const parent = getField(item.entries, "parent");
      if (parent !== undefined) {
        countExprsAndCheck(parent, funcNames, globalNames, addErr);
      }
    }
    const val = getField(item.entries, "value");
    if (val !== undefined) {
      countExprsAndCheck(val, funcNames, globalNames, addErr);
    }
    const cond = getField(item.entries, "cond");
    if (cond !== undefined) {
      countExprsAndCheck(cond, funcNames, globalNames, addErr);
    }
    const obj = getField(item.entries, "object");
    if (obj !== undefined) {
      countExprsAndCheck(obj, funcNames, globalNames, addErr);
    }
    const idx = getField(item.entries, "index");
    if (idx !== undefined) {
      countExprsAndCheck(idx, funcNames, globalNames, addErr);
    }
    const thenBranch = getField(item.entries, "then");
    if (thenBranch !== undefined && thenBranch.kind === "array") {
      count += walkStmts(thenBranch.items, funcNames, globalNames, addErr);
    }
    const elseBranch = getField(item.entries, "else");
    if (elseBranch !== undefined && elseBranch.kind === "array") {
      count += walkStmts(elseBranch.items, funcNames, globalNames, addErr);
    }
    const body = getField(item.entries, "body");
    if (body !== undefined && body.kind === "array") {
      count += walkStmts(body.items, funcNames, globalNames, addErr);
    }
    const condPre = getField(item.entries, "condPre");
    if (condPre !== undefined && condPre.kind === "array") {
      count += walkStmts(condPre.items, funcNames, globalNames, addErr);
    }
    const rightPre = getField(item.entries, "right");
    if (rightPre !== undefined && rightPre.kind === "array") {
      count += walkStmts(rightPre.items, funcNames, globalNames, addErr);
    }
    const catchBody = getField(item.entries, "catch");
    if (catchBody !== undefined && catchBody.kind === "array") {
      count += walkStmts(catchBody.items, funcNames, globalNames, addErr);
    }
    const finallyBody = getField(item.entries, "finally");
    if (finallyBody !== undefined && finallyBody.kind === "array") {
      count += walkStmts(finallyBody.items, funcNames, globalNames, addErr);
    }
  }
  return count;
}

function emitReport(
  ok: boolean,
  schemaVersion: number,
  entry: string,
  typeCount: number,
  globalCount: number,
  funcCount: number,
  stmtCount: number,
  canonicalSha256: string,
  errs: List<string>
): void {
  listSort(errs, (a: string, b: string): number => strCmp(a, b));
  const errArr = listNew<JsonValue>();
  const en = listLen(errs);
  for (let i = 0; i < en; i++) {
    listPush(errArr, jsonString(listGet(errs, i)));
  }
  const out = mapNew<string, JsonValue>();
  mapSet(out, "ok", jsonBool(ok));
  mapSet(out, "schemaVersion", jsonNumber(schemaVersion));
  mapSet(out, "entry", jsonString(entry));
  mapSet(out, "typeCount", jsonNumber(typeCount));
  mapSet(out, "globalCount", jsonNumber(globalCount));
  mapSet(out, "funcCount", jsonNumber(funcCount));
  mapSet(out, "stmtCount", jsonNumber(stmtCount));
  mapSet(out, "canonicalSha256", jsonString(canonicalSha256));
  mapSet(out, "errors", jsonArray(errArr));
  const res = stringifyJson(jsonObject(out));
  if (res.ok) {
    writeStdoutLine(res.value);
  }
}

function run(): void {
  const argv = args();
  let raw = "";
  if (argv.length > 0) {
    const f = readTextFile(argv[0]);
    if (!f.ok) {
      const errs = listNew<string>();
      listPush(errs, `read-failed:${f.code}`);
      emitReport(false, 0, "", 0, 0, 0, 0, "", errs);
      return;
    }
    raw = f.value;
  } else {
    const inp = readStdinAll();
    if (!inp.ok) {
      const errs = listNew<string>();
      listPush(errs, "stdin-failed");
      emitReport(false, 0, "", 0, 0, 0, 0, "", errs);
      return;
    }
    raw = inp.value;
  }

  const errs = listNew<string>();
  const addErr = (msg: string): void => {
    listPush(errs, msg);
  };

  const parsed = parseJson(raw);
  if (!parsed.ok) {
    addErr(`json-parse:${parsed.line}:${parsed.column}`);
    emitReport(false, 0, "", 0, 0, 0, 0, "", errs);
    return;
  }
  const canon = stringifyJson(parsed.value);
  const canonSha = canon.ok ? sha256StringHex(canon.value) : "";

  if (parsed.value.kind !== "object") {
    addErr("root-not-object");
    emitReport(false, 0, "", 0, 0, 0, 0, canonSha, errs);
    return;
  }
  const root = parsed.value.entries;

  const sv = getNum(root, "schemaVersion");
  let schemaVersion = 0;
  if (sv === undefined || (sv !== 1 && sv !== 2 && sv !== 3 && sv !== 4 && sv !== 5 && sv !== 6 && sv !== 7)) {
    addErr("bad-schema-version");
  } else {
    schemaVersion = sv;
  }

  const entryOpt = getStr(root, "entry");
  let entry = "";
  if (entryOpt === undefined || entryOpt === "") {
    addErr("missing-entry");
  } else {
    entry = entryOpt;
  }

  // 1. 校验 types 表
  const validKinds = buildValidKindSet();
  const typeIds = setNew<number>();
  let typeCount = 0;
  const typesVal = getField(root, "types");
  if (typesVal !== undefined && typesVal.kind !== "null") {
    if (typesVal.kind !== "array") {
      addErr("types-not-array");
    } else {
      typeCount = listLen(typesVal.items);
      for (let i = 0; i < typeCount; i++) {
        const td = listGet(typesVal.items, i);
        if (td.kind !== "object") {
          addErr("typedef-not-object");
          continue;
        }
        const id = getNum(td.entries, "id");
        const kind = getStr(td.entries, "kind");
        if (id === undefined || id < 8) {
          addErr("bad-type-id");
        } else if (!setAdd(typeIds, id)) {
          addErr(`duplicate-type-id:${id}`);
        }
        if (kind === undefined || !setHas(validKinds, kind)) {
          addErr("bad-type-kind");
        }
      }
      // 第二趟校验类型引用存在性
      for (let i = 0; i < typeCount; i++) {
        const td = listGet(typesVal.items, i);
        if (td.kind !== "object") {
          continue;
        }
        const kind = getStr(td.entries, "kind");
        const elem = getNum(td.entries, "element");
        if (elem !== undefined && !isValidTypeRef(elem, typeIds, kind === "promise")) {
          addErr(`bad-type-ref:${elem}`);
        }
        const keyT = getNum(td.entries, "key");
        if (keyT !== undefined && !isValidTypeRef(keyT, typeIds, false)) {
          addErr(`bad-type-ref:${keyT}`);
        }
        const resT = getNum(td.entries, "result");
        if (resT !== undefined && !isValidTypeRef(resT, typeIds, true)) {
          addErr(`bad-type-ref:${resT}`);
        }
        const props = getField(td.entries, "properties");
        if (props !== undefined && props.kind === "array") {
          const pn = listLen(props.items);
          for (let j = 0; j < pn; j++) {
            const prop = listGet(props.items, j);
            if (prop.kind === "object") {
              const pt = getNum(prop.entries, "type");
              if (pt !== undefined && !isValidTypeRef(pt, typeIds, false)) {
                addErr(`bad-type-ref:${pt}`);
              }
            }
          }
        }
        const staticsT = getNum(td.entries, "statics");
        if (staticsT !== undefined && !isValidTypeRef(staticsT, typeIds, false)) {
          addErr(`bad-type-ref:${staticsT}`);
        }
        const sigs = getField(td.entries, "signatures");
        if (sigs !== undefined && sigs.kind === "array") {
          const sn = listLen(sigs.items);
          for (let j = 0; j < sn; j++) {
            const sig = listGet(sigs.items, j);
            if (sig.kind === "object") {
              const sr = getNum(sig.entries, "result");
              if (sr !== undefined && !isValidTypeRef(sr, typeIds, false)) {
                addErr(`bad-type-ref:${sr}`);
              }
              const sparams = getField(sig.entries, "params");
              if (sparams !== undefined && sparams.kind === "array") {
                const spn = listLen(sparams.items);
                for (let k = 0; k < spn; k++) {
                  const sp = listGet(sparams.items, k);
                  if (sp.kind === "object") {
                    const spt = getNum(sp.entries, "type");
                    if (spt !== undefined && !isValidTypeRef(spt, typeIds, false)) {
                      addErr(`bad-type-ref:${spt}`);
                    }
                  }
                }
              }
            }
          }
        }
      }
    }
  }

  // 2. 校验 globals 表
  const globalNames = setNew<string>();
  let globalCount = 0;
  const globalsVal = getField(root, "globals");
  if (globalsVal !== undefined && globalsVal.kind !== "null") {
    if (globalsVal.kind !== "array") {
      addErr("globals-not-array");
    } else {
      globalCount = listLen(globalsVal.items);
      for (let i = 0; i < globalCount; i++) {
        const g = listGet(globalsVal.items, i);
        if (g.kind !== "object") {
          addErr("global-not-object");
          continue;
        }
        const gName = getStr(g.entries, "name");
        const gType = getNum(g.entries, "type");
        if (gName === undefined || gName === "") {
          addErr("global-missing-name");
        } else if (!setAdd(globalNames, gName)) {
          addErr(`duplicate-global:${gName}`);
        }
        if (gType !== undefined && !isValidTypeRef(gType, typeIds, false)) {
          addErr(`bad-global-type:${gType}`);
        }
      }
    }
  }

  // 3. 校验 functions 表与函数体语句
  const funcNames = setNew<string>();
  let funcCount = 0;
  let stmtCount = 0;
  const funcsVal = getField(root, "functions");
  if (funcsVal === undefined || funcsVal.kind !== "array") {
    addErr("missing-functions");
  } else {
    funcCount = listLen(funcsVal.items);
    if (funcCount === 0) {
      addErr("empty-functions");
    }
    for (let i = 0; i < funcCount; i++) {
      const fn = listGet(funcsVal.items, i);
      if (fn.kind !== "object") {
        addErr("func-not-object");
        continue;
      }
      const fName = getStr(fn.entries, "name");
      if (fName === undefined || fName === "") {
        addErr("func-missing-name");
      } else if (!setAdd(funcNames, fName)) {
        addErr(`duplicate-func:${fName}`);
      }
    }
    if (entry !== "" && !setHas(funcNames, entry)) {
      addErr(`missing-entry-func:${entry}`);
    }
    for (let i = 0; i < funcCount; i++) {
      const fn = listGet(funcsVal.items, i);
      if (fn.kind !== "object") {
        continue;
      }
      const resT = getNum(fn.entries, "result");
      if (resT !== undefined && !isValidTypeRef(resT, typeIds, true)) {
        addErr(`bad-result-type:${resT}`);
      }
      const paramsVal = getField(fn.entries, "params");
      if (paramsVal !== undefined && paramsVal.kind === "array") {
        const paramNames = setNew<string>();
        const pn = listLen(paramsVal.items);
        for (let j = 0; j < pn; j++) {
          const p = listGet(paramsVal.items, j);
          if (p.kind === "object") {
            const pName = getStr(p.entries, "name");
            if (pName === undefined || pName === "") {
              addErr("param-missing-name");
            } else if (!setAdd(paramNames, pName)) {
              addErr(`duplicate-param:${pName}`);
            }
            const pt = getNum(p.entries, "type");
            if (pt !== undefined && !isValidTypeRef(pt, typeIds, false)) {
              addErr(`bad-param-type:${pt}`);
            }
          }
        }
      }
      const bodyVal = getField(fn.entries, "body");
      if (bodyVal !== undefined && bodyVal.kind === "array") {
        stmtCount += walkStmts(bodyVal.items, funcNames, globalNames, addErr);
      }
    }
  }

  emitReport(
    listLen(errs) === 0,
    schemaVersion,
    entry,
    typeCount,
    globalCount,
    funcCount,
    stmtCount,
    canonSha,
    errs
  );
}

run();
