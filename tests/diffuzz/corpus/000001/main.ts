function traceNum(tag: string, value: number): number {
  console.log(tag);
  return value;
}

function sum(a: number, b: number, c: number): number {
  return a + b + c;
}

console.log(
  sum(
    traceNum("arg1", 1),
    traceNum("arg2", 2),
    traceNum("arg3", 3),
  ),
);
