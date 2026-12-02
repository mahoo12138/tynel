package sourcetest

import (
	"strings"
	"testing"
)

// TestS83StdlibEncodingFullAPI 端到端验证 @tynel/encoding 全部 14 项原生绑定：
// Base64（标准与 URL-safe）、Hex、UTF-8、RFC 3986 Percent、Form Query 与 QueryString 解析/序列化。
func TestS83StdlibEncodingFullAPI(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  base64Encode,
  base64Decode,
  base64UrlEncode,
  base64UrlDecode,
  hexEncode,
  hexDecode,
  utf8Encode,
  utf8Decode,
  urlEncodeComponent,
  urlDecodeComponent,
  urlEncodeQuery,
  urlDecodeQuery,
  queryParse,
  queryStringify,
  QueryEntry,
} from "@tynel/encoding";
import { bytesEqual, bytesLen, bytesNew, bytesSet } from "@tynel/bytes";

// 1. UTF-8 & Base64 Std / URL-safe
const raw = utf8Encode("你好, Tynel!");
console.log(bytesLen(raw));
const uDec = utf8Decode(raw);
console.log(uDec.ok);
console.log(uDec.value);

const b64 = base64Encode(raw);
console.log(b64);
const b64Dec = base64Decode(b64);
console.log(b64Dec.ok && bytesEqual(b64Dec.value, raw));

// 含 + / 的字节序列测试标准 Base64 与 URL-safe Base64 差异
const special = bytesNew(3);
bytesSet(special, 0, 251);
bytesSet(special, 1, 255);
bytesSet(special, 2, 254);
console.log(base64Encode(special));
console.log(base64UrlEncode(special));
const b64UrlDec = base64UrlDecode(base64UrlEncode(special));
console.log(b64UrlDec.ok && bytesEqual(b64UrlDec.value, special));
const b64UrlPadded = base64UrlDecode("Zg==");
console.log(b64UrlPadded.ok && bytesLen(b64UrlPadded.value) === 1);

// 2. Hex 编解码
console.log(hexEncode(special));
const hDec = hexDecode("fbffFE");
console.log(hDec.ok && bytesEqual(hDec.value, special));

// 3. RFC 3986 vs application/x-www-form-urlencoded
console.log(urlEncodeComponent("a b+c/d~e-f_g.h! 你好"));
const uComp = urlDecodeComponent("a%20b+c%2Fd%E4%BD%A0%E5%A5%BD");
console.log(uComp.ok);
console.log(uComp.value);

console.log(urlEncodeQuery("hello world+1&2=3"));
const uQuery = urlDecodeQuery("hello+world%2B1%262%3D3");
console.log(uQuery.ok);
console.log(uQuery.value);

// 4. QueryString 解析（保序、重名键、前导 ?）与序列化
const qp = queryParse("?a=1&b=hello+world&a=2&flag&&empty=");
console.log(qp.ok);
console.log(qp.value.length);
console.log(qp.value[0].key + "=" + qp.value[0].value);
console.log(qp.value[1].key + "=" + qp.value[1].value);
console.log(qp.value[2].key + "=" + qp.value[2].value);
console.log(qp.value[3].key + "=" + qp.value[3].value);

const qs = queryStringify(qp.value);
console.log(qs);

const customEntries: QueryEntry[] = [
  { key: "lang", value: "TypeScript" },
  { key: "note", value: "a b+c" },
];
console.log(queryStringify(customEntries));

// 5. 严格错误边界（全部 ok === false 且 error 非空）
const badUtf8 = bytesNew(2);
bytesSet(badUtf8, 0, 255);
bytesSet(badUtf8, 1, 254);
console.log(!utf8Decode(badUtf8).ok && utf8Decode(badUtf8).error.length > 0);
console.log(!base64Decode("Zg").ok);
console.log(!base64Decode("Zm\n9v").ok);
console.log(!base64UrlDecode("+//+").ok);
console.log(!hexDecode("abc").ok);
console.log(!urlDecodeComponent("%2").ok);
console.log(!urlDecodeQuery("%FF").ok);
console.log(!queryParse("k=%ZZ").ok);
`
	bin := buildInlineSource(t, root, h, "s83-stdlib-encoding", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s83-stdlib-encoding 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"14",
		"true",
		"你好, Tynel!",
		"5L2g5aW9LCBUeW5lbCE=",
		"true",
		"+//+",
		"-__-",
		"true",
		"true",
		"fbfffe",
		"true",
		"a%20b%2Bc%2Fd~e-f_g.h%21%20%E4%BD%A0%E5%A5%BD",
		"true",
		"a b+c/d你好",
		"hello+world%2B1%262%3D3",
		"true",
		"hello world+1&2=3",
		"true",
		"5",
		"a=1",
		"b=hello world",
		"a=2",
		"flag=",
		"a=1&b=hello+world&a=2&flag=&empty=",
		"lang=TypeScript&note=a+b%2Bc",
		"true",
		"true",
		"true",
		"true",
		"true",
		"true",
		"true",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS83GCVisibleEncodingStdlib 在激进 GC（GOGC=1）下反复执行 Base64、Hex、UTF-8、
// URL 编解码与 QueryString 解析/序列化，验证所有结果对象与切片对 Go GC 100% 可见。
func TestS83GCVisibleEncodingStdlib(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  base64Encode,
  base64Decode,
  hexEncode,
  hexDecode,
  utf8Encode,
  utf8Decode,
  queryParse,
  queryStringify,
} from "@tynel/encoding";
import { formatNumber } from "@tynel/text";

function run(): void {
  let acc = 0;
  for (let i = 0; i < 40; i = i + 1) {
    const idx = formatNumber(i);
    const b = utf8Encode("payload-" + idx + "-中文");
    const b64 = base64Encode(b);
    const d1 = base64Decode(b64);
    if (d1.ok) {
      const h = hexEncode(d1.value);
      const d2 = hexDecode(h);
      if (d2.ok) {
        const s = utf8Decode(d2.value);
        if (s.ok) {
          const qp = queryParse("k=" + idx + "&v=" + s.value);
          if (qp.ok) {
            const qs = queryStringify(qp.value);
            if (qs.length > 0) {
              acc = acc + qp.value.length;
            }
          }
        }
      }
    }
  }
  console.log(acc);
}

run();
`
	bin := buildInlineSource(t, root, h, "s83-gc-encoding-stdlib", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s83-gc-encoding-stdlib 退出 %d，stderr=%s", code, stderr)
	}
	if stdout != "80\n" {
		t.Fatalf("GOGC=1 输出 %q，期望 \"80\\n\"", stdout)
	}
}
