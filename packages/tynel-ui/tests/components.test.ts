// Phase 5 纯 Tynel 组件库与无头 UITester 端到端测试套件（零 any、零 as）
import {
  assertEqualNumber, assertEqualString, assertEqualBool, assertTrue, assertFalse
} from "@tynel/test";
import { bytesLen } from "@tynel/bytes";
import { appClipboardWriteText, appClipboardReadText } from "@tynel/app";
import {
  createBoolSignal, createNumberSignal, createStringSignal,
  div, text, rgba, DIR_ROW, DIR_COL,
  getLastLayoutComputedCount,
  button, checkbox, toggleSwitch, slider, scrollView, modal, popover,
  badge, appBar, card, tabs, navigationRail, carousel,
  TableColumn, TableRow, dataTable,
  ToastController, toastHost,
  CommandItem, commandPalette,
  THEME_DARK, THEME_LIGHT, getTheme, setThemeMode, toggleThemeMode, isDarkTheme,
  BP_COMPACT, BP_MEDIUM, BP_EXPANDED,
  viewportBreakpoint, viewportBreakpointName, isCompact, isExpanded,
  responsiveNumber, responsiveGridItemWidth,
  BADGE_ACCENT, BADGE_SUCCESS, BADGE_WARNING,
  TextInputController, createTextInputWithController, textInputContextMenuHost,
  UITester,
  KEY_RETURN_MAC, KEY_SPACE_MAC, KEY_ESCAPE_MAC,
  KEY_BACKSPACE_MAC, KEY_DELETE_MAC, KEY_LEFT_MAC, KEY_RIGHT_MAC,
  KEY_A_MAC, KEY_C_MAC, KEY_V_MAC, KEY_X_MAC, KEY_Z_MAC,
  MOD_SHIFT, MOD_CMD
} from "../src/index.ts";

export function testButtonHoverClickKeyboardAndZeroRelayout(): void {
  let clicks = 0;
  const root = div()
    .p(20)
    .itemsStart()
    .child(
      button("Submit", () => {
        clicks = clicks + 1;
      }, true, "btn-submit")
    )
    .build();

  const tester = new UITester(root, 300, 120, rgba(15, 20, 30, 255));
  const btn = tester.findByTag("btn-submit");
  assertTrue(btn !== undefined);
  const bgIdle = btn !== undefined ? btn.style.paint.bgColor : 0;

  // Hover 仅改变 bgColor（markPaintDirty），绝不触发重新布局
  tester.hover("btn-submit");
  assertEqualNumber(getLastLayoutComputedCount(), 0);
  const bgHovered = btn !== undefined ? btn.style.paint.bgColor : 0;
  assertTrue(bgHovered !== bgIdle);

  // 点击触发回调并自动获得焦点
  tester.click("btn-submit");
  assertEqualNumber(clicks, 1);
  assertEqualString(tester.focusedTag(), "btn-submit");

  // 键盘回车与空格触发按钮
  tester.pressKey(KEY_RETURN_MAC, 0);
  tester.pressKey(KEY_SPACE_MAC, 0);
  assertEqualNumber(clicks, 3);

  tester.dispose();
}

export function testCheckboxSwitchAndSliderInteractions(): void {
  const agreed = createBoolSignal(false);
  const dark = createBoolSignal(true);
  const volume = createNumberSignal(20);

  const root = div()
    .p(16)
    .gap(12)
    .itemsStart()
    .child(checkbox(agreed, "Accept terms", "cb-agree"))
    .child(toggleSwitch(dark, "Dark mode", "sw-dark"))
    .child(slider(volume, 0, 100, 10, 200, "sl-vol"))
    .build();

  const tester = new UITester(root, 360, 200, rgba(15, 20, 30, 255));

  // Checkbox 点击与空格切换
  assertFalse(agreed.peek());
  tester.click("cb-agree");
  assertTrue(agreed.peek());
  tester.pressKey(KEY_SPACE_MAC, 0);
  assertFalse(agreed.peek());

  // Switch 点击切换
  assertTrue(dark.peek());
  tester.click("sw-dark");
  assertFalse(dark.peek());

  // Slider 点击中心（100 / 200 = 50%）+ 左右键步进（step = 10）
  tester.click("sl-vol");
  assertEqualNumber(volume.peek(), 50);
  tester.pressKey(KEY_RIGHT_MAC, 0);
  assertEqualNumber(volume.peek(), 60);
  tester.pressKey(KEY_LEFT_MAC, 0);
  tester.pressKey(KEY_LEFT_MAC, 0);
  assertEqualNumber(volume.peek(), 40);

  tester.dispose();
}

