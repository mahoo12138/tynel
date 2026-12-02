package sourcetest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// TestS85StdlibNetCoreAsync 端到端验证 @tynel/net S8.5 全部 9 项异步网络原语：
// dnsLookup、tcpListen/tcpAccept/tcpListenerClose、tcpConnect、tcpRead/tcpWrite/tcpClose
// 以及 tlsConnect（连接测试进程启动的本机自签名 TLS 回显服务）。
func TestS85StdlibNetCoreAsync(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	// 在测试进程内启动一个本机自签名 TLS 回显服务，用于验证 tlsConnect 真实握手与加密收发。
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	tlsLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
	})
	if err != nil {
		t.Fatalf("启动本机 TLS 测试服务失败（需本机 loopback 网络权限）：%v", err)
	}
	defer tlsLn.Close()
	go func() {
		conn, err := tlsLn.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 128)
		n, err := conn.Read(buf)
		if err == nil && n > 0 {
			_, _ = conn.Write([]byte("tls-echo:" + string(buf[:n])))
		}
	}()

	src := fmt.Sprintf(`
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
} from "@tynel/net";
import { bytesFromUtf8, bytesToUtf8 } from "@tynel/bytes";

async function run(): Promise<void> {
  // 1. 异步 DNS 解析
  const dns = await dnsLookup("localhost");
  console.log(dns.ok && dns.value.length > 0);
  const badDns = await dnsLookup("");
  console.log(!badDns.ok && badDns.error.length > 0);

  // 2. 同进程并发异步 TCP 回显（Promise.all 同时驱动服务端与客户端）
  const lnRes = await tcpListen("127.0.0.1:0");
  console.log(lnRes.ok && lnRes.value.addr.length > 0);
  const ln = lnRes.value;

  const serverTask = async (): Promise<string> => {
    const acc = await tcpAccept(ln);
    if (!acc.ok) {
      return "accept-err:" + acc.error;
    }
    const conn = acc.value;
    const req = await tcpRead(conn, 1024);
    const decoded = bytesToUtf8(req.data);
    await tcpWrite(conn, bytesFromUtf8("echo:" + decoded.value));
    await tcpClose(conn);
    return "server-ok";
  };

  const clientTask = async (): Promise<string> => {
    const connRes = await tcpConnect(ln.addr, 3000);
    if (!connRes.ok) {
      return "connect-err:" + connRes.error;
    }
    const conn = connRes.value;
    const w = await tcpWrite(conn, bytesFromUtf8("hello-tcp"));
    const resp = await tcpRead(conn, 1024);
    const eofRead = await tcpRead(conn, 1024);
    await tcpClose(conn);
    const txt = bytesToUtf8(resp.data);
    return txt.value + "|w=" + (w.value === 9 ? "9" : "bad") + "|eof=" + (eofRead.eof ? "true" : "false");
  };

  const tasks: Promise<string>[] = [serverTask(), clientTask()];
  const results = await Promise.all(tasks);
  console.log(results[0]);
  console.log(results[1]);

  const lnClose = await tcpListenerClose(ln);
  console.log(lnClose.ok);

  // 3. 异步 TLS 客户端握手与加密读写
  const tlsRes = await tlsConnect(%q, "localhost", true, 3000);
  console.log(tlsRes.ok);
  const tlsConn = tlsRes.value;
  await tcpWrite(tlsConn, bytesFromUtf8("secret"));
  const tlsResp = await tcpRead(tlsConn, 1024);
  const tlsText = bytesToUtf8(tlsResp.data);
  console.log(tlsText.value);
  const tlsClose = await tcpClose(tlsConn);
  console.log(tlsClose.ok);
}

await run();
`, tlsLn.Addr().String())

	bin := buildInlineSource(t, root, h, "s85-stdlib-net-core", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s85-stdlib-net-core 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"true",
		"true",
		"true",
		"server-ok",
		"echo:hello-tcp|w=9|eof=true",
		"true",
		"true",
		"tls-echo:secret",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}
