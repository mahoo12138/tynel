import {
  sleep,
  taskAwait,
  taskGroupNew,
  taskGroupSpawn,
  taskGroupWait,
  taskSpawn,
} from "@tynel/async";
import type { CancellationToken } from "@tynel/async";
import {
  channelCap,
  channelClose,
  channelIsClosed,
  channelLen,
  channelNew,
  channelRecv,
  channelSend,
  channelTryRecv,
  channelTrySend,
} from "@tynel/sync";
import type { Channel, ChannelRecv } from "@tynel/sync";

interface Msg {
  id: number;
  tag: string;
}

async function runAll(): Promise<void> {
  // 1. 有界缓冲通道：trySend / len / cap / close / FIFO 排空 / tryRecv
  const ch1: Channel<number> = channelNew<number>(2);
  console.log("cap:" + (channelCap(ch1) === 2 ? "2" : "bad") + ":len0:" + (channelLen(ch1) === 0 ? "0" : "bad"));
  const s1 = channelTrySend(ch1, 10);
  const s2 = channelTrySend(ch1, 20);
  const s3 = channelTrySend(ch1, 30);
  console.log("trysend:" + (s1 && s2 && !s3 ? "ok" : "bad") + ":len2:" + (channelLen(ch1) === 2 ? "2" : "bad"));

  channelClose(ch1);
  channelClose(ch1); // 幂等
  const r1: ChannelRecv<number> = await channelRecv(ch1);
  const r2: ChannelRecv<number> = channelTryRecv(ch1);
  const r3: ChannelRecv<number> = await channelRecv(ch1);
  const v1 = r1.value ?? -1;
  const v2 = r2.value ?? -1;
  console.log("drain:" + (r1.ok && !r1.closed && v1 === 10 ? "10" : "bad") + ":" + (r2.ok && !r2.closed && v2 === 20 ? "20" : "bad") + ":" + (!r3.ok && r3.closed ? "eof" : "bad"));

  // 向已关闭通道发送（异步与非阻塞）均返回受控 Error
  try {
    await channelSend(ch1, 99);
    console.log("send-closed:unexpected");
  } catch (e) {
    console.log("send-closed:" + e.name);
  }
  try {
    channelTrySend(ch1, 99);
    console.log("trysend-closed:unexpected");
  } catch (e) {
    console.log("trysend-closed:" + e.name);
  }

  // 2. 无缓冲通道（capacity = 0）：多生产者 / 单消费者交会 + 泛型对象载荷
  const ch2: Channel<Msg> = channelNew<Msg>(0);
  const emptyCheck = channelTryRecv(ch2);
  console.log("empty:" + (!emptyCheck.ok && !emptyCheck.closed && !channelIsClosed(ch2) ? "open-empty" : "bad"));

  const producer = taskSpawn(async (_tok: CancellationToken): Promise<void> => {
    await channelSend(ch2, { id: 1, tag: "a" });
    await channelSend(ch2, { id: 2, tag: "b" });
    await channelSend(ch2, { id: 3, tag: "c" });
    channelClose(ch2);
  });

  let sum = 0;
  let tags = "";
  while (true) {
    const item = await channelRecv(ch2);
    if (!item.ok) {
      break;
    }
    if (item.value !== undefined) {
      sum += item.value.id;
      tags += item.value.tag;
    }
  }
  await taskAwait(producer);
  console.log("unbuf:" + (sum === 6 ? "6" : "bad") + ":" + tags);

  // 3. TaskGroup + Channel 并发流水线
  const pipe = channelNew<number>(4);
  const g = taskGroupNew(0);
  taskGroupSpawn(g, async (_tok: CancellationToken): Promise<void> => {
    for (let i = 1; i <= 5; i++) {
      await channelSend(pipe, i * 10);
    }
    channelClose(pipe);
  });
  let total = 0;
  taskGroupSpawn(g, async (_tok: CancellationToken): Promise<void> => {
    while (true) {
      const r = await channelRecv(pipe);
      if (!r.ok) {
        break;
      }
      if (r.value !== undefined) {
        total += r.value;
      }
    }
  });
  await taskGroupWait(g);
  console.log("pipe:" + (total === 150 ? "150" : "bad"));

  // 4. 阻塞中的发送者在通道关闭时被安全唤醒并拒绝（无 panic）
  const ch3 = channelNew<string>(0);
  const closer = taskSpawn(async (_tok: CancellationToken): Promise<void> => {
    await sleep(15);
    channelClose(ch3);
  });
  try {
    await channelSend(ch3, "blocked");
    console.log("wake-send:unexpected");
  } catch (e) {
    console.log("wake-send:" + e.name);
  }
  await taskAwait(closer);

  // 5. 非法容量抛 RangeError
  try {
    channelNew<number>(-1);
    console.log("bad-cap:unexpected");
  } catch (e) {
    console.log("bad-cap:" + e.name);
  }
}

await runAll();