export function testScrollViewClamping(): void {
  const inner = div().w(200).h(500).bg(rgba(40, 50, 70, 255));
  const root = div()
    .p(10)
    .child(scrollView(120, 500, inner, "sv-main"))
    .build();

  const tester = new UITester(root, 260, 160, rgba(15, 20, 30, 255));
  const sv = tester.findByTag("sv-main");
  assertTrue(sv !== undefined);
  assertEqualNumber(sv !== undefined ? sv.scrollY : -1, 0);

  tester.scroll("sv-main", 150);
  assertEqualNumber(sv !== undefined ? sv.scrollY : -1, 150);

  // 超过最大可滚动距离（500 - 120 = 380）时精确钳制
  tester.scroll("sv-main", 1000);
  assertEqualNumber(sv !== undefined ? sv.scrollY : -1, 380);

  // 向上越界钳制为 0
  tester.scroll("sv-main", -999);
  assertEqualNumber(sv !== undefined ? sv.scrollY : -1, 0);

  tester.dispose();
}

export function testModalAndPopoverOpenDismissAndUnmount(): void {
  const modalOpen = createBoolSignal(false);
  const popOpen = createBoolSignal(false);
  let closeCalls = 0;

  const root = div()
    .w(400)
    .h(300)
    .child(
      button("Open Modal", () => {
        modalOpen.set(true);
      }, true, "btn-open")
    )
    .child(
      modal(
        modalOpen,
        "Confirm Action",
        () => div().child(text("Are you sure?").fontSize(14)),
        () => {
          closeCalls = closeCalls + 1;
          modalOpen.set(false);
        },
        "dlg-confirm"
      )
    )
    .child(
      popover(
        popOpen,
        40,
        60,
        180,
        () => div().child(text("Flyout Tip").fontSize(13)),
        () => {
          popOpen.set(false);
        },
        "pop-tip"
      )
    )
    .build();

  const tester = new UITester(root, 400, 300, rgba(15, 20, 30, 255));
  assertTrue(tester.findByTag("dlg-confirm") === undefined);

  // 点击按钮打开 Modal
  tester.click("btn-open");
  assertTrue(modalOpen.peek());
  assertTrue(tester.findByTag("dlg-confirm") !== undefined);

  // 点击对话框卡片内部不关闭（stopPropagation）
  tester.click("dlg-confirm-card");
  assertTrue(modalOpen.peek());
  assertEqualNumber(closeCalls, 0);

  // 点击左上角遮罩区域关闭 Modal 并卸载子树
  tester.clickAt(5, 5);
  assertFalse(modalOpen.peek());
  assertEqualNumber(closeCalls, 1);
  assertTrue(tester.findByTag("dlg-confirm") === undefined);

  // 重新打开并用 ESC 关闭
  modalOpen.set(true);
  tester.layout();
  const dlg = tester.findByTag("dlg-confirm");
  assertTrue(dlg !== undefined);
  tester.dispatcher.focus(dlg);
  tester.pressKey(KEY_ESCAPE_MAC, 0);
  assertFalse(modalOpen.peek());
  assertEqualNumber(closeCalls, 2);

  // Popover 打开与 ESC 关闭
  popOpen.set(true);
  tester.layout();
  const pop = tester.findByTag("pop-tip");
  assertTrue(pop !== undefined);
  tester.dispatcher.focus(pop);
  tester.pressKey(KEY_ESCAPE_MAC, 0);
  assertFalse(popOpen.peek());
  assertTrue(tester.findByTag("pop-tip") === undefined);

  tester.dispose();
}

