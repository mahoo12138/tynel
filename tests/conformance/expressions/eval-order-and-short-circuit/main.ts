function traceNum(tag: string, v: number): number {
  console.log(tag);
  return v;
}

function traceBool(tag: string, v: boolean): boolean {
  console.log(tag);
  return v;
}

function sum3(a: number, b: number, c: number): number {
  return a + b + c;
}

console.log(sum3(traceNum("arg1", 1), traceNum("arg2", 2), traceNum("arg3", 3)));
console.log(traceBool("left-and", false) && traceBool("skip-and", true));
console.log(traceBool("left-or", true) || traceBool("skip-or", false));
console.log(traceBool("cond", true) ? traceNum("then-branch", 10) : traceNum("skip-else", 20));

const empty: number | null = null;
const resolved: number = empty ?? traceNum("fallback", 42);
console.log(resolved);
