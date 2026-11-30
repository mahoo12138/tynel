// 不可达的代码同样要过能力检查：这里的幂运算不会被生成，但仍要拒绝。
function early(): number {
  return 1;
  console.log(2 ** 3);
}

console.log(early());
