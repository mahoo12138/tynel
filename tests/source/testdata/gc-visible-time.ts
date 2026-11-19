import {
  DAY,
  HOUR,
  SECOND,
  formatUtcIso,
  fromUtcDateTime,
  monotonicMs,
  parseUtcIso,
  toUtcDateTime,
} from "@tynel/time";

function runStress(): number {
  let acc = 0;
  const start = monotonicMs();
  const base = 1795000000000;
  for (let i = 0; i < 600; i++) {
    const ts = base + i * (DAY + HOUR + SECOND) + (i - 300);
    const dtRes = toUtcDateTime(ts);
    const isoRes = formatUtcIso(ts);
    const parsed = parseUtcIso(isoRes.value);
    const rt = fromUtcDateTime(dtRes.value);
    if (dtRes.ok && isoRes.ok && parsed.ok && rt.ok && parsed.value === ts && rt.value === ts) {
      acc += isoRes.value.length + dtRes.value.month + dtRes.value.weekday;
    }
    const bad = toUtcDateTime(0 / 0);
    if (!bad.ok && bad.value.year === 0 && bad.error.length > 0) {
      acc += 1;
    }
  }
  const end = monotonicMs();
  if (end >= start && start >= 0) {
    acc += 7;
  }
  return acc;
}

console.log(runStress());
