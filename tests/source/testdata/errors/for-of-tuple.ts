function total(pair: [number, number]): number {
  let sum = 0;
  for (const x of pair) {
    sum = sum + x;
  }
  return sum;
}

total([1, 2]);
