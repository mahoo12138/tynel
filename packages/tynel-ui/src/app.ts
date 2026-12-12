// 原生窗口运行器（runWindowApp）：连接 @tynel/app + @tynel/gfx + @tynel/ui 响应式组件树（零 any、零 as）
// 支持 macOS 窗口实时拖拽缩放期间的同步响应式重排（无须等松开鼠标才刷新）
import { round } from "@tynel/math";
import { formatNumber } from "@tynel/text";
import { getEnv } from "@tynel/process";
import { sleepMs, monotonicMs } from "@tynel/time";
import { sleep, taskSpawn, taskCancel } from "@tynel/async";
import {
  mutexNew, mutexTryLock, mutexUnlock, mutexDestroy,
  atomicBoolNew, atomicBoolLoad, atomicBoolStore, atomicBoolDestroy
} from "@tynel/sync";
import {
  EVENT_WINDOW_RESIZE, EVENT_WINDOW_CLOSE, EVENT_WINDOW_SCALE_CHANGED,
  EVENT_MOUSE_DOWN, EVENT_MOUSE_UP, EVENT_MOUSE_MOVE, EVENT_SCROLL,
  EVENT_KEY_DOWN, EVENT_KEY_UP, EVENT_TEXT_INPUT,
  EVENT_IME_PREEDIT, EVENT_IME_COMMIT, EVENT_FRAME_TICK, EVENT_APP_QUIT,
  appBackendName, appCreateWindow, appWindowShow, appWindowClose,
  appWindowWidth, appWindowHeight, appWindowScale, appWindowNativeLayer,
  appWindowRequestFrame,
  appPollEventCount, appPollEventKind,
  appPollEventX, appPollEventY, appPollEventDeltaX, appPollEventDeltaY,
  appPollEventWidth, appPollEventHeight, appPollEventScale,
  appPollEventButton, appPollEventKeyCode, appPollEventModifiers,
  appPollEventText, appPollEventPreeditStart, appPollEventPreeditEnd
} from "@tynel/app";
import {
  gfxCreateRenderer, gfxDestroyRenderer, gfxRendererBackend,
  gfxPresentLayer, gfxRenderOffscreen,
  gfxLastDrawCallCount, gfxLastInstanceCount, gfxLastFrameTimeUs
} from "@tynel/gfx";
import type { Signal } from "./signal.ts";
import { createNumberSignal, batch } from "./signal.ts";
import type { UINode } from "./node.ts";
import { computeLayout } from "./layout.ts";
import { SceneEncoder } from "./scene_encoder.ts";
import { paintTree, EventDispatcher } from "./runtime.ts";
import { textInputContextMenuHost, tickCaretBlink } from "./text_input.ts";
import { updateViewportSize } from "./responsive.ts";
import { peekTheme } from "./theme.ts";
import { tickAnimationsNow, hasActiveAnimations } from "./animation.ts";

// =====================================================================
// 响应式帧率与渲染遥测（零 Go/ABI 修改，按 250ms 窗口采样且空闲自动回落 0 FPS）
// =====================================================================

class FrameTelemetryStore {
  fps: Signal<number>;
  frameTimeUs: Signal<number>;
  drawCalls: Signal<number>;
  instances: Signal<number>;
  windowStartMs: number;
  windowFrames: number;
  lastPresentMs: number;

  constructor() {
    this.fps = createNumberSignal(0);
    this.frameTimeUs = createNumberSignal(0);
    this.drawCalls = createNumberSignal(0);
    this.instances = createNumberSignal(0);
    this.windowStartMs = 0;
    this.windowFrames = 0;
    this.lastPresentMs = 0;
  }

