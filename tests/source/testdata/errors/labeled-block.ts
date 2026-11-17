// 块标签：TypeScript 允许 break 离开带标签的块，本阶段只支持循环标签。
function f(): number {
  let x: number = 0;
  outer: {
    x = 1;
    break outer;
  }
  return x;
}

console.log(f());
