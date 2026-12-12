// Phase 5+ 纯 Tynel 核心桌面组件库（零 any、零 as，全面接入响应式明暗主题与 Signals 细粒度更新）
import { round, ceil } from "@tynel/math";
import { formatNumber, toLowerCase, includes } from "@tynel/text";
import { listNew, listPush, listGet } from "@tynel/collections";
import { fontLayoutText, fontLayoutWidth, fontLayoutDestroy } from "@tynel/font";
import type { Signal } from "./signal.ts";
import { createBoolSignal, createNumberSignal, createStringSignal, onCleanup } from "./signal.ts";
import { ElementBuilder, div, text, rgba, show } from "./builder.ts";
import {
  getTheme,
  BADGE_ACCENT, BADGE_SUCCESS, BADGE_WARNING
} from "./theme.ts";
import {
  EASE_OUT_CUBIC,
  SPRING_SNAPPY, SPRING_SMOOTH,
  TweenValue, SpringValue,
  createAnimatedNumber, createSpringNumber, createAnimatedColor
} from "./animation.ts";
import {
  KEY_RETURN_MAC, KEY_SPACE_MAC, KEY_ESCAPE_MAC,
  KEY_LEFT_MAC, KEY_RIGHT_MAC,
  TextInputController, createTextInputWithController
} from "./text_input.ts";
import { frameFps, frameTimeUs, frameDrawCalls } from "./app.ts";

// =====================================================================
// 1. Button（Primary / Secondary、明暗主题自适应、Hover/Pressed 零重排变色）
// =====================================================================

export function button(
  label: string,
  onClick: () => void,
  primary: boolean,
  tagName: string
): ElementBuilder {
  const hovered = createBoolSignal(false);
  const pressed = createBoolSignal(false);
  const focused = createBoolSignal(false);
  const pressOffset = createSpringNumber(() => (pressed.get() ? 1.5 : 0), SPRING_SNAPPY);

  return div()
    .h(36)
    .px(14)
    .flexRow()
    .itemsCenter()
    .justifyCenter()
    .rounded(8)
    .squircle()
    .border(1, getTheme().controls.btnPrimaryBg)
    .focusable(true)
    .tag(tagName)
    .bindTranslateY(() => pressOffset.get())
    .bindBg(() => {
      const c = getTheme().controls;
      if (primary) {
        if (pressed.get()) {
          return c.btnPrimaryActive;
        }
        if (hovered.get()) {
          return c.btnPrimaryHover;
        }
        return c.btnPrimaryBg;
      }
      if (pressed.get()) {
        return c.btnSecondaryActive;
      }
      if (hovered.get()) {
        return c.btnSecondaryHover;
      }
      return c.btnSecondaryBg;
    })
    .bindBorderColor(() => {
      const c = getTheme().controls;
      if (focused.get()) {
        return c.focusRing;
      }
      return primary ? c.btnPrimaryBg : c.btnSecondaryBorder;
    })
    .onMouseEnter((_ev) => {
      hovered.set(true);
    })
    .onMouseLeave((_ev) => {
      hovered.set(false);
      pressed.set(false);
    })
    .onMouseDown((_ev) => {
      pressed.set(true);
    })
    .onMouseUp((_ev) => {
      pressed.set(false);
    })
    .onFocus((_ev) => {
      focused.set(true);
    })
    .onBlur((_ev) => {
      focused.set(false);
    })
    .onClick((_ev) => {
      onClick();
    })
    .onKeyDown((ev) => {
      if (ev.keyCode === KEY_RETURN_MAC || ev.keyCode === KEY_SPACE_MAC) {
        onClick();
        ev.stopPropagation();
      }
    })
    .child(
      text(label)
        .fontSize(13)
        .bindTextColor(() => {
          const th = getTheme();
          return primary ? th.textOnAccent : th.textPrimary;
        })
    );
}

// =====================================================================
// 2. Checkbox（细粒度选中状态切换 + 明暗主题自适应 + 键盘空格/回车支持）
// =====================================================================

export function checkbox(
  checked: Signal<boolean>,
  label: string,
  tagName: string
): ElementBuilder {
  const toggle = (): void => {
    checked.set(!checked.peek());
  };

  const indicator = div()
    .w(18)
    .h(18)
    .rounded(5)
    .squircle()
    .flexRow()
    .itemsCenter()
    .justifyCenter()
    .border(1, getTheme().borderDefault)
    .bindBg(() => (checked.get() ? getTheme().accent : getTheme().bgInset))
    .bindBorderColor(() => (checked.get() ? getTheme().accent : getTheme().borderStrong))
    .child(
      text("")
        .fontSize(12)
        .bindTextColor(() => getTheme().textOnAccent)
        .bindText(() => (checked.get() ? "✓" : ""))
    );

  return div()
    .flexRow()
    .itemsCenter()
    .gap(8)
    .h(28)
    .focusable(true)
    .tag(tagName)
    .onClick((_ev) => {
      toggle();
    })
    .onKeyDown((ev) => {
      if (ev.keyCode === KEY_SPACE_MAC || ev.keyCode === KEY_RETURN_MAC) {
        toggle();
        ev.stopPropagation();
      }
    })
    .child(indicator)
    .child(text(label).fontSize(14).bindTextColor(() => getTheme().textPrimary));
}

// =====================================================================
// 3. Switch（胶囊轨道 + 滑块指示器 + 明暗主题自适应）
// =====================================================================

