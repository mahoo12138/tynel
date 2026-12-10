type Wrapped<T> = { readonly box: T };
type Unwrap<T> = T extends Wrapped<infer U> ? U : T;
type TaggedBox = Wrapped<number> & { readonly tag: string };

type NumTree =
  | { readonly kind: "leaf"; readonly value: number }
  | { readonly kind: "node"; readonly left: NumTree; readonly right: NumTree };

function sumTree(t: NumTree): number {
  if (t.kind === "leaf") {
    return t.value;
  }
  return sumTree(t.left) + sumTree(t.right);
}

class Box {
  protected base: number;
  constructor(base: number) {
    this.base = base;
  }
  score(): number {
    return this.base;
  }
}

class ScaledBox extends Box {
  private factor: number;
  constructor(base: number, factor: number) {
    super(base);
    this.factor = factor;
  }
  override score(): number {
    return super.score() * this.factor;
  }
}

class ResGuard {
  private name: string;
  constructor(name: string) {
    this.name = name;
  }
  [Symbol.dispose](): void {
    console.log(`dispose:${this.name}`);
  }
}

function runCase(): void {
  const w: TaggedBox = { box: 14, tag: "ok" };
  const unwrapped: Unwrap<Wrapped<number>> = w.box;
  const tree: NumTree = {
    kind: "node",
    left: { kind: "leaf", value: 3 },
    right: { kind: "node", left: { kind: "leaf", value: 4 }, right: { kind: "leaf", value: 5 } },
  };
  const sb = new ScaledBox(unwrapped, 2);
  {
    using _r1 = new ResGuard("first");
    using _r2 = new ResGuard("second");
    console.log(`${w.tag}:${sb.score()}:${sumTree(tree)}`);
  }
}

runCase();