export function testTextInputEditingUndoClipboardAndIme(): void {
  const val = createStringSignal("");
  const ctrl = new TextInputController(val, false);

  const root = div()
    .p(16)
    .itemsStart()
    .child(createTextInputWithController(ctrl, "Type here...", 260, 36, "ti-main"))
    .build();

  const tester = new UITester(root, 320, 100, rgba(15, 20, 30, 255));
  tester.click("ti-main");
  assertEqualString(tester.focusedTag(), "ti-main");

  // 1. 基础输入与退格/前删
  tester.typeText("Hello");
  assertEqualString(val.peek(), "Hello");
  tester.typeText(" World");
  assertEqualString(val.peek(), "Hello World");

  tester.pressKey(KEY_BACKSPACE_MAC, 0);
  assertEqualString(val.peek(), "Hello Worl");

  // 2. 撤销 / 重做（Cmd+Z / Cmd+Shift+Z）
  tester.pressKey(KEY_Z_MAC, MOD_CMD);
  assertEqualString(val.peek(), "Hello World");
  tester.pressKey(KEY_Z_MAC, MOD_CMD | MOD_SHIFT);
  assertEqualString(val.peek(), "Hello Worl");

  // 3. 光标移动 + Shift 选区 + 剪贴板复制/剪切/粘贴
  tester.pressKey(KEY_LEFT_MAC, MOD_SHIFT);
  tester.pressKey(KEY_LEFT_MAC, MOD_SHIFT);
  tester.pressKey(KEY_LEFT_MAC, MOD_SHIFT);
  tester.pressKey(KEY_LEFT_MAC, MOD_SHIFT);
  assertEqualString(ctrl.getSelectedText(), "Worl");

  appClipboardWriteText("");
  tester.pressKey(KEY_C_MAC, MOD_CMD);
  assertEqualString(appClipboardReadText(), "Worl");

  tester.pressKey(KEY_X_MAC, MOD_CMD);
  assertEqualString(val.peek(), "Hello ");
  tester.pressKey(KEY_V_MAC, MOD_CMD);
  assertEqualString(val.peek(), "Hello Worl");

  // 4. Cmd+A 全选 + Delete 删除
  tester.pressKey(KEY_A_MAC, MOD_CMD);
  tester.pressKey(KEY_DELETE_MAC, 0);
  assertEqualString(val.peek(), "");

  // 5. 中文 IME 预编辑（无方括号、原生下划线 + 组合态按键不误删已提交文本）→ 更新 → 上屏闭环
  tester.typeText("故事");
  tester.imePreedit("ni", 0, 2);
  assertEqualString(ctrl.preedit.peek(), "ni");
  assertEqualString(ctrl.getDisplayText(), "故事ni");
  assertEqualString(val.peek(), "故事");

  const underline = tester.findByTag("ti-main-preedit-underline");
  assertTrue(underline !== undefined);
  assertTrue(underline !== undefined ? underline.style.visible : false);

  // 组合态期间按 Backspace 不应删除已提交的“故事”
  tester.pressKey(KEY_BACKSPACE_MAC, 0);
  assertEqualString(val.peek(), "故事");

  tester.imePreedit("nihao", 0, 5);
  assertEqualString(ctrl.getDisplayText(), "故事nihao");

  tester.imeCommit("你好世界");
  assertEqualString(ctrl.preedit.peek(), "");
  assertEqualString(val.peek(), "故事你好世界");
  assertEqualString(ctrl.getDisplayText(), "故事你好世界");
  assertFalse(underline !== undefined ? underline.style.visible : true);

  // 6. 光标可见性（聚焦可见）与选区高亮（Cmd+A 可见）
  const caret = tester.findByTag("ti-main-caret");
  assertTrue(caret !== undefined);
  assertTrue(caret !== undefined ? caret.style.visible : false);

  assertTrue(tester.findByTag("ti-main-selection") === undefined);
  tester.pressKey(KEY_A_MAC, MOD_CMD);
  const selBar = tester.findByTag("ti-main-selection");
  assertTrue(selBar !== undefined);
  assertTrue(selBar !== undefined ? selBar.style.visible : false);

  tester.dispose();
}

