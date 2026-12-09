function run(): void {
  console.log("before-throw");
  throw new Error("fatal");
}

run();
