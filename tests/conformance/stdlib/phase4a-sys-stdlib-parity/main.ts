import {
  includes,
  padStart,
  padEnd,
  replace,
  replaceAll,
  toLowerCase,
  toUpperCase,
  split,
  splitN,
  parseIntRadix,
  parseNumber,
  trim,
  utf16OffsetToUtf8,
  utf8OffsetToUtf16,
} from "@tynel/text";
import { bytesFromHex, bytesToUtf8 } from "@tynel/bytes";
import { relative, parse as parsePath, format as formatPath } from "@tynel/path";
import {
  base64Encode,
  base64Decode,
  base64UrlEncode,
  base64UrlDecode,
  hexEncode,
  hexDecode,
  utf8Encode,
  utf8Decode,
  urlEncodeComponent,
  urlDecodeComponent,
  urlEncodeQuery,
  urlDecodeQuery,
  queryParse,
  queryStringify,
} from "@tynel/encoding";
import {
  nowUnixMs,
  nowUnixSec,
  monotonicMs,
  monotonicNs,
  sleepMs,
  toUtcDateTime,
  fromUtcDateTime,
  formatUtcIso,
  parseUtcIso,
} from "@tynel/time";
import {
  makeTempDir,
  writeTextFile,
  appendTextFile,
  readTextFile,
  writeBytesFile,
  readBytesFile,
  exists,
  stat,
  mkdirAll,
  readDir,
  copyFile,
  rename,
  realpath,
  remove,
  removeAll,
  cwd as fsCwd,
} from "@tynel/fs";
import { cwd as procCwd, getEnv, envKeys, exec } from "@tynel/process";
import {
  jsonNull,
  jsonBool,
  jsonNumber,
  jsonString,
  jsonArray,
  jsonObject,
  parseJson,
  stringifyJson,
  stringifyJsonPretty,
  type JsonValue,
} from "@tynel/json";
import { listNew, listPush, mapNew, mapSet } from "@tynel/collections";

