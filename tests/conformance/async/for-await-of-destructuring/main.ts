export {};

interface Entry {
  name: string;
  count: number;
}

async function* asyncPairs(): AsyncGenerator<[string, number]> {
  yield ["k1", 10];
  yield ["k2", 20];
}

async function makeEntry(name: string, count: number): Promise<Entry> {
  return { name, count };
}

async function run(): Promise<void> {
  let aOut = "";
  for await (const [k, v] of asyncPairs()) {
    if (aOut.length > 0) {
      aOut += ",";
    }
    aOut += `${k}:${v}`;
  }
  console.log(`agen=${aOut}`);

  const list: Promise<Entry>[] = [makeEntry("p1", 3), makeEntry("p2", 4)];
  let pOut = "";
  for await (const { name, count } of list) {
    if (pOut.length > 0) {
      pOut += ",";
    }
    pOut += `${name}:${count}`;
  }
  console.log(`promises=${pOut}`);
}

await run();
