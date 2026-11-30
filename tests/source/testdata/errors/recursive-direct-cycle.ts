interface Bad {
  self: Bad;
}

function demo(x: Bad): number {
  return x === x ? 1 : 0;
}

console.log(0);
