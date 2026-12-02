package sourcetest

import (
	"strings"
	"testing"
)

// TestS86StdlibHttpClientAndServer 端到端验证 @tynel/net S8.6 全部 5 项异步 HTTP 原语：
// httpServe、httpGet、httpPost、httpFetch、httpServerClose，并在 GOGC=1 下验证并发请求与异常兜底。
func TestS86StdlibHttpClientAndServer(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  httpServe,
  httpServerClose,
  httpGet,
  httpPost,
  httpFetch,
  HttpHeader,
  HttpServerRequest,
  HttpServerResponse,
} from "@tynel/net";
import { sleep } from "@tynel/async";
import { formatNumber } from "@tynel/text";

async function handleRequest(req: HttpServerRequest): Promise<HttpServerResponse> {
  if (req.path === "/ping") {
    await sleep(5);
    const hdrs: HttpHeader[] = [{ name: "X-Tynel", value: "ok" }];
    return { status: 200, headers: hdrs, body: "pong:" + req.rawQuery };
  }
  if (req.path === "/echo") {
    const hdrs: HttpHeader[] = [{ name: "X-Method", value: req.method }];
    return { status: 201, headers: hdrs, body: req.method + "|" + req.body };
  }
  if (req.path === "/boom") {
    throw new Error("handler-boom");
  }
  const notFoundHdrs: HttpHeader[] = [];
  return { status: 404, headers: notFoundHdrs, body: "not-found" };
}

async function run(): Promise<void> {
  const srvRes = await httpServe("127.0.0.1:0", handleRequest);
  console.log(srvRes.ok && srvRes.value.addr.length > 0);
  const srv = srvRes.value;
  const base = "http://" + srv.addr;

  // 1. httpGet + 自定义响应头
  const r1 = await httpGet(base + "/ping?k=42", 3000);
  console.log(r1.ok && r1.value.status === 200);
  console.log(r1.value.body);
  let hasXTynel = false;
  for (let i = 0; i < r1.value.headers.length; i = i + 1) {
    if (r1.value.headers[i].name === "X-Tynel" && r1.value.headers[i].value === "ok") {
      hasXTynel = true;
    }
  }
  console.log(hasXTynel);

  // 2. httpPost
  const r2 = await httpPost(base + "/echo", "text/plain", "hello-http", 3000);
  console.log(r2.ok && r2.value.status === 201);
  console.log(r2.value.body);

  // 3. httpFetch（PUT + 自定义请求头）
  const putHdrs: HttpHeader[] = [{ name: "X-Client", value: "tynel" }];
  const r3 = await httpFetch({
    method: "PUT",
    url: base + "/echo",
    headers: putHdrs,
    body: "put-body",
    timeoutMs: 3000,
  });
  console.log(r3.ok && r3.value.status === 201 && r3.value.body === "PUT|put-body");

  // 4. 并发 Promise.all 请求（6 路并发）
  const reqs: Promise<string>[] = [];
  const makeReq = async (idx: number): Promise<string> => {
    const res = await httpGet(base + "/ping?i=" + formatNumber(idx), 3000);
    return res.ok ? res.value.body : "ERR";
  };
  const batch: Promise<string>[] = [
    makeReq(0),
    makeReq(1),
    makeReq(2),
    makeReq(3),
    makeReq(4),
    makeReq(5),
  ];
  const batchOut = await Promise.all(batch);
  console.log(batchOut.length);
  console.log(batchOut[0] + "|" + batchOut[5]);

  // 5. 处理器抛错被服务端安全兜底为 500，服务不崩溃
  const boom = await httpGet(base + "/boom", 3000);
  console.log(boom.ok && boom.value.status === 500);

  // 6. 优雅关闭
  const closed = await httpServerClose(srv);
  console.log(closed.ok);
}

await run();
`
	bin := buildInlineSource(t, root, h, "s86-stdlib-http", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s86-stdlib-http 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"true",
		"true",
		"pong:k=42",
		"true",
		"true",
		"POST|hello-http",
		"true",
		"6",
		"pong:i=0|pong:i=5",
		"true",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}
