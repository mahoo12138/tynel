// 不可达的代码同样要过能力检查：这里的宽松相等不会被生成，但仍要拒绝。
function early(a: number, b: number): number {
  return 1;
  console.log(a == b);
}

console.log(early(2, 3));
