import {
  channelNew,
  channelSend,
  channelRecv,
  channelClose,
  channelDestroy,
  atomicIntNew,
  atomicIntAdd,
  atomicIntLoad,
  atomicIntDestroy,
} from "@tynel/sync";
import { taskGroupNew, taskGroupSpawn, taskGroupWait } from "@tynel/async";
import type { CancellationToken } from "@tynel/async";

async function run(): Promise<void> {
  const ch = channelNew<number>(2);
  const counter = atomicIntNew(0);
  const group = taskGroupNew(2);

  taskGroupSpawn(group, async (_tok: CancellationToken): Promise<void> => {
    atomicIntAdd(counter, 10);
    await channelSend(ch, 10);
    atomicIntAdd(counter, 20);
    await channelSend(ch, 20);
    channelClose(ch);
  });

  const r1 = await channelRecv(ch);
  if (r1.ok && r1.value !== undefined) {
    console.log("recv=" + (r1.value === 10 ? "10" : "bad"));
  }
  const r2 = await channelRecv(ch);
  if (r2.ok && r2.value !== undefined) {
    console.log("recv=" + (r2.value === 20 ? "20" : "bad"));
  }
  const r3 = await channelRecv(ch);
  console.log("closed=" + (r3.closed ? "true" : "false"));

  await taskGroupWait(group);
  console.log("atomic=" + (atomicIntLoad(counter) === 30 ? "30" : "bad"));

  channelDestroy(ch);
  atomicIntDestroy(counter);
}

await run();