export function testTextInputRightClickContextMenu(): void {
  const val = createStringSignal("Tynel Native");
  const ctrl = new TextInputController(val, false);

  const root = div()
    .w(400)
    .h(260)
    .p(16)
    .itemsStart()
    .child(createTextInputWithController(ctrl, "Type...", 260, 36, "ti-ctx"))
    .child(textInputContextMenuHost())
    .build();

  const tester = new UITester(root, 400, 260, rgba(15, 20, 30, 255));
  assertTrue(tester.findByTag("ti-ctx-menu") === undefined);

  // 右键点击输入框弹出上下文菜单
  tester.dispatcher.dispatchMouseDown(50, 30, 2);
  tester.dispatcher.dispatchMouseUp(50, 30, 2);
  tester.layout();
  assertTrue(tester.findByTag("ti-ctx-menu") !== undefined);

  // 点击右键菜单中的 Select All：必须保持输入框聚焦且选区高亮可见
  tester.click("ti-ctx-select-all");
  assertEqualString(ctrl.getSelectedText(), "Tynel Native");
  assertEqualString(tester.focusedTag(), "ti-ctx");
  assertTrue(ctrl.focused.peek());
  assertTrue(tester.findByTag("ti-ctx-selection") !== undefined);
  assertTrue(tester.findByTag("ti-ctx-menu") === undefined);

  // 单行输入框粘贴含换行符的超长文本时自动去除换行并触发水平滚动防溢出
  appClipboardWriteText("./dist/ui-gallery-demo\n./dist/ui-gallery-demo\n./dist/ui-gallery-demo");
  tester.dispatcher.dispatchMouseDown(50, 30, 2);
  tester.dispatcher.dispatchMouseUp(50, 30, 2);
  tester.layout();
  tester.click("ti-ctx-paste");
  assertEqualString(val.peek(), "./dist/ui-gallery-demo ./dist/ui-gallery-demo ./dist/ui-gallery-demo");
  assertTrue(ctrl.scrollOffsetX.peek() > 0);
  assertTrue(ctrl.focused.peek());

  // 再次右键全选并 Copy，验证剪贴板写入
  appClipboardWriteText("");
  tester.dispatcher.dispatchMouseDown(50, 30, 2);
  tester.dispatcher.dispatchMouseUp(50, 30, 2);
  tester.layout();
  tester.click("ti-ctx-select-all");
  tester.dispatcher.dispatchMouseDown(50, 30, 2);
  tester.dispatcher.dispatchMouseUp(50, 30, 2);
  tester.layout();
  tester.click("ti-ctx-copy");
  assertEqualString(appClipboardReadText(), "./dist/ui-gallery-demo ./dist/ui-gallery-demo ./dist/ui-gallery-demo");
  assertTrue(tester.findByTag("ti-ctx-menu") === undefined);

  tester.dispose();
}

export function testTesterOffscreenRenderWithComponents(): void {
  const checked = createBoolSignal(true);
  const val = createStringSignal("Tynel UI 你好");
  const ctrl = new TextInputController(val, false);

  const root = div()
    .p(16)
    .gap(12)
    .itemsStart()
    .child(button("Primary", () => {}, true, "btn-1"))
    .child(checkbox(checked, "Enabled", "cb-1"))
    .child(createTextInputWithController(ctrl, "", 220, 36, "ti-1"))
    .build();

  const tester = new UITester(root, 320, 180, rgba(15, 20, 30, 255));
  const pixels = tester.renderOffscreen();
  assertEqualNumber(bytesLen(pixels), 320 * 180 * 4);

  // 背景像素 (4, 4) 应为 clearColor (15, 20, 30) 的 BGRA8Unorm
  assertEqualNumber(tester.pixelChannel(pixels, 4, 4, 0), 30);
  assertEqualNumber(tester.pixelChannel(pixels, 4, 4, 1), 20);
  assertEqualNumber(tester.pixelChannel(pixels, 4, 4, 2), 15);

  // Primary 按钮内部非文字区域 (22, 22) 应为蓝色 (37, 99, 235) 的 BGRA8Unorm
  assertEqualNumber(tester.pixelChannel(pixels, 22, 22, 0), 235);
  assertEqualNumber(tester.pixelChannel(pixels, 22, 22, 1), 99);
  assertEqualNumber(tester.pixelChannel(pixels, 22, 22, 2), 37);

  tester.dispose();
}

