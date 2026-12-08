function identity<T>(x: T): T {
  return x;
}

interface HasWeight {
  weight: number;
}

function doubleWeight<T extends HasWeight>(item: T): number {
  return item.weight * 2;
}

class Box<T> {
  value: T;
  constructor(v: T) {
    this.value = v;
  }
  get(): T {
    return this.value;
  }
}

const bn = new Box<number>(identity(42));
const bs = new Box<string>(identity("ok"));
console.log(bn.get());
console.log(bs.get());
console.log(doubleWeight({ weight: 5, label: "item" }));
