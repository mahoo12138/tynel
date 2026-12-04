import type { Channel, ChannelRecv, SelectCase } from "@tynel/sync";
import {
  channelClose,
  channelNew,
  channelRecv,
  channelSend,
  channelTryRecv,
  selectRecv,
  selectSend,
  selectTimeout,
  selectTry,
  selectWait,
} from "@tynel/sync";
import { sleep, taskAwait, taskSpawn } from "@tynel/async";
import { writeStdoutLine } from "@tynel/io";
import { formatNumber } from "@tynel/text";

async function run(): Promise<void> {
  // 1. selectTry: 无就绪分支返回 -1
  const numCh: Channel<number> = channelNew<number>(1);
  const strCh: Channel<string> = channelNew<string>(0);

  const tryNone = selectTry([
    selectRecv<number>(numCh, (_r: ChannelRecv<number>): void => {}),
    selectRecv<string>(strCh, (_r: ChannelRecv<string>): void => {}),
  ]);
  writeStdoutLine("try-none:" + formatNumber(tryNone));

  // 2. selectTry: 命中就绪发送分支并执行回调
  let sentMark = false;
  const trySendIdx = selectTry([
    selectRecv<string>(strCh, (_r: ChannelRecv<string>): void => {}),
    selectSend<number>(numCh, 42, (): void => {
      sentMark = true;
    }),
  ]);
  const drained = channelTryRecv<number>(numCh);
  const drainedVal = drained.ok && drained.value !== undefined ? drained.value : -1;
  writeStdoutLine(
    "try-send:" +
      formatNumber(trySendIdx) +
      ":" +
      (sentMark ? "yes" : "no") +
      ":" +
      formatNumber(drainedVal),
  );

  // 3. selectWait: 异构 Channel<number> / Channel<string> 异步接收
  let gotTag = "";
  const producer = taskSpawn<void>(async (_tok): Promise<void> => {
    await sleep(15);
    await channelSend<string>(strCh, "hello-select");
  });
  const waitCases: SelectCase[] = [
    selectRecv<number>(numCh, (r: ChannelRecv<number>): void => {
      if (r.ok && r.value !== undefined) {
        gotTag = "num:" + formatNumber(r.value);
      }
    }),
    selectRecv<string>(strCh, (r: ChannelRecv<string>): void => {
      if (r.ok && r.value !== undefined) {
        gotTag = "str:" + r.value;
      }
    }),
    selectTimeout(500, (): void => {
      gotTag = "timeout";
    }),
  ];
  const waitIdx = await selectWait(waitCases);
  await taskAwait<void>(producer);
  writeStdoutLine("wait-het:" + formatNumber(waitIdx) + ":" + gotTag);

  // 4. selectWait: 无缓冲通道 selectSend 交会
  const unbuf: Channel<number> = channelNew<number>(0);
  const consumer = taskSpawn<number>(async (_tok): Promise<number> => {
    await sleep(15);
    const r = await channelRecv<number>(unbuf);
    if (r.ok && r.value !== undefined) {
      return r.value;
    }
    return -1;
  });
  let sendAck = false;
  const sendIdx = await selectWait([
    selectSend<number>(unbuf, 99, (): void => {
      sendAck = true;
    }),
    selectTimeout(500, (): void => {}),
  ]);
  const consumed = await taskAwait<number>(consumer);
  writeStdoutLine(
    "wait-send:" +
      formatNumber(sendIdx) +
      ":" +
      (sendAck ? "ok" : "no") +
      ":" +
      formatNumber(consumed),
  );

  // 5. selectWait: 超时分支命中
  let timedOut = false;
  const timeoutIdx = await selectWait([
    selectRecv<number>(numCh, (_r: ChannelRecv<number>): void => {}),
    selectTimeout(15, (): void => {
      timedOut = true;
    }),
  ]);
  writeStdoutLine("wait-timeout:" + formatNumber(timeoutIdx) + ":" + (timedOut ? "yes" : "no"));

  // 6. selectWait: 已关闭通道立即返回 closed=true
  channelClose<number>(numCh);
  let closedFlag = false;
  const closedIdx = await selectWait([
    selectRecv<number>(numCh, (r: ChannelRecv<number>): void => {
      closedFlag = !r.ok && r.closed;
    }),
    selectTimeout(500, (): void => {}),
  ]);
  writeStdoutLine("wait-closed:" + formatNumber(closedIdx) + ":" + (closedFlag ? "eof" : "bad"));

  // 7. selectWait([]): 空分支数组拒绝 RangeError
  try {
    await selectWait([]);
    writeStdoutLine("empty:bad");
  } catch (e) {
    writeStdoutLine("empty:" + e.name);
  }
}

await run();