function run(): void {
  // 1. @tynel/text
  const parts = split("a,b,c", ",");
  const partsN = splitN("a,b,c", ",", 2);
  const rInt = parseIntRadix("ff", 16);
  const rNum = parseNumber("3.5");
  const rU8 = utf16OffsetToUtf8("a😀b", 3);
  const rU16 = utf8OffsetToUtf16("a😀b", 5);
  console.log(
    `text=${padStart("42", 5, "0")}|${padEnd("hi", 4, "!")}|${replace("foo bar foo", "foo", "baz")}|${replaceAll("foo bar foo", "foo", "baz")}|${toLowerCase("AbC")}|${toUpperCase("AbC")}|${parts.length}:${partsN.length}:${partsN[1]}|${rInt.ok}:${rInt.value}|${rNum.ok}:${rNum.value}|${rU8.ok}:${rU8.value}|${rU16.ok}:${rU16.value}`,
  );

  // 2. @tynel/bytes
  const hb = bytesFromHex("4869");
  const hs = hb.ok ? bytesToUtf8(hb.value) : { ok: false, value: "", error: hb.error };
  console.log(`bytes=${hb.ok}:${hs.ok}:${hs.value}`);

  // 3. @tynel/path
  const rel = relative("/a/b", "/a/c/d");
  const parsedP = parsePath("/a/b/c.ts");
  const fmtP = formatPath(parsedP);
  console.log(`path=${rel}|${parsedP.dir}|${parsedP.base}|${parsedP.ext}|${parsedP.name}|${fmtP}`);

  // 4. @tynel/encoding
  const b64 = base64Encode(utf8Encode("hi!"));
  const b64Dec = base64Decode(b64);
  const b64Str = b64Dec.ok ? utf8Decode(b64Dec.value).value : "";
  const b64Url = base64UrlEncode(utf8Encode("a+b/"));
  const b64UrlDec = base64UrlDecode(b64Url);
  const b64UrlStr = b64UrlDec.ok ? utf8Decode(b64UrlDec.value).value : "";
  const hx = hexEncode(utf8Encode("AB"));
  const hxDec = hexDecode(hx);
  const hxStr = hxDec.ok ? utf8Decode(hxDec.value).value : "";
  const uc = urlEncodeComponent("a b&c");
  const ucDec = urlDecodeComponent(uc).value;
  const uq = urlEncodeQuery("a b");
  const uqDec = urlDecodeQuery(uq).value;
  const qp = queryParse("k1=v+1&k2=2");
  const qs = qp.ok ? queryStringify(qp.value) : "";
  console.log(`enc=${b64}|${b64Str}|${b64UrlStr}|${hx}|${hxStr}|${uc}|${ucDec}|${uq}|${uqDec}|${qs}`);

  // 5. @tynel/time
  const t0 = nowUnixMs();
  const s0 = nowUnixSec();
  const m0 = monotonicMs();
  const n0 = monotonicNs();
  sleepMs(1);
  const pIso = parseUtcIso("2026-01-02T03:04:05.123Z");
  const dt = pIso.ok ? toUtcDateTime(pIso.value) : toUtcDateTime(0);
  const backMs = dt.ok ? fromUtcDateTime(dt.value) : fromUtcDateTime(dt.value);
  const fIso = backMs.ok ? formatUtcIso(backMs.value) : formatUtcIso(0);
  console.log(
    `time=${t0 > 0 && s0 > 0 && m0 >= 0 && n0 >= 0}|${pIso.ok}|${dt.ok}:${dt.value.year}-${dt.value.month}-${dt.value.day}|${backMs.ok && backMs.value === pIso.value}|${fIso.value}`,
  );

  // 6. @tynel/fs
  const fc = fsCwd();
  const td = makeTempDir("", "tynel-p4a-");
  const sub = `${td.value}/sub`;
  const mk = mkdirAll(sub);
  const f1 = `${sub}/a.txt`;
  const f2 = `${sub}/b.txt`;
  const f3 = `${sub}/c.txt`;
  const w1 = writeTextFile(f1, "hello");
  const a1 = appendTextFile(f1, " world");
  const r1 = readTextFile(f1);
  const wb = writeBytesFile(f2, utf8Encode("bin"));
  const rb = readBytesFile(f2);
  const rbStr = rb.ok ? bytesToUtf8(rb.value).value : "";
  const cp = copyFile(f1, f3);
  const rn = rename(f3, `${sub}/d.txt`);
  const ex = exists(`${sub}/d.txt`);
  const st = stat(`${sub}/d.txt`);
  const rd = readDir(sub);
  const rp = realpath(sub);
  const rm = remove(`${sub}/d.txt`);
  const exAfter = exists(`${sub}/d.txt`);
  const rmAll = removeAll(td.value);
  console.log(
    `fs=${fc.ok && td.ok && mk.ok && w1.ok && a1.ok && wb.ok && cp.ok && rn.ok && rm.ok && rmAll.ok}|${r1.value}|${rbStr}|${ex.value}:${exAfter.value}|${st.ok && st.value.isFile && st.value.size === 11}|${rd.ok && rd.value.length === 3}|${rp.ok}`,
  );

  // 7. @tynel/process
  const pc = procCwd();
  const keys = envKeys();
  const miss = getEnv("TYNEL_CONFORMANCE_MISSING_ENV_XYZ");
  const emptyEnv: string[] = [];
  const hasPosixSh = exists("/bin/sh");
  const isPosix = hasPosixSh.ok && hasPosixSh.value;
  const exRes = isPosix
    ? exec({
        program: "/bin/sh",
        args: ["-c", "printf ok_exec"],
        cwd: "",
        env: emptyEnv,
        clearEnv: false,
        stdin: "",
        timeoutMs: 2000,
      })
    : exec({
        program: "cmd.exe",
        args: ["/c", "echo ok_exec"],
        cwd: "",
        env: emptyEnv,
        clearEnv: false,
        stdin: "",
        timeoutMs: 2000,
      });
  console.log(
    `proc=${pc.ok && pc.value.length > 0}|${keys.length > 0}|${miss === undefined}|${exRes.ok}:${exRes.exitCode}:${trim(exRes.stdout)}:${exRes.timedOut}`,
  );

  // 8. @tynel/json
  const arr = listNew<JsonValue>();
  listPush(arr, jsonNull());
  listPush(arr, jsonBool(true));
  listPush(arr, jsonNumber(42));
  listPush(arr, jsonString("hi"));
  const obj = mapNew<string, JsonValue>();
  mapSet(obj, "k", jsonArray(arr));
  const jv = jsonObject(obj);
  const sCompact = stringifyJson(jv);
  const sPretty = stringifyJsonPretty(jv, 2);
  const pBack = parseJson(sCompact.value);
  const pErr = parseJson("{bad");
  console.log(
    `json=${sCompact.ok}:${sCompact.value}|${sPretty.ok && includes(sPretty.value, "\n")}|${pBack.ok && pBack.value.kind === "object"}|${!pErr.ok && pErr.offset === 1}`,
  );
}

run();