export function testAppBarCardTabsNavigationAndCarousel(): void {
  const navIdx = createNumberSignal(0);
  const tabIdx = createNumberSignal(0);
  const slideIdx = createNumberSignal(0);

  const root = div()
    .w(800)
    .h(560)
    .p(12)
    .gap(12)
    .flexCol()
    .child(
      appBar(
        "Tynel Studio",
        "Native Design System",
        776,
        badge("darwin/arm64", BADGE_ACCENT),
        "ab-main"
      )
    )
    .child(
      div()
        .flexRow()
        .gap(12)
        .child(
          navigationRail(
            navIdx,
            "SECTIONS",
            ["Overview", "Controls", "Tokens"],
            180,
            "nav-main"
          )
        )
        .child(
          div()
            .flexCol()
            .gap(12)
            .child(tabs(tabIdx, ["Buttons", "Inputs", "Sliders"], "tabs-main"))
            .child(
              card(
                "System Card",
                "Squircle elevation container",
                "Live",
                BADGE_SUCCESS,
                560,
                carousel(
                  slideIdx,
                  3,
                  528,
                  120,
                  (idx) => div()
                    .w(528)
                    .h(120)
                    .p(12)
                    .tag("slide-" + (idx === 0 ? "0" : (idx === 1 ? "1" : "2")))
                    .child(text("Slide").fontSize(14)),
                  "car-main"
                ),
                "card-main"
              )
            )
        )
    )
    .build();

  const tester = new UITester(root, 800, 560, rgba(10, 12, 16, 255));

  // AppBar & Card 正常挂载
  assertTrue(tester.findByTag("ab-main") !== undefined);
  assertTrue(tester.findByTag("card-main") !== undefined);

  // NavigationRail 点击切换选中项
  assertEqualNumber(navIdx.peek(), 0);
  tester.click("nav-main-1");
  assertEqualNumber(navIdx.peek(), 1);
  tester.click("nav-main-2");
  assertEqualNumber(navIdx.peek(), 2);

  // Tabs 点击切换选项卡
  assertEqualNumber(tabIdx.peek(), 0);
  tester.click("tabs-main-2");
  assertEqualNumber(tabIdx.peek(), 2);
  tester.click("tabs-main-1");
  assertEqualNumber(tabIdx.peek(), 1);

  // Carousel 初始渲染第 0 页，Next / Prev 闭环循环 + 圆点直达
  assertEqualNumber(slideIdx.peek(), 0);
  assertTrue(tester.findByTag("slide-0") !== undefined);
  assertTrue(tester.findByTag("slide-1") === undefined);

  tester.click("car-main-next");
  assertEqualNumber(slideIdx.peek(), 1);
  assertTrue(tester.findByTag("slide-1") !== undefined);
  assertTrue(tester.findByTag("slide-0") === undefined);

  tester.click("car-main-dot-2");
  assertEqualNumber(slideIdx.peek(), 2);
  assertTrue(tester.findByTag("slide-2") !== undefined);

  // 第 2 页点击 Next 循环回到第 0 页
  tester.click("car-main-next");
  assertEqualNumber(slideIdx.peek(), 0);
  assertTrue(tester.findByTag("slide-0") !== undefined);

  // 第 0 页点击 Prev 循环跳至末页第 2 页
  tester.click("car-main-prev");
  assertEqualNumber(slideIdx.peek(), 2);
  assertTrue(tester.findByTag("slide-2") !== undefined);

  tester.dispose();
}

