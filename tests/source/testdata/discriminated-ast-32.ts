interface N01 { kind: "k01"; id: number; v: number; }
interface N02 { kind: "k02"; id: number; a: Expr; }
interface N03 { kind: "k03"; id: number; a: Expr; }
interface N04 { kind: "k04"; id: number; a: Expr; }
interface N05 { kind: "k05"; id: number; a: Expr; }
interface N06 { kind: "k06"; id: number; a: Expr; }
interface N07 { kind: "k07"; id: number; a: Expr; }
interface N08 { kind: "k08"; id: number; a: Expr; }
interface N09 { kind: "k09"; id: number; l: Expr; r: Expr; }
interface N10 { kind: "k10"; id: number; l: Expr; r: Expr; }
interface N11 { kind: "k11"; id: number; l: Expr; r: Expr; }
interface N12 { kind: "k12"; id: number; l: Expr; r: Expr; }
interface N13 { kind: "k13"; id: number; l: Expr; r: Expr; }
interface N14 { kind: "k14"; id: number; l: Expr; r: Expr; }
interface N15 { kind: "k15"; id: number; l: Expr; r: Expr; }
interface N16 { kind: "k16"; id: number; l: Expr; r: Expr; }
interface N17 { kind: "k17"; id: number; l: Expr; r: Expr; }
interface N18 { kind: "k18"; id: number; l: Expr; r: Expr; }
interface N19 { kind: "k19"; id: number; l: Expr; r: Expr; }
interface N20 { kind: "k20"; id: number; l: Expr; r: Expr; }
interface N21 { kind: "k21"; id: number; l: Expr; r: Expr; }
interface N22 { kind: "k22"; id: number; l: Expr; r: Expr; }
interface N23 { kind: "k23"; id: number; l: Expr; r: Expr; }
interface N24 { kind: "k24"; id: number; l: Expr; r: Expr; }
interface N25 { kind: "k25"; id: number; c: Expr; t: Expr; f: Expr; }
interface N26 { kind: "k26"; id: number; x: Expr; lo: Expr; hi: Expr; }
interface N27 { kind: "k27"; id: number; items: Expr[]; }
interface N28 { kind: "k28"; id: number; items: Expr[]; }
interface N29 { kind: "k29"; id: number; tag: string; v: number; }
interface N30 { kind: "k30"; id: number; flag: boolean; v: number; }
interface N31 { kind: "k31"; id: number; a: Expr; bias: number; }
interface N32 { kind: "k32"; id: number; a: Expr; scale: number; }

type Expr =
  | N01 | N02 | N03 | N04 | N05 | N06 | N07 | N08
  | N09 | N10 | N11 | N12 | N13 | N14 | N15 | N16
  | N17 | N18 | N19 | N20 | N21 | N22 | N23 | N24
  | N25 | N26 | N27 | N28 | N29 | N30 | N31 | N32;

function lit(id: number, v: number): Expr {
  return { kind: "k01", id: id, v: v };
}

