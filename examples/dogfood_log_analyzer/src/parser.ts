import { regexCompile, regexFind, type Regex } from "@tynel/regex";
import { parseNumber, trim } from "@tynel/text";

export type LogLevel = "INFO" | "WARN" | "ERROR";

export interface LogEntry {
  readonly timestamp: string;
  readonly level: LogLevel;
  readonly service: string;
  readonly latencyMs: number;
  readonly message: string;
}

export class LogParseError extends Error {
  readonly lineNumber: number;
  constructor(lineNumber: number, detail: string) {
    super(`line ${lineNumber}: ${detail}`);
    this.name = "LogParseError";
    this.lineNumber = lineNumber;
  }
}

function compileLinePattern(): Regex {
  const res = regexCompile(
    "^([0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2})\\s+(INFO|WARN|ERROR)\\s+([a-z0-9_-]+)\\s+([0-9]+(?:\\.[0-9]+)?)ms\\s+(.*)$",
  );
  if (!res.ok) {
    throw new Error(`regex compile failed: ${res.error}`);
  }
  return res.value;
}

export function parseLogLine(line: string, lineNumber: number): LogEntry {
  const cleaned = trim(line);
  if (cleaned === "") {
    throw new LogParseError(lineNumber, "empty line");
  }
  const re = compileLinePattern();
  const m = regexFind(re, cleaned);
  if (!m.matched || m.groups.length < 6) {
    throw new LogParseError(lineNumber, "invalid log format");
  }
  const lvlRaw = m.groups[2];
  let level: LogLevel = "INFO";
  if (lvlRaw === "WARN") {
    level = "WARN";
  } else if (lvlRaw === "ERROR") {
    level = "ERROR";
  }
  const lat = parseNumber(m.groups[4]);
  if (!lat.ok || lat.value < 0) {
    throw new LogParseError(lineNumber, "invalid latency");
  }
  return {
    timestamp: m.groups[1],
    level: level,
    service: m.groups[3],
    latencyMs: lat.value,
    message: m.groups[5],
  };
}