export function toggleSwitch(
  checked: Signal<boolean>,
  label: string,
  tagName: string
): ElementBuilder {
  const toggle = (): void => {
    checked.set(!checked.peek());
  };

  const knobSlide = createSpringNumber(() => (checked.get() ? 18 : 0), SPRING_SNAPPY);
  const trackBg = createAnimatedColor(
    () => (checked.get() ? getTheme().success : getTheme().controls.controlTrackOff),
    160,
    EASE_OUT_CUBIC
  );

  const knob = div()
    .absolute()
    .left(3)
    .top(3)
    .w(16)
    .h(16)
    .rounded(8)
    .bindBg(() => getTheme().controls.controlKnob)
    .bindTranslateX(() => knobSlide.get());

  const track = div()
    .w(40)
    .h(22)
    .rounded(11)
    .bindBg(() => trackBg.get())
    .child(knob);

  return div()
    .flexRow()
    .itemsCenter()
    .gap(10)
    .h(28)
    .focusable(true)
    .tag(tagName)
    .onClick((_ev) => {
      toggle();
    })
    .onKeyDown((ev) => {
      if (ev.keyCode === KEY_SPACE_MAC || ev.keyCode === KEY_RETURN_MAC) {
        toggle();
        ev.stopPropagation();
      }
    })
    .child(track)
    .child(text(label).fontSize(14).bindTextColor(() => getTheme().textPrimary));
}

// =====================================================================
// 4. Slider（轨道点击/拖拽定位 + 左右方向键步进 + 明暗主题自适应）
// =====================================================================

function snapSliderValue(raw: number, min: number, max: number, step: number): number {
  let clamped = raw;
  if (clamped < min) {
    clamped = min;
  }
  if (clamped > max) {
    clamped = max;
  }
  if (step > 0) {
    const steps = round((clamped - min) / step);
    clamped = min + steps * step;
    if (clamped < min) {
      clamped = min;
    }
    if (clamped > max) {
      clamped = max;
    }
  }
  return clamped;
}

export function slider(
  value: Signal<number>,
  min: number,
  max: number,
  step: number,
  trackWidth: number,
  tagName: string
): ElementBuilder {
  const safeSpan = max > min ? max - min : 1;
  const safeWidth = trackWidth > 20 ? trackWidth : 120;
  let dragging = false;

  const updateFromLocalX = (localX: number): void => {
    let ratio = localX / safeWidth;
    if (ratio < 0) {
      ratio = 0;
    }
    if (ratio > 1) {
      ratio = 1;
    }
    const next = snapSliderValue(min + ratio * safeSpan, min, max, step);
    value.set(next);
  };

  const fillBar = div()
    .absolute()
    .left(0)
    .top(9)
    .h(6)
    .rounded(3)
    .bindBg(() => getTheme().accent)
    .bindWidth(() => {
      const ratio = (value.get() - min) / safeSpan;
      const clamped = ratio < 0 ? 0 : (ratio > 1 ? 1 : ratio);
      return round(clamped * safeWidth);
    });

  const thumb = div()
    .absolute()
    .top(4)
    .w(16)
    .h(16)
    .rounded(8)
    .bindBg(() => getTheme().controls.controlKnob)
    .border(2, getTheme().accent)
    .bindBorderColor(() => getTheme().accent)
    .bindStyle((s) => {
      const ratio = (value.get() - min) / safeSpan;
      const clamped = ratio < 0 ? 0 : (ratio > 1 ? 1 : ratio);
      s.left = round(clamped * (safeWidth - 16));
    });

  const track = div()
    .absolute()
    .left(0)
    .top(9)
    .w(safeWidth)
    .h(6)
    .rounded(3)
    .bindBg(() => getTheme().controls.controlTrackOff);

  return div()
    .w(safeWidth)
    .h(24)
    .focusable(true)
    .tag(tagName)
    .onMouseDown((ev) => {
      dragging = true;
      updateFromLocalX(ev.localX);
    })
    .onMouseMove((ev) => {
      if (dragging) {
        updateFromLocalX(ev.localX);
      }
    })
    .onMouseUp((_ev) => {
      dragging = false;
    })
    .onKeyDown((ev) => {
      const delta = step > 0 ? step : safeSpan / 10;
      if (ev.keyCode === KEY_LEFT_MAC) {
        value.set(snapSliderValue(value.peek() - delta, min, max, step));
        ev.stopPropagation();
      } else if (ev.keyCode === KEY_RIGHT_MAC) {
        value.set(snapSliderValue(value.peek() + delta, min, max, step));
        ev.stopPropagation();
      }
    })
    .child(track)
    .child(fillBar)
    .child(thumb);
}

// =====================================================================
// 5. ScrollView（裁剪视口 + 滚轮限幅滚动）
// =====================================================================

export function scrollView(
  viewportHeight: number,
  contentHeight: number,
  content: ElementBuilder,
  tagName: string
): ElementBuilder {
  const container = div()
    .h(viewportHeight)
    .overflowHidden()
    .tag(tagName)
    .child(content);

  const node = container.node;
  container.onScroll((ev) => {
    const maxScroll = contentHeight - viewportHeight;
    let nextY = node.scrollY + ev.deltaY;
    if (nextY < 0) {
      nextY = 0;
    }
    if (maxScroll <= 0) {
      nextY = 0;
    } else if (nextY > maxScroll) {
      nextY = maxScroll;
    }
    if (node.scrollY !== nextY) {
      node.scrollY = nextY;
      node.markPaintDirty();
    }
    ev.stopPropagation();
  });

  return container;
}

// =====================================================================
// 6. Modal（居中遮罩弹窗，ESC / 遮罩点击关闭，明暗主题自适应）
// =====================================================================

