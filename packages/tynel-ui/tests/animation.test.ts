// 原生动画引擎单元测试（缓动曲线、物理弹簧、颜色插值、零重排变换与作用域释放，零 any、零 as）
import {
  assertEqualNumber, assertTrue, assertFalse
} from "@tynel/test";
import {
  createBoolSignal, createNumberSignal, createRoot,
  div, text, rgba,
  tabs, navigationRail, carousel,
  getLastLayoutComputedCount,
  UITester,
  EASE_LINEAR, EASE_OUT_CUBIC, EASE_OUT_BACK,
  SPRING_SNAPPY, SPRING_BOUNCY,
  evaluateEasing, lerpColor, colorR, colorG, colorB, colorA, scaleColorAlpha,
  TweenValue, SpringValue,
  createAnimatedNumber, createSpringNumber, createAnimatedColor, createFrameLoop,
  advanceAnimations, hasActiveAnimations, resetAnimationClock
} from "../src/index.ts";

export function testEasingCurvesAndColorInterpolation(): void {
  // 缓动边界与单调性验证
  assertEqualNumber(evaluateEasing(EASE_LINEAR, 0.5), 0.5);
  assertEqualNumber(evaluateEasing(EASE_OUT_CUBIC, 0), 0);
  assertEqualNumber(evaluateEasing(EASE_OUT_CUBIC, 1), 1);
  assertTrue(evaluateEasing(EASE_OUT_CUBIC, 0.5) > 0.8);
  // EASE_OUT_BACK 中段具有轻微回弹过冲（> 1）
  assertTrue(evaluateEasing(EASE_OUT_BACK, 0.7) > 1.0);

  // 颜色通道拆解、预乘 Alpha 插值与透明度乘法
  const red = rgba(200, 40, 20, 255);
  const blue = rgba(0, 140, 220, 255);
  const mid = lerpColor(red, blue, 0.5);
  assertEqualNumber(colorR(mid), 100);
  assertEqualNumber(colorG(mid), 90);
  assertEqualNumber(colorB(mid), 120);
  assertEqualNumber(colorA(mid), 255);

  // 透明色 rgba(0,0,0,0) -> 浅色悬停背景的过渡必须保持目标 RGB，仅淡入 Alpha（绝不发灰）
  const hoverMid = lerpColor(rgba(0, 0, 0, 0), rgba(241, 245, 249, 255), 0.5);
  assertEqualNumber(colorR(hoverMid), 241);
  assertEqualNumber(colorG(hoverMid), 245);
  assertEqualNumber(colorB(hoverMid), 249);
  assertEqualNumber(colorA(hoverMid), 128);

  const halfAlpha = scaleColorAlpha(rgba(100, 150, 200, 200), 0.5);
  assertEqualNumber(colorR(halfAlpha), 100);
  assertEqualNumber(colorA(halfAlpha), 100);
}

export function testTweenAndSpringPhysicsConvergence(): void {
  resetAnimationClock();

  // 1. TweenValue 时间推进收敛
  const tw = new TweenValue(0);
  tw.animateTo(100, 200, EASE_OUT_CUBIC);
  assertTrue(tw.isRunning());
  assertTrue(hasActiveAnimations());

  advanceAnimations(50);
  const v50 = tw.value.peek();
  assertTrue(v50 > 50 && v50 < 100);

  // 分步推进完剩余 160ms
  for (let i = 0; i < 4; i = i + 1) {
    advanceAnimations(40);
  }
  assertFalse(tw.isRunning());
  assertEqualNumber(tw.value.peek(), 100);

  // 2. SpringValue 物理弹簧（支持过冲与中途打断重定向）
  const sp = new SpringValue(0, SPRING_BOUNCY);
  sp.setTarget(100);
  assertTrue(sp.isRunning());

  let sawOvershoot = false;
  for (let i = 0; i < 40; i = i + 1) {
    advanceAnimations(16);
    if (sp.value.peek() > 100) {
      sawOvershoot = true;
    }
  }
  assertTrue(sawOvershoot);

  // 中途反向重定向到 20 并收敛
  sp.setTarget(20);
  for (let i = 0; i < 120; i = i + 1) {
    advanceAnimations(16);
  }
  assertFalse(sp.isRunning());
  assertEqualNumber(sp.value.peek(), 20);

  tw.dispose();
  sp.dispose();
  assertFalse(hasActiveAnimations());
}

