// 这个函数没有被调用，但检查不靠可达性：里面的 try/catch 同样要拒绝。
function neverCalled(n: number): number {
  try {
    return n;
  } catch {
    return 0;
  }
}
