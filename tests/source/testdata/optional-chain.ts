type Point = { x: number; y: number };

function getX(p: Point | null): number | undefined {
  return p?.x;
}

function len(s: string | undefined): number | undefined {
  return s?.length;
}

function size(xs: number[] | undefined): number | undefined {
  return xs?.length;
}

function mark(): Point | null {
  console.log(7);
  return { x: 5, y: 6 };
}

function once(): number {
  return mark()?.x ?? 0;
}

function maybe(flag: boolean): number {
  let p: Point | null = { x: 4, y: 5 };
  if (flag) {
    p = null;
  }
  return p?.x ?? 1;
}

function hasX(p: Point | null): boolean {
  return (p?.x ?? -1) > 0;
}

console.log(getX({ x: 1, y: 2 }) ?? 0);
console.log(getX(null) ?? 0);
console.log(len("abc") ?? 0);
console.log(len(undefined) ?? 0);
console.log(size([1, 2, 3]) ?? 0);
console.log(size(undefined) ?? 0);
console.log(once());
console.log(maybe(true));
console.log(maybe(false));
console.log(hasX({ x: 1, y: 2 }));
console.log(hasX(null));