export function testReactiveAnimationHooksAndZeroRelayout(): void {
  resetAnimationClock();

  const targetX = createNumberSignal(0);
  const targetAlpha = createNumberSignal(1.0);
  const targetColor = createNumberSignal(rgba(40, 80, 200, 255));

  let disposeScope = (): void => {};
  const root = createRoot((dispose) => {
    disposeScope = dispose;
    const animX = createSpringNumber(() => targetX.get(), SPRING_SNAPPY);
    const animAlpha = createAnimatedNumber(() => targetAlpha.get(), 160, EASE_OUT_CUBIC);
    const animBg = createAnimatedColor(() => targetColor.get(), 160, EASE_OUT_CUBIC);

    return div()
      .w(320)
      .h(160)
      .p(16)
      .child(
        div()
          .w(80)
          .h(40)
          .tag("anim-box")
          .bindTranslateX(() => animX.get())
          .bindOpacity(() => animAlpha.get())
          .bindBg(() => animBg.get())
      )
      .build();
  });

  const tester = new UITester(root, 320, 160, rgba(10, 12, 16, 255));
  const box = tester.findByTag("anim-box");
  assertTrue(box !== undefined);
  assertEqualNumber(box !== undefined ? box.style.paint.translateX : -1, 0);

  // 触发位置、透明度、颜色三项同步动画
  targetX.set(120);
  targetAlpha.set(0.4);
  targetColor.set(rgba(200, 60, 100, 255));

  // 推进一帧（16ms）：全部为纯绘制属性，必须零重排！
  tester.advanceTime(16);
  assertEqualNumber(getLastLayoutComputedCount(), 0);
  assertTrue(box !== undefined ? box.style.paint.translateX > 0 : false);
  assertTrue(box !== undefined ? box.style.paint.opacity < 1.0 : false);
  assertTrue(box !== undefined ? colorR(box.style.paint.bgColor) > 40 : false);

  // 推进直至所有动画收敛
  for (let i = 0; i < 60; i = i + 1) {
    tester.advanceTime(16);
  }
  assertEqualNumber(getLastLayoutComputedCount(), 0);
  assertEqualNumber(box !== undefined ? box.style.paint.translateX : -1, 120);
  assertTrue(box !== undefined ? box.style.paint.opacity < 0.41 && box.style.paint.opacity > 0.39 : false);
  assertEqualNumber(box !== undefined ? colorR(box.style.paint.bgColor) : -1, 200);

  // 销毁作用域后，所有动画驱动器必须确定性注销（零泄漏）
  disposeScope();
  tester.dispose();
  assertFalse(hasActiveAnimations());
}

