class Res {
  tag: string;
  constructor(tag: string) {
    this.tag = tag;
    console.log("open:" + tag);
  }
  [Symbol.dispose](): void {
    console.log("close:" + this.tag);
  }
}

class SubRes extends Res {
  constructor(tag: string) {
    super(tag);
  }
  override [Symbol.dispose](): void {
    console.log("sub-close:" + this.tag);
  }
}

function maybeRes(ok: boolean, tag: string): Res | null {
  if (ok) {
    return new Res(tag);
  }
  return null;
}

function earlyRet(): string {
  using r = new Res("RET");
  return "val:" + r.tag;
}

function run(): void {
  {
    using a = new Res("A");
    using b = new Res("B");
    console.log("body:" + a.tag + b.tag);
  }
  {
    using x = new Res("X"), y = new Res("Y");
    console.log("multi:" + x.tag + y.tag);
  }
  console.log(earlyRet());
  try {
    using u1 = new Res("U1");
    using u2 = new Res("U2");
    console.log("err:" + u1.tag + u2.tag);
    throw new Error("fail");
  } catch (e) {
    console.log("caught:" + e.message);
  }
  const tags: string[] = ["L0", "L1", "L2"];
  for (let i = 0; i < tags.length; i++) {
    using item = new Res(tags[i]);
    if (i === 0) {
      continue;
    }
    if (i === 1) {
      break;
    }
    console.log(item.tag);
  }
  {
    using poly: Res = new SubRes("P");
    using empty: Res | null = maybeRes(false, "NO");
    using present: Res | null = maybeRes(true, "YES");
    if (empty === null && present !== null) {
      console.log("ok:" + poly.tag + ":" + present.tag);
    }
  }
}

run();
