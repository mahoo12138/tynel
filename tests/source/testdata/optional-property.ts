interface Option {
  x: number;
  y?: number;
}

interface Label {
  name: string;
  note?: string;
}

interface Box {
  id: number;
  option?: Option;
}

function getY(o: Option): number {
  return o.y ?? -1;
}

function hasY(o: Option): boolean {
  return o.y !== undefined;
}

function makeOption(x: number): Option {
  return { x: x };
}

function maybeY(o: Option | undefined): number {
  return o?.y ?? -2;
}

function firstNote(items: Label[]): string {
  return items[0].note ?? "none";
}

function boxOption(box: Box): number {
  return box.option?.y ?? -3;
}

function copy(o: Option): Option {
  return { x: o.x, y: o.y };
}

const a: Option = { x: 1 };
const b: Option = { x: 2, y: 3 };

console.log(getY(a));
console.log(getY(b));
console.log(hasY(a));
console.log(hasY(b));
console.log(makeOption(4).y ?? -4);
console.log(maybeY(undefined));
console.log(maybeY({ x: 5, y: 6 }));
console.log(firstNote([{ name: "p" }]));
console.log(firstNote([{ name: "q", note: "hi" }]));
console.log(boxOption({ id: 7 }));
console.log(boxOption({ id: 8, option: { x: 9, y: 10 } }));
console.log(getY(copy({ x: 11, y: 12 })));
console.log(getY(copy({ x: 13 })));
