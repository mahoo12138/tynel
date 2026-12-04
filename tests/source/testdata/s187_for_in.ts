interface Config {
  host: string;
  port?: number;
  tls: boolean;
}

type Named = { name: string };
type Aged = { age: number };

class BaseEntity {
  id: number;
  #secretBase: string;
  constructor(id: number) {
    this.id = id;
    this.#secretBase = "hidden-base";
  }
  peekBase(): string {
    return this.#secretBase;
  }
}

class UserEntity extends BaseEntity {
  role: string;
  #secretUser: number;
  constructor(id: number, role: string) {
    super(id);
    this.role = role;
    this.#secretUser = 99;
  }
  peekUser(): number {
    return this.#secretUser;
  }
}

function collectKeysObj(o: { x: number; y: string; z: boolean }): string {
  let out = "";
  for (const k in o) {
    if (out.length > 0) {
      out += ",";
    }
    out += k;
  }
  return out;
}

function collectConfigKeys(c: Config): string {
  let out = "";
  for (const k in c) {
    if (out.length > 0) {
      out += ",";
    }
    out += k;
  }
  return out;
}

function collectIntersectionKeys(v: Named & Aged): string {
  let out = "";
  for (const k in v) {
    if (out.length > 0) {
      out += ",";
    }
    out += k;
  }
  return out;
}

function collectClassKeys(u: UserEntity): string {
  let out = "";
  for (const k in u) {
    if (out.length > 0) {
      out += ",";
    }
    out += k;
  }
  return out;
}

function testControlFlowAndOnce(): void {
  let evalCount = 0;
  const makeObj = (): { a: number; b: number; c: number } => {
    evalCount = evalCount + 1;
    return { a: 1, b: 2, c: 3 };
  };
  let picked = "";
  for (const k in makeObj()) {
    if (k === "b") {
      continue;
    }
    if (k === "c") {
      break;
    }
    picked += k;
  }
  console.log("once:" + picked + ":" + (evalCount === 1 ? "1" : "bad"));

  let pairs = "";
  const left = { p: 1, q: 2 };
  const right = { r: 1, s: 2 };
  outer: for (const a in left) {
    for (const b in right) {
      if (a === "q" && b === "r") {
        break outer;
      }
      if (pairs.length > 0) {
        pairs += ";";
      }
      pairs += a + "-" + b;
    }
  }
  console.log("labeled:" + pairs);
}

function testClosureAndEmpty(): void {
  const fns: (() => string)[] = [];
  const src = { first: 1, second: 2 };
  const captured: string[] = [];
  let idx = 0;
  for (let k in src) {
    const f = (): string => k;
    if (idx === 0) {
      k = "mutated-first";
    }
    idx = idx + 1;
    console.log("cap:" + f());
  }

  let emptyCount = 0;
  const emptyObj: {} = {};
  for (const k in emptyObj) {
    emptyCount = emptyCount + 1;
    console.log(k);
  }
  console.log("empty:" + (emptyCount === 0 ? "0" : "bad"));
  console.log("dummy:" + (fns.length === 0 && captured.length === 0 ? "ok" : "bad"));
}

console.log("obj:" + collectKeysObj({ x: 1, y: "hi", z: true }));
console.log("opt-omit:" + collectConfigKeys({ host: "localhost", tls: true }));
console.log("opt-set:" + collectConfigKeys({ host: "localhost", port: 443, tls: true }));
const namedAged: Named & Aged = { name: "tynel", age: 1 };
console.log("inter:" + collectIntersectionKeys(namedAged));
const u = new UserEntity(7, "admin");
console.log("class:" + collectClassKeys(u) + ":" + u.peekBase() + ":" + (u.peekUser() === 99 ? "99" : "bad"));
testControlFlowAndOnce();
testClosureAndEmpty();
