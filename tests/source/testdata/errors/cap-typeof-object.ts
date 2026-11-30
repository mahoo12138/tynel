function check(x: string | (() => number)): boolean {
  return typeof x === "function";
}

console.log(check("a"));
