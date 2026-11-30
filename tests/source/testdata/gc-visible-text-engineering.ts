import {
  formatNumber,
  parseNumber,
  split,
  join,
  replaceAll,
  padStart,
  sbNew,
  sbWithCapacity,
  sbAppend,
  sbAppendChar,
  sbLen,
  sbClear,
  sbToString,
  utf8ByteLen,
  utf8OffsetToUtf16,
  utf16OffsetToUtf8,
} from "@tynel/text";
import type { StringBuilder, TextResult } from "@tynel/text";

function run(): number {
  let checksum: number = 0;

  for (let round: number = 0; round < 30; round++) {
    const sb: StringBuilder = round % 2 === 0 ? sbNew() : sbWithCapacity(16);
    for (let i: number = 0; i < 12; i++) {
      sbAppend(sb, "k");
      sbAppend(sb, formatNumber(round * 12 + i));
      sbAppendChar(sb, 44);
    }
    const built: string = sbToString(sb);
    const lenBefore: number = sbLen(sb);
    sbClear(sb);
    checksum += lenBefore - sbLen(sb);

    const parts: string[] = split(built, ",");
    const rejoined: string = join(parts, ";");
    const replaced: string = replaceAll(rejoined, "k", "v");
    const padded: string = padStart(formatNumber(round), 4, "0");

    const parsed: TextResult<number> = parseNumber(padded);
    if (parsed.ok) {
      checksum += parsed.value;
    }

    const mixed: string = padded + "中😀" + replaced;
    const bLen: number = utf8ByteLen(mixed);
    const r8: TextResult<number> = utf16OffsetToUtf8(mixed, 4);
    const r16: TextResult<number> = utf8OffsetToUtf16(mixed, 11);
    if (r8.ok && r16.ok) {
      checksum += bLen + r8.value + r16.value;
    }
  }

  return checksum;
}

console.log(run());
