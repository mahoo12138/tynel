// 激进 GC（GOGC=1）下验证递归对象、泛型递归树与互递归 AST 的所有指针字段均对 GC 可见。
interface ChainNode {
  val: number;
  tag: string;
  next?: ChainNode;
}

interface Tree<T> {
  val: T;
  left?: Tree<T>;
  right?: Tree<T>;
}

function buildChain(n: number): ChainNode {
  let head: ChainNode = { val: n, tag: "tail" };
  for (let i = n - 1; i >= 1; i--) {
    head = { val: i, tag: "mid", next: head };
  }
  return head;
}

function sumChain(head: ChainNode | undefined): number {
  let cur: ChainNode | undefined = head;
  let total = 0;
  while (cur !== undefined) {
    total += cur.val + cur.tag.length;
    cur = cur.next;
  }
  return total;
}

function buildTree(depth: number, base: number): Tree<number> {
  if (depth <= 0) {
    return { val: base };
  }
  return {
    val: base,
    left: buildTree(depth - 1, base + 1),
    right: buildTree(depth - 1, base + 2),
  };
}

function sumTree(t: Tree<number> | undefined): number {
  if (t === undefined) {
    return 0;
  }
  return t.val + sumTree(t.left) + sumTree(t.right);
}

function stress(): number {
  let acc = 0;
  for (let round = 0; round < 40; round++) {
    const chain = buildChain(80);
    const tree = buildTree(5, round);
    // 分配临时垃圾对象触发激进 GC
    let junk: ChainNode = { val: round, tag: "junk" };
    for (let k = 0; k < 20; k++) {
      junk = { val: k, tag: "trash", next: junk };
    }
    acc += sumChain(chain) + sumTree(tree) + junk.val;
  }
  return acc;
}

console.log(stress());
