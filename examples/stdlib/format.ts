import { PI, hypot, round } from "@tynel/math";
import { includes, slice, trim } from "@tynel/text";
import { listGet, listLen, listNew, listPush } from "@tynel/collections";
import type { List } from "@tynel/collections";
import { SEP, format, join, parse } from "@tynel/path";
import type { ParsedPath } from "@tynel/path";
import { DAY, SECOND, formatUtcIso, fromUtcDateTime, parseUtcIso, toUtcDateTime } from "@tynel/time";
import type { UtcDateTime } from "@tynel/time";

export function statusTag(ok: boolean): string {
  if (ok) {
    return "ok";
  }
  return "bad";
}

export function buildSummaryLines(rawName: string, isoInput: string): List<string> {
  const out: List<string> = listNew<string>();
  const clean = trim(rawName);
  const parsed: ParsedPath = parse(join(SEP + "tynel", clean));
  listPush(out, "math=" + statusTag(round(PI * 100) === 314 && hypot(3, 4) === 5));
  listPush(out, "text=" + statusTag(includes(slice(clean, 0, 6), "report")));
  listPush(out, "path=" + parsed.base + ":" + format(parsed));

  const ts = parseUtcIso(isoInput);
  const dtRes = toUtcDateTime(ts.value + DAY + 2 * SECOND);
  const dt: UtcDateTime = dtRes.value;
  const rt = fromUtcDateTime(dt);
  const iso = formatUtcIso(rt.value);
  const timeOk = ts.ok && dtRes.ok && rt.ok && iso.ok && dt.year === 2026 && dt.month === 11 && dt.day === 20;
  if (timeOk) {
    listPush(out, "time=" + iso.value);
  } else {
    listPush(out, "time=bad");
  }
  return out;
}

export function summaryCount(items: List<string>): number {
  return listLen(items);
}

export function summaryAt(items: List<string>, index: number): string {
  return listGet(items, index);
}
