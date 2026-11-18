import {
  type List,
  listNew,
  listLen,
  listGet,
  listPush,
  listPop,
  listClear,
  listToArray,
  arrayConcat,
  arraySlice,
} from "@tynel/collections";

interface Entry {
  id: number;
  text: string;
  nums: List<number>;
  tags: string[];
}

function buildEntry(id: number): Entry {
  const nums: List<number> = listNew();
  listPush(nums, id);
  listPush(nums, id + 1);
  return {
    id: id,
    text: "row-" + "中文",
    nums: nums,
    tags: ["alpha", "beta"],
  };
}

function stress(): void {
  const keep: List<Entry> = listNew();
  const scratch: List<string> = listNew();
  let checksum = 0;
  let clearStep = 0;

  for (let i = 0; i < 600; i++) {
    listPush(scratch, "trash-1");
    listPush(scratch, "trash-2");
    listPush(scratch, "trash-3");
    const popped = listPop(scratch);
    checksum += popped.length;
    clearStep++;
    if (clearStep === 17) {
      clearStep = 0;
      listClear(scratch);
    }

    const e = buildEntry(i);
    listPush(keep, e);
    if (listLen(keep) > 32) {
      const stale = listPop(keep);
      checksum += stale.id;
    }

    const joined = arrayConcat(["x"], e.tags);
    const sliced = arraySlice(joined, 1, 3);
    checksum += sliced[0].length + sliced[1].length;
  }

  const finalArr = listToArray(keep);
  for (const item of finalArr) {
    checksum += item.id + item.text.length + listGet(item.nums, 1) + item.tags[0].length;
  }

  console.log(checksum);
}

stress();
