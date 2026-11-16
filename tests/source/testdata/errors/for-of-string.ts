function chars(s: string): number {
  let count = 0;
  for (const c of s) {
    count = count + 1;
  }
  return count;
}

chars("abc");