export function testLightDarkThemeSystemLiveSwitch(): void {
  setThemeMode(THEME_DARK);

  const root = div()
    .w(400)
    .h(200)
    .p(16)
    .gap(12)
    .bindBg(() => getTheme().bgCanvas)
    .tag("theme-root")
    .child(card("Theme Card", "Subtitle", "Live", BADGE_ACCENT, 360, button("Switch", () => { toggleThemeMode(); }, false, "btn-sw"), "theme-card"))
    .build();

  const tester = new UITester(root, 400, 200, getTheme().bgCanvas);
  const rootNode = tester.findByTag("theme-root");
  const cardNode = tester.findByTag("theme-card");
  assertTrue(rootNode !== undefined);
  assertTrue(cardNode !== undefined);

  assertTrue(isDarkTheme());
  const darkRootBg = rootNode !== undefined ? rootNode.style.paint.bgColor : 0;
  const darkCardBg = cardNode !== undefined ? cardNode.style.paint.bgColor : 0;

  // 切换到亮色主题：背景与卡片色即时更新，且仅标脏绘制（零重排）
  tester.click("btn-sw");
  assertFalse(isDarkTheme());
  assertEqualNumber(getLastLayoutComputedCount(), 0);
  const lightRootBg = rootNode !== undefined ? rootNode.style.paint.bgColor : 0;
  const lightCardBg = cardNode !== undefined ? cardNode.style.paint.bgColor : 0;
  assertTrue(lightRootBg !== darkRootBg);
  assertTrue(lightCardBg !== darkCardBg);

  // 还原暗色主题避免影响其他测试
  setThemeMode(THEME_DARK);
  assertTrue(isDarkTheme());
  tester.dispose();
}

export function testResponsiveViewportBreakpointsAndReflow(): void {
  const root = div()
    .w(1100)
    .h(600)
    .gap(12)
    .tag("resp-box")
    .bindDirection(() => (isExpanded() ? DIR_ROW : DIR_COL))
    .child(
      div()
        .h(80)
        .tag("resp-col")
        .bindWidth(() => responsiveNumber(280, 420, 520))
    )
    .build();

  const tester = new UITester(root, 1100, 600, rgba(10, 12, 16, 255));
  assertEqualNumber(viewportBreakpoint(), BP_EXPANDED);
  assertEqualString(viewportBreakpointName(), "expanded");
  const box = tester.findByTag("resp-box");
  const col = tester.findByTag("resp-col");
  assertEqualNumber(box !== undefined ? box.style.direction : -1, DIR_ROW);
  assertEqualNumber(col !== undefined ? col.layout.width : -1, 520);
  assertEqualNumber(responsiveGridItemWidth(800, 3, 14), 257);

  // 缩放到 Medium 断点（820px）
  tester.resize(820, 600);
  assertEqualNumber(viewportBreakpoint(), BP_MEDIUM);
  assertEqualString(viewportBreakpointName(), "medium");
  assertEqualNumber(box !== undefined ? box.style.direction : -1, DIR_COL);
  assertEqualNumber(col !== undefined ? col.layout.width : -1, 420);

  // 缩放到 Compact 断点（600px）
  tester.resize(600, 600);
  assertEqualNumber(viewportBreakpoint(), BP_COMPACT);
  assertTrue(isCompact());
  assertEqualString(viewportBreakpointName(), "compact");
  assertEqualNumber(col !== undefined ? col.layout.width : -1, 280);

  tester.dispose();
}