  recordFrame(rendererId: number): void {
    const now = monotonicMs();
    if (this.windowStartMs <= 0) {
      this.windowStartMs = now;
    }
    this.windowFrames = this.windowFrames + 1;
    this.lastPresentMs = now;

    const elapsed = now - this.windowStartMs;
    if (elapsed >= 250) {
      const nextFps = round((this.windowFrames * 1000) / elapsed);
      const us = gfxLastFrameTimeUs(rendererId);
      const dc = gfxLastDrawCallCount(rendererId);
      const inst = gfxLastInstanceCount(rendererId);
      batch(() => {
        this.fps.set(nextFps);
        this.frameTimeUs.set(us);
        this.drawCalls.set(dc);
        this.instances.set(inst);
      });
      this.windowStartMs = now;
      this.windowFrames = 0;
    } else if (this.drawCalls.peek() === 0) {
      const us = gfxLastFrameTimeUs(rendererId);
      const dc = gfxLastDrawCallCount(rendererId);
      const inst = gfxLastInstanceCount(rendererId);
      batch(() => {
        this.frameTimeUs.set(us);
        this.drawCalls.set(dc);
        this.instances.set(inst);
      });
    }
  }

  settleIdleIfNeeded(): boolean {
    if (this.fps.peek() === 0 || this.lastPresentMs <= 0) {
      return false;
    }
    const now = monotonicMs();
    if (now - this.lastPresentMs >= 500) {
      this.fps.set(0);
      this.windowFrames = 0;
      this.windowStartMs = now;
      return true;
    }
    return false;
  }
}

const _frameTelemetry = new FrameTelemetryStore();

export function frameFps(): number {
  return _frameTelemetry.fps.get();
}

export function frameTimeUs(): number {
  return _frameTelemetry.frameTimeUs.get();
}

export function frameDrawCalls(): number {
  return _frameTelemetry.drawCalls.get();
}

export function frameInstances(): number {
  return _frameTelemetry.instances.get();
}

export class WindowAppConfig {
  title: string;
  width: number;
  height: number;
  clearColor: number;
  resizable: boolean;

  constructor(
    title: string,
    width: number,
    height: number,
    clearColor: number,
    resizable: boolean
  ) {
    this.title = title;
    this.width = width;
    this.height = height;
    this.clearColor = clearColor;
    this.resizable = resizable;
  }
}

export class WindowFrameStats {
  backend: string;
  renderer: string;
  frames: number;
  drawCalls: number;
  instances: number;
  lastFrameUs: number;

  constructor(
    backend: string,
    renderer: string,
    frames: number,
    drawCalls: number,
    instances: number,
    lastFrameUs: number
  ) {
    this.backend = backend;
    this.renderer = renderer;
    this.frames = frames;
    this.drawCalls = drawCalls;
    this.instances = instances;
    this.lastFrameUs = lastFrameUs;
  }
}

class LiveWindowState {
  width: number;
  height: number;
  scale: number;
  frames: number;

  constructor(w: number, h: number, s: number) {
    this.width = w;
    this.height = h;
    this.scale = s;
    this.frames = 0;
  }
}

function toPhysicalDim(logical: number, scale: number): number {
  const px = round(logical * scale);
  return px > 0 ? px : 1;
}

