// 一元 + 作用于 string 属于隐式 ToNumber，按 cap.bad-type 拒绝。
function coerce(s: string): number {
  return +s;
}

console.log(coerce("3"));