export function modal(
  open: Signal<boolean>,
  title: string,
  bodyFactory: () => ElementBuilder,
  onClose: () => void,
  tagName: string
): ElementBuilder {
  return show(
    () => open.get(),
    () => {
      const fade = new TweenValue(0.05);
      fade.animateTo(1, 180, EASE_OUT_CUBIC);
      const slideY = new SpringValue(16, SPRING_SMOOTH);
      slideY.setTarget(0);
      onCleanup(() => {
        fade.dispose();
        slideY.dispose();
      });

      const dialogCard = div()
        .w(380)
        .p(20)
        .gap(12)
        .flexCol()
        .rounded(12)
        .squircle()
        .bindBg(() => getTheme().bgCard)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .shadow(getTheme().shadowOverlay, 0, 14, 32, 0)
        .bindShadowColor(() => getTheme().shadowOverlay)
        .bindTranslateY(() => slideY.value.get())
        .tag(tagName + "-card")
        .onClick((ev) => {
          ev.stopPropagation();
        })
        .child(text(title).fontSize(17).bindTextColor(() => getTheme().textPrimary))
        .child(bodyFactory());

      return div()
        .absolute()
        .left(0)
        .top(0)
        .right(0)
        .bottom(0)
        .flexCol()
        .itemsCenter()
        .justifyCenter()
        .bindOpacity(() => fade.value.get())
        .bindBg(() => getTheme().bgOverlayBackdrop)
        .focusable(true)
        .tag(tagName)
        .onClick((_ev) => {
          onClose();
        })
        .onKeyDown((ev) => {
          if (ev.keyCode === KEY_ESCAPE_MAC) {
            onClose();
            ev.stopPropagation();
          }
        })
        .child(dialogCard);
    }
  )
    .absolute()
    .left(0)
    .top(0)
    .right(0)
    .bottom(0)
    .bindVisible(() => open.get());
}

// =====================================================================
// 7. Popover / Flyout（锚点浮层 + 明暗主题自适应）
// =====================================================================

export function popover(
  open: Signal<boolean>,
  anchorX: number,
  anchorY: number,
  width: number,
  contentFactory: () => ElementBuilder,
  onClose: () => void,
  tagName: string
): ElementBuilder {
  return show(
    () => open.get(),
    () => {
      return div()
        .absolute()
        .left(anchorX)
        .top(anchorY)
        .w(width)
        .p(14)
        .rounded(12)
        .squircle()
        .bindBg(() => getTheme().bgCard)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .shadow(getTheme().shadowOverlay, 0, 10, 24, 0)
        .bindShadowColor(() => getTheme().shadowOverlay)
        .focusable(true)
        .tag(tagName)
        .onKeyDown((ev) => {
          if (ev.keyCode === KEY_ESCAPE_MAC) {
            onClose();
            ev.stopPropagation();
          }
        })
        .child(contentFactory());
    }
  )
    .absolute()
    .left(0)
    .top(0)
    .right(0)
    .bottom(0)
    .passthroughContainer()
    .bindVisible(() => open.get());
}

// =====================================================================
// 8. Badge（Tynel 技术风格状态徽章：Neutral / Accent / Success / Warning）
// =====================================================================

export function badge(label: string, tone: number): ElementBuilder {
  return div()
    .px(8)
    .py(3)
    .rounded(6)
    .squircle()
    .border(1, getTheme().borderDefault)
    .flexRow()
    .itemsCenter()
    .justifyCenter()
    .bindBg(() => {
      const th = getTheme();
      if (tone === BADGE_ACCENT) {
        return th.accentSoft;
      }
      if (tone === BADGE_SUCCESS) {
        return th.successSoft;
      }
      if (tone === BADGE_WARNING) {
        return th.warningSoft;
      }
      return th.bgElevated;
    })
    .bindBorderColor(() => {
      const th = getTheme();
      if (tone === BADGE_ACCENT) {
        return th.accentBorder;
      }
      if (tone === BADGE_SUCCESS) {
        return th.success;
      }
      if (tone === BADGE_WARNING) {
        return th.warning;
      }
      return th.borderDefault;
    })
    .child(
      text(label)
        .fontSize(11)
        .bindTextColor(() => {
          const th = getTheme();
          if (tone === BADGE_ACCENT) {
            return th.accentText;
          }
          if (tone === BADGE_SUCCESS) {
            return th.successText;
          }
          if (tone === BADGE_WARNING) {
            return th.warningText;
          }
          return th.textSecondary;
        })
    );
}

// =====================================================================
// 9. AppBar（顶部应用命令栏：品牌标识 + 标题/副标题 + 右侧操作槽）
// =====================================================================

export function appBar(
  title: string,
  subtitle: string,
  width: number,
  actions: ElementBuilder,
  tagName: string
): ElementBuilder {
  const monogram = div()
    .w(28)
    .h(28)
    .rounded(7)
    .squircle()
    .bindGradient(() => getTheme().accent, () => getTheme().accentActive, 0.78)
    .border(1, rgba(147, 197, 253, 95))
    .flexRow()
    .itemsCenter()
    .justifyCenter()
    .child(text("T").fontSize(15).bindTextColor(() => getTheme().textOnAccent));

  const titleCol = div()
    .flexCol()
    .gap(2)
    .child(text(title).fontSize(15).bindTextColor(() => getTheme().textPrimary));
  if (subtitle.length > 0) {
    titleCol.child(text(subtitle).fontSize(11).bindTextColor(() => getTheme().textMuted));
  }

  const bar = div()
    .h(54)
    .px(16)
    .rounded(12)
    .squircle()
    .bindBg(() => getTheme().bgSurface)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .shadow(getTheme().shadowCard, 0, 6, 16, 0)
    .bindShadowColor(() => getTheme().shadowCard)
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .tag(tagName)
    .child(
      div()
        .flexRow()
        .itemsCenter()
        .gap(12)
        .child(monogram)
        .child(titleCol)
    )
    .child(actions);

  if (width > 0) {
    bar.w(width);
  }
  return bar;
}

// =====================================================================
// 10. Card（Tynel 精密卡片容器：Squircle + 1px 细边框 + 标题/徽章头部）
// =====================================================================

