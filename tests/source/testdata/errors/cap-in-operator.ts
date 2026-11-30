interface A { kind: "a"; x: number; }
interface B { kind: "b"; y: string; }

function check(v: A | B): boolean {
  return "x" in v;
}

console.log(check({ kind: "a", x: 1 }));
