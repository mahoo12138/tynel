// 原生 GPU 动画引擎（缓动插值、物理弹簧、颜色渐变与帧时钟调度器，零 any、零 as、零模块级 let）
import { floor, round } from "@tynel/math";
import { monotonicMs } from "@tynel/time";
import type { Map } from "@tynel/collections";
import { mapNew, mapSet, mapDelete, mapKeys, mapGet } from "@tynel/collections";
import { gfxPackRgba } from "@tynel/gfx";
import type { Signal } from "./signal.ts";
import { createNumberSignal, createEffect, onCleanup, batch } from "./signal.ts";

// =====================================================================
// 1. 颜色通道拆解、透明度调制与线性插值（0xRRGGBBAA）
// =====================================================================

export function clamp01(t: number): number {
  if (t <= 0) {
    return 0;
  }
  if (t >= 1) {
    return 1;
  }
  return t;
}

export function absNum(v: number): number {
  return v < 0 ? -v : v;
}

export function colorR(color: number): number {
  return floor(color / 16777216) & 255;
}

export function colorG(color: number): number {
  return floor(color / 65536) & 255;
}

export function colorB(color: number): number {
  return floor(color / 256) & 255;
}

export function colorA(color: number): number {
  return color & 255;
}

export function scaleColorAlpha(color: number, factor: number): number {
  if (color === 0 || factor >= 0.999) {
    return color;
  }
  if (factor <= 0.001) {
    return 0;
  }
  const a = round(colorA(color) * factor);
  if (a <= 0) {
    return 0;
  }
  return gfxPackRgba(colorR(color), colorG(color), colorB(color), a);
}

export function lerpNumber(from: number, to: number, t: number): number {
  return from + (to - from) * t;
}

export function lerpColor(from: number, to: number, t: number): number {
  if (from === to) {
    return to;
  }
  const ct = clamp01(t);
  if (ct <= 0) {
    return from;
  }
  if (ct >= 1) {
    return to;
  }
  const a0 = colorA(from);
  const a1 = colorA(to);
  const a = a0 + (a1 - a0) * ct;
  if (a <= 0.5) {
    return 0;
  }
  // 在预乘 Alpha 空间中插值，彻底消除透明色 rgba(0,0,0,0) 过渡时的发灰/发黑现象
  const w0 = a0 * (1 - ct);
  const w1 = a1 * ct;
  const r = round((colorR(from) * w0 + colorR(to) * w1) / a);
  const g = round((colorG(from) * w0 + colorG(to) * w1) / a);
  const b = round((colorB(from) * w0 + colorB(to) * w1) / a);
  return gfxPackRgba(r, g, b, round(a));
}

// =====================================================================
// 2. 缓动函数曲线（Easing Curves）
// =====================================================================

export const EASE_LINEAR = 0;
export const EASE_IN_QUAD = 1;
export const EASE_OUT_QUAD = 2;
export const EASE_IN_OUT_QUAD = 3;
export const EASE_OUT_CUBIC = 4;
export const EASE_IN_OUT_CUBIC = 5;
export const EASE_OUT_QUART = 6;
export const EASE_OUT_BACK = 7;

export function evaluateEasing(curve: number, rawT: number): number {
  const t = clamp01(rawT);
  if (curve === EASE_IN_QUAD) {
    return t * t;
  }
  if (curve === EASE_OUT_QUAD) {
    return 1 - (1 - t) * (1 - t);
  }
  if (curve === EASE_IN_OUT_QUAD) {
    if (t < 0.5) {
      return 2 * t * t;
    }
    const u = -2 * t + 2;
    return 1 - (u * u) * 0.5;
  }
  if (curve === EASE_OUT_CUBIC) {
    const u = 1 - t;
    return 1 - u * u * u;
  }
  if (curve === EASE_IN_OUT_CUBIC) {
    if (t < 0.5) {
      return 4 * t * t * t;
    }
    const u = -2 * t + 2;
    return 1 - (u * u * u) * 0.5;
  }
  if (curve === EASE_OUT_QUART) {
    const u = 1 - t;
    return 1 - u * u * u * u;
  }
  if (curve === EASE_OUT_BACK) {
    const c1 = 1.70158;
    const c3 = c1 + 1;
    const u = t - 1;
    return 1 + c3 * u * u * u + c1 * u * u;
  }
  return t;
}

// =====================================================================
// 3. 物理弹簧配置（Spring Physics Presets）
// =====================================================================

