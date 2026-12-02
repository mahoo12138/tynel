package netrt

import (
	"fmt"
	"sync"
	"testing"
)

func TestHttpServeAndClientConcurrent(t *testing.T) {
	ok, sid, addr, errMsg := HttpServe("127.0.0.1:0", func(method, path, rawQuery string, hNames, hVals []string, body string) (float64, []string, []string, string) {
		if path == "/echo" {
			return 201, []string{"X-Echo-Method"}, []string{method}, method + "|" + path + "|" + rawQuery + "|" + body
		}
		return 404, []string{"Content-Type"}, []string{"text/plain"}, "not-found"
	})
	if !ok || errMsg != "" {
		t.Fatalf("HttpServe failed: %q", errMsg)
	}
	defer HttpServerClose(sid)

	baseURL := "http://" + addr

	// GET
	ok, status, _, _, _, body, errMsg := HttpGet(baseURL+"/echo?k=1", 3000)
	if !ok || status != 201 || body != "GET|/echo|k=1|" {
		t.Fatalf("HttpGet = (%v, %v, %q, %q)", ok, status, body, errMsg)
	}

	// POST
	ok, status, _, hNames, hVals, body, errMsg := HttpPost(baseURL+"/echo", "text/plain", "hello-post", 3000)
	if !ok || status != 201 || body != "POST|/echo||hello-post" {
		t.Fatalf("HttpPost = (%v, %v, %q, %q)", ok, status, body, errMsg)
	}
	foundHeader := false
	for i := range hNames {
		if hNames[i] == "X-Echo-Method" && hVals[i] == "POST" {
			foundHeader = true
		}
	}
	if !foundHeader {
		t.Fatalf("missing X-Echo-Method header: %v / %v", hNames, hVals)
	}

	// 并发 HttpFetch
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload := fmt.Sprintf("req-%d", idx)
			ok, st, _, _, _, rb, em := HttpFetch("PUT", baseURL+"/echo?i="+fmt.Sprint(idx), []string{"X-Req"}, []string{payload}, payload, 3000)
			if !ok || st != 201 || rb != "PUT|/echo|i="+fmt.Sprint(idx)+"|"+payload {
				errs <- fmt.Errorf("req %d failed: ok=%v st=%v rb=%q err=%q", idx, ok, st, rb, em)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if ok, errMsg := HttpServerClose(sid); !ok {
		t.Fatalf("HttpServerClose failed: %q", errMsg)
	}
}
