function first(xs: number[] | undefined): number | undefined {
  return xs?.[0];
}

function firstOrNull(xs: number[] | null): number | undefined {
  return xs?.[0];
}

function firstText(xs: string[] | undefined): string | undefined {
  return xs?.[0];
}

function next(n: number): number {
  console.log(n);
  return n;
}

function mark(n: number): number {
  console.log(n);
  return n;
}

function pick(xs: number[] | undefined): number | undefined {
  return xs?.[next(0)];
}

function once(xs: number[] | undefined, i: number): number | undefined {
  return xs?.[mark(i)];
}

console.log(first([4, 5]) ?? 0);
console.log(first(undefined) ?? 0);
console.log(firstOrNull(null) ?? 0);
console.log(pick([8]) ?? 0);
console.log(pick(undefined) ?? 0);
console.log(once([6], 0) ?? 0);
console.log(firstText(["a"]) ?? "none");
console.log(firstText(undefined) ?? "none");
