function classify(k: number): string {
  switch (k) {
    case 1:
      return "one";
    case 2:
      return "two";
    default:
      return "other";
  }
}

function run(): void {
  outer: for (let i = 0; i < 3; i++) {
    for (let j = 0; j < 3; j++) {
      if (i === 0 && j === 2) {
        continue outer;
      }
      if (i === 1 && j === 1) {
        break outer;
      }
      console.log((i === 0 ? "0" : "1") + ":" + (j === 0 ? "0" : "1"));
    }
  }

  const nums: number[] = [1, 2, 3, 4, 5];
  let total = 0;
  for (const n of nums) {
    total += n;
  }
  console.log("sum=" + (total === 15 ? "15" : "bad"));

  let d = 0;
  do {
    d++;
  } while (d < 3);
  console.log("do=" + (d === 3 ? "3" : "bad"));

  console.log("switch=" + classify(2));
}

run();