export function testDataTableToastAndCommandPalette(): void {
  const selectedRow = createNumberSignal(0);
  const paletteOpen = createBoolSignal(false);
  const toast = new ToastController();
  let cmdRan = 0;

  const cols: TableColumn[] = [
    new TableColumn("NAME", 160),
    new TableColumn("STATUS", 120)
  ];
  const rows: TableRow[] = [
    new TableRow(["Metal", "Ready"], BADGE_SUCCESS),
    new TableRow(["IME", "Active"], BADGE_WARNING)
  ];
  const commands: CommandItem[] = [
    new CommandItem("run", "Run Diagnostics", "System", "R", () => {
      cmdRan = cmdRan + 1;
      toast.show("Diagnostics", "All checks green", BADGE_SUCCESS);
    }),
    new CommandItem("other", "Reset Layout", "View", "L", () => {
      cmdRan = cmdRan + 10;
    })
  ];

  const root = div()
    .w(600)
    .h(460)
    .p(16)
    .gap(12)
    .flexCol()
    .child(dataTable(cols, rows, selectedRow, 320, "tbl-test"))
    .child(button("Open Palette", () => { paletteOpen.set(true); }, true, "btn-open-pal"))
    .child(commandPalette(paletteOpen, commands, () => { paletteOpen.set(false); }, "pal-test"))
    .child(toastHost(toast, "toast-test"))
    .build();

  const tester = new UITester(root, 600, 460, rgba(10, 12, 16, 255));

  // 1. DataTable 点击切换选中行
  assertEqualNumber(selectedRow.peek(), 0);
  tester.click("tbl-test-row-1");
  assertEqualNumber(selectedRow.peek(), 1);

  // 2. CommandPalette 打开、搜索过滤并执行命令触发 Toast
  assertTrue(tester.findByTag("pal-test") === undefined);
  tester.click("btn-open-pal");
  assertTrue(tester.findByTag("pal-test") !== undefined);
  assertTrue(tester.findByTag("pal-test-item-run") !== undefined);
  assertTrue(tester.findByTag("pal-test-item-other") !== undefined);

  // 输入关键词 "diag" 过滤仅保留 Run Diagnostics
  tester.click("pal-test-search");
  tester.typeText("diag");
  assertTrue(tester.findByTag("pal-test-item-run") !== undefined);
  assertTrue(tester.findByTag("pal-test-item-other") === undefined);

  // 点击命令项：执行回调、关闭面板并弹出 Toast
  tester.click("pal-test-item-run");
  assertEqualNumber(cmdRan, 1);
  assertFalse(paletteOpen.peek());
  assertTrue(tester.findByTag("toast-test") !== undefined);

  // 3. 点击 Toast 关闭按钮卸载通知
  tester.click("toast-test-close");
  assertFalse(toast.visible.peek());
  assertTrue(tester.findByTag("toast-test") === undefined);

  tester.dispose();
}

export function testPointerEventsPassthroughAndNonBlockingToast(): void {
  const toast = new ToastController();
  let pageClicks = 0;
  let ignoredClicks = 0;

  const root = div()
    .w(600)
    .h(400)
    .p(20)
    .gap(12)
    .flexCol()
    .itemsStart()
    .child(
      button("Page Action", () => {
        pageClicks = pageClicks + 1;
      }, true, "btn-under-toast")
    )
    .child(
      div()
        .absolute()
        .left(0)
        .top(0)
        .w(240)
        .h(120)
        .ignorePointer()
        .onClick((_ev) => {
          ignoredClicks = ignoredClicks + 1;
        })
    )
    .child(toastHost(toast, "toast-nb"))
    .build();

  const tester = new UITester(root, 600, 400, rgba(10, 12, 16, 255));

  // 弹出 Toast 后，点击页面上的按钮必须正常穿透触发，不能被全屏 Toast 浮层拦截
  toast.show("Theme Switched", "Non-blocking floating toast", BADGE_ACCENT);
  tester.layout();
  assertTrue(tester.findByTag("toast-nb") !== undefined);

  tester.click("btn-under-toast");
  assertEqualNumber(pageClicks, 1);
  assertEqualNumber(ignoredClicks, 0);
  // Toast 依然保持显示，直到用户点击关闭按钮
  assertTrue(toast.visible.peek());

  tester.click("toast-nb-close");
  assertFalse(toast.visible.peek());
  assertTrue(tester.findByTag("toast-nb") === undefined);

  tester.dispose();
}
