function zero(): number {
  return 0;
}

function inc(x: number): number {
  return x + 1;
}

function sum(a: number, b: number): number {
  return a + b;
}

function apply(fn: (() => number) | undefined): number | undefined {
  return fn?.();
}

function applyArg(fn: ((x: number) => number) | undefined, v: number): number | undefined {
  return fn?.(v);
}

function mark(n: number): number {
  console.log(n);
  return n;
}

function pick(fn: ((x: number) => number) | undefined): number | undefined {
  return fn?.(mark(7));
}

function pair(fn: ((a: number, b: number) => number) | undefined): number | undefined {
  return fn?.(mark(1), mark(2));
}

function make(ok: boolean): (() => number) | undefined {
  if (ok) {
    console.log(9);
    return zero;
  }
  console.log(8);
  return undefined;
}

function firstOrNull(fn: (() => number) | null): number | undefined {
  return fn?.();
}

function has(fn: (() => number) | undefined): boolean {
  const value = fn?.();
  return value !== undefined;
}

console.log(apply(zero) ?? -1);
console.log(apply(undefined) ?? -1);
console.log(applyArg(inc, 4) ?? -1);
console.log(applyArg(undefined, 4) ?? -1);
console.log(pick(inc) ?? -1);
console.log(pick(undefined) ?? -1);
console.log(pair(sum) ?? -1);
console.log(pair(undefined) ?? -1);
console.log(make(true)?.() ?? -1);
console.log(make(false)?.() ?? -1);
console.log(firstOrNull(zero) ?? -1);
console.log(firstOrNull(null) ?? -1);
console.log(has(zero));
console.log(has(undefined));
