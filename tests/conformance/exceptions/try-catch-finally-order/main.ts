class AppError extends Error {
  status: number;
  constructor(msg: string, status: number) {
    super(msg);
    this.name = "AppError";
    this.status = status;
  }
}

function failNow(): number {
  throw new AppError("boom", 500);
}

function run(): number {
  try {
    console.log("enter-try");
    return failNow();
  } catch (e) {
    if (e instanceof AppError) {
      console.log("caught:" + e.name + ":" + e.message);
      return e.status;
    }
    throw e;
  } finally {
    console.log("run-finally");
  }
}

console.log(run());