export function card(
  title: string,
  subtitle: string,
  badgeText: string,
  badgeTone: number,
  width: number,
  content: ElementBuilder,
  tagName: string
): ElementBuilder {
  const headerRow = div()
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .child(text(title).fontSize(14).bindTextColor(() => getTheme().textPrimary));

  if (width > 0) {
    const innerW = width - 32 > 60 ? width - 32 : 60;
    headerRow.w(innerW);
  }

  if (badgeText.length > 0) {
    headerRow.child(badge(badgeText, badgeTone));
  }

  const root = div()
    .p(16)
    .gap(10)
    .flexCol()
    .rounded(12)
    .squircle()
    .bindBg(() => getTheme().bgCard)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .shadow(getTheme().shadowCard, 0, 8, 20, 0)
    .bindShadowColor(() => getTheme().shadowCard)
    .tag(tagName)
    .child(headerRow);

  if (width > 0) {
    root.w(width);
  }

  if (subtitle.length > 0) {
    root.child(text(subtitle).fontSize(12).bindTextColor(() => getTheme().textSecondary));
  }

  return root.child(content);
}

// =====================================================================
// 11. Tabs（分段式技术选项卡：细粒度高亮 + 明暗主题自适应）
// =====================================================================

function measureTabButtonWidth(label: string): number {
  const handle = fontLayoutText(label, "", 13, 0, 1, false);
  const textW = fontLayoutWidth(handle);
  fontLayoutDestroy(handle);
  const total = ceil(textW) + 28;
  return total > 48 ? total : 48;
}

function clampTabIndex(raw: number, count: number): number {
  if (count <= 0 || raw < 0) {
    return 0;
  }
  return raw >= count ? count - 1 : raw;
}

export function tabs(
  activeIndex: Signal<number>,
  labels: string[],
  tagName: string
): ElementBuilder {
  const n = labels.length;
  const tabWidths = listNew<number>();
  const tabXs = listNew<number>();
  let cursorX = 4;
  for (let i = 0; i < n; i = i + 1) {
    const w = measureTabButtonWidth(labels[i]);
    listPush(tabWidths, w);
    listPush(tabXs, cursorX);
    cursorX = cursorX + w + 4;
  }

  const bar = div()
    .p(4)
    .gap(4)
    .flexRow()
    .itemsCenter()
    .rounded(10)
    .squircle()
    .bindBg(() => getTheme().bgInset)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .tag(tagName);

  // 单个连续左右滑动的选中胶囊 + Cobalt 高亮条（弹簧物理平滑位移动画与宽度自适应）
  const pillX = createSpringNumber(
    () => (n > 0 ? listGet(tabXs, clampTabIndex(activeIndex.get(), n)) : 4),
    SPRING_SNAPPY
  );
  const pillW = createSpringNumber(
    () => (n > 0 ? listGet(tabWidths, clampTabIndex(activeIndex.get(), n)) : 48),
    SPRING_SNAPPY
  );

  if (n > 0) {
    const activePill = div()
      .absolute()
      .left(0)
      .top(4)
      .h(30)
      .rounded(7)
      .squircle()
      .ignorePointer()
      .tag(tagName + "-pill")
      .bindBg(() => getTheme().bgCard)
      .border(1, getTheme().borderDefault)
      .bindBorderColor(() => getTheme().borderDefault)
      .bindTranslateX(() => pillX.get())
      .bindWidth(() => round(pillW.get()));
    bar.child(activePill);
  }

  for (let i = 0; i < n; i = i + 1) {
    const idx = i;
    const label = labels[i];
    const itemW = listGet(tabWidths, i);
    const hovered = createBoolSignal(false);
    const tabHoverBg = createAnimatedColor(
      () => {
        if (activeIndex.get() === idx) {
          return rgba(0, 0, 0, 0);
        }
        if (hovered.get()) {
          return getTheme().bgHoverSubtle;
        }
        return rgba(0, 0, 0, 0);
      },
      160,
      EASE_OUT_CUBIC
    );
    const tabTextCol = createAnimatedColor(
      () => (activeIndex.get() === idx ? getTheme().textPrimary : getTheme().textSecondary),
      160,
      EASE_OUT_CUBIC
    );

    const tabBtn = div()
      .w(itemW)
      .h(30)
      .rounded(7)
      .squircle()
      .flexRow()
      .itemsCenter()
      .justifyCenter()
      .focusable(true)
      .tag(tagName + "-" + formatNumber(idx))
      .bindBg(() => tabHoverBg.get())
      .onMouseEnter((_ev) => {
        hovered.set(true);
      })
      .onMouseLeave((_ev) => {
        hovered.set(false);
      })
      .onClick((_ev) => {
        activeIndex.set(idx);
      })
      .onKeyDown((ev) => {
        if (ev.keyCode === KEY_RETURN_MAC || ev.keyCode === KEY_SPACE_MAC) {
          activeIndex.set(idx);
          ev.stopPropagation();
        }
      })
      .child(
        text(label)
          .fontSize(13)
          .bindTextColor(() => tabTextCol.get())
      );
    bar.child(tabBtn);
  }

  if (n > 0) {
    const activeIndicator = div()
      .absolute()
      .left(0)
      .bottom(5)
      .h(2)
      .rounded(1)
      .ignorePointer()
      .tag(tagName + "-indicator")
      .bindBg(() => getTheme().accent)
      .bindTranslateX(() => pillX.get() + 10)
      .bindWidth(() => {
        const w = round(pillW.get()) - 20;
        return w > 12 ? w : 12;
      });
    bar.child(activeIndicator);
  }

  return bar;
}

// =====================================================================
// 12. NavigationRail（侧边技术导航栏：物理弹簧滑动 Cobalt 指示条 + 平滑配色过渡）
// =====================================================================

