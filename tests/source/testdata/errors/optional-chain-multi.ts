type MaybePoint = { x: number | null };

function show(p: MaybePoint | null): void {
  p?.x;
}

show(null);
