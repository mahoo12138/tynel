import { assertEqualNumber, assertEqualString, assertTrue } from "@tynel/test";
import { mapGet } from "@tynel/collections";
import { join } from "@tynel/text";
import { parseLogLine, LogParseError } from "../src/parser.ts";
import { analyzeLogText, formatReportJson } from "../src/stats.ts";

export function testParseValidLine(): void {
  const entry = parseLogLine("2026-12-03 10:00:01 INFO auth-api 12.5ms login ok", 1);
  assertEqualString(entry.level, "INFO");
  assertEqualString(entry.service, "auth-api");
  assertEqualNumber(entry.latencyMs, 12.5);
  assertEqualString(entry.message, "login ok");
}

export function testParseMalformedThrowsLogParseError(): void {
  let caught = false;
  let lineNo = 0;
  try {
    parseLogLine("corrupted line without fields", 7);
  } catch (e) {
    if (e instanceof LogParseError) {
      caught = true;
      lineNo = e.lineNumber;
    }
  }
  assertTrue(caught);
  assertEqualNumber(lineNo, 7);
}

export function testAggregateAndDeterministicReport(): void {
  const sample = join(
    [
      "2026-12-03 10:00:01 INFO auth-api 10ms ok",
      "2026-12-03 10:00:02 WARN auth-api 30ms slow token",
      "2026-12-03 10:00:03 ERROR billing 120ms timeout",
      "malformed-garbage-line",
    ],
    "\n",
  );

  const summary = analyzeLogText(sample);
  assertEqualNumber(summary.totalLines, 4);
  assertEqualNumber(summary.parsedLines, 3);
  assertEqualNumber(summary.malformedLines, 1);
  assertEqualNumber(summary.warnLines, 1);
  assertEqualNumber(summary.errorLines, 1);

  const auth = mapGet(summary.services, "auth-api");
  assertTrue(auth !== undefined);
  if (auth !== undefined) {
    assertEqualNumber(auth.count, 2);
    assertEqualNumber(auth.minLatencyMs, 10);
    assertEqualNumber(auth.maxLatencyMs, 30);
  }

  const r1 = formatReportJson(summary);
  const r2 = formatReportJson(summary);
  assertEqualString(r1, r2);
}
