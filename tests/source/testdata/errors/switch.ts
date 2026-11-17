function pick(n: number): number {
  switch (n) {
    case 1:
      return 1;
    default:
      return 0;
  }
}

console.log(pick(1));