export class SpringConfig {
  stiffness: number;
  damping: number;
  mass: number;
  restDelta: number;
  restSpeed: number;

  constructor(
    stiffness: number,
    damping: number,
    mass: number,
    restDelta: number,
    restSpeed: number
  ) {
    this.stiffness = stiffness;
    this.damping = damping;
    this.mass = mass > 0.01 ? mass : 1;
    this.restDelta = restDelta > 0 ? restDelta : 0.001;
    this.restSpeed = restSpeed > 0 ? restSpeed : 0.01;
  }
}

export const SPRING_SNAPPY = new SpringConfig(420, 34, 1, 0.05, 0.1);
export const SPRING_SMOOTH = new SpringConfig(260, 26, 1, 0.05, 0.1);
export const SPRING_BOUNCY = new SpringConfig(320, 16, 1, 0.05, 0.1);

// =====================================================================
// 4. 全局帧时钟调度器（统一 60/120fps 驱动 + 无头测试确定性步进）
// =====================================================================

export type AnimStepFn = (dtMs: number) => boolean;

class AnimDriverEntry {
  stepFn: AnimStepFn;

  constructor(stepFn: AnimStepFn) {
    this.stepFn = stepFn;
  }
}

class AnimationClock {
  nextId: number;
  drivers: Map<number, AnimDriverEntry>;
  cachedKeys: number[];
  keysDirty: boolean;
  driverCount: number;
  lastTickMs: number;
  hasTicked: boolean;

  constructor() {
    this.nextId = 1;
    this.drivers = mapNew<number, AnimDriverEntry>();
    this.cachedKeys = [];
    this.keysDirty = false;
    this.driverCount = 0;
    this.lastTickMs = 0;
    this.hasTicked = false;
  }

  register(stepFn: AnimStepFn): number {
    const id = this.nextId;
    this.nextId = this.nextId + 1;
    mapSet(this.drivers, id, new AnimDriverEntry(stepFn));
    this.driverCount = this.driverCount + 1;
    this.keysDirty = true;
    return id;
  }

  unregister(id: number): void {
    if (id > 0 && mapGet(this.drivers, id) !== undefined) {
      mapDelete(this.drivers, id);
      if (this.driverCount > 0) {
        this.driverCount = this.driverCount - 1;
      }
      this.keysDirty = true;
    }
  }

  activeCount(): number {
    return this.driverCount;
  }

  step(deltaMs: number): boolean {
    if (this.driverCount === 0) {
      return false;
    }
    if (this.keysDirty) {
      this.cachedKeys = mapKeys(this.drivers);
      this.keysDirty = false;
    }
    const keys = this.cachedKeys;
    const n = keys.length;
    if (n === 0) {
      return false;
    }
    const safeDt = deltaMs > 50 ? 50 : (deltaMs < 0 ? 0 : deltaMs);
    let anyChanged = false;
    batch(() => {
      for (let i = 0; i < n; i = i + 1) {
        const id = keys[i];
        const entry = mapGet(this.drivers, id);
        if (entry !== undefined) {
          const stepFn = entry.stepFn;
          const stillActive = stepFn(safeDt);
          anyChanged = true;
          if (!stillActive) {
            mapDelete(this.drivers, id);
            if (this.driverCount > 0) {
              this.driverCount = this.driverCount - 1;
            }
            this.keysDirty = true;
          }
        }
      }
    });
    return anyChanged;
  }

  tickNow(): boolean {
    const now = monotonicMs();
    if (!this.hasTicked) {
      this.hasTicked = true;
      this.lastTickMs = now;
      return this.driverCount > 0;
    }
    const dt = now - this.lastTickMs;
    this.lastTickMs = now;
    if (dt <= 0) {
      return this.driverCount > 0;
    }
    return this.step(dt);
  }

  reset(): void {
    const keys = mapKeys(this.drivers);
    for (let i = 0; i < keys.length; i = i + 1) {
      mapDelete(this.drivers, keys[i]);
    }
    this.cachedKeys = [];
    this.keysDirty = false;
    this.driverCount = 0;
    this.hasTicked = false;
    this.lastTickMs = 0;
  }
}

const _animClock = new AnimationClock();

export function hasActiveAnimations(): boolean {
  return _animClock.activeCount() > 0;
}

export function activeAnimationCount(): number {
  return _animClock.activeCount();
}

export function tickAnimationsNow(): boolean {
  return _animClock.tickNow();
}

export function advanceAnimations(deltaMs: number): boolean {
  return _animClock.step(deltaMs);
}

