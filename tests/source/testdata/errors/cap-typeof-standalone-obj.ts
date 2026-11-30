interface Box { a: number; }

function tagOf(b: Box): string {
  return typeof b;
}

console.log(tagOf({ a: 1 }));
