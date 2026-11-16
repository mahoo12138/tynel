function first(pair: [number, string] | undefined): number | undefined {
  return pair?.[0];
}

console.log(first([1, "a"]) ?? 0);
