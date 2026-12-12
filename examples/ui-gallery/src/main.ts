// examples/ui-gallery — Tynel UI Studio v2（实时逐像素响应式布局 + 明暗双主题 + 完整原生组件库，零 any、零 as）
import { sin, cos, sqrt, floor, round, PI } from "@tynel/math";
import { formatNumber } from "@tynel/text";
import { arrayRange } from "@tynel/collections";
import {
  createBoolSignal, createNumberSignal, createStringSignal, createStringMemo,
  ElementBuilder, div, text, rgba, show,
  DIR_ROW, DIR_COL,
  button, checkbox, toggleSwitch, slider, scrollView, modal, popover,
  badge, appBar, card, tabs, navigationRail, carouselResponsive,
  TableColumn, TableRow, dataTable,
  ToastController, toastHost,
  CommandItem, commandPalette, fpsOverlay,
  TextInputController, createTextInputWithController,
  KEY_K_MAC, MOD_CMD, MOD_CTRL,
  createVirtualList,
  WindowAppConfig, runWindowApp,
  frameFps, frameTimeUs, frameDrawCalls, frameInstances,
  getTheme, isDarkTheme, toggleThemeMode, setThemeMode, THEME_DARK, THEME_LIGHT,
  BADGE_NEUTRAL, BADGE_ACCENT, BADGE_SUCCESS, BADGE_WARNING,
  viewportWidth, viewportHeight, viewportBreakpointName,
  isCompact, isExpanded, responsiveNumber, responsiveGridItemWidth,
  EASE_OUT_CUBIC, EASE_IN_OUT_CUBIC, EASE_OUT_BACK,
  SPRING_SNAPPY, SPRING_SMOOTH, SPRING_BOUNCY,
  clamp01, lerpColor,
  createAnimatedNumber, createSpringNumber, createAnimatedColor, createFrameLoop
} from "../../../packages/tynel-ui/src/index.ts";

// 4 段技术光谱常量（预打包，避免每粒子每帧重复调用 rgba()）
const PERF_DARK_C0 = rgba(59, 130, 246, 255);
const PERF_DARK_C1 = rgba(6, 182, 212, 255);
const PERF_DARK_C2 = rgba(16, 185, 129, 255);
const PERF_DARK_C3 = rgba(139, 92, 246, 255);
const PERF_LIGHT_C0 = rgba(37, 99, 235, 255);
const PERF_LIGHT_C1 = rgba(8, 145, 178, 255);
const PERF_LIGHT_C2 = rgba(5, 150, 105, 255);
const PERF_LIGHT_C3 = rgba(124, 58, 237, 255);

// 4 段技术光谱插值（适配 Graphite Obsidian 暗色与 Alabaster Porcelain 亮色高对比度）
function samplePerfPalette(norm: number, dark: boolean): number {
  const t = clamp01(norm);
  if (t < 0.333) {
    return lerpColor(dark ? PERF_DARK_C0 : PERF_LIGHT_C0, dark ? PERF_DARK_C1 : PERF_LIGHT_C1, t * 3.0);
  }
  if (t < 0.666) {
    return lerpColor(dark ? PERF_DARK_C1 : PERF_LIGHT_C1, dark ? PERF_DARK_C2 : PERF_LIGHT_C2, (t - 0.333) * 3.0);
  }
  return lerpColor(dark ? PERF_DARK_C2 : PERF_LIGHT_C2, dark ? PERF_DARK_C3 : PERF_LIGHT_C3, (t - 0.666) * 3.0);
}

function heroSlide(
  kicker: string,
  badgeText: string,
  badgeTone: number,
  headline: string,
  description: string,
  metricLabel: string,
  metricValue: string,
  darkStart: number,
  darkEnd: number,
  lightStart: number,
  lightEnd: number,
  widthFn: () => number
): ElementBuilder {
  const innerWFn = (): number => {
    const w = widthFn() - 48;
    return w > 180 ? w : 180;
  };
  return div()
    .bindWidth(widthFn)
    .h(222)
    .p(24)
    .flexCol()
    .justifyBetween()
    .bindGradient(
      () => (isDarkTheme() ? darkStart : lightStart),
      () => (isDarkTheme() ? darkEnd : lightEnd),
      0.55
    )
    .child(
      div()
        .bindWidth(innerWFn)
        .flexRow()
        .itemsCenter()
        .justifyBetween()
        .child(text(kicker).fontSize(11).bindTextColor(() => getTheme().accentText))
        .child(badge(badgeText, badgeTone))
    )
    .child(
      div()
        .flexCol()
        .gap(8)
        .child(text(headline).fontSize(22).bindTextColor(() => getTheme().textPrimary))
        .child(text(description).bindWidth(innerWFn).fontSize(13).bindTextColor(() => getTheme().textSecondary))
    )
    .child(
      div()
        .bindWidth(innerWFn)
        .rounded(8)
        .px(14)
        .py(10)
        .border(1, getTheme().borderSubtle)
        .bindBorderColor(() => getTheme().borderSubtle)
        .bindBg(() => (isDarkTheme() ? rgba(10, 12, 16, 135) : rgba(255, 255, 255, 195)))
        .flexRow()
        .itemsCenter()
        .justifyBetween()
        .child(text(metricLabel).fontSize(12).bindTextColor(() => getTheme().textSecondary))
        .child(text(metricValue).fontSize(13).bindTextColor(() => getTheme().textPrimary))
    );
}

function dynamicSwatch(
  name: string,
  darkHex: string,
  lightHex: string,
  colorFn: () => number,
  widthFn: () => number
): ElementBuilder {
  const chipWFn = (): number => {
    const w = widthFn() - 20;
    return w > 32 ? w : 32;
  };
  return div()
    .bindWidth(widthFn)
    .p(10)
    .gap(6)
    .flexCol()
    .rounded(10)
    .squircle()
    .bindBg(() => getTheme().bgInset)
    .border(1, getTheme().borderSubtle)
    .bindBorderColor(() => getTheme().borderSubtle)
    .child(
      div()
        .bindWidth(chipWFn)
        .h(38)
        .rounded(7)
        .squircle()
        .bindBg(colorFn)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
    )
    .child(text(name).fontSize(12).bindTextColor(() => getTheme().textPrimary))
    .child(
      text("")
        .fontSize(11)
        .bindTextColor(() => getTheme().textMuted)
        .bindText(() => (isDarkTheme() ? darkHex : lightHex))
    );
}