export function testTabsNavigationAndCarouselAnimations(): void {
  resetAnimationClock();

  const tabIdx = createNumberSignal(0);
  const navIdx = createNumberSignal(0);
  const slideIdx = createNumberSignal(0);

  let disposeScope = (): void => {};
  const root = createRoot((dispose) => {
    disposeScope = dispose;
    return div()
      .w(640)
      .h(480)
      .p(12)
      .gap(12)
      .flexCol()
      .child(tabs(tabIdx, ["One", "Two", "Three"], "anim-tabs"))
      .child(navigationRail(navIdx, "NAV", ["Item 0", "Item 1", "Item 2"], 180, "anim-nav"))
      .child(
        carousel(
          slideIdx,
          3,
          420,
          100,
          (idx) => div()
            .w(420)
            .h(100)
            .tag("anim-slide-" + (idx === 0 ? "0" : (idx === 1 ? "1" : "2")))
            .child(text("Slide").fontSize(14)),
          "anim-car"
        )
      )
      .build();
  });

  const tester = new UITester(root, 640, 480, rgba(10, 12, 16, 255));

  // 1. NavigationRail 左侧指示条初始在第 0 项（translateY = 9），切到第 2 项平滑滑向 93
  const navInd = tester.findByTag("anim-nav-indicator");
  assertTrue(navInd !== undefined);
  assertEqualNumber(navInd !== undefined ? navInd.style.paint.translateY : -1, 9);

  tester.click("anim-nav-2");
  tester.advanceTime(16);
  const midNavY = navInd !== undefined ? navInd.style.paint.translateY : -1;
  assertTrue(midNavY > 9 && midNavY < 93);

  // 2. Tabs 底部高亮条切换时沿水平方向弹簧滑向目标 Tab
  const tabInd = tester.findByTag("anim-tabs-indicator");
  assertTrue(tabInd !== undefined);
  const startTabX = tabInd !== undefined ? tabInd.style.paint.translateX : -1;
  assertTrue(startTabX >= 14);

  tester.click("anim-tabs-1");
  tester.advanceTime(32);
  const midTabX = tabInd !== undefined ? tabInd.style.paint.translateX : -1;
  assertTrue(midTabX > startTabX);

  // 3. Carousel 点击 Next 后新页面从右侧（translateX > 0）滑入并淡入
  tester.click("anim-car-next");
  const slide1 = tester.findByTag("anim-slide-1");
  assertTrue(slide1 !== undefined);
  assertTrue(slide1 !== undefined ? slide1.style.paint.translateX > 0 : false);
  assertTrue(slide1 !== undefined ? slide1.style.paint.opacity < 0.2 : false);

  // 推进时钟直至所有组件动画完全收敛
  for (let i = 0; i < 60; i = i + 1) {
    tester.advanceTime(16);
  }
  assertEqualNumber(navInd !== undefined ? navInd.style.paint.translateY : -1, 93);
  const endTabX = tabInd !== undefined ? tabInd.style.paint.translateX : -1;
  assertTrue(endTabX > midTabX);
  assertEqualNumber(slide1 !== undefined ? slide1.style.paint.translateX : -1, 0);
  assertEqualNumber(slide1 !== undefined ? slide1.style.paint.opacity : -1, 1);

  disposeScope();
  tester.dispose();
  assertFalse(hasActiveAnimations());
}

export function testFrameLoopAndBindPaintZeroRelayout(): void {
  resetAnimationClock();

  const playing = createBoolSignal(true);
  const speed = createNumberSignal(2.0);

  let disposeScope = (): void => {};
  const root = createRoot((dispose) => {
    disposeScope = dispose;
    const loopSec = createFrameLoop(() => playing.get(), () => speed.get());
    return div()
      .w(240)
      .h(120)
      .child(
        div()
          .absolute()
          .left(0)
          .top(0)
          .w(12)
          .h(12)
          .tag("loop-dot")
          .bindPaint((p) => {
            const t = loopSec.get();
            p.translateX = t * 100;
            p.translateY = t * 50;
            p.opacity = 0.5 + t * 0.2;
          })
      )
      .build();
  });

  const tester = new UITester(root, 240, 120, rgba(10, 12, 16, 255));
  const dot = tester.findByTag("loop-dot");
  assertTrue(dot !== undefined);
  assertTrue(hasActiveAnimations());

  // 推进 50ms，2x 速度 => 0.1s => translateX = 10, translateY = 5，且全程零重排
  tester.advanceTime(50);
  assertEqualNumber(getLastLayoutComputedCount(), 0);
  assertTrue(dot !== undefined ? dot.style.paint.translateX > 9.9 && dot.style.paint.translateX < 10.1 : false);
  assertTrue(dot !== undefined ? dot.style.paint.translateY > 4.9 && dot.style.paint.translateY < 5.1 : false);

  // 暂停后立即注销帧时钟，避免空闲空转
  playing.set(false);
  assertFalse(hasActiveAnimations());

  // 恢复后重新激活
  playing.set(true);
  assertTrue(hasActiveAnimations());

  disposeScope();
  tester.dispose();
  assertFalse(hasActiveAnimations());
}
