// 数组 length 属性写入不在 S6B.1 子集内，按 cap.assign-target 拒绝。
function f(): number {
  const xs: number[] = [1, 2, 3];
  xs.length = 1;
  return xs.length;
}

console.log(f());
