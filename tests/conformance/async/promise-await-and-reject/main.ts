export {};

async function compute(x: number): Promise<number> {
  return x * 10;
}

async function failAsync(): Promise<number> {
  throw new Error("rejected");
}

async function run(): Promise<void> {
  console.log("step1");
  const a = await compute(1);
  console.log("step2");
  const b = await compute(2);
  console.log(a + b);
  try {
    await failAsync();
  } catch (e) {
    console.log("caught-async:" + e.message);
  }
}

await run();
