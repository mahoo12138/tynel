function test(o: { a: number; b: number }): number {
  const { a, ...rest } = o;
  return a + rest.b;
}
console.log(test({ a: 1, b: 2 }));
