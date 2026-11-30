interface Pos {
  line: number;
  col?: number;
}

interface Token {
  kind: string;
  pos: Pos;
}

// 1. 对象解构：同名、重命名、嵌套、默认值与 let 可变绑定
function inspectToken(tok: Token): string {
  const { kind, pos: { line, col = 1 } } = tok;
  let { line: curLine } = tok.pos;
  curLine += 10;
  return `${kind}@${line}:${col}/${curLine}`;
}

console.log(inspectToken({ kind: "id", pos: { line: 3 } }));
console.log(inspectToken({ kind: "kw", pos: { line: 5, col: 9 } }));

// 2. 元组解构：普通、空槽跳过、嵌套
function unpackPair(p: [string, [number, boolean]]): string {
  const [name, [, flag]] = p;
  return `${name}=${flag}`;
}

console.log(unpackPair(["ok", [99, true]]));
console.log(unpackPair(["no", [0, false]]));

// 3. 函数与箭头函数参数解构
function formatPos({ line, col = 0 }: Pos): string {
  return `${line}:${col}`;
}

function swapSum([a, b]: [number, number]): number {
  return a * 10 + b;
}

const arrowUnpack = ({ kind, pos: { line } }: Token): string => `${kind}#${line}`;

console.log(formatPos({ line: 7 }));
console.log(formatPos({ line: 7, col: 4 }));
console.log(swapSum([2, 8]));
console.log(arrowUnpack({ kind: "num", pos: { line: 12 } }));
