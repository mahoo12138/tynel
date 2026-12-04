export {};

async function tagAsync(s: string): Promise<string> {
  return s;
}

class AsyncRes {
  label: string;
  constructor(label: string) {
    this.label = label;
    console.log("aopen:" + label);
  }
  async [Symbol.asyncDispose](): Promise<void> {
    const t = await tagAsync("aclose:" + this.label);
    console.log(t);
  }
}

class SyncFallbackRes {
  label: string;
  constructor(label: string) {
    this.label = label;
    console.log("sopen:" + label);
  }
  [Symbol.dispose](): void {
    console.log("sclose:" + this.label);
  }
}

async function mixedLIFO(): Promise<string> {
  using s = new SyncFallbackRes("S1");
  await using a = new AsyncRes("A1");
  await using fb = new SyncFallbackRes("FB1");
  const msg = await tagAsync(s.label + "+" + a.label + "+" + fb.label);
  console.log("mixed:" + msg);
  return msg;
}

async function asyncThrowAndNullable(): Promise<void> {
  try {
    await using g1 = new AsyncRes("E1");
    await using none: AsyncRes | undefined = undefined;
    if (none === undefined) {
      console.log("before-throw:" + g1.label);
    }
    throw new RangeError("async-fail");
  } catch (e) {
    console.log("acaught:" + e.name + ":" + e.message);
  }
}

async function run(): Promise<void> {
  const res = await mixedLIFO();
  console.log("done:" + res);
  await asyncThrowAndNullable();
}

await run();
