function sum(xs: number[]): number {
  let total = 0;
  for (const x of xs) {
    total = total + x;
  }
  return total;
}

function join(xs: string[]): string {
  let out = "";
  for (const s of xs) {
    out = out + s;
  }
  return out;
}

function labels(xs: { name: string; score: number }[]): number {
  let total = 0;
  for (const item of xs) {
    console.log(item.name);
    total = total + item.score;
  }
  return total;
}

function skip(xs: number[]): number {
  let total = 0;
  for (const x of xs) {
    if (x === 2) {
      continue;
    }
    if (x === 4) {
      break;
    }
    total = total + x;
  }
  return total;
}

function nested(): number {
  let total = 0;
  for (const x of [1, 2]) {
    for (const y of [10, 20]) {
      total = total + x * y;
    }
  }
  return total;
}

function source(): number[] {
  console.log(7);
  return [3, 4];
}

function rebind(xs: number[]): number {
  let total = 0;
  for (let x of xs) {
    x = x + 1;
    total = total + x;
  }
  return total;
}

console.log(sum([1, 2, 3]));
console.log(sum([]));
console.log(join(["a", "b", "c"]));
console.log(labels([{ name: "x", score: 2 }, { name: "y", score: 3 }]));
console.log(skip([1, 2, 3, 4, 5]));
console.log(nested());
console.log(sum(source()));
console.log(rebind([1, 2]));
