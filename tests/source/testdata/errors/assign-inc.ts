// 自增自减出现在表达式值位置：本阶段只支持作为独立语句或 for 更新。
function f(): number {
  let x: number = 1;
  const y: number = x++;
  return y;
}

console.log(f());
