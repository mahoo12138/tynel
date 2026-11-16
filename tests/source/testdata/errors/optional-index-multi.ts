function first(xs: (number | null)[] | undefined): void {
  xs?.[0];
}

first(undefined);