export function navigationRail(
  activeIndex: Signal<number>,
  sectionTitle: string,
  labels: string[],
  width: number,
  tagName: string
): ElementBuilder {
  const innerW = width - 20 > 80 ? width - 20 : 80;
  const pillY = createSpringNumber(() => activeIndex.get() * 42 + 9, SPRING_SNAPPY);

  const itemsBox = div()
    .w(innerW)
    .flexCol()
    .gap(6);

  const n = labels.length;
  for (let i = 0; i < n; i = i + 1) {
    const idx = i;
    const label = labels[i];
    const hovered = createBoolSignal(false);
    const itemBg = createAnimatedColor(
      () => {
        const th = getTheme();
        if (activeIndex.get() === idx) {
          return th.accentSoft;
        }
        if (hovered.get()) {
          return th.bgElevated;
        }
        return rgba(0, 0, 0, 0);
      },
      160,
      EASE_OUT_CUBIC
    );
    const itemBorder = createAnimatedColor(
      () => (activeIndex.get() === idx ? getTheme().accentBorder : rgba(0, 0, 0, 0)),
      160,
      EASE_OUT_CUBIC
    );
    const itemTextCol = createAnimatedColor(
      () => (activeIndex.get() === idx ? getTheme().textPrimary : getTheme().textSecondary),
      160,
      EASE_OUT_CUBIC
    );
    const labelNudgeX = createSpringNumber(
      () => (activeIndex.get() === idx || hovered.get() ? 2 : 0),
      SPRING_SNAPPY
    );

    const navItem = div()
      .w(innerW)
      .h(36)
      .pl(20)
      .pr(8)
      .rounded(8)
      .squircle()
      .flexRow()
      .itemsCenter()
      .focusable(true)
      .tag(tagName + "-" + formatNumber(idx))
      .bindBg(() => itemBg.get())
      .border(1, rgba(0, 0, 0, 0))
      .bindBorderColor(() => itemBorder.get())
      .onMouseEnter((_ev) => {
        hovered.set(true);
      })
      .onMouseLeave((_ev) => {
        hovered.set(false);
      })
      .onClick((_ev) => {
        activeIndex.set(idx);
      })
      .onKeyDown((ev) => {
        if (ev.keyCode === KEY_RETURN_MAC || ev.keyCode === KEY_SPACE_MAC) {
          activeIndex.set(idx);
          ev.stopPropagation();
        }
      })
      .child(
        text(label)
          .fontSize(13)
          .bindTextColor(() => itemTextCol.get())
          .bindTranslateX(() => labelNudgeX.get())
      );

    itemsBox.child(navItem);
  }

  // 单个连续物理弹簧滑动指示条（跨项切换时丝滑沿轨道滑行，零重排）
  const slidingPill = div()
    .absolute()
    .left(8)
    .top(0)
    .w(3)
    .h(18)
    .rounded(2)
    .ignorePointer()
    .tag(tagName + "-indicator")
    .bindBg(() => getTheme().accent)
    .bindTranslateY(() => pillY.get());
  itemsBox.child(slidingPill);

  return div()
    .w(width)
    .p(10)
    .gap(6)
    .flexCol()
    .rounded(12)
    .squircle()
    .bindBg(() => getTheme().bgSurface)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .tag(tagName)
    .child(
      div()
        .px(10)
        .py(6)
        .child(text(sectionTitle).fontSize(11).bindTextColor(() => getTheme().textMuted))
    )
    .child(itemsBox);
}

// =====================================================================
// 13. Carousel（轮播展示器：方向感知滑入淡入 + 弹簧胶囊分页指示器）
// =====================================================================

class CarouselMotionState {
  direction: number;
  hasSwitched: boolean;

  constructor() {
    this.direction = 1;
    this.hasSwitched = false;
  }
}

function mountAnimatedSlide(
  motion: CarouselMotionState,
  renderSlide: () => ElementBuilder
): ElementBuilder {
  if (!motion.hasSwitched) {
    return renderSlide();
  }
  const startX = motion.direction >= 0 ? 44 : -44;
  const slideX = new SpringValue(startX, SPRING_SMOOTH);
  slideX.setTarget(0);
  const fade = new TweenValue(0.08);
  fade.animateTo(1, 200, EASE_OUT_CUBIC);
  onCleanup(() => {
    slideX.dispose();
    fade.dispose();
  });
  return renderSlide()
    .bindTranslateX(() => slideX.value.get())
    .bindOpacity(() => fade.value.get());
}

export function carousel(
  activeIndex: Signal<number>,
  slideCount: number,
  width: number,
  slideHeight: number,
  renderSlide: (index: number) => ElementBuilder,
  tagName: string
): ElementBuilder {
  const safeCount = slideCount > 0 ? slideCount : 1;
  const motion = new CarouselMotionState();

  const goPrev = (): void => {
    motion.direction = -1;
    motion.hasSwitched = true;
    const cur = activeIndex.peek();
    activeIndex.set(cur > 0 ? cur - 1 : safeCount - 1);
  };

  const goNext = (): void => {
    motion.direction = 1;
    motion.hasSwitched = true;
    const cur = activeIndex.peek();
    activeIndex.set((cur + 1) % safeCount);
  };

  const viewport = div()
    .w(width)
    .h(slideHeight)
    .rounded(12)
    .squircle()
    .overflowHidden()
    .bindBg(() => getTheme().bgCard)
    .border(1, getTheme().borderDefault)
    .bindBorderColor(() => getTheme().borderDefault)
    .shadow(getTheme().shadowCard, 0, 10, 24, 0)
    .bindShadowColor(() => getTheme().shadowCard)
    .tag(tagName + "-viewport");

  for (let i = 0; i < safeCount; i = i + 1) {
    const idx = i;
    viewport.child(
      show(
        () => activeIndex.get() === idx,
        () => mountAnimatedSlide(motion, () => renderSlide(idx))
      )
        .absolute()
        .left(0)
        .top(0)
        .w(width)
        .h(slideHeight)
        .bindVisible(() => activeIndex.get() === idx)
    );
  }

  const dots = div().flexRow().itemsCenter().gap(6);
  for (let i = 0; i < safeCount; i = i + 1) {
    const idx = i;
    const dotW = createSpringNumber(() => (activeIndex.get() === idx ? 24 : 8), SPRING_SNAPPY);
    const dotBg = createAnimatedColor(
      () => (activeIndex.get() === idx ? getTheme().accent : getTheme().borderStrong),
      180,
      EASE_OUT_CUBIC
    );
    dots.child(
      div()
        .h(8)
        .rounded(4)
        .tag(tagName + "-dot-" + formatNumber(idx))
        .bindWidth(() => round(dotW.get()))
        .bindBg(() => dotBg.get())
        .onClick((_ev) => {
          const cur = activeIndex.peek();
          if (idx !== cur) {
            motion.direction = idx > cur ? 1 : -1;
            motion.hasSwitched = true;
            activeIndex.set(idx);
          }
        })
    );
  }

  const controlsRow = div()
    .w(width)
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .child(
      text("")
        .fontSize(12)
        .bindTextColor(() => getTheme().textMuted)
        .bindText(() => "0" + formatNumber(activeIndex.get() + 1) + " / 0" + formatNumber(safeCount))
    )
    .child(dots)
    .child(
      div()
        .flexRow()
        .gap(8)
        .child(button("< Prev", goPrev, false, tagName + "-prev"))
        .child(button("Next >", goNext, true, tagName + "-next"))
    );

  return div()
    .w(width)
    .flexCol()
    .gap(12)
    .tag(tagName)
    .child(viewport)
    .child(controlsRow);
}

