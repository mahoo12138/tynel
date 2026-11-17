import {
  slice,
  sliceFrom,
  substring,
  substringFrom,
  indexOf,
  indexOfFrom,
  lastIndexOf,
  lastIndexOfFrom,
  includes,
  includesFrom,
  startsWith,
  startsWithAt,
  endsWith,
  endsWithAt,
  trim as cleanTrim,
  trimStart,
  trimEnd,
  charAt,
  charCodeAt,
  fromCharCode,
  repeat,
} from "@tynel/text";

function traceStr(tag: number, value: string): string {
  console.log(tag);
  return value;
}

function traceNum(tag: number, value: number): number {
  console.log(tag);
  return value;
}

function shadowSlice(slice: string): string {
  return slice + "!";
}

function genericText<T>(x: T, raw: string): T {
  const _t = cleanTrim(raw);
  const _n = _t.length;
  return x;
}

const trimWrap = (s: string): string => {
  return cleanTrim(s);
};

function applyStr(fn: (s: string) => string, s: string): string {
  return fn(s);
}

// 1. slice / sliceFrom 与孤立代理项保留
const sample = "a😀世界z";
console.log(slice(sample, 1, 5));
console.log(sliceFrom(sample, 3));
console.log(slice(sample, -3, -1));
console.log(slice(sample, 4, 2));
console.log(slice(sample, -1 / 0, 1 / 0) === sample);
console.log(slice(sample, 0 / 0, 1));

const hi = slice("😀", 0, 1);
const lo = slice("😀", 1, 2);
console.log(hi.length);
console.log(lo.length);
console.log(charCodeAt(hi, 0));
console.log(charCodeAt(lo, 0));
console.log(hi + lo === "😀");
console.log(hi + lo);
console.log(hi);

// 2. substring / substringFrom 钳位与乱序交换
console.log(substring("abcdef", 4, 1));
console.log(substring("abcdef", -3, 2));
console.log(substring("abcdef", 0 / 0, 1 / 0));
console.log(substringFrom("abcdef", 3));
console.log(substringFrom("abcdef", -5));

// 3. indexOf / indexOfFrom / lastIndexOf / lastIndexOfFrom / includes
console.log(indexOf("a😀b😀c", "b"));
console.log(indexOf("abcdef", "missing"));
console.log(indexOfFrom("ababa", "a", 1));
console.log(indexOfFrom("abc", "", 99));
console.log(indexOfFrom("abc", "a", 0 / 0));

console.log(lastIndexOf("ababa", "a"));
console.log(lastIndexOf("ababa", "missing"));
console.log(lastIndexOfFrom("ababa", "a", 0 / 0));
console.log(lastIndexOfFrom("ababa", "a", 3));
console.log(lastIndexOfFrom("ab", "a", -5));
console.log(lastIndexOfFrom("ba", "a", -5));
console.log(lastIndexOfFrom("abc", "", 99));

console.log(includes("hello 世界", "世界"));
console.log(includes("😀", hi));
console.log(includesFrom("ababa", "b", 2));
console.log(includesFrom("ababa", "a", 5));

// 4. startsWith / startsWithAt / endsWith / endsWithAt
console.log(startsWith("hello", "he"));
console.log(startsWith("", ""));
console.log(startsWithAt("hello", "ll", 2));
console.log(startsWithAt("hello", "he", 0 / 0));
console.log(startsWithAt("hello", "", 99));
console.log(endsWith("世界😀", "😀"));
console.log(endsWithAt("abcdef", "cd", 4));
console.log(endsWithAt("abcdef", "a", 0 / 0));
console.log(endsWithAt("abcdef", "", 0 / 0));

// 5. trim / trimStart / trimEnd（ECMA-262 空白集合，显式不裁剪 0x0085 与 0x180e）
console.log(cleanTrim(" \t\r\n\v\f\u00a0\ufeff\u3000ok\u2028\u2029\u202f\u205f "));
console.log(trimStart("  hi  "));
console.log(trimEnd("  hi  "));
console.log(cleanTrim(fromCharCode(0x0085)).length);
console.log(cleanTrim(fromCharCode(0x180e)).length);
console.log(cleanTrim(hi).length);

// 6. charAt / charCodeAt / fromCharCode / repeat 边界
console.log(charAt("abc", 1));
console.log(charAt("abc", 0 / 0));
console.log(charAt("abc", -0.5));
console.log(charAt("abc", -1) === "");
console.log(charAt("abc", 9) === "");
console.log(charCodeAt("abc", 0));
console.log(charCodeAt("abc", 0 / 0));
console.log(charCodeAt("abc", -1));
console.log(charCodeAt("abc", 1 / 0));

const nul = fromCharCode(0);
console.log(nul.length);
console.log(charCodeAt(nul, 0));
console.log(fromCharCode(65536 + 66));
console.log(charCodeAt(fromCharCode(-1), 0));
console.log(charCodeAt(fromCharCode(0 / 0), 0));
console.log(fromCharCode(0xd83d) + fromCharCode(0xde00));

console.log(repeat("ab", 3));
console.log(repeat("ab", 0) === "");
console.log(repeat("", 5) === "");
console.log(repeat("ab", 0 / 0) === "");
console.log(repeat("ab", -0.5) === "");
console.log(repeat("😀", 2).length);

// 7. 求值顺序、遮蔽、泛型组合与箭头包装
console.log(slice(traceStr(101, "abcdef"), traceNum(102, 1), traceNum(103, 4)));
console.log(shadowSlice("ok"));
console.log(genericText(77, "  x  "));
console.log(applyStr(trimWrap, "  wrap  "));