export function resetAnimationClock(): void {
  _animClock.reset();
}

// =====================================================================
// 5. TweenValue（时间驱动缓动动画控制器）
// =====================================================================

export class TweenValue {
  value: Signal<number>;
  from: number;
  to: number;
  elapsedMs: number;
  durationMs: number;
  curve: number;
  running: boolean;
  driverId: number;
  disposed: boolean;

  constructor(initial: number) {
    this.value = createNumberSignal(initial);
    this.from = initial;
    this.to = initial;
    this.elapsedMs = 0;
    this.durationMs = 0;
    this.curve = EASE_OUT_CUBIC;
    this.running = false;
    this.driverId = 0;
    this.disposed = false;
  }

  jumpTo(target: number): void {
    this.stop();
    this.from = target;
    this.to = target;
    this.elapsedMs = 0;
    this.value.set(target);
  }

  animateTo(target: number, durationMs: number, curve: number): void {
    if (this.disposed) {
      return;
    }
    const cur = this.value.peek();
    if (durationMs <= 0 || absNum(target - cur) < 0.0001) {
      this.jumpTo(target);
      return;
    }
    this.from = cur;
    this.to = target;
    this.elapsedMs = 0;
    this.durationMs = durationMs;
    this.curve = curve;
    this.running = true;

    if (this.driverId === 0) {
      const self = this;
      this.driverId = _animClock.register((dtMs) => self._step(dtMs));
    }
  }

  _step(dtMs: number): boolean {
    if (!this.running || this.disposed) {
      this.driverId = 0;
      return false;
    }
    this.elapsedMs = this.elapsedMs + dtMs;
    const rawT = this.durationMs > 0 ? this.elapsedMs / this.durationMs : 1;
    if (rawT >= 1) {
      this.running = false;
      this.driverId = 0;
      this.value.set(this.to);
      return false;
    }
    const eased = evaluateEasing(this.curve, rawT);
    this.value.set(lerpNumber(this.from, this.to, eased));
    return true;
  }

  isRunning(): boolean {
    return this.running;
  }

  stop(): void {
    this.running = false;
    if (this.driverId > 0) {
      _animClock.unregister(this.driverId);
      this.driverId = 0;
    }
  }

  dispose(): void {
    this.disposed = true;
    this.stop();
  }
}

// =====================================================================
// 6. SpringValue（物理弹簧动画控制器：连续速度、可中途打断重定向）
// =====================================================================

export class SpringValue {
  value: Signal<number>;
  target: number;
  velocity: number;
  config: SpringConfig;
  running: boolean;
  driverId: number;
  disposed: boolean;

  constructor(initial: number, config: SpringConfig) {
    this.value = createNumberSignal(initial);
    this.target = initial;
    this.velocity = 0;
    this.config = config;
    this.running = false;
    this.driverId = 0;
    this.disposed = false;
  }

  jumpTo(next: number): void {
    this.stop();
    this.target = next;
    this.velocity = 0;
    this.value.set(next);
  }

  setVelocity(v: number): void {
    this.velocity = v;
    if (!this.running && !this.disposed) {
      this.running = true;
      const self = this;
      this.driverId = _animClock.register((dtMs) => self._step(dtMs));
    }
  }

  setTarget(nextTarget: number): void {
    if (this.disposed) {
      return;
    }
    this.target = nextTarget;
    const cur = this.value.peek();
    if (absNum(nextTarget - cur) <= this.config.restDelta && absNum(this.velocity) <= this.config.restSpeed) {
      this.jumpTo(nextTarget);
      return;
    }
    this.running = true;
    if (this.driverId === 0) {
      const self = this;
      this.driverId = _animClock.register((dtMs) => self._step(dtMs));
    }
  }

  _step(dtMs: number): boolean {
    if (!this.running || this.disposed) {
      this.driverId = 0;
      return false;
    }
    let pos = this.value.peek();
    let vel = this.velocity;
    const k = this.config.stiffness;
    const c = this.config.damping;
    const m = this.config.mass;
    const target = this.target;

    // 4ms 固定子步长半隐式欧拉积分，保证高刚度弹簧数值绝对稳定
    let remSec = dtMs * 0.001;
    const maxStep = 0.004;
    let steps = 0;
    while (remSec > 0.00001 && steps < 25) {
      const h = remSec > maxStep ? maxStep : remSec;
      const force = -k * (pos - target) - c * vel;
      const acc = force / m;
      vel = vel + acc * h;
      pos = pos + vel * h;
      remSec = remSec - h;
      steps = steps + 1;
    }

    if (absNum(target - pos) <= this.config.restDelta && absNum(vel) <= this.config.restSpeed) {
      this.velocity = 0;
      this.running = false;
      this.driverId = 0;
      this.value.set(target);
      return false;
    }

    this.velocity = vel;
    this.value.set(pos);
    return true;
  }

