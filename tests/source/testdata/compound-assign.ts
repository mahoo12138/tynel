// 复合赋值（+=、-=、*=、/=）与独立语句 / for 更新中的自增自减（++、--）。
function arithmeticChain(seed: number): number {
  let x: number = seed;
  x += 5;
  x -= 3;
  x *= 2;
  x /= 4;
  return x;
}

function step(tag: number, delta: number): number {
  console.log(tag);
  return delta;
}

function rhsEffects(): number {
  let total: number = 10;
  total += step(1, 5);
  total -= step(2, 3);
  total *= step(3, 2);
  return total;
}

function joinParts(parts: string[]): string {
  let out: string = "[";
  for (let i: number = 0; i < parts.length; i++) {
    if (i > 0) {
      out += ",";
    }
    out += parts[i];
  }
  out += "]";
  return out;
}

function incDecStatements(): number {
  let x: number = 5;
  x++;
  ++x;
  x--;
  --x;
  x++;
  return x;
}

function forUpdates(): number {
  let sum: number = 0;
  for (let i: number = 0; i < 5; i++) {
    if (i === 2) {
      continue;
    }
    sum += i;
  }
  for (let k: number = 3; k > 0; --k) {
    sum += k * 10;
  }
  for (let s: number = 1; s < 6; s += 2) {
    sum += s;
  }
  return sum;
}

function labeledForInc(): number {
  let count: number = 0;
  outer: for (let i: number = 0; i < 3; i++) {
    for (let j: number = 0; j < 3; ++j) {
      if (j === 1) {
        continue outer;
      }
      count++;
    }
  }
  return count;
}

console.log(arithmeticChain(10));
console.log(rhsEffects());
console.log(joinParts(["a", "b", "c"]));
console.log(incDecStatements());
console.log(forUpdates());
console.log(labeledForInc());
