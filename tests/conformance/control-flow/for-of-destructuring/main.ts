interface Item {
  a: string;
  b: number;
  c?: number;
}

interface ScoreBox {
  score: number;
}

interface CustomStep {
  done: boolean;
  value: { id: string; val: number };
}

class CustomIter {
  private i: number = 0;
  private data: { id: string; val: number }[];

  constructor(data: { id: string; val: number }[]) {
    this.data = data;
  }

  next(): CustomStep {
    if (this.i < this.data.length) {
      const v = this.data[this.i];
      this.i++;
      return { done: false, value: v };
    }
    return { done: true, value: { id: "", val: 0 } };
  }
}

class CustomIterable {
  private data: { id: string; val: number }[];

  constructor(data: { id: string; val: number }[]) {
    this.data = data;
  }

  [Symbol.iterator](): CustomIter {
    return new CustomIter(this.data);
  }
}

function* pairGen(): Generator<[string, number]> {
  yield ["g1", 10];
  yield ["g2", 20];
  yield ["g3", 30];
}

function run(): void {
  const pairs: [string, number][] = [
    ["a", 1],
    ["b", 2],
    ["c", 3],
  ];
  let pairOut = "";
  for (const [k, v] of pairs) {
    if (pairOut.length > 0) {
      pairOut += ",";
    }
    pairOut += `${k}:${v}`;
  }
  console.log(`pairs=${pairOut}`);

  const items: Item[] = [
    { a: "x", b: 1 },
    { a: "y", b: 5, c: 20 },
  ];
  let objOut = "";
  for (const { a, b: renamed, c = 10 } of items) {
    if (objOut.length > 0) {
      objOut += ",";
    }
    objOut += `${a}:${renamed + c}`;
  }
  console.log(`objs=${objOut}`);

  const nums: [number, number][] = [
    [1, 9],
    [2, 18],
  ];
  let mutOut = "";
  const fns: (() => number)[] = [() => 0, () => 0];
  let fnIdx = 0;
  for (let [x, y] of nums) {
    x += y;
    if (mutOut.length > 0) {
      mutOut += ",";
    }
    mutOut += `${x}`;
    const capturedY = y;
    fns[fnIdx] = () => x + (capturedY > 10 ? 2 : 1);
    fnIdx++;
  }
  console.log(`mut=${mutOut}`);
  console.log(`closures=${fns[0]()},${fns[1]()}`);

  const nested: [string, ScoreBox][] = [
    ["p", { score: 7 }],
    ["q", { score: 9 }],
  ];
  let nestedOut = "";
  for (const [label, { score }] of nested) {
    if (nestedOut.length > 0) {
      nestedOut += ",";
    }
    nestedOut += `${label}:${score}`;
  }
  console.log(`nested=${nestedOut}`);

  const rows: number[][] = [
    [1, 2, 3],
    [4, 5],
  ];
  let restOut = "";
  for (const [head, ...tail] of rows) {
    if (restOut.length > 0) {
      restOut += ",";
    }
    restOut += `${head}:${tail.length}`;
  }
  console.log(`rest=${restOut}`);

  const k = "outer";
  let firstShadow = "";
  for (const [k, v] of pairs) {
    firstShadow = `${k}:${v}`;
    break;
  }
  console.log(`shadow=${k}|${firstShadow}`);

  let genOut = "";
  for (const [k, v] of pairGen()) {
    if (k === "g3") {
      break;
    }
    if (genOut.length > 0) {
      genOut += ",";
    }
    genOut += `${k}:${v}`;
  }
  console.log(`gen=${genOut}`);

  const custom = new CustomIterable([
    { id: "c1", val: 5 },
    { id: "c2", val: 8 },
  ]);
  let customOut = "";
  for (const { id, val } of custom) {
    if (customOut.length > 0) {
      customOut += ",";
    }
    customOut += `${id}:${val}`;
  }
  console.log(`custom=${customOut}`);
}

run();
