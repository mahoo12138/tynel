package netrt

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"
)

func TestDnsLookupLocalhost(t *testing.T) {
	ok, addrs, errMsg := DnsLookup("localhost")
	if !ok || len(addrs) == 0 || errMsg != "" {
		t.Fatalf("DnsLookup(localhost) failed: ok=%v addrs=%v err=%q", ok, addrs, errMsg)
	}
	if ok, _, _ := DnsLookup(""); ok {
		t.Fatalf("empty host should fail")
	}
}

func TestTcpLoopbackEcho(t *testing.T) {
	ok, lid, addr, errMsg := TcpListen("127.0.0.1:0")
	if !ok || errMsg != "" {
		t.Fatalf("TcpListen failed: %q", errMsg)
	}
	defer TcpListenerClose(lid)

	done := make(chan error, 1)
	go func() {
		ok, sid, _, _, errMsg := TcpAccept(lid)
		if !ok {
			done <- nil
			t.Errorf("TcpAccept failed: %q", errMsg)
			return
		}
		defer TcpClose(sid)
		ok, data, eof, errMsg := TcpRead(sid, 1024)
		if !ok || eof || string(data) != "ping-tynel" {
			t.Errorf("server TcpRead = (%v, %q, %v, %q)", ok, data, eof, errMsg)
		}
		ok, n, errMsg := TcpWrite(sid, []byte("pong:"+string(data)))
		if !ok || n != 15 {
			t.Errorf("server TcpWrite = (%v, %v, %q)", ok, n, errMsg)
		}
		done <- nil
	}()

	ok, cid, _, _, errMsg := TcpConnect(addr, 3000)
	if !ok {
		t.Fatalf("TcpConnect failed: %q", errMsg)
	}
	ok, n, errMsg := TcpWrite(cid, []byte("ping-tynel"))
	if !ok || n != 10 {
		t.Fatalf("client TcpWrite = (%v, %v, %q)", ok, n, errMsg)
	}
	ok, reply, eof, errMsg := TcpRead(cid, 1024)
	if !ok || eof || string(reply) != "pong:ping-tynel" {
		t.Fatalf("client TcpRead = (%v, %q, %v, %q)", ok, reply, eof, errMsg)
	}
	if ok, errMsg := TcpClose(cid); !ok {
		t.Fatalf("TcpClose failed: %q", errMsg)
	}
	<-done
}

func TestTlsLoopbackHandshake(t *testing.T) {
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
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		n, _ := conn.Read(buf)
		_, _ = conn.Write([]byte("tls:" + string(buf[:n])))
	}()

	ok, cid, _, _, errMsg := TlsConnect(ln.Addr().String(), "localhost", true, 3000)
	if !ok {
		t.Fatalf("TlsConnect failed: %q", errMsg)
	}
	defer TcpClose(cid)
	if ok, _, errMsg := TcpWrite(cid, []byte("hello")); !ok {
		t.Fatalf("TLS write failed: %q", errMsg)
	}
	ok, got, _, errMsg := TcpRead(cid, 64)
	if !ok || string(got) != "tls:hello" {
		t.Fatalf("TLS read = (%v, %q, %q)", ok, got, errMsg)
	}
}
