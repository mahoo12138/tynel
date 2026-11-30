interface Leaf { kind: "leaf"; label: string; value: number; }
interface Branch { kind: "branch"; tag: string; left: Tree; right: Tree; }
interface ListNode { kind: "list"; items: Tree[]; }
type Tree = Leaf | Branch | ListNode;
type Box = Tree | string | number;

function makeTree(depth: number, seed: number): Tree {
  if (depth <= 0) {
    return { kind: "leaf", label: "leaf-node", value: seed };
  }
  if (depth % 2 === 0) {
    return {
      kind: "branch",
      tag: "br",
      left: makeTree(depth - 1, seed + 1),
      right: makeTree(depth - 1, seed + 2),
    };
  }
  return {
    kind: "list",
    items: [makeTree(depth - 1, seed + 1), makeTree(depth - 1, seed + 3)],
  };
}

function evalTree(t: Tree): number {
  switch (t.kind) {
    case "leaf":
      return t.value + t.label.length;
    case "branch":
      return t.tag.length + evalTree(t.left) + evalTree(t.right);
    case "list": {
      let s = 0;
      for (const it of t.items) {
        s += evalTree(it);
      }
      return s;
    }
  }
}

function evalBox(b: Box): number {
  if (typeof b === "string") {
    return b.length;
  }
  if (typeof b === "number") {
    return b;
  }
  return evalTree(b);
}

function run(): number {
  let total = 0;
  for (let r = 0; r < 60; r++) {
    const t = makeTree(4, r);
    const b1: Box = t;
    const b2: Box = "payload-" + (r % 2 === 0 ? "even" : "odd");
    const b3: Box = r;
    total += evalBox(b1) + evalBox(b2) + evalBox(b3);
  }
  return total;
}

console.log(run());