export function runWindowApp(
  config: WindowAppConfig,
  buildRoot: (windowId: number) => UINode
): WindowFrameStats {
  const backend = appBackendName();
  const winId = appCreateWindow(
    config.title,
    config.width,
    config.height,
    config.resizable,
    true
  );
  appWindowShow(winId);

  const rendererId = gfxCreateRenderer();
  const rendererName = gfxRendererBackend(rendererId);

  let initW = appWindowWidth(winId);
  if (initW <= 0) {
    initW = config.width;
  }
  let initH = appWindowHeight(winId);
  if (initH <= 0) {
    initH = config.height;
  }
  let initScale = appWindowScale(winId);
  if (initScale <= 0) {
    initScale = 1.0;
  }

  const state = new LiveWindowState(initW, initH, initScale);

  // 在构建组件树前同步初始视口尺寸，确保响应式断点首帧即准确
  updateViewportSize(state.width, state.height);

  const root = buildRoot(winId);
  root.appendChild(textInputContextMenuHost().build());
  root.style.width = state.width;
  root.style.height = state.height;
  root.markLayoutDirty();

  const dispatcher = new EventDispatcher(root);
  const encoder = new SceneEncoder(8192);

  const resolveClearColor = (): number => {
    if (root.style.paint.bgColor !== 0) {
      return root.style.paint.bgColor;
    }
    return config.clearColor !== 0 ? config.clearColor : peekTheme().bgCanvas;
  };

  // 首帧布局与绘制
  computeLayout(root, state.width, state.height);
  const firstDL = paintTree(root, encoder, state.scale, resolveClearColor());
  const firstPhysW = toPhysicalDim(state.width, state.scale);
  const firstPhysH = toPhysicalDim(state.height, state.scale);
  const layerPtr = appWindowNativeLayer(winId);

  // 在无头/CI 环境（TYNEL_PLATFORM=fake）下执行单帧离屏验证并干净退出，不阻塞测试
  if (backend === "fake" || layerPtr === 0) {
    gfxRenderOffscreen(rendererId, firstDL, firstPhysW, firstPhysH, state.scale);
    state.frames = 1;
    const stats = new WindowFrameStats(
      backend,
      rendererName,
      state.frames,
      gfxLastDrawCallCount(rendererId),
      gfxLastInstanceCount(rendererId),
      gfxLastFrameTimeUs(rendererId)
    );
    root.dispose();
    gfxDestroyRenderer(rendererId);
    appWindowClose(winId);
    return stats;
  }

  // 原生 macOS 窗口首帧呈递
  gfxPresentLayer(rendererId, layerPtr, firstDL, firstPhysW, firstPhysH, state.scale, false);
  state.frames = 1;
  _frameTelemetry.recordFrame(rendererId);
  // 若首帧即存在活跃动画（如循环动画/弹簧），立即启动 CADisplayLink 硬件 VSync 泵
  if (hasActiveAnimations() || root.layoutDirty || root.paintDirty) {
    appWindowRequestFrame(winId);
  }

  // 实时拖拽缩放协作引擎：
  // macOS AppKit 在拖拽窗口边缘期间会进入同步模态追踪循环，导致 appPollEventCount() 在松手前不返回。
  // 主线程在进入 appPollEventCount() 前释放 uiMutex，后台协程每 4ms 检测窗口尺寸变化，
  // 一旦变化立即在持有 uiMutex 期间执行完整响应式布局与绘制，并通过 syncTransaction=true
  // 唤醒主线程 windowDidResize: 在当前 CATransaction 内同步呈递，实现与原生/Flutter 一致的丝滑实时重排。
  const uiMutex = mutexNew();
  const stopFlag = atomicBoolNew(false);
  mutexTryLock(uiMutex);

  const resizeWorker = taskSpawn<number>(async (_token) => {
    while (!atomicBoolLoad(stopFlag)) {
      await sleep(4);
      if (atomicBoolLoad(stopFlag)) {
        break;
      }
      const nextW = appWindowWidth(winId);
      const nextH = appWindowHeight(winId);
      const nextScale = appWindowScale(winId);
      if (nextW <= 0 || nextH <= 0) {
        continue;
      }
      const effScale = nextScale > 0 ? nextScale : state.scale;
      if (nextW === state.width && nextH === state.height && effScale === state.scale) {
        continue;
      }
      if (!mutexTryLock(uiMutex)) {
        continue;
      }
      if (!atomicBoolLoad(stopFlag)) {
        const latestW = appWindowWidth(winId);
        const latestH = appWindowHeight(winId);
        const latestScale = appWindowScale(winId);
        const finalW = latestW > 0 ? latestW : nextW;
        const finalH = latestH > 0 ? latestH : nextH;
        const finalScale = latestScale > 0 ? latestScale : effScale;
        if (finalW !== state.width || finalH !== state.height || finalScale !== state.scale) {
          state.width = finalW;
          state.height = finalH;
          state.scale = finalScale;
          updateViewportSize(finalW, finalH);
          root.style.width = finalW;
          root.style.height = finalH;
          root.markLayoutDirty();
          computeLayout(root, finalW, finalH);
          const dl = paintTree(root, encoder, finalScale, resolveClearColor());
          const physW = toPhysicalDim(finalW, finalScale);
          const physH = toPhysicalDim(finalH, finalScale);
          gfxPresentLayer(rendererId, layerPtr, dl, physW, physH, finalScale, true);
          state.frames = state.frames + 1;
          _frameTelemetry.recordFrame(rendererId);
        }
      }
      mutexUnlock(uiMutex);
    }
    return 0;
  });

  let running = true;
  let needsRender = false;
  let syncPresent = false;

  const perfTrace = getEnv("TYNEL_PERF_TRACE") === "1";
  let ptWinStart = monotonicMs();
  let ptFrames = 0;
  let ptPollMs = 0;
  let ptLockMs = 0;
  let ptEvMs = 0;
  let ptTickMs = 0;
  let ptLayoutMs = 0;
  let ptLayoutRuns = 0;
  let ptPaintMs = 0;
  let ptTailMs = 0;

  while (running) {
    const t0 = perfTrace ? monotonicMs() : 0;
    // 释放 uiMutex，允许拖拽窗口期间后台实时重排协程接管 UI 树
    mutexUnlock(uiMutex);
    const count = appPollEventCount();
    const t1 = perfTrace ? monotonicMs() : 0;
    // 重新获取 uiMutex，保证主线程与后台协程绝不并发访问 UI 树
    while (!mutexTryLock(uiMutex)) {
      sleepMs(1);
    }
    const t2 = perfTrace ? monotonicMs() : 0;

    for (let i = 0; i < count; i = i + 1) {
      const kind = appPollEventKind(i);
      if (kind === EVENT_WINDOW_CLOSE || kind === EVENT_APP_QUIT) {
        running = false;
      } else if (kind === EVENT_WINDOW_RESIZE) {
        const nextW = appPollEventWidth(i);
        const nextH = appPollEventHeight(i);
        if (nextW > 0 && nextH > 0 && (nextW !== state.width || nextH !== state.height)) {
          state.width = nextW;
          state.height = nextH;
          updateViewportSize(state.width, state.height);
          root.style.width = state.width;
          root.style.height = state.height;
          root.markLayoutDirty();
          needsRender = true;
          syncPresent = true;
        }
      } else if (kind === EVENT_WINDOW_SCALE_CHANGED) {
        const nextScale = appPollEventScale(i);
        if (nextScale > 0 && nextScale !== state.scale) {
          state.scale = nextScale;
          root.markPaintDirty();
          needsRender = true;
          syncPresent = true;
        }
      } else if (kind === EVENT_MOUSE_MOVE) {
        dispatcher.dispatchMouseMove(appPollEventX(i), appPollEventY(i));
        needsRender = true;
      } else if (kind === EVENT_MOUSE_DOWN) {
        dispatcher.dispatchMouseDown(appPollEventX(i), appPollEventY(i), appPollEventButton(i));
        needsRender = true;
      } else if (kind === EVENT_MOUSE_UP) {
        dispatcher.dispatchMouseUp(appPollEventX(i), appPollEventY(i), appPollEventButton(i));
        needsRender = true;
      } else if (kind === EVENT_SCROLL) {
        dispatcher.dispatchScroll(
          appPollEventX(i), appPollEventY(i),
          appPollEventDeltaX(i), appPollEventDeltaY(i)
        );
        needsRender = true;
      } else if (kind === EVENT_KEY_DOWN) {
        dispatcher.dispatchKeyDown(appPollEventKeyCode(i), appPollEventModifiers(i));
        needsRender = true;
      } else if (kind === EVENT_KEY_UP) {
        dispatcher.dispatchKeyUp(appPollEventKeyCode(i), appPollEventModifiers(i));
        needsRender = true;
      } else if (kind === EVENT_TEXT_INPUT) {
        dispatcher.dispatchTextInput(appPollEventText(i));
        needsRender = true;
      } else if (kind === EVENT_IME_PREEDIT) {
        dispatcher.dispatchImePreedit(
          appPollEventText(i),
          appPollEventPreeditStart(i),
          appPollEventPreeditEnd(i)
        );
        needsRender = true;
      } else if (kind === EVENT_IME_COMMIT) {
        dispatcher.dispatchImeCommit(appPollEventText(i));
        needsRender = true;
      } else if (kind === EVENT_FRAME_TICK) {
        needsRender = true;
      }
    }
    const t3 = perfTrace ? monotonicMs() : 0;

    if (tickCaretBlink()) {
      needsRender = true;
    }

    if (tickAnimationsNow()) {
      needsRender = true;
    }
    const t4 = perfTrace ? monotonicMs() : 0;

    if (root.layoutDirty || root.paintDirty) {
      needsRender = true;
    }

    let idleSettled = false;
    if (!needsRender && _frameTelemetry.settleIdleIfNeeded()) {
      needsRender = true;
      idleSettled = true;
    }

    let t5 = t4;
    let t6 = t4;
    let t7 = t4;
    if (running && needsRender) {
      // 仅当布局树真正变脏时才执行 Flexbox 重排，纯绘制动画帧（如 2D Perf Lab / 弹簧）零重排开销
      if (root.layoutDirty) {
        computeLayout(root, state.width, state.height);
        if (perfTrace) {
          ptLayoutRuns = ptLayoutRuns + 1;
        }
      }
      t5 = perfTrace ? monotonicMs() : 0;
      const dl = paintTree(root, encoder, state.scale, resolveClearColor());
      t6 = perfTrace ? monotonicMs() : 0;
      const physW = toPhysicalDim(state.width, state.scale);
      const physH = toPhysicalDim(state.height, state.scale);
      gfxPresentLayer(rendererId, layerPtr, dl, physW, physH, state.scale, syncPresent);
      t7 = perfTrace ? monotonicMs() : 0;
      state.frames = state.frames + 1;
      if (!idleSettled) {
        _frameTelemetry.recordFrame(rendererId);
      }
      needsRender = false;
      syncPresent = false;
    }

    // 只要存在活跃动画或待渲染脏标记，就保持 CADisplayLink VSync 唤醒（60/120Hz）；静止后自动暂停休眠
    if (running && (hasActiveAnimations() || root.layoutDirty || root.paintDirty)) {
      appWindowRequestFrame(winId);
    }

    if (perfTrace) {
      const t8 = monotonicMs();
      ptFrames = ptFrames + 1;
      ptPollMs = ptPollMs + (t1 - t0);
      ptLockMs = ptLockMs + (t2 - t1);
      ptEvMs = ptEvMs + (t3 - t2);
      ptTickMs = ptTickMs + (t4 - t3);
      ptLayoutMs = ptLayoutMs + (t5 - t4);
      ptPaintMs = ptPaintMs + (t6 - t5);
      ptTailMs = ptTailMs + (t8 - t7);
      const el = t8 - ptWinStart;
      if (el >= 1000) {
        const n = ptFrames > 0 ? ptFrames : 1;
        const f2 = (v: number): string => formatNumber(round(v * 100) / 100);
        console.log(
          "[perf:ui] iters=" + formatNumber(ptFrames) +
          " poll=" + f2(ptPollMs / n) + "ms" +
          " lock=" + f2(ptLockMs / n) + "ms" +
          " ev=" + f2(ptEvMs / n) + "ms" +
          " tick=" + f2(ptTickMs / n) + "ms" +
          " layout=" + f2(ptLayoutMs / n) + "ms(" + formatNumber(ptLayoutRuns) + ")" +
          " paint=" + f2(ptPaintMs / n) + "ms" +
          " tail=" + f2(ptTailMs / n) + "ms"
        );
        ptWinStart = t8;
        ptFrames = 0;
        ptPollMs = 0;
        ptLockMs = 0;
        ptEvMs = 0;
        ptTickMs = 0;
        ptLayoutMs = 0;
        ptLayoutRuns = 0;
        ptPaintMs = 0;
        ptTailMs = 0;
      }
    }
  }

  atomicBoolStore(stopFlag, true);
  mutexUnlock(uiMutex);
  taskCancel(resizeWorker, "window closed");
  sleepMs(10);
  mutexDestroy(uiMutex);
  atomicBoolDestroy(stopFlag);

  const finalStats = new WindowFrameStats(
    backend,
    rendererName,
    state.frames,
    gfxLastDrawCallCount(rendererId),
    gfxLastInstanceCount(rendererId),
    gfxLastFrameTimeUs(rendererId)
  );
  root.dispose();
  gfxDestroyRenderer(rendererId);
  appWindowClose(winId);
  return finalStats;
}
