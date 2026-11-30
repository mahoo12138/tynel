import { listNew, listPush, listGet, listLen } from "@tynel/collections";

interface Box {
  label: string;
  val: number;
}

function makeWorker(seed: number, box: Box): (delta: number) => number {
  let acc = seed;
  const tag = box.label;
  return (delta: number): number => {
    acc += delta + box.val + tag.length;
    return acc;
  };
}

function run(): void {
  const workers = listNew<(d: number) => number>();
  for (let i = 0; i < 400; i++) {
    const b: Box = { label: `item-${i}`, val: i % 7 };
    listPush(workers, makeWorker(i, b));
  }
  let total = 0;
  for (let round = 0; round < 3; round++) {
    for (let i = 0; i < listLen(workers); i++) {
      const fn = listGet(workers, i);
      total += fn(round + 1);
    }
  }
  console.log(total);
}

run();
