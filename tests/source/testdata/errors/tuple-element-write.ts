// 定长元组索引写入不在 S6B.1 子集内，按 cap.assign-target 拒绝。
function f(): number {
  const pair: [number, string] = [1, "a"];
  pair[0] = 2;
  return pair[0];
}

console.log(f());
