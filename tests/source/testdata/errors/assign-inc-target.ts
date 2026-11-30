// 定长元组上的自增写入不在 S6B.1 子集内，按 cap.assign-target 拒绝。
function f(): number {
  const pair: [number, number] = [1, 2];
  pair[0]++;
  return pair[0];
}

console.log(f());
