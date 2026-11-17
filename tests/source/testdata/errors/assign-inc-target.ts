// 对象字段的自增属于字段写入，目标不是直接标识符，按 cap.assign-target 拒绝。
interface Counter {
  value: number;
}

function f(c: Counter): number {
  c.value++;
  return c.value;
}

console.log(f({ value: 1 }));
