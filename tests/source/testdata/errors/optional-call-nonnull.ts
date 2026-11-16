function zero(): number {
  return 0;
}

function call(): number | undefined {
  const fn = zero;
  return fn?.();
}

call();