  isRunning(): boolean {
    return this.running;
  }

  stop(): void {
    this.running = false;
    if (this.driverId > 0) {
      _animClock.unregister(this.driverId);
      this.driverId = 0;
    }
  }

  dispose(): void {
    this.disposed = true;
    this.stop();
  }
}

// =====================================================================
// 7. 声明式响应式动画 Hooks（自动追踪 Signal 变化并随作用域自动释放）
// =====================================================================

export function createAnimatedNumber(
  source: () => number,
  durationMs: number,
  curve: number
): Signal<number> {
  let initialized = false;
  const tween = new TweenValue(0);

  const eff = createEffect(() => {
    const next = source();
    if (!initialized) {
      initialized = true;
      tween.jumpTo(next);
    } else {
      tween.animateTo(next, durationMs, curve);
    }
  });

  onCleanup(() => {
    eff.dispose();
    tween.dispose();
  });

  return tween.value;
}

export function createSpringNumber(
  source: () => number,
  config: SpringConfig
): Signal<number> {
  let initialized = false;
  const spring = new SpringValue(0, config);

  const eff = createEffect(() => {
    const next = source();
    if (!initialized) {
      initialized = true;
      spring.jumpTo(next);
    } else {
      spring.setTarget(next);
    }
  });

  onCleanup(() => {
    eff.dispose();
    spring.dispose();
  });

  return spring.value;
}

class ColorTweenState {
  color: Signal<number>;
  fromColor: number;
  toColor: number;
  progress: TweenValue;
  initialized: boolean;

  constructor() {
    this.color = createNumberSignal(0);
    this.fromColor = 0;
    this.toColor = 0;
    this.progress = new TweenValue(1);
    this.initialized = false;
  }
}

export function createAnimatedColor(
  source: () => number,
  durationMs: number,
  curve: number
): Signal<number> {
  const st = new ColorTweenState();

  const srcEff = createEffect(() => {
    const next = source();
    if (!st.initialized) {
      st.initialized = true;
      st.fromColor = next;
      st.toColor = next;
      st.color.set(next);
      st.progress.jumpTo(1);
      return;
    }
    const cur = st.color.peek();
    if (cur === next) {
      return;
    }
    st.fromColor = cur;
    st.toColor = next;
    st.progress.jumpTo(0);
    st.progress.animateTo(1, durationMs, curve);
  });

  const progEff = createEffect(() => {
    const p = st.progress.value.get();
    st.color.set(lerpColor(st.fromColor, st.toColor, p));
  });

  onCleanup(() => {
    srcEff.dispose();
    progEff.dispose();
    st.progress.dispose();
  });

  return st.color;
}

// =====================================================================
// 8. 持续循环帧时钟 Hook（用于复杂 2D 连续动画与性能压测，暂停/卸载自动注销零空转）
// =====================================================================

class FrameLoopState {
  elapsedSec: Signal<number>;
  speed: number;
  driverId: number;
  disposed: boolean;

  constructor() {
    this.elapsedSec = createNumberSignal(0);
    this.speed = 1;
    this.driverId = 0;
    this.disposed = false;
  }

  start(): void {
    if (this.disposed || this.driverId > 0) {
      return;
    }
    const self = this;
    this.driverId = _animClock.register((dtMs) => {
      if (self.disposed) {
        self.driverId = 0;
        return false;
      }
      const next = self.elapsedSec.peek() + dtMs * 0.001 * self.speed;
      self.elapsedSec.set(next);
      return true;
    });
  }

  stop(): void {
    if (this.driverId > 0) {
      _animClock.unregister(this.driverId);
      this.driverId = 0;
    }
  }

  dispose(): void {
    this.disposed = true;
    this.stop();
  }
}

export function createFrameLoop(
  active: () => boolean,
  speedFn: () => number
): Signal<number> {
  const st = new FrameLoopState();

  const eff = createEffect(() => {
    const sp = speedFn();
    st.speed = sp > 0 ? sp : 0;
    if (active() && st.speed > 0) {
      st.start();
    } else {
      st.stop();
    }
  });

  onCleanup(() => {
    eff.dispose();
    st.dispose();
  });

  return st.elapsedSec;
}
