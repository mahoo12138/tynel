// Package netrt 提供 @tynel/net 标准库的纯 Go 网络运行时实现（DNS、TCP、TLS）。
//
// 本包仅依赖 Go 标准库，零 any、零 reflect、零 unsafe.Pointer，
// 支持四目标 CGO_ENABLED=0 静态交叉编译，并由 Go netpoller 驱动非阻塞并发。
package netrt

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultDialTimeout = 30 * time.Second
	maxReadBytes       = 16 << 20 // 16 MiB 单次读取上限
)

var (
	nextHandleID atomic.Uint64

	listenersMu sync.RWMutex
	listeners   = make(map[uint64]net.Listener)

	connsMu sync.RWMutex
	conns   = make(map[uint64]net.Conn)
)

func allocHandleID() uint64 {
	return nextHandleID.Add(1)
}

func toHandleID(v float64) (uint64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 1 || v != math.Trunc(v) {
		return 0, false
	}
	return uint64(v), true
}

func dialTimeoutFromMs(timeoutMs float64) time.Duration {
	if math.IsNaN(timeoutMs) || math.IsInf(timeoutMs, 0) || timeoutMs <= 0 {
		return defaultDialTimeout
	}
	return time.Duration(timeoutMs * float64(time.Millisecond))
}

// DnsLookup 异步解析主机名为 IP 地址列表。
func DnsLookup(host string) (bool, []string, string) {
	if host == "" {
		return false, nil, "dnsLookup: host must not be empty"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return false, nil, "dnsLookup failed: " + err.Error()
	}
	return true, addrs, ""
}

// TcpListen 监听指定 TCP 地址，返回 (ok, id, boundAddr, errMsg)。
func TcpListen(addr string) (bool, float64, string, string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false, 0, "", "tcpListen failed: " + err.Error()
	}
	id := allocHandleID()
	listenersMu.Lock()
	listeners[id] = ln
	listenersMu.Unlock()
	return true, float64(id), ln.Addr().String(), ""
}

// TcpAccept 接受入站 TCP 连接，返回 (ok, connID, localAddr, remoteAddr, errMsg)。
func TcpAccept(listenerID float64) (bool, float64, string, string, string) {
	id, ok := toHandleID(listenerID)
	if !ok {
		return false, 0, "", "", "tcpAccept: invalid listener handle"
	}
	listenersMu.RLock()
	ln, exists := listeners[id]
	listenersMu.RUnlock()
	if !exists {
		return false, 0, "", "", "tcpAccept: listener is closed"
	}
	c, err := ln.Accept()
	if err != nil {
		return false, 0, "", "", "tcpAccept failed: " + err.Error()
	}
	cid := allocHandleID()
	connsMu.Lock()
	conns[cid] = c
	connsMu.Unlock()
	return true, float64(cid), c.LocalAddr().String(), c.RemoteAddr().String(), ""
}

// TcpListenerClose 幂等关闭 TCP 监听器并移除句柄。
func TcpListenerClose(listenerID float64) (bool, string) {
	id, ok := toHandleID(listenerID)
	if !ok {
		return false, "tcpListenerClose: invalid listener handle"
	}
	listenersMu.Lock()
	ln, exists := listeners[id]
	if exists {
		delete(listeners, id)
	}
	listenersMu.Unlock()
	if !exists {
		return true, ""
	}
	if err := ln.Close(); err != nil {
		return false, "tcpListenerClose failed: " + err.Error()
	}
	return true, ""
}

// TcpConnect 建立出站 TCP 连接，返回 (ok, connID, localAddr, remoteAddr, errMsg)。
func TcpConnect(addr string, timeoutMs float64) (bool, float64, string, string, string) {
	dialer := &net.Dialer{Timeout: dialTimeoutFromMs(timeoutMs)}
	c, err := dialer.Dial("tcp", addr)
	if err != nil {
		return false, 0, "", "", "tcpConnect failed: " + err.Error()
	}
	cid := allocHandleID()
	connsMu.Lock()
	conns[cid] = c
	connsMu.Unlock()
	return true, float64(cid), c.LocalAddr().String(), c.RemoteAddr().String(), ""
}

// TlsConnect 建立出站 TLS 连接并返回统一连接句柄。
func TlsConnect(addr, serverName string, insecureSkipVerify bool, timeoutMs float64) (bool, float64, string, string, string) {
	dialer := &net.Dialer{Timeout: dialTimeoutFromMs(timeoutMs)}
	cfg := &tls.Config{
		ServerName:         serverName,
		InsecureSkipVerify: insecureSkipVerify,
		MinVersion:         tls.VersionTLS12,
	}
	c, err := tls.DialWithDialer(dialer, "tcp", addr, cfg)
	if err != nil {
		return false, 0, "", "", "tlsConnect failed: " + err.Error()
	}
	cid := allocHandleID()
	connsMu.Lock()
	conns[cid] = c
	connsMu.Unlock()
	return true, float64(cid), c.LocalAddr().String(), c.RemoteAddr().String(), ""
}

// TcpRead 从连接读取最多 maxBytes 字节，返回 (ok, data, eof, errMsg)。
func TcpRead(connID, maxBytes float64) (bool, []byte, bool, string) {
	id, ok := toHandleID(connID)
	if !ok {
		return false, nil, false, "tcpRead: invalid connection handle"
	}
	if math.IsNaN(maxBytes) || math.IsInf(maxBytes, 0) || maxBytes < 1 || maxBytes != math.Trunc(maxBytes) {
		return false, nil, false, "tcpRead: maxBytes must be a positive integer"
	}
	n := int(maxBytes)
	if n > maxReadBytes {
		n = maxReadBytes
	}
	connsMu.RLock()
	c, exists := conns[id]
	connsMu.RUnlock()
	if !exists {
		return false, nil, false, "tcpRead: connection is closed"
	}
	buf := make([]byte, n)
	readN, err := c.Read(buf)
	if readN > 0 {
		out := make([]byte, readN)
		copy(out, buf[:readN])
		return true, out, false, ""
	}
	if errors.Is(err, io.EOF) {
		return true, []byte{}, true, ""
	}
	if err != nil {
		return false, nil, false, "tcpRead failed: " + err.Error()
	}
	return true, []byte{}, false, ""
}

// TcpWrite 将全部字节写入连接，返回 (ok, writtenBytes, errMsg)。
func TcpWrite(connID float64, data []byte) (bool, float64, string) {
	id, ok := toHandleID(connID)
	if !ok {
		return false, 0, "tcpWrite: invalid connection handle"
	}
	connsMu.RLock()
	c, exists := conns[id]
	connsMu.RUnlock()
	if !exists {
		return false, 0, "tcpWrite: connection is closed"
	}
	written := 0
	for written < len(data) {
		n, err := c.Write(data[written:])
		written += n
		if err != nil {
			return false, float64(written), "tcpWrite failed: " + err.Error()
		}
	}
	return true, float64(written), ""
}

// TcpClose 幂等关闭连接并移除句柄。
func TcpClose(connID float64) (bool, string) {
	id, ok := toHandleID(connID)
	if !ok {
		return false, "tcpClose: invalid connection handle"
	}
	connsMu.Lock()
	c, exists := conns[id]
	if exists {
		delete(conns, id)
	}
	connsMu.Unlock()
	if !exists {
		return true, ""
	}
	if err := c.Close(); err != nil {
		return false, "tcpClose failed: " + err.Error()
	}
	return true, ""
}
