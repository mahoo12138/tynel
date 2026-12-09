type Shape =
  | { kind: "square"; side: number }
  | { kind: "rect"; width: number; height: number };

function area(s: Shape): number {
  if (s.kind === "square") {
    return s.side * s.side;
  }
  return s.width * s.height;
}

const sq: Shape = { kind: "square", side: 5 };
const rc: Shape = { kind: "rect", width: 3, height: 4 };
console.log(area(sq));
console.log(area(rc));

const cfg = { port: 200, host: "localhost" } satisfies { port: number; host: string };
console.log(cfg.port);