export function carouselResponsive(
  activeIndex: Signal<number>,
  slideCount: number,
  widthFn: () => number,
  slideHeight: number,
  renderSlide: (index: number) => ElementBuilder,
  tagName: string
): ElementBuilder {
  const safeCount = slideCount > 0 ? slideCount : 1;
  const motion = new CarouselMotionState();

  const goPrev = (): void => {
    motion.direction = -1;
    motion.hasSwitched = true;
    const cur = activeIndex.peek();
    activeIndex.set(cur > 0 ? cur - 1 : safeCount - 1);
  };

  const goNext = (): void => {
    motion.direction = 1;
    motion.hasSwitched = true;
    const cur = activeIndex.peek();
    activeIndex.set((cur + 1) % safeCount);
  };

  const viewport = div()
    .bindWidth(widthFn)
    .h(slideHeight)
    .rounded(12)
    .squircle()
    .overflowHidden()
    .bindBg(() => getTheme().bgCard)
    .border(1, getTheme().borderDefault)
    .bindBorderColor(() => getTheme().borderDefault)
    .shadow(getTheme().shadowCard, 0, 10, 24, 0)
    .bindShadowColor(() => getTheme().shadowCard)
    .tag(tagName + "-viewport");

  for (let i = 0; i < safeCount; i = i + 1) {
    const idx = i;
    viewport.child(
      show(
        () => activeIndex.get() === idx,
        () => mountAnimatedSlide(motion, () => renderSlide(idx))
      )
        .absolute()
        .left(0)
        .top(0)
        .bindWidth(widthFn)
        .h(slideHeight)
        .bindVisible(() => activeIndex.get() === idx)
    );
  }

  const dots = div().flexRow().itemsCenter().gap(6);
  for (let i = 0; i < safeCount; i = i + 1) {
    const idx = i;
    const dotW = createSpringNumber(() => (activeIndex.get() === idx ? 24 : 8), SPRING_SNAPPY);
    const dotBg = createAnimatedColor(
      () => (activeIndex.get() === idx ? getTheme().accent : getTheme().borderStrong),
      180,
      EASE_OUT_CUBIC
    );
    dots.child(
      div()
        .h(8)
        .rounded(4)
        .tag(tagName + "-dot-" + formatNumber(idx))
        .bindWidth(() => round(dotW.get()))
        .bindBg(() => dotBg.get())
        .onClick((_ev) => {
          const cur = activeIndex.peek();
          if (idx !== cur) {
            motion.direction = idx > cur ? 1 : -1;
            motion.hasSwitched = true;
            activeIndex.set(idx);
          }
        })
    );
  }

  const controlsRow = div()
    .bindWidth(widthFn)
    .flexRow()
    .itemsCenter()
    .justifyBetween()
    .child(
      text("")
        .fontSize(12)
        .bindTextColor(() => getTheme().textMuted)
        .bindText(() => "0" + formatNumber(activeIndex.get() + 1) + " / 0" + formatNumber(safeCount))
    )
    .child(dots)
    .child(
      div()
        .flexRow()
        .gap(8)
        .child(button("< Prev", goPrev, false, tagName + "-prev"))
        .child(button("Next >", goNext, true, tagName + "-next"))
    );

  return div()
    .bindWidth(widthFn)
    .flexCol()
    .gap(12)
    .tag(tagName)
    .child(viewport)
    .child(controlsRow);
}

// =====================================================================
// 14. DataTable（高密度精密数据表：表头、行高亮、点击选中、明暗主题自适应）
// =====================================================================

export class TableColumn {
  title: string;
  width: number;

  constructor(title: string, width: number) {
    this.title = title;
    this.width = width;
  }
}

export class TableRow {
  cells: string[];
  tone: number;

  constructor(cells: string[], tone: number) {
    this.cells = cells;
    this.tone = tone;
  }
}

