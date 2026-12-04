package netrt

import (
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultHttpTimeout = 30 * time.Second
	maxHttpBodyBytes   = 64 << 20 // 64 MiB HTTP 响应/请求体保护上限
)

type httpServerEntry struct {
	srv *http.Server
	ln  net.Listener
}

var (
	httpServersMu sync.RWMutex
	httpServers   = make(map[uint64]*httpServerEntry)
)

func httpTimeoutFromMs(timeoutMs float64) time.Duration {
	if math.IsNaN(timeoutMs) || math.IsInf(timeoutMs, 0) || timeoutMs <= 0 {
		return defaultHttpTimeout
	}
	return time.Duration(timeoutMs * float64(time.Millisecond))
}

func flattenHeaders(h http.Header) ([]string, []string) {
	if len(h) == 0 {
		return []string{}, []string{}
	}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	names := make([]string, 0, len(keys))
	vals := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range h[k] {
			names = append(names, k)
			vals = append(vals, v)
		}
	}
	return names, vals
}

// HttpFetch 发送异步 HTTP 请求，返回 (ok, status, statusText, headerNames, headerVals, body, errMsg)。
func HttpFetch(method, rawURL string, headerNames, headerVals []string, body string, timeoutMs float64) (bool, float64, string, []string, []string, string, string) {
	if method == "" {
		method = http.MethodGet
	}
	if rawURL == "" {
		return false, 0, "", nil, nil, "", "httpFetch: url must not be empty"
	}
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return false, 0, "", nil, nil, "", "httpFetch request error: " + err.Error()
	}
	n := len(headerNames)
	if len(headerVals) < n {
		n = len(headerVals)
	}
	for i := 0; i < n; i++ {
		if headerNames[i] != "" {
			req.Header.Add(headerNames[i], headerVals[i])
		}
	}
	timeout := httpTimeoutFromMs(timeoutMs)
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: -1}
	tr := &http.Transport{
		DisableKeepAlives:     true,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Timeout: timeout, Transport: tr}
	resp, err := client.Do(req)
	if err != nil {
		return false, 0, "", nil, nil, "", "httpFetch failed: " + err.Error()
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxHttpBodyBytes+1)
	rawBody, err := io.ReadAll(limited)
	if err != nil {
		return false, 0, "", nil, nil, "", "httpFetch read body failed: " + err.Error()
	}
	if len(rawBody) > maxHttpBodyBytes {
		return false, 0, "", nil, nil, "", "httpFetch response body exceeds 64 MiB limit"
	}
	rNames, rVals := flattenHeaders(resp.Header)
	return true, float64(resp.StatusCode), resp.Status, rNames, rVals, string(rawBody), ""
}

// HttpGet 发送异步 HTTP GET 请求。
func HttpGet(rawURL string, timeoutMs float64) (bool, float64, string, []string, []string, string, string) {
	return HttpFetch(http.MethodGet, rawURL, nil, nil, "", timeoutMs)
}

// HttpPost 发送异步 HTTP POST 请求。
func HttpPost(rawURL, contentType, body string, timeoutMs float64) (bool, float64, string, []string, []string, string, string) {
	var hNames, hVals []string
	if contentType != "" {
		hNames = []string{"Content-Type"}
		hVals = []string{contentType}
	}
	return HttpFetch(http.MethodPost, rawURL, hNames, hVals, body, timeoutMs)
}

// HttpHandlerFunc 是由 Go Fork 生成的强类型异步回调桥接函数签名。
type HttpHandlerFunc func(method, path, rawQuery string, headerNames, headerVals []string, body string) (float64, []string, []string, string)

// HttpServe 启动异步 HTTP Server，监听指定地址并在后台并发处理请求。
// 返回 (ok, serverID, boundAddr, errMsg)。
func HttpServe(addr string, handler HttpHandlerFunc) (bool, float64, string, string) {
	if handler == nil {
		return false, 0, "", "httpServe: handler must not be nil"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false, 0, "", "httpServe listen failed: " + err.Error()
	}
	muxHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, fmt.Sprintf("internal handler error: %v", rec))
			}
		}()
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxHttpBodyBytes+1))
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}
		if len(rawBody) > maxHttpBodyBytes {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		reqNames, reqVals := flattenHeaders(r.Header)
		statusF, respNames, respVals, respBody := handler(r.Method, r.URL.Path, r.URL.RawQuery, reqNames, reqVals, string(rawBody))
		n := len(respNames)
		if len(respVals) < n {
			n = len(respVals)
		}
		for i := 0; i < n; i++ {
			if respNames[i] != "" {
				w.Header().Add(respNames[i], respVals[i])
			}
		}
		status := http.StatusOK
		if !math.IsNaN(statusF) && !math.IsInf(statusF, 0) && statusF >= 100 && statusF <= 599 {
			status = int(math.Trunc(statusF))
		}
		w.WriteHeader(status)
		if respBody != "" {
			_, _ = io.WriteString(w, respBody)
		}
	})
	srv := &http.Server{
		Handler:           muxHandler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	id := allocHandleID()
	httpServersMu.Lock()
	httpServers[id] = &httpServerEntry{srv: srv, ln: ln}
	httpServersMu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()
	return true, float64(id), ln.Addr().String(), ""
}

// HttpServerClose 异步优雅关闭 HTTP Server 并释放句柄。
func HttpServerClose(serverID float64) (bool, string) {
	id, ok := toHandleID(serverID)
	if !ok {
		return false, "httpServerClose: invalid server handle"
	}
	httpServersMu.Lock()
	entry, exists := httpServers[id]
	if exists {
		delete(httpServers, id)
	}
	httpServersMu.Unlock()
	if !exists {
		return true, ""
	}
	entry.srv.SetKeepAlivesEnabled(false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := entry.srv.Shutdown(ctx); err != nil {
		_ = entry.srv.Close()
		return false, "httpServerClose failed: " + err.Error()
	}
	return true, ""
}
