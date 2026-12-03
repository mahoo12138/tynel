import {
  type List,
  listNew,
  listPush,
  listLen,
  listGet,
  type Map,
  mapNew,
  mapHas,
  mapGet,
  mapSet,
  mapKeys,
} from "@tynel/collections";
import {
  type JsonValue,
  jsonNumber,
  jsonString,
  jsonObject,
  stringifyJson,
} from "@tynel/json";
import { sha256StringHex } from "@tynel/crypto";
import { split, trim } from "@tynel/text";
import { type LogEntry, LogParseError, parseLogLine } from "./parser.ts";

export interface ServiceBucket {
  count: number;
  warnCount: number;
  errorCount: number;
  totalLatencyMs: number;
  minLatencyMs: number;
  maxLatencyMs: number;
}

export interface AnalysisSummary {
  readonly totalLines: number;
  readonly parsedLines: number;
  readonly malformedLines: number;
  readonly errorLines: number;
  readonly warnLines: number;
  readonly services: Map<string, ServiceBucket>;
}

export function analyzeLogText(raw: string): AnalysisSummary {
  const lines = split(raw, "\n");
  const services = mapNew<string, ServiceBucket>();
  let totalLines = 0;
  let parsedLines = 0;
  let malformedLines = 0;
  let errorLines = 0;
  let warnLines = 0;

  for (let i = 0; i < lines.length; i++) {
    const line = trim(lines[i]);
    if (line === "") {
      continue;
    }
    totalLines += 1;
    try {
      const entry: LogEntry = parseLogLine(line, i + 1);
      parsedLines += 1;
      if (entry.level === "ERROR") {
        errorLines += 1;
      } else if (entry.level === "WARN") {
        warnLines += 1;
      }
      if (!mapHas(services, entry.service)) {
        mapSet(services, entry.service, {
          count: 1,
          warnCount: entry.level === "WARN" ? 1 : 0,
          errorCount: entry.level === "ERROR" ? 1 : 0,
          totalLatencyMs: entry.latencyMs,
          minLatencyMs: entry.latencyMs,
          maxLatencyMs: entry.latencyMs,
        });
      } else {
        const prev = mapGet(services, entry.service);
        if (prev !== undefined) {
          prev.count += 1;
          if (entry.level === "WARN") {
            prev.warnCount += 1;
          }
          if (entry.level === "ERROR") {
            prev.errorCount += 1;
          }
          prev.totalLatencyMs += entry.latencyMs;
          if (entry.latencyMs < prev.minLatencyMs) {
            prev.minLatencyMs = entry.latencyMs;
          }
          if (entry.latencyMs > prev.maxLatencyMs) {
            prev.maxLatencyMs = entry.latencyMs;
          }
        }
      }
    } catch (e) {
      if (e instanceof LogParseError) {
        malformedLines += 1;
      } else {
        throw e;
      }
    }
  }

  return {
    totalLines: totalLines,
    parsedLines: parsedLines,
    malformedLines: malformedLines,
    errorLines: errorLines,
    warnLines: warnLines,
    services: services,
  };
}

export function formatReportJson(summary: AnalysisSummary): string {
  const svcMap = mapNew<string, JsonValue>();
  const keys = mapKeys(summary.services);
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const b = mapGet(summary.services, k);
    if (b === undefined) {
      continue;
    }
    const avg = b.count > 0 ? b.totalLatencyMs / b.count : 0;
    const item = mapNew<string, JsonValue>();
    mapSet(item, "count", jsonNumber(b.count));
    mapSet(item, "warnCount", jsonNumber(b.warnCount));
    mapSet(item, "errorCount", jsonNumber(b.errorCount));
    mapSet(item, "minLatencyMs", jsonNumber(b.minLatencyMs));
    mapSet(item, "maxLatencyMs", jsonNumber(b.maxLatencyMs));
    mapSet(item, "avgLatencyMs", jsonNumber(avg));
    mapSet(svcMap, k, jsonObject(item));
  }

  const body = mapNew<string, JsonValue>();
  mapSet(body, "totalLines", jsonNumber(summary.totalLines));
  mapSet(body, "parsedLines", jsonNumber(summary.parsedLines));
  mapSet(body, "malformedLines", jsonNumber(summary.malformedLines));
  mapSet(body, "warnLines", jsonNumber(summary.warnLines));
  mapSet(body, "errorLines", jsonNumber(summary.errorLines));
  mapSet(body, "services", jsonObject(svcMap));

  const bodyEncoded = stringifyJson(jsonObject(body));
  if (!bodyEncoded.ok) {
    throw new Error("failed to encode report body");
  }
  const digest = sha256StringHex(bodyEncoded.value);
  mapSet(body, "reportSha256", jsonString(digest));

  const finalEncoded = stringifyJson(jsonObject(body));
  if (!finalEncoded.ok) {
    throw new Error("failed to encode final report");
  }
  return finalEncoded.value;
}
