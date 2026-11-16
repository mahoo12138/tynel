function call(fn: (() => void) | undefined): void {
  fn?.();
}

call(undefined);