function runGalleryDemo(): void {
  const navIndex = createNumberSignal(0);
  const slideIndex = createNumberSignal(0);
  const tabIndex = createNumberSignal(0);
  const selectedRow = createNumberSignal(0);

  const clicks = createNumberSignal(0);
  const autoSave = createBoolSignal(true);
  const notifications = createBoolSignal(true);
  const volume = createNumberSignal(65);
  const modalOpen = createBoolSignal(false);
  const popoverOpen = createBoolSignal(false);
  const paletteOpen = createBoolSignal(false);
  const inputText = createStringSignal("Hello Tynel UI 你好");
  const vlistStatus = createStringSignal("Rows 0 .. 10 / 100,000");

  const toast = new ToastController();

  const clickSummary = createStringMemo(() => "Action triggers: " + formatNumber(clicks.get()));
  const controlSummary = createStringMemo(() => {
    const s = autoSave.get() ? "ON" : "OFF";
    const n = notifications.get() ? "ON" : "OFF";
    return "Auto-save: " + s + "  |  Alerts: " + n + "  |  Gain: " + formatNumber(volume.get()) + "%";
  });
  const inputSummary = createStringMemo(() => {
    const val = inputText.get();
    return "Length: " + formatNumber(val.length) + "  |  Value: " + val;
  });
  const bpStatusText = createStringMemo(() => {
    return viewportBreakpointName() + " • " + formatNumber(viewportWidth()) + "×" + formatNumber(viewportHeight());
  });
  const themeBtnLabel = createStringMemo(() => (isDarkTheme() ? "Light" : "Dark"));

  const cfg = new WindowAppConfig(
    "Tynel UI Studio — Responsive & Dual-Theme",
    1080,
    720,
    0,
    true
  );

  const stats = runWindowApp(cfg, (winId) => {
    const inputCtrl = new TextInputController(inputText, false);
    inputCtrl.attachWindow(winId);

    // 响应式尺寸辅助计算（随窗口拖动每一像素实时重算）
    const outerPad = (): number => responsiveNumber(12, 16, 20);
    const barWidth = (): number => {
      const w = viewportWidth() - outerPad() * 2;
      return w > 320 ? w : 320;
    };
    const sidebarWidth = (): number => (isCompact() ? 0 : 200);
    const stageWidth = (): number => {
      const gap = isCompact() ? 0 : 16;
      const w = barWidth() - sidebarWidth() - gap;
      return w > 300 ? w : 300;
    };

    const handleToggleTheme = (): void => {
      toggleThemeMode();
      const th = getTheme();
      toast.show(
        "Theme Switched",
        "Active palette: " + th.name + " (zero relayout)",
        BADGE_ACCENT
      );
    };

    // DataTable 数据源
    const tableCols: TableColumn[] = [
      new TableColumn("COMPONENT", 170),
      new TableColumn("ENGINE", 170),
      new TableColumn("LATENCY", 110),
      new TableColumn("STATUS", 110)
    ];
    const tableRows: TableRow[] = [
      new TableRow(["Metal Batcher", "Instanced SDF", "1 DrawCall", "Ready"], BADGE_SUCCESS),
      new TableRow(["Signal Graph", "Fine-Grained", "0.23 us", "Active"], BADGE_ACCENT),
      new TableRow(["CoreText + IME", "NSTextInput", "530ms Blink", "Verified"], BADGE_SUCCESS),
      new TableRow(["VirtualList", "O(visible) Pool", "0.022 ms", "100k Rows"], BADGE_WARNING)
    ];

    // CommandPalette 命令注册表
    const commands: CommandItem[] = [
      new CommandItem("theme", "Toggle Light / Dark Theme", "Appearance", "T", () => {
        handleToggleTheme();
      }),
      new CommandItem("overview", "Go to Overview & Carousel", "Navigation", "1", () => {
        navIndex.set(0);
      }),
      new CommandItem("controls", "Go to Tabs & Controls", "Navigation", "2", () => {
        navIndex.set(1);
      }),
      new CommandItem("data", "Go to DataTable & Lists", "Navigation", "3", () => {
        navIndex.set(2);
      }),
      new CommandItem("tokens", "Go to Theme & Responsive", "Navigation", "4", () => {
        navIndex.set(3);
      }),
      new CommandItem("motion", "Go to Motion & Springs", "Navigation", "5", () => {
        navIndex.set(4);
      }),
      new CommandItem("perflab", "Go to 2D Perf Lab", "Navigation", "6", () => {
        navIndex.set(5);
      }),
      new CommandItem("toast", "Show Toast Notification", "Action", "N", () => {
        toast.show("Command Executed", "Triggered from Cmd+K CommandPalette", BADGE_SUCCESS);
      }),
      new CommandItem("modal", "Open Native Modal", "Action", "M", () => {
        modalOpen.set(true);
      })
    ];

    // ScrollView 列表构建（响应式宽度）
    const buildScrollItems = (itemWFn: () => number): ElementBuilder => {
      const list = div().flexCol().gap(6).bindWidth(itemWFn);
      for (let i = 1; i <= 14; i = i + 1) {
        const idx = i;
        list.child(
          div()
            .bindWidth(itemWFn)
            .h(30)
            .px(10)
            .rounded(7)
            .squircle()
            .flexRow()
            .itemsCenter()
            .justifyBetween()
            .bindBg(() => (idx % 2 === 0 ? getTheme().bgElevated : getTheme().bgSurface))
            .border(1, getTheme().borderSubtle)
            .bindBorderColor(() => getTheme().borderSubtle)
            .child(text("Viewport Row #" + formatNumber(idx)).fontSize(12).bindTextColor(() => getTheme().textPrimary))
            .child(text("Metal Scissor").fontSize(11).bindTextColor(() => getTheme().textMuted))
        );
      }
      return list;
    };

    // 100,000 行虚拟列表构建（响应式宽度）
    const rowItems = arrayRange(0, 100000);
    const buildVirtualListSection = (listWFn: () => number): ElementBuilder => {
      const vlist = createVirtualList<number>(
        rowItems,
        28,
        196,
        2,
        (item, idx) => {
          return div()
            .flexRow()
            .itemsCenter()
            .justifyBetween()
            .px(10)
            .bindBg(() => (idx % 2 === 0 ? getTheme().bgElevated : getTheme().bgSurface))
            .child(
              text("Virtual Row #" + formatNumber(item))
                .fontSize(12)
                .bindTextColor(() => getTheme().textPrimary)
            )
            .child(
              text("O(visible)")
                .fontSize(11)
                .bindTextColor(() => getTheme().accentText)
            );
        }
      );

      const syncVListStatus = (): void => {
        vlistStatus.set(
          "Rows " + formatNumber(vlist.getVisibleRangeStart()) +
          " .. " + formatNumber(vlist.getVisibleRangeEnd()) +
          "  (" + formatNumber(vlist.getMaterializedCount()) + " nodes / 100,000)"
        );
      };
      syncVListStatus();
      vlist.builder
        .bindWidth(listWFn)
        .rounded(8)
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .onScroll((ev) => {
          vlist.scrollBy(ev.deltaY);
          syncVListStatus();
          ev.stopPropagation();
        });

      return div()
        .flexCol()
        .gap(8)
        .child(
          div()
            .flexRow()
            .gap(8)
            .child(button("Top", () => { vlist.scrollTo(0); syncVListStatus(); }, false, "btn-vl-top"))
            .child(button("Row 50,000", () => { vlist.scrollTo(50000 * 28); syncVListStatus(); }, true, "btn-vl-mid"))
            .child(button("Bottom", () => { vlist.scrollTo(100000 * 28); syncVListStatus(); }, false, "btn-vl-end"))
        )
        .child(vlist.builder)
        .child(
          text("")
            .fontSize(12)
            .bindTextColor(() => getTheme().accentText)
            .bindText(() => vlistStatus.get())
        );
    };

    // Page 0: Overview & Carousel（逐像素响应式 3 列 / 单列自适应）
    const buildOverviewPage = (): ElementBuilder => {
      const cardWFn = (): number => responsiveGridItemWidth(stageWidth(), isExpanded() ? 3 : 1, 14);

      const hero = carouselResponsive(
        slideIndex,
        4,
        stageWidth,
        222,
        (idx) => {
          if (idx === 0) {
            return heroSlide(
              "GRAPHICS PIPELINE",
              "1 DrawCall",
              BADGE_ACCENT,
              "Zero-cgo Metal Instanced Renderer",
              "Direct ObjC/Metal dispatch with analytical Squircle SDF, smooth shadows, and live-resize transaction sync.",
              "Target Architecture",
              "darwin/arm64  •  CGO_ENABLED=0  •  60+ FPS",
              rgba(20, 35, 68, 255),
              rgba(13, 18, 28, 255),
              rgba(219, 234, 254, 255),
              rgba(241, 245, 249, 255),
              stageWidth
            );
          }
          if (idx === 1) {
            return heroSlide(
              "DUAL THEME SYSTEM",
              "Zero Relayout",
              BADGE_SUCCESS,
              "Graphite Obsidian & Alabaster Porcelain",
              "Fine-grained Signal palette bindings switch Dark and Light themes instantaneously with paint-only dirty updates.",
              "Switch Trigger",
              "Top-right Theme Button or Cmd+K Palette",
              rgba(16, 46, 42, 255),
              rgba(13, 18, 28, 255),
              rgba(209, 250, 229, 255),
              rgba(240, 253, 244, 255),
              stageWidth
            );
          }
          if (idx === 2) {
            return heroSlide(
              "RESPONSIVE ENGINE",
              "60fps Live Reflow",
              BADGE_ACCENT,
              "Compact / Medium / Expanded Live Reflow",
              "Drag the macOS window edge continuously to watch NavigationRail collapse, cards reflow, and viewports adapt in real time.",
              "Thresholds",
              "Compact <720  •  Medium 720-999  •  Expanded >=1000",
              rgba(36, 26, 62, 255),
              rgba(13, 18, 28, 255),
              rgba(237, 233, 254, 255),
              rgba(245, 243, 255, 255),
              stageWidth
            );
          }
          return heroSlide(
            "DATA & COMMANDS",
            "Cmd+K Ready",
            BADGE_WARNING,
            "DataTable, Toast & CommandPalette",
            "High-density interactive tables, non-blocking toasts, and instant keyboard command filtering built in pure Tynel.",
            "Try It Now",
            "Press Cmd+K or click Data & Lists",
            rgba(54, 34, 18, 255),
            rgba(13, 18, 28, 255),
            rgba(254, 243, 199, 255),
            rgba(255, 251, 235, 255),
            stageWidth
          );
        },
        "hero-carousel"
      );

      const cardsContainer = div()
        .bindWidth(stageWidth)
        .gap(14)
        .bindDirection(() => (isExpanded() ? DIR_ROW : DIR_COL))
        .child(
          card(
            "Dual Theme",
            "Graphite Obsidian dark & Alabaster Porcelain light.",
            "Live",
            BADGE_ACCENT,
            0,
            div()
              .flexCol()
              .gap(8)
              .child(
                div()
                  .flexRow()
                  .justifyBetween()
                  .child(text("Current").fontSize(12).bindTextColor(() => getTheme().textMuted))
                  .child(text("").fontSize(12).bindTextColor(() => getTheme().accentText).bindText(() => getTheme().name))
              )
              .child(button("Toggle Theme", handleToggleTheme, false, "btn-card-theme")),
            "card-surface"
          ).bindWidth(cardWFn)
        )
        .child(
          card(
            "Interactive Controls",
            "Segmented tabs, CJK IME input, and fine-grained sliders.",
            "Signals",
            BADGE_SUCCESS,
            0,
            div()
              .flexCol()
              .gap(8)
              .child(
                div()
                  .flexRow()
                  .justifyBetween()
                  .child(text("Action Count").fontSize(12).bindTextColor(() => getTheme().textMuted))
                  .child(text("").fontSize(12).bindTextColor(() => getTheme().textPrimary).bindText(() => formatNumber(clicks.get())))
              )
              .child(button("Open Controls", () => { navIndex.set(1); }, true, "btn-goto-controls")),
            "card-controls"
          ).bindWidth(cardWFn)
        )
        .child(
          card(
            "Data & Commands",
            "DataTable, 100k VirtualList, Toast, and Cmd+K Palette.",
            "New",
            BADGE_WARNING,
            0,
            div()
              .flexCol()
              .gap(8)
              .child(
                div()
                  .flexRow()
                  .justifyBetween()
                  .child(text("Breakpoint").fontSize(12).bindTextColor(() => getTheme().textMuted))
                  .child(text("").fontSize(12).bindTextColor(() => getTheme().textPrimary).bindText(() => viewportBreakpointName()))
              )
              .child(button("Open Cmd+K", () => { paletteOpen.set(true); }, false, "btn-goto-palette")),
            "card-data"
          ).bindWidth(cardWFn)
        );

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(16)
        .child(hero)
        .child(cardsContainer);
    };

    // Page 1: Tabs & Controls（逐像素响应式，拖动不丢失焦点）
    const buildControlsPage = (): ElementBuilder => {
      const inputWFn = (): number => {
        const w = stageWidth() - 32;
        return w > 220 ? w : 220;
      };

      const tabBar = tabs(
        tabIndex,
        ["Buttons & Toast", "TextInput & IME", "Selection & Sliders"],
        "studio-tabs"
      );

      const tabPanel0 = show(
        () => tabIndex.get() === 0,
        () => card(
          "Buttons, Badges & Toast Notifications",
          "Primary Cobalt actions, Neutral surfaces, 4 semantic badge tones, and non-blocking Toasts.",
          "Zero Relayout",
          BADGE_ACCENT,
          0,
          div()
            .flexCol()
            .gap(14)
            .child(
              div()
                .flexRow()
                .gap(10)
                .child(button("Primary Action", () => { clicks.set(clicks.peek() + 1); }, true, "btn-primary"))
                .child(button("Secondary", () => { clicks.set(clicks.peek() + 1); }, false, "btn-secondary"))
                .child(button("Show Toast", () => {
                  toast.show("Build Succeeded", "Zero-cgo Metal frame rendered in 1 DrawCall", BADGE_SUCCESS);
                }, false, "btn-toast"))
                .child(button("Reset", () => { clicks.set(0); }, false, "btn-reset-clicks"))
            )
            .child(
              text("")
                .fontSize(13)
                .bindTextColor(() => getTheme().accentText)
                .bindText(() => clickSummary.get())
            )
            .child(
              div()
                .flexRow()
                .itemsCenter()
                .gap(10)
                .child(badge("Neutral", BADGE_NEUTRAL))
                .child(badge("Precision Cobalt", BADGE_ACCENT))
                .child(badge("Terminal Emerald", BADGE_SUCCESS))
                .child(badge("Warning Amber", BADGE_WARNING))
            ),
          "card-tab-buttons"
        ).bindWidth(stageWidth)
      ).bindVisible(() => tabIndex.get() === 0);

      const tabPanel1 = show(
        () => tabIndex.get() === 1,
        () => card(
          "TextInput (CJK IME / Caret Blink / Right-Click Menu)",
          "Supports Chinese Pinyin composing underline, horizontal scroll clipping, selection, Cmd+A/C/X/V/Z, and context menu.",
          "CoreText",
          BADGE_SUCCESS,
          0,
          div()
            .flexCol()
            .gap(12)
            .child(
              createTextInputWithController(inputCtrl, "Click here and type English or 中文...", 360, 38, "ti-main")
                .bindWidth(inputWFn)
            )
            .child(
              div()
                .flexRow()
                .gap(8)
                .child(button("Undo", () => { inputCtrl.undo(); }, false, "btn-undo"))
                .child(button("Redo", () => { inputCtrl.redo(); }, false, "btn-redo"))
                .child(button("Clear", () => {
                  inputCtrl.selectAll();
                  inputCtrl.backspace();
                }, false, "btn-clear"))
            )
            .child(
              text("")
                .bindWidth(inputWFn)
                .maxLines(1)
                .ellipsis(true)
                .fontSize(12)
                .bindTextColor(() => getTheme().textSecondary)
                .bindText(() => inputSummary.get())
            ),
          "card-tab-input"
        ).bindWidth(stageWidth)
      ).bindVisible(() => tabIndex.get() === 1);

      const tabPanel2 = show(
        () => tabIndex.get() === 2,
        () => card(
          "Checkbox, Switch & Precision Slider",
          "Fine-grained signal controls with keyboard Space / Arrow stepping and zero-relayout state transitions.",
          "Signals",
          BADGE_WARNING,
          0,
          div()
            .flexCol()
            .gap(16)
            .child(
              div()
                .flexRow()
                .gap(24)
                .child(checkbox(autoSave, "Auto-save workspace", "cb-autosave"))
                .child(toggleSwitch(notifications, "Live build alerts", "sw-notify"))
            )
            .child(
              div()
                .flexRow()
                .itemsCenter()
                .gap(14)
                .child(text("Audio Gain").fontSize(13).bindTextColor(() => getTheme().textPrimary))
                .child(slider(volume, 0, 100, 5, 280, "sl-volume"))
            )
            .child(
              div()
                .p(12)
                .rounded(8)
                .bindBg(() => getTheme().bgInset)
                .border(1, getTheme().borderSubtle)
                .bindBorderColor(() => getTheme().borderSubtle)
                .child(
                  text("")
                    .fontSize(12)
                    .bindTextColor(() => getTheme().accentText)
                    .bindText(() => controlSummary.get())
                )
            ),
          "card-tab-selection"
        ).bindWidth(stageWidth)
      ).bindVisible(() => tabIndex.get() === 2);

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(14)
        .child(tabBar)
        .child(tabPanel0)
        .child(tabPanel1)
        .child(tabPanel2);
    };

    // Page 2: DataTable & Lists（逐像素响应式）
    const buildDataPage = (): ElementBuilder => {
      const tableWFn = (): number => {
        const w = stageWidth() - 32;
        return w > 320 ? w : 320;
      };
      const halfWFn = (): number => (isExpanded() ? responsiveGridItemWidth(stageWidth(), 2, 14) : stageWidth());
      const innerListWFn = (): number => {
        const w = halfWFn() - 32;
        return w > 200 ? w : 200;
      };

      const tableCard = card(
        "DataTable — Engine Telemetry",
        "Click any row to select. Adapts seamlessly to Light & Dark palettes.",
        "Interactive",
        BADGE_ACCENT,
        0,
        div()
          .flexCol()
          .gap(8)
          .child(dataTable(tableCols, tableRows, selectedRow, 0, "tbl-telemetry").bindWidth(tableWFn))
          .child(
            text("")
              .fontSize(12)
              .bindTextColor(() => getTheme().accentText)
              .bindText(() => "Selected Row #" + formatNumber(selectedRow.get() + 1) + " / " + formatNumber(tableRows.length))
          ),
        "card-table"
      ).bindWidth(stageWidth);

      const listsRow = div()
        .bindWidth(stageWidth)
        .gap(14)
        .bindDirection(() => (isExpanded() ? DIR_ROW : DIR_COL))
        .child(
          card(
            "ScrollView",
            "Hardware-clipped viewport with trackpad scrolling.",
            "14 Items",
            BADGE_NEUTRAL,
            0,
            scrollView(220, 480, buildScrollItems(innerListWFn), "sv-demo")
              .bindWidth(innerListWFn)
              .rounded(8)
              .border(1, getTheme().borderDefault)
              .bindBorderColor(() => getTheme().borderDefault)
              .bindBg(() => getTheme().bgInset),
            "card-scroll"
          ).bindWidth(halfWFn)
        )
        .child(
          card(
            "VirtualList",
            "100,000 rows materialized strictly on demand.",
            "100k",
            BADGE_ACCENT,
            0,
            buildVirtualListSection(innerListWFn),
            "card-vlist"
          ).bindWidth(halfWFn)
        );

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(14)
        .child(tableCard)
        .child(listsRow);
    };

    // Page 3: Theme & Responsive System Inspector（逐像素响应式）
    const buildThemePage = (): ElementBuilder => {
      const swatchWFn = (): number => responsiveGridItemWidth(stageWidth() - 32, 5, 10);
      const halfWFn = (): number => (isExpanded() ? responsiveGridItemWidth(stageWidth(), 2, 14) : stageWidth());

      const surfaceCard = card(
        "Reactive Surface Hierarchy",
        "Switch between Dark (Graphite Obsidian) and Light (Alabaster Porcelain) with zero relayout.",
        "Dual Theme",
        BADGE_ACCENT,
        0,
        div()
          .flexCol()
          .gap(12)
          .child(
            div()
              .flexRow()
              .gap(8)
              .child(button("Dark: Graphite Obsidian", () => { setThemeMode(THEME_DARK); }, true, "btn-set-dark"))
              .child(button("Light: Alabaster Porcelain", () => { setThemeMode(THEME_LIGHT); }, false, "btn-set-light"))
          )
          .child(
            div()
              .flexRow()
              .gap(10)
              .child(dynamicSwatch("Canvas", "#0A0C10", "#F3F6FA", () => getTheme().bgCanvas, swatchWFn))
              .child(dynamicSwatch("Surface", "#10131A", "#FAFBFD", () => getTheme().bgSurface, swatchWFn))
              .child(dynamicSwatch("Card", "#151922", "#FFFFFF", () => getTheme().bgCard, swatchWFn))
              .child(dynamicSwatch("Elevated", "#1C212D", "#F1F5F9", () => getTheme().bgElevated, swatchWFn))
              .child(dynamicSwatch("Inset", "#0D1017", "#E8EEF6", () => getTheme().bgInset, swatchWFn))
          ),
        "card-theme-surfaces"
      ).bindWidth(stageWidth);

      const responsiveCard = card(
        "Responsive Breakpoint System",
        "Live viewport signals drive layout direction, sidebar visibility, and grid column widths continuously.",
        "Live",
        BADGE_SUCCESS,
        0,
        div()
          .flexCol()
          .gap(10)
          .child(
            div()
              .p(12)
              .rounded(8)
              .bindBg(() => getTheme().bgInset)
              .border(1, getTheme().borderSubtle)
              .bindBorderColor(() => getTheme().borderSubtle)
              .flexCol()
              .gap(6)
              .child(text("").fontSize(14).bindTextColor(() => getTheme().accentText).bindText(() => bpStatusText.get()))
              .child(text("Compact: < 720px  |  Medium: 720-999px  |  Expanded: >= 1000px").fontSize(11).bindTextColor(() => getTheme().textSecondary))
          )
          .child(
            div()
              .flexRow()
              .gap(8)
              .child(badge("Sidebar Auto-Hide", BADGE_NEUTRAL))
              .child(badge("Live 60fps Reflow", BADGE_ACCENT))
          ),
        "card-responsive-info"
      ).bindWidth(halfWFn);

      const accentCard = card(
        "Precision Cobalt & Semantic Tokens",
        "Consistent high-contrast accents across dark and light surfaces.",
        "WCAG AA",
        BADGE_WARNING,
        0,
        div()
          .flexRow()
          .gap(8)
          .child(badge("Accent", BADGE_ACCENT))
          .child(badge("Success", BADGE_SUCCESS))
          .child(badge("Warning", BADGE_WARNING))
          .child(badge("Neutral", BADGE_NEUTRAL)),
        "card-theme-accents"
      ).bindWidth(halfWFn);

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(14)
        .child(surfaceCard)
        .child(
          div()
            .bindWidth(stageWidth)
            .gap(14)
            .bindDirection(() => (isExpanded() ? DIR_ROW : DIR_COL))
            .child(responsiveCard)
            .child(accentCard)
        );
    };

    // Page 4: Motion & Springs 交互实验室（物理弹簧 + 缓动曲线 + 颜色/透明度渐变，全程零重排）
    const buildMotionPage = (): ElementBuilder => {
      const springToggle = createBoolSignal(false);
      const morphState = createNumberSignal(0);
      const halfWFn = (): number => (isExpanded() ? responsiveGridItemWidth(stageWidth(), 2, 14) : stageWidth());
      const fullTrackWFn = (): number => {
        const w = stageWidth() - 32;
        return w > 240 ? w : 240;
      };
      const halfTrackWFn = (): number => {
        const w = halfWFn() - 32;
        return w > 180 ? w : 180;
      };
      const fullTravelFn = (): number => {
        const d = fullTrackWFn() - 56;
        return d > 120 ? d : 120;
      };
      const halfTravelFn = (): number => {
        const d = halfTrackWFn() - 56;
        return d > 80 ? d : 80;
      };

      const snappyX = createSpringNumber(() => (springToggle.get() ? fullTravelFn() : 0), SPRING_SNAPPY);
      const smoothX = createSpringNumber(() => (springToggle.get() ? fullTravelFn() : 0), SPRING_SMOOTH);
      const bouncyX = createSpringNumber(() => (springToggle.get() ? fullTravelFn() : 0), SPRING_BOUNCY);

      const cubicX = createAnimatedNumber(() => (springToggle.get() ? halfTravelFn() : 0), 420, EASE_OUT_CUBIC);
      const backX = createAnimatedNumber(() => (springToggle.get() ? halfTravelFn() : 0), 480, EASE_OUT_BACK);

      const morphBg = createAnimatedColor(
        () => {
          const m = morphState.get() % 3;
          if (m === 1) {
            return getTheme().success;
          }
          if (m === 2) {
            return getTheme().warning;
          }
          return getTheme().accent;
        },
        320,
        EASE_IN_OUT_CUBIC
      );
      const morphAlpha = createAnimatedNumber(
        () => (morphState.get() % 2 === 1 ? 0.55 : 1.0),
        260,
        EASE_OUT_CUBIC
      );

      const buildTrack = (
        label: string,
        badgeLabel: string,
        tone: number,
        wFn: () => number,
        xFn: () => number,
        puckColorFn: () => number
      ): ElementBuilder => {
        return div()
          .flexCol()
          .gap(6)
          .child(
            div()
              .bindWidth(wFn)
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .child(text(label).fontSize(12).bindTextColor(() => getTheme().textPrimary))
              .child(badge(badgeLabel, tone))
          )
          .child(
            div()
              .bindWidth(wFn)
              .h(34)
              .p(4)
              .rounded(10)
              .squircle()
              .bindBg(() => getTheme().bgInset)
              .border(1, getTheme().borderSubtle)
              .bindBorderColor(() => getTheme().borderSubtle)
              .child(
                div()
                  .w(46)
                  .h(24)
                  .rounded(7)
                  .squircle()
                  .bindBg(puckColorFn)
                  .bindTranslateX(xFn)
              )
          );
      };

      const springCard = card(
        "Physics Springs — Interruptible Velocity",
        "Click Toggle Motion repeatedly mid-flight to observe continuous-velocity spring retargeting (zero relayout).",
        "60fps",
        BADGE_ACCENT,
        0,
        div()
          .flexCol()
          .gap(12)
          .child(
            div()
              .flexRow()
              .gap(8)
              .child(button("Toggle Motion", () => { springToggle.set(!springToggle.peek()); }, true, "btn-motion-toggle"))
              .child(button("Show Toast Slide-In", () => {
                toast.show("Spring Physics", "Toast slides in via SPRING_SMOOTH + zero-relayout opacity", BADGE_ACCENT);
              }, false, "btn-motion-toast"))
          )
          .child(buildTrack("SPRING_SNAPPY", "k=420 c=34", BADGE_ACCENT, fullTrackWFn, () => snappyX.get(), () => getTheme().accent))
          .child(buildTrack("SPRING_SMOOTH", "k=260 c=26", BADGE_SUCCESS, fullTrackWFn, () => smoothX.get(), () => getTheme().success))
          .child(buildTrack("SPRING_BOUNCY", "k=320 c=16", BADGE_WARNING, fullTrackWFn, () => bouncyX.get(), () => getTheme().warning)),
        "card-motion-springs"
      ).bindWidth(stageWidth);

      const easingCard = card(
        "Easing Curves",
        "Time-driven EASE_OUT_CUBIC & EASE_OUT_BACK trajectories.",
        "Tweens",
        BADGE_SUCCESS,
        0,
        div()
          .flexCol()
          .gap(10)
          .child(buildTrack("EASE_OUT_CUBIC", "420ms", BADGE_ACCENT, halfTrackWFn, () => cubicX.get(), () => getTheme().accentHover))
          .child(buildTrack("EASE_OUT_BACK", "480ms", BADGE_WARNING, halfTrackWFn, () => backX.get(), () => getTheme().warning)),
        "card-motion-easings"
      ).bindWidth(halfWFn);

      const colorCard = card(
        "RGBA Color & Opacity Morphing",
        "Smooth channel interpolation and cascading subtree opacity.",
        "Paint-Only",
        BADGE_WARNING,
        0,
        div()
          .flexCol()
          .gap(12)
          .child(button("Cycle Color & Alpha", () => { morphState.set(morphState.peek() + 1); }, false, "btn-motion-morph"))
          .child(
            div()
              .h(64)
              .px(16)
              .rounded(10)
              .squircle()
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .bindBg(() => morphBg.get())
              .bindOpacity(() => morphAlpha.get())
              .child(text("Live Animated Surface").fontSize(14).bindTextColor(() => getTheme().textOnAccent))
              .child(badge("Zero Relayout", BADGE_NEUTRAL))
          ),
        "card-motion-color"
      ).bindWidth(halfWFn);

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(14)
        .child(springCard)
        .child(
          div()
            .bindWidth(stageWidth)
            .gap(14)
            .bindDirection(() => (isExpanded() ? DIR_ROW : DIR_COL))
            .child(easingCard)
            .child(colorCard)
        );
    };

    // Page 5: 2D Perf Lab — 高密度循环二维动画性能压测场（单节点单 bindPaint 零重排，1 DrawCall）
    const buildPerfLabPage = (): ElementBuilder => {
      const sceneMode = createNumberSignal(0);
      const tierIndex = createNumberSignal(1);
      const playing = createBoolSignal(true);
      const speedIndex = createNumberSignal(1);

      const tierCounts = [144, 324, 576, 900];
      const tierSides = [12, 18, 24, 30];
      const speedValues = [0.5, 1.0, 2.0];
      const speedLabels = ["Speed 0.5x", "Speed 1.0x", "Speed 2.0x"];

      const activeNodeCount = (): number => tierCounts[tierIndex.get()];
      const activeSpeed = (): number => speedValues[speedIndex.get()];

      const loopTime = createFrameLoop(
        () => playing.get(),
        () => activeSpeed()
      );

      const canvasWFn = (): number => {
        const w = stageWidth() - 32;
        return w > 280 ? w : 280;
      };
      const canvasH = 390;

      const buildTierChip = (label: string, idx: number, tagName: string): ElementBuilder => {
        return div()
          .h(30)
          .px(10)
          .rounded(7)
          .squircle()
          .flexRow()
          .itemsCenter()
          .justifyCenter()
          .focusable(true)
          .tag(tagName)
          .border(1, getTheme().borderDefault)
          .bindBg(() => (tierIndex.get() === idx ? getTheme().accent : getTheme().bgElevated))
          .bindBorderColor(() => (tierIndex.get() === idx ? getTheme().accentHover : getTheme().borderDefault))
          .onClick((_ev) => {
            tierIndex.set(idx);
          })
          .child(
            text(label)
              .fontSize(12)
              .bindTextColor(() => (tierIndex.get() === idx ? getTheme().textOnAccent : getTheme().textPrimary))
          );
      };

      const buildTelemetryPill = (label: string, valueFn: () => string): ElementBuilder => {
        return div()
          .px(10)
          .py(5)
          .rounded(7)
          .squircle()
          .flexRow()
          .itemsCenter()
          .gap(6)
          .bindBg(() => getTheme().bgInset)
          .border(1, getTheme().borderSubtle)
          .bindBorderColor(() => getTheme().borderSubtle)
          .child(text(label).fontSize(11).bindTextColor(() => getTheme().textMuted))
          .child(text("").fontSize(12).bindTextColor(() => getTheme().accentText).bindText(valueFn));
      };

      // 按当前档位构建 N 个零重排 2D 动画粒子（每节点仅 1 个 bindPaint Effect）
      const buildParticleLayer = (tier: number): ElementBuilder => {
        const count = tierCounts[tier];
        const side = tierSides[tier];
        const spriteSize = tier >= 3 ? 7 : (tier === 2 ? 8 : (tier === 1 ? 10 : 12));
        const halfSprite = spriteSize * 0.5;
        const spriteRadius = tier >= 2 ? 2.5 : 3.5;
        const layer = div().absolute().left(0).top(0).ignorePointer();

        for (let i = 0; i < count; i = i + 1) {
          const idx = i;
          const col = idx % side;
          const row = floor(idx / side);
          const u = side > 1 ? (col / (side - 1)) * 2.0 - 1.0 : 0;
          const v = side > 1 ? (row / (side - 1)) * 2.0 - 1.0 : 0;
          const normIdx = count > 1 ? idx / (count - 1) : 0;
          const arm = idx % 5;
          const ribbon = idx % 4;
          const seedPhase = idx * 0.371;
          // 预计算每粒子静态不变量，避免在 60/120Hz bindPaint 热路径上重复求平方根与三角相位
          const rNorm = sqrt(normIdx * 0.94 + 0.06);
          const omega = (0.55 + (1.0 - rNorm) * 1.45) * (arm % 2 === 0 ? 1.0 : -0.82);
          const armAngleBase = arm * (2.0 * PI / 5.0) + rNorm * 5.2;
          const rNorm4 = rNorm * 4.0;
          const armBreathPhase = arm * 1.25 - rNorm * 7.5;
          const armColorPhase = arm * 1.1 - rNorm * 3.0;
          const vortexColorBase = rNorm * 0.68;
          const vortexOpacityPhase = seedPhase * 0.2 - rNorm * 6.0;
          const baseYWave = canvasH * 0.5 + v * (canvasH * 0.39) - halfSprite;
          const uvDiag = (u + v) * 4.5;
          const fx = 2.0 + ribbon;
          const fy = 3.0 + (ribbon % 3);
          const lissPhaseBase = normIdx * PI * 4.0;
          const lissSpeed = 0.75 + ribbon * 0.14;
          const ribbonXOff = ribbon * 0.8;
          const ribbonYOff = -ribbon * 0.6;
          const epiNormOff = normIdx * 9.0;
          const ribbonColorBase = normIdx + ribbon * 0.25;
          const ryMax = canvasH * 0.42;
          const lissRy = ryMax * 0.84;
          const cyMinusHalf = canvasH * 0.5 - halfSprite;

          const particle = div()
            .absolute()
            .left(0)
            .top(0)
            .w(spriteSize)
            .h(spriteSize)
            .rounded(spriteRadius)
            .squircle()
            .ignorePointer()
            .bindPaint((p) => {
              const t = loopTime.get();
              const mode = sceneMode.get();
              const cw = canvasWFn();
              const cx = cw * 0.5;
              const cxMinusHalf = cx - halfSprite;
              const rxMax = cw * 0.43;
              const dark = isDarkTheme();

              if (mode === 0) {
                // Mode 0: Orbital Vortex（五臂对数螺旋星系 + 径向呼吸驻波 + 中心进动）
                const angle = armAngleBase + t * omega + sin(t * 1.1 + rNorm4) * 0.28;
                const breathR = rNorm * (1.0 + 0.14 * sin(t * 2.4 + armBreathPhase));
                const driftX = cos(t * 0.65) * 14.0;
                const driftY = sin(t * 0.85) * 10.0;
                p.translateX = cxMinusHalf + driftX + cos(angle) * rxMax * breathR;
                p.translateY = cyMinusHalf + driftY + sin(angle) * ryMax * breathR;
                const colorPhase = vortexColorBase + (sin(t * 1.2 + armColorPhase) * 0.5 + 0.5) * 0.32;
                p.bgColor = samplePerfPalette(colorPhase, dark);
                p.opacity = 0.42 + 0.58 * (0.5 + 0.5 * sin(t * 2.8 + vortexOpacityPhase));
                return;
              }

              if (mode === 1) {
                // Mode 1: Harmonic Wave Mesh（双移动波源 + 对角剪切波二维干涉矩阵）
                const baseX = cxMinusHalf + u * (cw * 0.41);
                const e1x = cos(t * 0.95) * 0.55;
                const e1y = sin(t * 1.15) * 0.55;
                const e2x = -cos(t * 0.72) * 0.6;
                const e2y = cos(t * 1.05) * 0.55;
                const du1 = u - e1x;
                const dv1 = v - e1y;
                const du2 = u - e2x;
                const dv2 = v - e2y;
                const d1 = sqrt(du1 * du1 + dv1 * dv1);
                const d2 = sqrt(du2 * du2 + dv2 * dv2);
                const w1 = sin(d1 * 9.5 - t * 3.4);
                const w2 = cos(d2 * 8.5 + t * 2.7);
                const w3 = sin(uvDiag - t * 2.1) * 0.5;
                const z = (w1 + w2 + w3) * 0.4;
                const liftX = cos(d1 * 5.0 - t * 2.0) * z * 7.5;
                const liftY = sin(d2 * 5.0 + t * 2.0) * z * 7.5 - z * 11.0;
                p.translateX = baseX + liftX;
                p.translateY = baseYWave + liftY;
                p.bgColor = samplePerfPalette(z * 0.5 + 0.5, dark);
                p.opacity = 0.28 + 0.72 * clamp01(z * 0.55 + 0.52);
                return;
              }

              // Mode 2: Lissajous Kinetic Swarm（4 股多频耦合李萨如丝带 + 二级周转圆）
              const phase = lissPhaseBase + t * lissSpeed;
              const lx = sin(phase * fx + ribbonXOff + t * 0.55) * (rxMax * 0.86);
              const ly = cos(phase * fy + ribbonYOff + t * 0.42) * lissRy;
              const epiR = 8.0 + 10.0 * sin(t * 1.8 + epiNormOff);
              const epiA = t * 3.6 + seedPhase;
              p.translateX = cxMinusHalf + lx + cos(epiA) * epiR;
              p.translateY = cyMinusHalf + ly + sin(epiA) * epiR;
              p.bgColor = samplePerfPalette((ribbonColorBase + t * 0.18) % 1.0, dark);
              p.opacity = 0.36 + 0.64 * (0.5 + 0.5 * cos(phase * 2.0 - t * 3.0));
            });

          layer.child(particle);
        }
        return layer;
      };

      // 背景脉冲轨道环与核心光晕（纯绘制动画，零重排）
      const buildAmbientRing = (diameter: number, phaseOffset: number): ElementBuilder => {
        const r = diameter * 0.5;
        return div()
          .absolute()
          .left(0)
          .top(0)
          .w(diameter)
          .h(diameter)
          .rounded(r)
          .circular()
          .border(1, getTheme().borderSubtle)
          .ignorePointer()
          .bindPaint((p) => {
            const t = loopTime.get();
            const cw = canvasWFn();
            const wobbleX = cos(t * 0.65 + phaseOffset) * 10.0;
            const wobbleY = sin(t * 0.85 + phaseOffset) * 7.0;
            p.translateX = cw * 0.5 - r + wobbleX;
            p.translateY = canvasH * 0.5 - r + wobbleY;
            p.borderColor = getTheme().accent;
            p.opacity = 0.14 + 0.12 * (0.5 + 0.5 * sin(t * 1.8 + phaseOffset));
          });
      };

      const stageBox = div()
        .bindWidth(canvasWFn)
        .h(canvasH)
        .rounded(12)
        .squircle()
        .overflowHidden()
        .relative()
        .border(1, getTheme().borderDefault)
        .bindBorderColor(() => getTheme().borderDefault)
        .bindGradient(
          () => (isDarkTheme() ? rgba(11, 15, 24, 255) : rgba(235, 241, 250, 255)),
          () => (isDarkTheme() ? rgba(16, 22, 34, 255) : rgba(248, 250, 252, 255)),
          0.75
        )
        .child(buildAmbientRing(120, 0.0))
        .child(buildAmbientRing(230, 1.7))
        .child(buildAmbientRing(340, 3.4))
        .child(
          div()
            .absolute()
            .left(0)
            .top(0)
            .w(18)
            .h(18)
            .rounded(9)
            .circular()
            .ignorePointer()
            .bindPaint((p) => {
              const t = loopTime.get();
              const cw = canvasWFn();
              p.translateX = cw * 0.5 - 9 + cos(t * 0.65) * 14.0;
              p.translateY = canvasH * 0.5 - 9 + sin(t * 0.85) * 10.0;
              p.bgColor = samplePerfPalette((sin(t * 0.8) * 0.5 + 0.5), isDarkTheme());
              p.opacity = 0.65 + 0.35 * sin(t * 3.2);
            })
        )
        .child(show(() => tierIndex.get() === 0, () => buildParticleLayer(0)).bindVisible(() => tierIndex.get() === 0))
        .child(show(() => tierIndex.get() === 1, () => buildParticleLayer(1)).bindVisible(() => tierIndex.get() === 1))
        .child(show(() => tierIndex.get() === 2, () => buildParticleLayer(2)).bindVisible(() => tierIndex.get() === 2))
        .child(show(() => tierIndex.get() === 3, () => buildParticleLayer(3)).bindVisible(() => tierIndex.get() === 3));

      const perfCard = card(
        "2D Animation Performance Lab",
        "Continuous looping 2D procedural field driving hundreds of squircle instances per frame via single-effect bindPaint (zero relayout, 1 DrawCall).",
        "Stress Test",
        BADGE_ACCENT,
        0,
        div()
          .flexCol()
          .gap(12)
          .child(
            div()
              .bindWidth(canvasWFn)
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .gap(8)
              .child(tabs(sceneMode, ["Orbital Vortex", "Wave Mesh", "Lissajous Swarm"], "perf-mode-tabs"))
              .child(
                div()
                  .flexRow()
                  .itemsCenter()
                  .gap(8)
                  .child(
                    div()
                      .h(32)
                      .px(12)
                      .rounded(8)
                      .squircle()
                      .flexRow()
                      .itemsCenter()
                      .justifyCenter()
                      .focusable(true)
                      .tag("btn-perf-play")
                      .bindBg(() => (playing.get() ? getTheme().bgElevated : getTheme().accent))
                      .border(1, getTheme().borderDefault)
                      .bindBorderColor(() => (playing.get() ? getTheme().borderDefault : getTheme().accentHover))
                      .onClick((_ev) => {
                        playing.set(!playing.peek());
                      })
                      .child(
                        text("")
                          .fontSize(12)
                          .bindTextColor(() => (playing.get() ? getTheme().textPrimary : getTheme().textOnAccent))
                          .bindText(() => (playing.get() ? "Pause" : "Resume"))
                      )
                  )
                  .child(
                    div()
                      .h(32)
                      .px(10)
                      .rounded(8)
                      .squircle()
                      .flexRow()
                      .itemsCenter()
                      .justifyCenter()
                      .focusable(true)
                      .tag("btn-perf-speed")
                      .bindBg(() => getTheme().bgElevated)
                      .border(1, getTheme().borderDefault)
                      .bindBorderColor(() => getTheme().borderDefault)
                      .onClick((_ev) => {
                        speedIndex.set((speedIndex.peek() + 1) % 3);
                      })
                      .child(
                        text("")
                          .fontSize(12)
                          .bindTextColor(() => getTheme().textPrimary)
                          .bindText(() => speedLabels[speedIndex.get()])
                      )
                  )
              )
          )
          .child(
            div()
              .bindWidth(canvasWFn)
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .gap(10)
              .child(
                div()
                  .flexRow()
                  .itemsCenter()
                  .gap(6)
                  .child(text("Nodes:").fontSize(12).bindTextColor(() => getTheme().textSecondary))
                  .child(buildTierChip("144", 0, "btn-tier-144"))
                  .child(buildTierChip("324", 1, "btn-tier-324"))
                  .child(buildTierChip("576", 2, "btn-tier-576"))
                  .child(buildTierChip("900", 3, "btn-tier-900"))
              )
              .child(
                div()
                  .flexRow()
                  .itemsCenter()
                  .gap(8)
                  .child(buildTelemetryPill("FPS", () => {
                    const f = frameFps();
                    return f > 0 ? formatNumber(f) : "Idle";
                  }))
                  .child(buildTelemetryPill("FRAME", () => {
                    const us = frameTimeUs();
                    const ms10 = round(us / 100);
                    return formatNumber(floor(ms10 / 10)) + "." + formatNumber(ms10 % 10) + "ms";
                  }))
                  .child(buildTelemetryPill("INST", () => formatNumber(frameInstances())))
                  .child(buildTelemetryPill("DC", () => formatNumber(frameDrawCalls())))
                  .child(buildTelemetryPill("ACTIVE", () => formatNumber(activeNodeCount())))
              )
          )
          .child(stageBox),
        "card-perf-lab"
      ).bindWidth(stageWidth);

      return div()
        .bindWidth(stageWidth)
        .flexCol()
        .gap(14)
        .child(perfCard);
    };

    // 顶部 AppBar（响应式全宽 + 断点徽章 + 明暗切换 + Cmd+K + Modal）
    const topBar = appBar(
      "Tynel UI Studio",
      "Responsive  •  Dual Theme  •  Zero-cgo Metal",
      0,
      div()
        .flexRow()
        .itemsCenter()
        .gap(8)
        .child(
          div()
            .px(8)
            .py(4)
            .rounded(6)
            .squircle()
            .bindBg(() => getTheme().bgElevated)
            .border(1, getTheme().borderDefault)
            .bindBorderColor(() => getTheme().borderDefault)
            .bindVisible(() => !isCompact())
            .child(
              text("")
                .fontSize(11)
                .bindTextColor(() => getTheme().textSecondary)
                .bindText(() => bpStatusText.get())
            )
        )
        .child(
          div()
            .h(32)
            .px(10)
            .rounded(8)
            .squircle()
            .flexRow()
            .itemsCenter()
            .justifyCenter()
            .bindBg(() => getTheme().bgElevated)
            .border(1, getTheme().borderDefault)
            .bindBorderColor(() => getTheme().borderDefault)
            .focusable(true)
            .tag("btn-toggle-theme")
            .onClick((_ev) => {
              handleToggleTheme();
            })
            .child(
              text("")
                .fontSize(12)
                .bindTextColor(() => getTheme().textPrimary)
                .bindText(() => themeBtnLabel.get())
            )
        )
        .child(button("Cmd+K", () => { paletteOpen.set(true); }, false, "btn-palette"))
        .child(button("Modal", () => { modalOpen.set(true); }, true, "btn-modal")),
      "studio-appbar"
    ).bindWidth(barWidth);

    // 紧凑断点顶部导航条（仅 compact < 720px 时挂载）
    const compactNavBar = show(
      () => isCompact(),
      () => tabs(navIndex, ["Overview", "Controls", "Data", "Theme", "Motion", "Perf Lab"], "compact-nav")
    ).bindVisible(() => isCompact());

    // 左侧 NavigationRail（medium / expanded 时挂载）
    const leftSidebar = show(
      () => !isCompact(),
      () => {
        return div()
          .w(200)
          .flexCol()
          .gap(14)
          .child(
            navigationRail(
              navIndex,
              "COMPONENTS",
              ["Overview & Carousel", "Tabs & Controls", "Data & Lists", "Theme & Responsive", "Motion & Springs", "2D Perf Lab"],
              200,
              "studio-nav"
            )
          )
          .child(
            div()
              .w(200)
              .p(14)
              .gap(8)
              .flexCol()
              .rounded(12)
              .squircle()
              .bindBg(() => getTheme().bgSurface)
              .border(1, getTheme().borderSubtle)
              .bindBorderColor(() => getTheme().borderSubtle)
              .child(text("SYSTEM").fontSize(11).bindTextColor(() => getTheme().textMuted))
              .child(text("").fontSize(13).bindTextColor(() => getTheme().textPrimary).bindText(() => getTheme().name))
              .child(text("Press Cmd+K anywhere for quick commands.").fontSize(11).bindTextColor(() => getTheme().textSecondary))
              .child(
                div()
                  .flexRow()
                  .gap(6)
                  .child(badge("v0.6", BADGE_NEUTRAL))
                  .child(badge("Metal", BADGE_SUCCESS))
              )
          );
      }
    ).bindVisible(() => !isCompact());

    // 右侧动态页面舞台（单实例挂载，逐像素原地重排不丢状态）
    const stage = div()
      .bindWidth(stageWidth)
      .child(
        show(
          () => navIndex.get() === 0,
          buildOverviewPage
        ).bindVisible(() => navIndex.get() === 0)
      )
      .child(
        show(
          () => navIndex.get() === 1,
          buildControlsPage
        ).bindVisible(() => navIndex.get() === 1)
      )
      .child(
        show(
          () => navIndex.get() === 2,
          buildDataPage
        ).bindVisible(() => navIndex.get() === 2)
      )
      .child(
        show(
          () => navIndex.get() === 3,
          buildThemePage
        ).bindVisible(() => navIndex.get() === 3)
      )
      .child(
        show(
          () => navIndex.get() === 4,
          buildMotionPage
        ).bindVisible(() => navIndex.get() === 4)
      )
      .child(
        show(
          () => navIndex.get() === 5,
          buildPerfLabPage
        ).bindVisible(() => navIndex.get() === 5)
      );

    return div()
      .p(20)
      .gap(14)
      .flexCol()
      .bindBg(() => getTheme().bgCanvas)
      .bindStyle((s) => {
        const pad = outerPad();
        s.padTop = pad;
        s.padRight = pad;
        s.padBottom = pad;
        s.padLeft = pad;
      })
      .onKeyDown((ev) => {
        const hasCmd = (ev.modifiers & MOD_CMD) !== 0 || (ev.modifiers & MOD_CTRL) !== 0;
        if (hasCmd && ev.keyCode === KEY_K_MAC) {
          paletteOpen.set(!paletteOpen.peek());
          ev.stopPropagation();
        }
      })
      .child(topBar)
      .child(compactNavBar)
      .child(
        div()
          .bindWidth(barWidth)
          .flexRow()
          .bindGap(() => (isCompact() ? 0 : 16))
          .child(leftSidebar)
          .child(stage)
      )
      .child(
        popover(
          popoverOpen,
          720,
          82,
          300,
          () => div()
            .flexCol()
            .gap(10)
            .child(text("Command Flyout").fontSize(14).bindTextColor(() => getTheme().textPrimary))
            .child(text("Anchored overlay with Squircle SDF radius and dual-theme elevation.").fontSize(12).bindTextColor(() => getTheme().textSecondary))
            .child(button("Dismiss", () => { popoverOpen.set(false); }, false, "btn-close-pop")),
          () => { popoverOpen.set(false); },
          "pop-demo"
        )
      )
      .child(
        modal(
          modalOpen,
          "Tynel Native Modal",
          () => div()
            .flexCol()
            .gap(12)
            .child(
              text("Rendered directly on macOS Metal with zero cgo. Adapts automatically to Dark & Light palettes.")
                .fontSize(13)
                .bindTextColor(() => getTheme().textSecondary)
            )
            .child(
              div()
                .flexRow()
                .justifyEnd()
                .gap(8)
                .child(button("Close", () => { modalOpen.set(false); }, true, "btn-close-modal"))
            ),
          () => { modalOpen.set(false); },
          "dlg-showcase"
        )
      )
      .child(
        commandPalette(
          paletteOpen,
          commands,
          () => { paletteOpen.set(false); },
          "studio-palette"
        )
      )
      .child(toastHost(toast, "studio-toast"))
      .child(fpsOverlay("studio-fps"))
      .build();
  });

  console.log("ui-gallery finished");
  console.log("backend=" + stats.backend + " renderer=" + stats.renderer);
  console.log("frames=" + formatNumber(stats.frames) + " drawCalls=" + formatNumber(stats.drawCalls) + " instances=" + formatNumber(stats.instances));
}

runGalleryDemo();
