// 字符串与数字混用的 += 会触发隐式转换，按 cap.bad-type 拒绝。
function f(): string {
  let s: string = "a";
  s += 1;
  return s;
}

console.log(f());
