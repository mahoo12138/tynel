import { type List, listGet, listLen, listNew, listPush } from "@tynel/collections";

// 1. 递归链表（深度 > 50）
interface ListNode {
  value: number;
  next?: ListNode;
}

function buildList(n: number): ListNode {
  let head: ListNode = { value: n };
  for (let i = n - 1; i >= 1; i--) {
    head = { value: i, next: head };
  }
  return head;
}

function sumList(head: ListNode | undefined): number {
  let cur: ListNode | undefined = head;
  let total = 0;
  while (cur !== undefined) {
    total += cur.value;
    cur = cur.next;
  }
  return total;
}

// 2. 泛型递归二叉树 + 泛型函数操作递归泛型接口
interface TreeNode<T> {
  value: T;
  left?: TreeNode<T>;
  right?: TreeNode<T>;
}

function treeCount<T>(node: TreeNode<T> | undefined): number {
  if (node === undefined) {
    return 0;
  }
  return 1 + treeCount(node.left) + treeCount(node.right);
}

function treeRootValue<T>(node: TreeNode<T>): T {
  return node.value;
}

function sumNumTree(node: TreeNode<number> | undefined): number {
  if (node === undefined) {
    return 0;
  }
  return node.value + sumNumTree(node.left) + sumNumTree(node.right);
}

// 3. 互递归 AST（可选属性 + 数组阻断环）
interface Expr {
  kind: string;
  val: number;
  left?: Expr;
  right?: Expr;
  stmt?: Stmt;
}

interface Stmt {
  kind: string;
  expr?: Expr;
  body: Stmt[];
}

function evalExpr(e: Expr): number {
  if (e.kind === "num") {
    return e.val;
  }
  if (e.kind === "add") {
    const l = e.left !== undefined ? evalExpr(e.left) : 0;
    const r = e.right !== undefined ? evalExpr(e.right) : 0;
    return l + r;
  }
  if (e.kind === "block" && e.stmt !== undefined) {
    return evalStmt(e.stmt);
  }
  return 0;
}

function evalStmt(s: Stmt): number {
  let acc = 0;
  if (s.expr !== undefined) {
    acc += evalExpr(s.expr);
  }
  for (const child of s.body) {
    acc += evalStmt(child);
  }
  return acc;
}

// 4. 泛型接口与泛型类型别名
interface Box<T> {
  value: T;
}

interface Result<T, E> {
  ok: boolean;
  value?: T;
  error?: E;
}

type Maybe<T> = T | undefined;
type Mapper<A, B> = (a: A) => B;

function unbox<T>(b: Box<T>): T {
  return b.value;
}

function applyMapper<A, B>(x: A, fn: Mapper<A, B>): B {
  return fn(x);
}

function run(): void {
  // 链表（深度 60，1..60 和为 1830）
  const list = buildList(60);
  console.log(sumList(list));
  console.log(list === list);
  const tail: ListNode = { value: 99 };
  list.next = tail;
  console.log(sumList(list));

  // 泛型二叉树
  const numTree: TreeNode<number> = {
    value: 10,
    left: { value: 5, left: { value: 2 }, right: { value: 3 } },
    right: { value: 20 },
  };
  console.log(treeCount(numTree));
  console.log(treeRootValue(numTree));
  console.log(sumNumTree(numTree));

  const strTree: TreeNode<string> = {
    value: "root",
    left: { value: "L" },
    right: { value: "R" },
  };
  console.log(treeCount(strTree));
  console.log(treeRootValue(strTree));

  // 互递归 AST
  const emptyStmts: Stmt[] = [];
  const ast: Stmt = {
    kind: "seq",
    body: [
      {
        kind: "expr",
        expr: {
          kind: "add",
          val: 0,
          left: { kind: "num", val: 12 },
          right: {
            kind: "block",
            val: 0,
            stmt: {
              kind: "expr",
              expr: { kind: "num", val: 30 },
              body: emptyStmts,
            },
          },
        },
        body: emptyStmts,
      },
    ],
  };
  console.log(evalStmt(ast));

  // 泛型接口与泛型类型别名
  const numBox: Box<number> = { value: 77 };
  const strBox: Box<string> = { value: "boxed" };
  console.log(unbox(numBox));
  console.log(unbox(strBox));

  const okRes: Result<number, string> = { ok: true, value: 200 };
  const errRes: Result<number, string> = { ok: false, error: "bad" };
  console.log(okRes.value ?? -1);
  console.log(errRes.error ?? "none");

  const m1: Maybe<number> = 123;
  const m2: Maybe<number> = undefined;
  console.log(m1 ?? 0);
  console.log(m2 ?? -1);

  const dbl: Mapper<number, number> = (x: number): number => x * 2;
  console.log(applyMapper(21, dbl));

  // List<ListNode> 组合容器递归
  const nodes: List<ListNode> = listNew<ListNode>();
  listPush(nodes, { value: 7 });
  listPush(nodes, { value: 8, next: { value: 9 } });
  console.log(listLen(nodes));
  const second = listGet(nodes, 1);
  console.log(sumList(second));
}

run();
