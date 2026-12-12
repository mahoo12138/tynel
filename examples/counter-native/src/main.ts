// examples/counter-native — 原生 macOS Metal/AppKit 交互计数器 Demo（零 any、零 as）
import { formatNumber } from "@tynel/text";
import {
  createBoolSignal, createNumberSignal, createStringMemo,
  div, text, rgba, button, toggleSwitch,
  WindowAppConfig, runWindowApp
} from "../../../packages/tynel-ui/src/index.ts";

function runCounterDemo(): void {
  const count = createNumberSignal(0);
  const step = createNumberSignal(1);
  const darkTheme = createBoolSignal(true);

  const countText = createStringMemo(() => formatNumber(count.get()));
  const detailText = createStringMemo(() => {
    const v = count.get();
    const s = step.get();
    const parity = v % 2 === 0 ? "Even" : "Odd";
    return "Step: " + formatNumber(s) + "  |  2x: " + formatNumber(v * 2) + "  |  " + parity;
  });

  const bgDark = rgba(13, 17, 23, 255);
  const bgSlate = rgba(22, 27, 38, 255);
  const cardDark = rgba(22, 27, 34, 255);
  const cardSlate = rgba(31, 41, 55, 255);

  const cfg = new WindowAppConfig(
    "Tynel Native Counter",
    460,
    340,
    bgDark,
    true
  );

  const stats = runWindowApp(cfg, (_winId) => {
    const cycleStep = (): void => {
      const cur = step.peek();
      if (cur === 1) {
        step.set(5);
      } else if (cur === 5) {
        step.set(10);
      } else {
        step.set(1);
      }
    };

    return div()
      .w(460)
      .h(340)
      .p(24)
      .flexCol()
      .itemsCenter()
      .justifyCenter()
      .bindBg(() => (darkTheme.get() ? bgDark : bgSlate))
      .child(
        div()
          .w(392)
          .p(24)
          .gap(18)
          .flexCol()
          .itemsCenter()
          .rounded(14)
          .squircle()
          .border(1, rgba(56, 68, 88, 255))
          .shadow(rgba(0, 0, 0, 140), 0, 12, 28, 0)
          .bindBg(() => (darkTheme.get() ? cardDark : cardSlate))
          .child(
            div()
              .w(344)
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .child(
                text("Tynel Native Counter")
                  .fontSize(18)
                  .textColor(rgba(248, 250, 252, 255))
              )
              .child(
                div()
                  .px(8)
                  .py(4)
                  .rounded(6)
                  .bg(rgba(30, 58, 138, 255))
                  .child(
                    text("Metal / Signals")
                      .fontSize(11)
                      .textColor(rgba(191, 219, 254, 255))
                  )
              )
          )
          .child(
            div()
              .w(344)
              .h(88)
              .rounded(10)
              .flexCol()
              .itemsCenter()
              .justifyCenter()
              .gap(4)
              .bg(rgba(15, 23, 42, 255))
              .border(1, rgba(51, 65, 85, 255))
              .child(
                text("")
                  .fontSize(38)
                  .textColor(rgba(96, 165, 250, 255))
                  .bindText(() => countText.get())
              )
              .child(
                text("")
                  .fontSize(12)
                  .textColor(rgba(148, 163, 184, 255))
                  .bindText(() => detailText.get())
              )
          )
          .child(
            div()
              .flexRow()
              .gap(10)
              .child(button("- Step", () => { count.set(count.peek() - step.peek()); }, false, "btn-dec"))
              .child(button("Reset", () => { count.set(0); }, false, "btn-reset"))
              .child(button("+ Step", () => { count.set(count.peek() + step.peek()); }, true, "btn-inc"))
          )
          .child(
            div()
              .w(344)
              .flexRow()
              .itemsCenter()
              .justifyBetween()
              .child(button("Cycle Step (1/5/10)", cycleStep, false, "btn-step"))
              .child(toggleSwitch(darkTheme, "Deep Dark", "sw-theme"))
          )
      )
      .build();
  });

  console.log("counter-native finished");
  console.log("backend=" + stats.backend + " renderer=" + stats.renderer);
  console.log("frames=" + formatNumber(stats.frames) + " drawCalls=" + formatNumber(stats.drawCalls) + " instances=" + formatNumber(stats.instances));
}

runCounterDemo();
