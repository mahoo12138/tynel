import {
  dnsLookup,
  tcpListen,
  tcpAccept,
  tcpListenerClose,
  tcpConnect,
  tlsConnect,
  tcpRead,
  tcpWrite,
  tcpClose,
  httpFetch,
  httpGet,
  httpPost,
  httpServe,
  httpServerClose,
  HttpHeader,
  HttpServerRequest,
  HttpServerResponse,
} from "@tynel/net";
import { bytesFromUtf8, bytesLen } from "@tynel/bytes";
import { utf8Decode } from "@tynel/encoding";

function findHeader(headers: HttpHeader[], target: string): string {
  for (let i = 0; i < headers.length; i = i + 1) {
    const n = headers[i].name;
    if (target === "X-Custom" && (n === "X-Custom" || n === "x-custom")) {
      return headers[i].value;
    }
    if (target === "X-Server" && (n === "X-Server" || n === "x-server")) {
      return headers[i].value;
    }
  }
  return "";
}

async function run(): Promise<void> {
  // 1. DNS lookup
  const d1 = await dnsLookup("localhost");
  const d2 = await dnsLookup("");
  console.log(`dns=${d1.ok}|${d1.value.length > 0}|${d2.ok}|${d2.error.length > 0}`);

  // 2. TCP loopback: listen -> accept + connect -> write -> read -> close -> EOF
  const lnRes = await tcpListen("127.0.0.1:0");
  const ln = lnRes.value;
  const acceptP = tcpAccept(ln);
  const cliRes = await tcpConnect(ln.addr, 5000);
  const srvRes = await acceptP;
  const cli = cliRes.value;
  const srv = srvRes.value;

  const payload = bytesFromUtf8("hello-tcp");
  const wRes = await tcpWrite(cli, payload);
  const r1 = await tcpRead(srv, 64);
  const r1Text = utf8Decode(r1.data).value;
  const cClose = await tcpClose(cli);
  const r2 = await tcpRead(srv, 64);
  const sClose = await tcpClose(srv);
  const lnClose = await tcpListenerClose(ln);
  console.log(
    `tcp=${lnRes.ok}|${cliRes.ok}|${srvRes.ok}|${wRes.ok}:${wRes.value}|${r1.ok}:${r1.eof}:${r1Text}|${r2.ok}:${r2.eof}:${bytesLen(r2.data)}|${cClose.ok}:${sClose.ok}:${lnClose.ok}`
  );

  // 3. TLS connect error path parity
  const tlsRes = await tlsConnect("127.0.0.1:1", "localhost", false, 500);
  console.log(`tls=${tlsRes.ok}|${tlsRes.error.length > 0}`);

  // 4. HTTP loopback: httpServe + httpGet + httpPost + httpFetch + httpServerClose
  const srvHttpRes = await httpServe("127.0.0.1:0", async (req: HttpServerRequest): Promise<HttpServerResponse> => {
    if (req.path === "/hello") {
      return {
        status: 200,
        headers: [{ name: "X-Server", value: "tynel" }],
        body: `${req.method}|${req.path}|${req.rawQuery}`,
      };
    }
    if (req.path === "/echo") {
      return {
        status: 200,
        headers: [{ name: "X-Server", value: "tynel" }],
        body: `${req.method}|${req.body}`,
      };
    }
    const custom = findHeader(req.headers, "X-Custom");
    return {
      status: 201,
      headers: [{ name: "X-Server", value: "tynel" }],
      body: `${req.method}|${req.path}|${custom}|${req.body}`,
    };
  });
  const httpSrv = srvHttpRes.value;
  const base = "http://" + httpSrv.addr;

  const gRes = await httpGet(base + "/hello?a=1&b=2", 5000);
  const pRes = await httpPost(base + "/echo", "text/plain", "ping-post", 5000);
  const fRes = await httpFetch({
    method: "PUT",
    url: base + "/custom",
    headers: [{ name: "X-Custom", value: "v42" }],
    body: "payload-put",
    timeoutMs: 5000,
  });
  const hClose = await httpServerClose(httpSrv);

  console.log(
    `http=${srvHttpRes.ok}|${gRes.ok}:${gRes.value.status}:${gRes.value.statusText}:${findHeader(gRes.value.headers, "X-Server")}:${gRes.value.body}|${pRes.ok}:${pRes.value.status}:${pRes.value.body}|${fRes.ok}:${fRes.value.status}:${fRes.value.body}|${hClose.ok}`
  );
}

await run();
