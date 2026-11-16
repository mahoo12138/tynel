interface Maybe {
  x: number;
  y?: number | null;
}

function read(o: Maybe): number {
  return o.y ?? -1;
}

console.log(read({ x: 1 }));
