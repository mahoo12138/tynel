function readLater(): number {
  return LATER;
}

const FIRST: number = readLater();
const LATER: number = 42;
console.log(FIRST);
