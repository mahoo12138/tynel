function f(n: number): number {
  let out = 0;
  switch (n) {
    case 1:
      out += 1;
    case 2:
      out += 2;
      break;
    default:
      out += 10;
      break;
  }
  return out;
}

console.log(f(1));
