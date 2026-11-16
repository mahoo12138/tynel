const inc = function (x: number): number {
  return x + 1;
};

const block = (x: number): number => {
  return x + 3;
};

const sum = function (n: number): number {
  let total: number = 0;
  for (let i: number = 0; i < n; i = i + 1) {
    total = total + i;
  }
  return total;
};

function makeInc(): (x: number) => number {
  return function (x: number): number {
    return x + 1;
  };
}

function apply(fn: (x: number) => number, value: number): number {
  return fn(value);
}

function classify(n: number): string {
  const label = (value: number): string => {
    if (value < 0) {
      return "negative";
    }
    return "non-negative";
  };
  return label(n);
}

function local(): number {
  const twice = function (x: number): number {
    return x * 2;
  };
  return twice(21);
}

console.log(inc(2));
console.log(block(4));
console.log(sum(4));
console.log(makeInc()(5));
console.log(apply((x: number): number => {
  return x * 2;
}, 6));
console.log(classify(-1));
console.log(classify(2));
console.log(local());