export function dataTable(
  columns: TableColumn[],
  rows: TableRow[],
  selectedIndex: Signal<number>,
  width: number,
  tagName: string
): ElementBuilder {
  const table = div()
    .flexCol()
    .rounded(10)
    .squircle()
    .overflowHidden()
    .bindBg(() => getTheme().bgCard)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .tag(tagName);
  if (width > 0) {
    table.w(width);
  }

  // 表头
  const header = div()
    .h(34)
    .px(12)
    .flexRow()
    .itemsCenter()
    .bindBg(() => getTheme().bgSurface);
  if (width > 0) {
    header.w(width);
  }

  const colCount = columns.length;
  for (let c = 0; c < colCount; c = c + 1) {
    const col = columns[c];
    header.child(
      div()
        .w(col.width)
        .child(
          text(col.title)
            .fontSize(11)
            .bindTextColor(() => getTheme().textMuted)
        )
    );
  }
  table.child(header);
  const headerSep = div().h(1).bindBg(() => getTheme().borderSubtle);
  if (width > 0) {
    headerSep.w(width);
  }
  table.child(headerSep);

  // 数据行
  const rowCount = rows.length;
  for (let r = 0; r < rowCount; r = r + 1) {
    const rowIdx = r;
    const rowData = rows[r];
    const hovered = createBoolSignal(false);

    const rowEl = div()
      .h(36)
      .px(12)
      .flexRow()
      .itemsCenter();
    if (width > 0) {
      rowEl.w(width);
    }
    rowEl
      .focusable(true)
      .tag(tagName + "-row-" + formatNumber(rowIdx))
      .bindBg(() => {
        const th = getTheme();
        if (selectedIndex.get() === rowIdx) {
          return th.accentSoft;
        }
        if (hovered.get()) {
          return th.bgHoverSubtle;
        }
        return rowIdx % 2 === 1 ? th.bgSurface : th.bgCard;
      })
      .onMouseEnter((_ev) => {
        hovered.set(true);
      })
      .onMouseLeave((_ev) => {
        hovered.set(false);
      })
      .onClick((_ev) => {
        selectedIndex.set(rowIdx);
      });

    for (let c = 0; c < colCount; c = c + 1) {
      const col = columns[c];
      const cellVal = c < rowData.cells.length ? rowData.cells[c] : "";
      const isLast = c === colCount - 1;
      if (isLast && rowData.tone > 0) {
        rowEl.child(
          div()
            .w(col.width)
            .flexRow()
            .itemsCenter()
            .child(badge(cellVal, rowData.tone))
        );
      } else {
        rowEl.child(
          div()
            .w(col.width)
            .child(
              text(cellVal)
                .fontSize(12)
                .maxLines(1)
                .ellipsis(true)
                .bindTextColor(() => (c === 0 ? getTheme().textPrimary : getTheme().textSecondary))
            )
        );
      }
    }

    table.child(rowEl);
    if (r + 1 < rowCount) {
      const rowSep = div().h(1).bindBg(() => getTheme().borderSubtle);
      if (width > 0) {
        rowSep.w(width);
      }
      table.child(rowSep);
    }
  }

  return table;
}

// =====================================================================
// 15. Toast / Notification（右下角非阻塞浮动通知）
// =====================================================================

export class ToastController {
  visible: Signal<boolean>;
  title: Signal<string>;
  message: Signal<string>;
  tone: Signal<number>;

  constructor() {
    this.visible = createBoolSignal(false);
    this.title = createStringSignal("");
    this.message = createStringSignal("");
    this.tone = createNumberSignal(BADGE_ACCENT);
  }

  show(titleText: string, messageText: string, toneVal: number): void {
    this.title.set(titleText);
    this.message.set(messageText);
    this.tone.set(toneVal);
    this.visible.set(true);
  }

  dismiss(): void {
    this.visible.set(false);
  }
}

export function toastHost(ctrl: ToastController, tagName: string): ElementBuilder {
  return show(
    () => ctrl.visible.get(),
    () => {
      const fade = new TweenValue(0.05);
      fade.animateTo(1, 180, EASE_OUT_CUBIC);
      const slideY = new SpringValue(22, SPRING_SMOOTH);
      slideY.setTarget(0);
      onCleanup(() => {
        fade.dispose();
        slideY.dispose();
      });

      const accentStrip = div()
        .w(4)
        .h(44)
        .rounded(2)
        .bindBg(() => {
          const th = getTheme();
          const t = ctrl.tone.get();
          if (t === BADGE_SUCCESS) {
            return th.success;
          }
          if (t === BADGE_WARNING) {
            return th.warning;
          }
          if (t === BADGE_ACCENT) {
            return th.accent;
          }
          return th.borderStrong;
        });

      return div()
        .absolute()
        .right(20)
        .bottom(20)
        .w(320)
        .bindOpacity(() => fade.value.get())
        .bindTranslateY(() => slideY.value.get())
        .p(12)
        .gap(12)
        .flexRow()
        .itemsCenter()
        .justifyBetween()
        .rounded(12)
        .squircle()
        .bindBg(() => getTheme().bgCard)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .shadow(getTheme().shadowOverlay, 0, 10, 26, 0)
        .bindShadowColor(() => getTheme().shadowOverlay)
        .tag(tagName)
        .child(
          div()
            .flexRow()
            .itemsCenter()
            .gap(10)
            .child(accentStrip)
            .child(
              div()
                .w(218)
                .flexCol()
                .gap(3)
                .child(
                  text("")
                    .fontSize(13)
                    .bindTextColor(() => getTheme().textPrimary)
                    .bindText(() => ctrl.title.get())
                )
                .child(
                  text("")
                    .w(218)
                    .fontSize(11)
                    .maxLines(1)
                    .ellipsis(true)
                    .bindTextColor(() => getTheme().textSecondary)
                    .bindText(() => ctrl.message.get())
                )
            )
        )
        .child(
          div()
            .w(26)
            .h(26)
            .rounded(6)
            .flexRow()
            .itemsCenter()
            .justifyCenter()
            .bindBg(() => getTheme().bgElevated)
            .tag(tagName + "-close")
            .onClick((ev) => {
              ctrl.dismiss();
              ev.stopPropagation();
            })
            .child(text("×").fontSize(14).bindTextColor(() => getTheme().textSecondary))
        );
    }
  )
    .absolute()
    .left(0)
    .top(0)
    .right(0)
    .bottom(0)
    .passthroughContainer()
    .bindVisible(() => ctrl.visible.get());
}

// =====================================================================
// 16. CommandPalette（Cmd+K 命令面板：搜索过滤 + 快捷键提示 + 回车/点击执行）
// =====================================================================

export class CommandItem {
  id: string;
  label: string;
  category: string;
  shortcut: string;
  action: () => void;

