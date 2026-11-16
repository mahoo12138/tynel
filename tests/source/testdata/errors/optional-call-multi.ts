function maybe(n: number): number | null {
  return n;
}

function call(fn: (() => number | null) | undefined): number | null | undefined {
  return fn?.();
}

call(undefined);
