import {
  DAY,
  HOUR,
  MILLISECOND,
  MINUTE,
  SECOND,
  formatUtcIso,
  fromUtcDateTime,
  parseUtcIso,
  toUtcDateTime,
} from "@tynel/time";
import type { TimeResult, UtcDateTime } from "@tynel/time";

console.log(MILLISECOND);
console.log(SECOND);
console.log(MINUTE);
console.log(HOUR / SECOND);
console.log(DAY / HOUR);
console.log(HOUR === 3600000);
console.log(DAY === 86400000);

function printDt(res: TimeResult<UtcDateTime>): void {
  console.log(res.ok);
  console.log(res.value.year);
  console.log(res.value.month);
  console.log(res.value.day);
  console.log(res.value.hour);
  console.log(res.value.minute);
  console.log(res.value.second);
  console.log(res.value.millisecond);
  console.log(res.value.weekday);
}

printDt(toUtcDateTime(0));
console.log(formatUtcIso(0).value);

printDt(toUtcDateTime(-1));
console.log(formatUtcIso(-1).value);

console.log(formatUtcIso(1000.9).value);
console.log(formatUtcIso(-0.9).value);
console.log(formatUtcIso(-1000.9).value);

console.log(formatUtcIso(-62167219200000).value);
console.log(formatUtcIso(253402300799999).value);

const nanDt = toUtcDateTime(0 / 0);
console.log(!nanDt.ok && nanDt.value.year === 0 && nanDt.error.length > 0);
const infDt = toUtcDateTime(1 / 0);
console.log(!infDt.ok && infDt.value.month === 0);
console.log(!toUtcDateTime(-62167219200001).ok);
console.log(!toUtcDateTime(253402300800000).ok);
const nanIso = formatUtcIso(0 / 0);
console.log(!nanIso.ok && nanIso.value === "" && nanIso.error.length > 0);

const p1 = parseUtcIso("2026-11-19T17:05:06.789+08:00");
console.log(p1.ok);
console.log(formatUtcIso(p1.value).value);

const p2 = parseUtcIso("2026-11-19T04:05:06.5-05:00");
console.log(p2.ok);
console.log(formatUtcIso(p2.value).value);

const p3 = parseUtcIso("2026-11-19T09:05:06.05Z");
console.log(p3.ok);
console.log(formatUtcIso(p3.value).value);

const p4 = parseUtcIso("2026-11-19T09:05:06.123999Z");
console.log(p4.ok);
console.log(formatUtcIso(p4.value).value);

const p5 = parseUtcIso("2026-11-19T09:05:06Z");
console.log(p5.ok);
console.log(formatUtcIso(p5.value).value);

console.log(parseUtcIso("2024-02-29T00:00:00Z").ok);
console.log(parseUtcIso("2000-02-29T00:00:00Z").ok);
console.log(parseUtcIso("0000-02-29T00:00:00Z").ok);
console.log(parseUtcIso("2026-02-29T00:00:00Z").ok);
console.log(parseUtcIso("1900-02-29T00:00:00Z").ok);

console.log(parseUtcIso("").ok);
console.log(parseUtcIso(" 2026-11-19T00:00:00Z").ok);
console.log(parseUtcIso("2026-11-19").ok);
console.log(parseUtcIso("2026-11-19T00:00:00").ok);
console.log(parseUtcIso("2026-11-19T00:00:00.Z").ok);
console.log(parseUtcIso("2026-11-19T24:00:00Z").ok);
console.log(parseUtcIso("0000-01-01T00:00:00+01:00").ok);
console.log(parseUtcIso("9999-12-31T23:59:59-01:00").ok);

const shifted = p1.value + 2 * DAY + 3 * HOUR + 4 * MINUTE + 5 * SECOND + 6 * MILLISECOND;
const shiftedDt = toUtcDateTime(shifted);
printDt(shiftedDt);
const rt = fromUtcDateTime(shiftedDt.value);
console.log(rt.ok && rt.value === shifted);

const manual = fromUtcDateTime({
  year: 2026,
  month: 11,
  day: 19,
  hour: 9,
  minute: 5,
  second: 6,
  millisecond: 789,
  weekday: 99,
});
console.log(manual.ok && manual.value === p1.value);

console.log(
  fromUtcDateTime({
    year: 2026,
    month: 2,
    day: 29,
    hour: 0,
    minute: 0,
    second: 0,
    millisecond: 0,
    weekday: 0,
  }).ok,
);
console.log(
  fromUtcDateTime({
    year: 2026,
    month: 4,
    day: 31,
    hour: 0,
    minute: 0,
    second: 0,
    millisecond: 0,
    weekday: 0,
  }).ok,
);
console.log(
  fromUtcDateTime({
    year: 2026,
    month: 13,
    day: 1,
    hour: 0,
    minute: 0,
    second: 0,
    millisecond: 0,
    weekday: 0,
  }).ok,
);
console.log(
  fromUtcDateTime({
    year: 2026,
    month: 1,
    day: 1,
    hour: 24,
    minute: 0,
    second: 0,
    millisecond: 0,
    weekday: 0,
  }).ok,
);
console.log(
  fromUtcDateTime({
    year: 2026.5,
    month: 1,
    day: 1,
    hour: 0,
    minute: 0,
    second: 0,
    millisecond: 0,
    weekday: 0,
  }).ok,
);

function traceIso(s: string): string {
  console.log("arg:" + s);
  return s;
}
console.log(formatUtcIso(parseUtcIso(traceIso("2026-01-02T03:04:05.006Z")).value).value);
