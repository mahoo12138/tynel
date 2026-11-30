// 未实现的复合赋值运算符（如 **=）仍按 cap.compound-assignment 拒绝。
function f(): number {
  let x: number = 5;
  x **= 2;
  return x;
}

console.log(f());
