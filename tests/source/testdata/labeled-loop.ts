// 带标签的循环：break / continue 跨层跳转。
function findPair(target: number): number {
  let found: number = -1;
  outer: for (let i = 0; i < 3; i = i + 1) {
    for (let j = 0; j < 3; j = j + 1) {
      if (i * 3 + j === target) {
        found = i * 10 + j;
        break outer;
      }
    }
  }
  return found;
}

function skipRow(skip: number): number {
  let total: number = 0;
  outer: for (let i = 0; i < 3; i = i + 1) {
    for (let j = 0; j < 3; j = j + 1) {
      if (j === skip) {
        continue outer;
      }
      total = total + 1;
    }
  }
  return total;
}

function whileLabel(limit: number): number {
  let i: number = 0;
  let hits: number = 0;
  scan: while (i < limit) {
    i = i + 1;
    if (i === 2) {
      continue scan;
    }
    if (i === 4) {
      break scan;
    }
    hits = hits + 1;
  }
  return hits * 10 + i;
}

function doLabel(): number {
  let i: number = 0;
  let sum: number = 0;
  step: do {
    i = i + 1;
    if (i === 2) {
      continue step;
    }
    sum = sum + i;
  } while (i < 3);
  return sum;
}

function stacked(): number {
  let total: number = 0;
  a: b: for (let i = 0; i < 3; i = i + 1) {
    if (i === 1) {
      continue a;
    }
    total = total + i * 10 + 1;
  }
  return total;
}

function scanRows(grid: number[][], stopAt: number): number {
  let total: number = 0;
  rows: for (const row of grid) {
    for (const value of row) {
      if (value === stopAt) {
        break rows;
      }
      total = total + value;
    }
  }
  return total;
}

function skipRows(grid: number[][], skip: number): number {
  let total: number = 0;
  next: for (const row of grid) {
    for (const value of row) {
      if (value === skip) {
        continue next;
      }
      total = total + value;
    }
  }
  return total;
}

console.log(findPair(5));
console.log(skipRow(1));
console.log(whileLabel(10));
console.log(doLabel());
console.log(stacked());
console.log(scanRows([[1, 2], [3, 4]], 4));
console.log(skipRows([[1, 2], [3, 4], [5]], 2));
