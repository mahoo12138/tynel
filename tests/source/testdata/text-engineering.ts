import {
  formatNumber,
  formatBool,
  parseNumber,
  parseIntRadix,
  split,
  splitN,
  join,
  replace,
  replaceAll,
  toLowerCase,
  toUpperCase,
  padStart,
  padEnd,
  sbNew,
  sbWithCapacity,
  sbAppend,
  sbAppendChar,
  sbLen,
  sbClear,
  sbToString,
  utf8ByteLen,
  utf8OffsetToUtf16,
  utf16OffsetToUtf8,
  fromCharCode,
  charCodeAt,
} from "@tynel/text";
import type { StringBuilder, TextResult } from "@tynel/text";

function printRes(r: TextResult<number>): void {
  if (r.ok) {
    console.log("ok:" + formatNumber(r.value));
  } else {
    console.log("err:" + formatBool(r.error.length > 0));
  }
}

function appendPair(sb: StringBuilder, key: string, val: number): void {
  sbAppend(sb, key);
  sbAppendChar(sb, 61);
  sbAppend(sb, formatNumber(val));
}

// 1. formatNumber & formatBool
console.log(formatNumber(0));
console.log(formatNumber(-0));
console.log(formatNumber(42.5));
console.log(formatNumber(1 / 0));
console.log(formatNumber(-1 / 0));
console.log(formatNumber(0 / 0));
console.log(formatBool(true));
console.log(formatBool(false));

// 2. parseNumber
printRes(parseNumber(" 42.5 "));
printRes(parseNumber("-1e3"));
printRes(parseNumber(".5"));
printRes(parseNumber("Infinity"));
printRes(parseNumber("-Infinity"));
printRes(parseNumber(""));
printRes(parseNumber("NaN"));
printRes(parseNumber("0x10"));
printRes(parseNumber("12abc"));

// 3. parseIntRadix
printRes(parseIntRadix("ff", 16));
printRes(parseIntRadix("0xFF", 16));
printRes(parseIntRadix(" -1010 ", 2));
printRes(parseIntRadix("z", 36));
printRes(parseIntRadix("10", 1));
printRes(parseIntRadix("10", 37));
printRes(parseIntRadix("12g", 16));
const maxSafe: TextResult<number> = parseIntRadix("9007199254740991", 10);
console.log(maxSafe.ok && maxSafe.value === 9007199254740991);
printRes(parseIntRadix("9007199254740992", 10));

// 4. split / splitN / join
const csv: string[] = split("a,b,,c", ",");
console.log(csv.length);
console.log(join(csv, "|"));
const chars: string[] = split("A😀B", "");
console.log(chars.length);
console.log(join(chars, "-"));
const lim: string[] = splitN("a:b:c:d", ":", 2);
console.log(lim.length);
console.log(join(lim, "/"));
const limZero: string[] = splitN("a:b", ":", 0);
console.log(limZero.length);
console.log(join([], ","));

// 5. replace / replaceAll (pure literal, including $&)
console.log(replace("foo bar foo", "foo", "$&"));
console.log(replaceAll("foo bar foo", "foo", "$1"));
console.log(replace("ab", "", "!"));
console.log(replaceAll("ab", "", "!"));

// 6. toLowerCase / toUpperCase (ASCII + Unicode + lone surrogate preserved)
console.log(toLowerCase("HeLLo 世界 ÄÖÜ"));
console.log(toUpperCase("heLLo 世界 äöü"));
const loneHi: string = fromCharCode(0xd800);
const mixed: string = "a" + loneHi + "B";
const upMixed: string = toUpperCase(mixed);
console.log(upMixed.length);
console.log(charCodeAt(upMixed, 0));
console.log(charCodeAt(upMixed, 1));
console.log(charCodeAt(upMixed, 2));

// 7. padStart / padEnd
console.log(padStart("42", 5, "0"));
console.log(padEnd("hi", 5, "."));
console.log(padStart("abc", 6, "12"));
console.log(padEnd("abc", 2, "0"));
console.log(padStart("x", 4, ""));

// 8. StringBuilder (identity, capacity, append, appendChar, len, clear, toString isolation)
const sb1: StringBuilder = sbNew();
const sb2: StringBuilder = sbWithCapacity(32);
console.log(sb1 === sb1);
console.log(sb1 === sb2);
console.log(sb1 !== sb2);
appendPair(sb1, "x", 7);
sbAppend(sb1, ",世界😀");
console.log(sbLen(sb1));
const snap: string = sbToString(sb1);
console.log(snap);
sbClear(sb1);
console.log(sbLen(sb1));
console.log(sbToString(sb1));
console.log(snap);
sbAppend(sb2, "reused");
console.log(sbToString(sb2));

// 9. UTF-8 / UTF-16 offset bridge (ASCII + CJK + emoji + lone surrogate)
const sample: string = "a中😀b";
console.log(utf8ByteLen(sample));
printRes(utf16OffsetToUtf8(sample, 0));
printRes(utf16OffsetToUtf8(sample, 1));
printRes(utf16OffsetToUtf8(sample, 2));
printRes(utf16OffsetToUtf8(sample, 4));
printRes(utf16OffsetToUtf8(sample, 5));
printRes(utf16OffsetToUtf8(sample, 3));
printRes(utf8OffsetToUtf16(sample, 0));
printRes(utf8OffsetToUtf16(sample, 1));
printRes(utf8OffsetToUtf16(sample, 4));
printRes(utf8OffsetToUtf16(sample, 8));
printRes(utf8OffsetToUtf16(sample, 9));
printRes(utf8OffsetToUtf16(sample, 2));
printRes(utf8OffsetToUtf16(sample, 5));
printRes(utf8OffsetToUtf16(sample, 10));

const withLone: string = "x" + loneHi + "y";
console.log(utf8ByteLen(withLone));
printRes(utf16OffsetToUtf8(withLone, 2));
printRes(utf8OffsetToUtf16(withLone, 4));
