import {
  bytesNew,
  bytesFromUtf8,
  bytesToUtf8,
  bytesFromHex,
  bytesToHex,
  bytesLen,
  bytesGet,
  bytesSet,
  bytesSlice,
  bytesAppend,
  bytesConcat,
  bytesEqual,
  bytesReadU32LE,
  bytesWriteU32LE,
  bytesWriteU32BE,
  bytesReadU32BE,
} from "@tynel/bytes";
import { sha256Hex, sha256Bytes } from "@tynel/crypto";
import {
  makeTempDir,
  writeBytesFile,
  readBytesFile,
  realpath,
  removeAll,
} from "@tynel/fs";
import { argAt } from "@tynel/process";
import { join } from "@tynel/path";

function run(): void {
  const sandbox = argAt(0);
  const tmpRes = makeTempDir(sandbox, "s6b10-gc-");
  if (!tmpRes.ok) {
    console.log(-1);
    return;
  }
  const workDir = tmpRes.value;
  let total = 0;
  for (let i = 0; i < 60; i++) {
    const b = bytesNew(8);
    bytesWriteU32LE(b, 0, i * 100 + 1);
    bytesWriteU32BE(b, 4, i * 100 + 2);
    bytesAppend(b, i % 256);
    const tail = bytesFromUtf8("项");
    const combined = bytesConcat(b, tail);
    const sliced = bytesSlice(combined, 0, 8);
    if (bytesReadU32LE(sliced, 0) === i * 100 + 1 && bytesReadU32BE(sliced, 4) === i * 100 + 2) {
      total += 1;
    }

    const digest = sha256Bytes(combined);
    const hex = sha256Hex(combined);
    const parsed = bytesFromHex(hex);
    if (parsed.ok && bytesEqual(digest, parsed.value) && bytesLen(digest) === 32) {
      total += 2;
    }

    const utf8Check = bytesToUtf8(tail);
    if (utf8Check.ok && utf8Check.value === "项") {
      total += 1;
    }

    if (i % 10 === 0) {
      const f = join(workDir, "bin.dat");
      const w = writeBytesFile(f, combined);
      const r = readBytesFile(f);
      const rp = realpath(f);
      if (w.ok && r.ok && rp.ok && bytesEqual(r.value, combined) && bytesGet(r.value, 8) === i % 256) {
        total += 10;
      }
      bytesSet(b, 0, 0x7f);
      if (bytesGet(b, 0) === 0x7f && bytesToHex(digest).length === 64) {
        total += 5;
      }
    }
  }
  removeAll(workDir);
  console.log(total);
}

run();
