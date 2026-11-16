function call(fn: (() => number) | undefined): void {
  fn?.();
}

call(undefined);
