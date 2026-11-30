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
  bytesReadU32BE,
  bytesWriteU32BE,
} from "@tynel/bytes";
import { sha256Hex, sha256StringHex, sha256Bytes } from "@tynel/crypto";

// 1. bytesNew / bytesLen / bytesGet / bytesSet / bytesToHex
const buf = bytesNew(4);
console.log(bytesLen(buf));
console.log(bytesGet(buf, 0));
bytesSet(buf, 0, 0x0a);
bytesSet(buf, 1, 0xbc);
bytesSet(buf, 2, 0x00);
bytesSet(buf, 3, 0xff);
console.log(bytesGet(buf, 1));
console.log(bytesToHex(buf));

// 2. bytesFromUtf8 / bytesToUtf8（含中文与 emoji）
const utf8Buf = bytesFromUtf8("hi你好😀");
console.log(bytesLen(utf8Buf));
const decoded = bytesToUtf8(utf8Buf);
console.log(decoded.ok);
console.log(decoded.value);

// 非法 UTF-8 字节序列显式返回 ok=false
const badUtf8Hex = bytesFromHex("fffe80");
console.log(badUtf8Hex.ok);
const badUtf8 = bytesToUtf8(badUtf8Hex.value);
console.log(badUtf8.ok);
console.log(badUtf8.error.length > 0);

// 3. bytesFromHex 大小写与错误分支
const hexOk = bytesFromHex("DEadBeEf");
console.log(hexOk.ok);
console.log(bytesToHex(hexOk.value));
const hexOdd = bytesFromHex("abc");
console.log(hexOdd.ok);
const hexBad = bytesFromHex("zz");
console.log(hexBad.ok);

// 4. bytesSlice / bytesAppend / bytesConcat / bytesEqual 与引用身份 === / !==
const sub = bytesSlice(hexOk.value, 1, 3);
console.log(bytesToHex(sub));
const negSub = bytesSlice(hexOk.value, -2, 10);
console.log(bytesToHex(negSub));
const emptySub = bytesSlice(hexOk.value, 3, 1);
console.log(bytesLen(emptySub));

// 原地 append 不影响先前 slice
console.log(bytesAppend(sub, 0x42));
console.log(bytesToHex(sub));
console.log(bytesToHex(hexOk.value));

const joined = bytesConcat(sub, negSub);
console.log(bytesToHex(joined));

const copyOfSub = bytesSlice(sub, 0, bytesLen(sub));
console.log(bytesEqual(sub, copyOfSub));
console.log(bytesEqual(sub, negSub));
console.log(sub === sub);
console.log(sub === copyOfSub);
console.log(sub !== copyOfSub);

// 5. U32 LE / BE 编解码（含 0x12345678 与 0xffffffff）
const u32 = bytesNew(8);
bytesWriteU32LE(u32, 0, 0x12345678);
bytesWriteU32BE(u32, 4, 0x12345678);
console.log(bytesToHex(u32));
console.log(bytesReadU32LE(u32, 0) === 305419896);
console.log(bytesReadU32BE(u32, 4) === 305419896);
console.log(bytesReadU32BE(u32, 0) === 2018915346);

bytesWriteU32LE(u32, 0, 4294967295);
bytesWriteU32BE(u32, 4, 0);
console.log(bytesReadU32LE(u32, 0) === 4294967295);
console.log(bytesReadU32BE(u32, 4));

// 6. @tynel/crypto SHA-256 标准向量
console.log(sha256StringHex(""));
console.log(sha256StringHex("abc"));
console.log(sha256StringHex("你好"));

const abcBytes = bytesFromUtf8("abc");
console.log(sha256Hex(abcBytes));
const abcDigest = sha256Bytes(abcBytes);
console.log(bytesLen(abcDigest));
console.log(bytesToHex(abcDigest));
