// 字符串下标写入在 TypeScript 严格检查下报 TS2542。
function f(s: string): string {
  s[0] = "x";
  return s;
}

console.log(f("abc"));