  constructor(
    id: string,
    label: string,
    category: string,
    shortcut: string,
    action: () => void
  ) {
    this.id = id;
    this.label = label;
    this.category = category;
    this.shortcut = shortcut;
    this.action = action;
  }
}

function matchesCommandQuery(item: CommandItem, rawQuery: string): boolean {
  if (rawQuery.length === 0) {
    return true;
  }
  const q = toLowerCase(rawQuery);
  return includes(toLowerCase(item.label), q) || includes(toLowerCase(item.category), q);
}

export function commandPalette(
  open: Signal<boolean>,
  items: CommandItem[],
  onClose: () => void,
  tagName: string
): ElementBuilder {
  return show(
    () => open.get(),
    () => {
      const query = createStringSignal("");
      const inputCtrl = new TextInputController(query, false);

      const listContainer = div().w(448).flexCol().gap(4);
      const n = items.length;
      for (let i = 0; i < n; i = i + 1) {
        const item = items[i];
        const hovered = createBoolSignal(false);

        const row = div()
          .w(448)
          .h(38)
          .px(12)
          .rounded(8)
          .squircle()
          .flexRow()
          .itemsCenter()
          .justifyBetween()
          .focusable(true)
          .tag(tagName + "-item-" + item.id)
          .bindVisible(() => matchesCommandQuery(item, query.get()))
          .bindBg(() => (hovered.get() ? getTheme().accentSoft : rgba(0, 0, 0, 0)))
          .onMouseEnter((_ev) => {
            hovered.set(true);
          })
          .onMouseLeave((_ev) => {
            hovered.set(false);
          })
          .onClick((ev) => {
            ev.stopPropagation();
            onClose();
            item.action();
          })
          .child(
            div()
              .flexRow()
              .itemsCenter()
              .gap(8)
              .child(text(item.label).fontSize(13).bindTextColor(() => getTheme().textPrimary))
              .child(text(item.category).fontSize(11).bindTextColor(() => getTheme().textMuted))
          )
          .child(badge(item.shortcut, 0));

        listContainer.child(row);
      }

      const fade = new TweenValue(0.05);
      fade.animateTo(1, 150, EASE_OUT_CUBIC);
      const dropY = new SpringValue(-14, SPRING_SNAPPY);
      dropY.setTarget(0);
      onCleanup(() => {
        fade.dispose();
        dropY.dispose();
      });

      const panel = div()
        .w(480)
        .p(16)
        .gap(12)
        .flexCol()
        .rounded(14)
        .squircle()
        .bindBg(() => getTheme().bgCard)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .shadow(getTheme().shadowOverlay, 0, 18, 40, 0)
        .bindShadowColor(() => getTheme().shadowOverlay)
        .bindTranslateY(() => dropY.value.get())
        .tag(tagName + "-panel")
        .onClick((ev) => {
          ev.stopPropagation();
        })
        .onKeyDown((ev) => {
          if (ev.keyCode === KEY_ESCAPE_MAC) {
            onClose();
            ev.stopPropagation();
          }
        })
        .child(
          div()
            .w(448)
            .flexRow()
            .itemsCenter()
            .justifyBetween()
            .child(text("Command Palette").fontSize(14).bindTextColor(() => getTheme().textPrimary))
            .child(badge("ESC", 0))
        )
        .child(createTextInputWithController(inputCtrl, "Type a command to filter...", 448, 36, tagName + "-search"))
        .child(listContainer);

      return div()
        .absolute()
        .left(0)
        .top(0)
        .right(0)
        .bottom(0)
        .pt(76)
        .flexCol()
        .itemsCenter()
        .bindOpacity(() => fade.value.get())
        .bindBg(() => getTheme().bgOverlayBackdrop)
        .focusable(true)
        .tag(tagName)
        .onClick((_ev) => {
          onClose();
        })
        .onKeyDown((ev) => {
          if (ev.keyCode === KEY_ESCAPE_MAC) {
            onClose();
            ev.stopPropagation();
          }
        })
        .child(panel);
    }
  )
    .absolute()
    .left(0)
    .top(0)
    .right(0)
    .bottom(0)
    .bindVisible(() => open.get());
}

// =====================================================================
// 17. FpsOverlay（左下角非阻塞实时帧率 / 渲染耗时 / DrawCall 浮窗 HUD）
// =====================================================================

export function fpsOverlay(tagName: string): ElementBuilder {
  const dot = div()
    .w(7)
    .h(7)
    .rounded(4)
    .bindBg(() => {
      const fps = frameFps();
      const th = getTheme();
      if (fps >= 45) {
        return th.success;
      }
      if (fps > 0) {
        return th.warning;
      }
      return th.textMuted;
    });

  const label = text("")
    .fontSize(11)
    .bindTextColor(() => getTheme().textSecondary)
    .bindText(() => {
      const fps = frameFps();
      const us = frameTimeUs();
      const dc = frameDrawCalls();
      const msTenths = round(us / 100);
      const msWhole = (msTenths - (msTenths % 10)) / 10;
      const msFrac = msTenths % 10;
      const fpsPart = fps > 0 ? (formatNumber(fps) + " FPS") : "Idle";
      return fpsPart + "  •  " + formatNumber(msWhole) + "." + formatNumber(msFrac) + "ms  •  " + formatNumber(dc) + " DC";
    });

  return div()
    .absolute()
    .left(14)
    .bottom(14)
    .px(10)
    .py(6)
    .gap(7)
    .rounded(8)
    .squircle()
    .flexRow()
    .itemsCenter()
    .ignorePointer()
    .bindBg(() => getTheme().bgSurface)
    .border(1, getTheme().borderDefault)
    .bindBorderColor(() => getTheme().borderDefault)
    .shadow(getTheme().shadowCard, 0, 4, 12, 0)
    .bindShadowColor(() => getTheme().shadowCard)
    .tag(tagName)
    .child(dot)
    .child(label);
}
