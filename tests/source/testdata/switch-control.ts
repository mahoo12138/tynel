type Color = "red" | "green" | "blue";
type Bit = 0 | 1;

function evalDisc(n: number): number {
  console.log("disc:" + (n === 2 ? "2" : "other"));
  return n;
}

function switchNumber(n: number): string {
  switch (evalDisc(n)) {
    case 0:
      return "zero";
    case 1:
    case 2:
    case 3:
      return "small";
    default:
      return "other";
  }
}

function switchMiddleDefault(s: string): number {
  let out = 0;
  switch (s) {
    case "a":
      out = 1;
      break;
    default:
      out = 99;
      break;
    case "b":
    case "c":
      out = 2;
      break;
  }
  return out;
}

function switchBool(b: boolean): string {
  switch (b) {
    case true:
      return "T";
    case false:
      return "F";
  }
}

function exhaustiveColor(c: Color): number {
  switch (c) {
    case "red":
      return 10;
    case "green":
      return 20;
    case "blue":
      return 30;
  }
}

function exhaustiveBit(b: Bit): string {
  switch (b) {
    case 0:
      return "off";
    case 1:
      return "on";
  }
}

function switchInLoop(): number {
  let total = 0;
  for (let i = 0; i < 6; i++) {
    switch (i) {
      case 0:
      case 1:
        total += 1;
        break;
      case 2:
        continue;
      case 3:
        total += 10;
        break;
      default:
        total += 100;
        break;
    }
    total += 1000;
  }
  return total;
}

function labeledSwitchAndLoop(): number {
  let acc = 0;
  outer: for (let i = 0; i < 4; i++) {
    sw: switch (i) {
      case 0:
        acc += 1;
        break sw;
      case 1:
        acc += 10;
        continue outer;
      case 2:
        acc += 100;
        break outer;
      default:
        acc += 1000;
        break;
    }
    acc += 5;
  }
  return acc;
}

console.log(switchNumber(2));
console.log(switchNumber(-0));
console.log(switchNumber(0 / 0));

console.log(switchMiddleDefault("a"));
console.log(switchMiddleDefault("b"));
console.log(switchMiddleDefault("c"));
console.log(switchMiddleDefault("z"));

console.log(switchBool(true));
console.log(switchBool(false));

console.log(exhaustiveColor("red"));
console.log(exhaustiveColor("green"));
console.log(exhaustiveColor("blue"));
console.log(exhaustiveBit(0));
console.log(exhaustiveBit(1));

console.log(switchInLoop());
console.log(labeledSwitchAndLoop());
