interface Option {
  x: number;
  y?: number;
}

const value: Option = { x: 1, y: undefined };
console.log(value.x);
