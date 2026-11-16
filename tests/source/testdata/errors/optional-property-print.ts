interface Option {
  x: number;
  y?: number;
}

function show(o: Option): void {
  console.log(o.y);
}

show({ x: 1 });