function evalExpr(e: Expr): number {
  switch (e.kind) {
    case "k01": return e.v;
    case "k02": return -evalExpr(e.a);
    case "k03": return evalExpr(e.a) + 1;
    case "k04": return evalExpr(e.a) - 1;
    case "k05": return evalExpr(e.a) * 2;
    case "k06": return evalExpr(e.a) * 3;
    case "k07": {
      const x = evalExpr(e.a);
      return x < 0 ? -x : x;
    }
    case "k08": {
      const x = evalExpr(e.a);
      return x * x;
    }
    case "k09": return evalExpr(e.l) + evalExpr(e.r);
    case "k10": return evalExpr(e.l) - evalExpr(e.r);
    case "k11": return evalExpr(e.l) * evalExpr(e.r);
    case "k12": return evalExpr(e.l) / evalExpr(e.r);
    case "k13": return evalExpr(e.l) % evalExpr(e.r);
    case "k14": {
      const a = evalExpr(e.l);
      const b = evalExpr(e.r);
      return a < b ? a : b;
    }
    case "k15": {
      const a = evalExpr(e.l);
      const b = evalExpr(e.r);
      return a > b ? a : b;
    }
    case "k16": return evalExpr(e.l) < evalExpr(e.r) ? 1 : 0;
    case "k17": return evalExpr(e.l) <= evalExpr(e.r) ? 1 : 0;
    case "k18": return evalExpr(e.l) > evalExpr(e.r) ? 1 : 0;
    case "k19": return evalExpr(e.l) >= evalExpr(e.r) ? 1 : 0;
    case "k20": return evalExpr(e.l) === evalExpr(e.r) ? 1 : 0;
    case "k21": return evalExpr(e.l) !== evalExpr(e.r) ? 1 : 0;
    case "k22": return evalExpr(e.l) & evalExpr(e.r);
    case "k23": return evalExpr(e.l) | evalExpr(e.r);
    case "k24": return evalExpr(e.l) ^ evalExpr(e.r);
    case "k25": return evalExpr(e.c) !== 0 ? evalExpr(e.t) : evalExpr(e.f);
    case "k26": {
      const x = evalExpr(e.x);
      const lo = evalExpr(e.lo);
      const hi = evalExpr(e.hi);
      if (x < lo) { return lo; }
      if (x > hi) { return hi; }
      return x;
    }
    case "k27": {
      let s = 0;
      for (const it of e.items) {
        s += evalExpr(it);
      }
      return s;
    }
    case "k28": {
      let p = 1;
      for (const it of e.items) {
        p *= evalExpr(it);
      }
      return p;
    }
    case "k29": return e.tag.length + e.v;
    case "k30": return e.flag ? e.v : -e.v;
    case "k31": return evalExpr(e.a) + e.bias;
    case "k32": return evalExpr(e.a) * e.scale;
  }
}

function commonMeta(e: Expr): string {
  if (e.kind === "k01") {
    return "lit:" + (e.v === 5 ? "5" : "x");
  }
  return e.kind;
}

const a = lit(1, 5);
const b = lit(2, 3);
const nodes: Expr[] = [
  a,
  { kind: "k02", id: 2, a: a },
  { kind: "k03", id: 3, a: a },
  { kind: "k04", id: 4, a: a },
  { kind: "k05", id: 5, a: a },
  { kind: "k06", id: 6, a: a },
  { kind: "k07", id: 7, a: { kind: "k02", id: 70, a: b } },
  { kind: "k08", id: 8, a: b },
  { kind: "k09", id: 9, l: a, r: b },
  { kind: "k10", id: 10, l: a, r: b },
  { kind: "k11", id: 11, l: a, r: b },
  { kind: "k12", id: 12, l: lit(120, 12), r: b },
  { kind: "k13", id: 13, l: lit(130, 11), r: b },
  { kind: "k14", id: 14, l: a, r: b },
  { kind: "k15", id: 15, l: a, r: b },
  { kind: "k16", id: 16, l: b, r: a },
  { kind: "k17", id: 17, l: a, r: a },
  { kind: "k18", id: 18, l: a, r: b },
  { kind: "k19", id: 19, l: b, r: a },
  { kind: "k20", id: 20, l: a, r: lit(200, 5) },
  { kind: "k21", id: 21, l: a, r: b },
  { kind: "k22", id: 22, l: lit(220, 6), r: lit(221, 3) },
  { kind: "k23", id: 23, l: lit(230, 4), r: lit(231, 1) },
  { kind: "k24", id: 24, l: lit(240, 6), r: lit(241, 3) },
  { kind: "k25", id: 25, c: lit(250, 1), t: a, f: b },
  { kind: "k26", id: 26, x: lit(260, 10), lo: b, hi: a },
  { kind: "k27", id: 27, items: [a, b, lit(270, 2)] },
  { kind: "k28", id: 28, items: [a, b, lit(280, 2)] },
  { kind: "k29", id: 29, tag: "abcd", v: 10 },
  { kind: "k30", id: 30, flag: true, v: 7 },
  { kind: "k31", id: 31, a: b, bias: 4 },
  { kind: "k32", id: 32, a: b, scale: 6 },
];

function run(): void {
  let sumVal = 0;
  let sumId = 0;
  for (const n of nodes) {
    sumVal += evalExpr(n);
    sumId += n.id;
  }
  console.log(sumVal);
  console.log(sumId);
  console.log(commonMeta(a));
  console.log(commonMeta(nodes[31]));
}

run();
