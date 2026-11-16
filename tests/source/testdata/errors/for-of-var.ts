function total(xs: number[]): number {
  let sum = 0;
  for (var x of xs) {
    sum = sum + x;
  }
  return sum;
}

total([1, 2]);
