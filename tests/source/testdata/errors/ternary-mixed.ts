// 两条分支类型不同：S6B.5 起支持联合成员三元式，缩窄后可正常执行。
function pick(flag: boolean): number {
  const v = flag ? 1 : false;
  if (typeof v === "number") {
    return v;
  }
  return 0;
}

console.log(pick(true));
