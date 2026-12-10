function runTryMutate(): number {
  let acc = 10;
  try {
    acc = acc + 5;
    throw new Error("boom");
  } catch (e) {
    acc = acc + 7;
  } finally {
    acc = acc * 2;
  }
  return acc;
}

console.log(runTryMutate());
