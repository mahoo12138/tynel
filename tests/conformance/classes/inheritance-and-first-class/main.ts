class Base {
  #secret: number;
  static {
    console.log("static-init");
  }
  constructor(v: number) {
    this.#secret = v;
  }
  read(): number {
    return this.#secret;
  }
  tag(): string {
    return "base:7";
  }
}

class Sub extends Base {
  constructor(v: number) {
    super(v);
  }
  override tag(): string {
    return "sub:7";
  }
}

const b: Base = new Base(7);
const s: Base = new Sub(7);
console.log(b.tag());
console.log(s.tag());
console.log(s instanceof Sub);
console.log(s instanceof Base);

const DynBox = class {
  v: number;
  constructor(x: number) {
    this.v = x + 5;
  }
};

function instantiate(C: new (x: number) => { v: number }, n: number): number {
  const inst = new C(n);
  return inst.v;
}

console.log(instantiate(DynBox, 10));
