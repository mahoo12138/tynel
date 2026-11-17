// 模块级标签循环：标签本身合法，但模块级循环仍不在本阶段子集内。
outer: for (let i = 0; i < 1; i = i + 1) {
  console.log(i);
}
