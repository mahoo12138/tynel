interface Box {
  v: number;
}

function makeCounter(start: number): () => number {
  let n = start;
  return (): number => {
    n += 1;
    return n;
  };
}

function run(): void {
  const a: Box = { v: 1 };
  const b: Box = { v: 1 };
  const c: Box = a;
  console.log(a === c);
  console.log(a === b);

  const inc = makeCounter(10);
  console.log(inc());
  console.log(inc());

  let acc = 0;
  for (let i = 0; i < 200; i++) {
    const tmp: Box = { v: 1 };
    acc += tmp.v;
  }
  console.log(acc);
}

run();
