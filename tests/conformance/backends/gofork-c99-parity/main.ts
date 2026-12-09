function fib(n: number): number {
  if (n <= 1) {
    return n;
  }
  return fib(n - 1) + fib(n - 2);
}

const pair: [number, number] = [4, 5];
const s: string = "hello " + "世界";

class Counter {
  v: number;
  constructor(init: number) {
    this.v = init;
  }
  add(delta: number): number {
    this.v += delta;
    return this.v;
  }
}

const c = new Counter(10);
console.log(fib(10));
console.log(pair[0] + pair[1]);
console.log(s);
console.log(s.length);
console.log(-0);
console.log(1 / 0);
console.log(c.add(20));
console.log(c instanceof Counter);
