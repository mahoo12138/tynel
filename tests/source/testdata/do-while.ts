function count(n: number): number {
  let i = 0;
  do {
    i = i + 1;
  } while (i < n);
  return i;
}

function once(): number {
  let hits = 0;
  do {
    hits = hits + 1;
  } while (hits < 0);
  return hits;
}

function skip(): number {
  let total = 0;
  let i = 0;
  do {
    i = i + 1;
    if (i === 3) {
      continue;
    }
    total = total + i;
  } while (i < 5);
  return total;
}

function halt(): number {
  let total = 0;
  let i = 0;
  do {
    i = i + 1;
    total = total + i;
    if (i === 2) {
      break;
    }
  } while (i < 10);
  return total;
}

function mark(n: number): boolean {
  console.log(n);
  return n < 2;
}

function continueMark(): number {
  let total = 0;
  let i = 0;
  do {
    i = i + 1;
    if (i === 1) {
      continue;
    }
    total = total + i;
  } while (mark(i));
  return total;
}

function always(): number {
  do {
    return 7;
  } while (false);
}

console.log(count(3));
console.log(count(0));
console.log(once());
console.log(skip());
console.log(halt());
console.log(continueMark());
console.log(always());
