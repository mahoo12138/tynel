// 这个函数没有被调用，但检查不靠可达性：里面的 class 声明同样要拒绝。
function neverCalled(n: number): number {
  class Box {
    v: number = n;
  }
  return new Box().v;
}
