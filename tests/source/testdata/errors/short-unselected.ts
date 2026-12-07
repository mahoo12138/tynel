// 未选中的右侧同样过能力检查：这里的宽松相等不会被求值，但仍要拒绝。
const a: number = 2;
const b: number = 3;
console.log(false && (a == b));
