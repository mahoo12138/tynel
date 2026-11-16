function outer(): (x: number) => number {
  const n: number = 2;
  return function (x: number): number {
    return x + n;
  };
}

console.log(outer()(3));
