import {
  listNew,
  listPush,
  listGet,
  listLen,
  listReverse,
  listSlice,
  listExtend,
  listSort,
  arraySort,
  mapNew,
  mapSet,
  mapGet,
  mapDelete,
  mapSize,
  mapClear,
  mapValues,
  setNew,
  setAdd,
  setDelete,
  setSize,
  setValues,
} from "@tynel/collections";

interface Entry {
  id: number;
  label: string;
}

function runStress(): number {
  let total = 0;
  for (let round = 0; round < 30; round++) {
    const m = mapNew<string, Entry>();
    const s = setNew<string>();
    const l = listNew<Entry>();

    for (let i = 0; i < 40; i++) {
      const k = `k-${round}-${i}`;
      const e: Entry = { id: (i * 7 + round) % 13, label: `v-${round}-${i}` };
      mapSet(m, k, e);
      setAdd(s, k);
      listPush(l, e);
    }

    // 删除一半条目，触发 clear 槽位释放
    for (let i = 0; i < 20; i++) {
      const k = `k-${round}-${i * 2}`;
      mapDelete(m, k);
      setDelete(s, k);
    }

    total += mapSize(m) + setSize(s);
    const vals = mapValues(m);
    for (let i = 0; i < vals.length; i++) {
      total += vals[i].id + vals[i].label.length;
    }
    const sks = setValues(s);
    for (let i = 0; i < sks.length; i++) {
      const got = mapGet(m, sks[i]);
      if (got !== undefined) {
        total += got.id;
      }
    }

    const bias = round % 2 === 0 ? 1 : -1;
    listSort(l, (a: Entry, b: Entry): number => (a.id - b.id) * bias);
    const sub = listSlice(l, 5, 25);
    listReverse(sub);
    listExtend(sub, vals);
    const sortedVals = arraySort(vals, (a: Entry, b: Entry): number => a.id - b.id);
    total += listLen(sub) + listGet(sub, 0).id + sortedVals[0].id;

    mapClear(m);
    total += mapSize(m);
  }
  return total;
}

console.log(runStress());
