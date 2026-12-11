package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordingTransport struct {
	base      http.RoundTripper
	failHTTPS bool
	mu        sync.Mutex
	schemes   []string
}

func (rt *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	rt.schemes = append(rt.schemes, req.URL.Scheme)
	rt.mu.Unlock()
	if req.URL.Scheme == "https" && rt.failHTTPS {
		return nil, fmt.Errorf("%s request failed: connection refused", req.URL.Scheme)
	}
	return rt.base.RoundTrip(req)
}

func (rt *recordingTransport) seen() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]string(nil), rt.schemes...)
}

func newTestRunner(host string, client *http.Client, cache time.Duration) *runner {
	return &runner{
		cache:   cache,
		apiKey:  "mcsapi_test",
		host:    host,
		client:  client,
		entries: map[string]cacheEntry{},
	}
}

func TestRunnerFallsBackToHTTPAndRemembersScheme(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"success":true,"output":"ok"}`)
	}))
	defer srv.Close()

	rt := &recordingTransport{base: http.DefaultTransport, failHTTPS: true}
	rn := newTestRunner(strings.TrimPrefix(srv.URL, "http://"), &http.Client{Transport: rt}, time.Minute)
	rn.retryDelays = []time.Duration{0, 0, 0}

	if out, err := rn.send("ls"); err != nil || out != "ok" {
		t.Fatalf("first send = %q, %v; want ok, nil", out, err)
	}
	if got, want := rt.seen(), []string{"https", "https", "https", "https", "http"}; !equalStrings(got, want) {
		t.Fatalf("schemes = %v, want %v", got, want)
	}

	if out, err := rn.send("pwd"); err != nil || out != "ok" {
		t.Fatalf("second send = %q, %v; want ok, nil", out, err)
	}
	if got, want := rt.seen(), []string{"https", "https", "https", "https", "http", "http"}; !equalStrings(got, want) {
		t.Fatalf("schemes = %v, want %v (scheme should be remembered)", got, want)
	}
	if rn.resolved != "http" {
		t.Fatalf("resolved = %q, want http", rn.resolved)
	}
}

func TestRunnerForceHTTPSPreventsFallback(t *testing.T) {
	rt := &recordingTransport{base: http.DefaultTransport, failHTTPS: true}
	rn := newTestRunner("example.invalid", &http.Client{Transport: rt}, time.Minute)
	rn.forceHTTPS = true
	rn.retryDelays = []time.Duration{0, 0, 0}

	_, err := rn.send("ls")
	if err == nil || !strings.Contains(err.Error(), "https is enforced") {
		t.Fatalf("send error = %v, want enforced https failure", err)
	}
	if got, want := rt.seen(), []string{"https", "https", "https", "https"}; !equalStrings(got, want) {
		t.Fatalf("schemes = %v, want %v (must not fall back to http)", got, want)
	}
}

func TestRunnerDoesNotFallBackWhenAPIReportsFailure(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"success":false,"output":"boom"}`)
	}))
	defer srv.Close()

	rn := newTestRunner(strings.TrimPrefix(srv.URL, "https://"), srv.Client(), time.Minute)

	_, err := rn.send("ls")
	if err == nil || !strings.Contains(err.Error(), "API reported failure: boom") {
		t.Fatalf("send error = %v, want API failure", err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 (an API response must not trigger the http fallback)", requests)
	}
}

func TestRunnerCachesUntilExpiry(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"success":true,"output":"out%d"}`, n)
	}))
	defer srv.Close()

	rn := newTestRunner(strings.TrimPrefix(srv.URL, "http://"), srv.Client(), 100*time.Millisecond)
	rn.resolved = "http"

	if out, err := rn.run("ls"); err != nil || out != "out1" {
		t.Fatalf("first run = %q, %v; want out1, nil", out, err)
	}
	if out, err := rn.run("ls"); err != nil || out != "out1" {
		t.Fatalf("cached run = %q, %v; want out1, nil", out, err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 while cached", requests)
	}

	time.Sleep(250 * time.Millisecond)

	if out, err := rn.run("ls"); err != nil || out != "out2" {
		t.Fatalf("expired run = %q, %v; want out2, nil", out, err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2 after expiry", requests)
	}
}

func TestRunnerKeepsCachedOutputWhenRequestFails(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		f := fail
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if f {
			fmt.Fprint(w, `{"success":false,"output":"boom"}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"output":"out1"}`)
	}))
	defer srv.Close()

	rn := newTestRunner(strings.TrimPrefix(srv.URL, "http://"), srv.Client(), 50*time.Millisecond)
	rn.resolved = "http"

	if out, err := rn.run("ls"); err != nil || out != "out1" {
		t.Fatalf("first run = %q, %v; want out1, nil", out, err)
	}

	mu.Lock()
	fail = true
	mu.Unlock()
	time.Sleep(120 * time.Millisecond)

	if out, err := rn.run("ls"); err != nil || out != "out1" {
		t.Fatalf("failed run = %q, %v; want cached out1, nil", out, err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2 (expired entry must still be retried)", requests)
	}
}

func TestRunnerRejectsMalformedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not json")
	}))
	defer srv.Close()

	rn := newTestRunner(strings.TrimPrefix(srv.URL, "http://"), srv.Client(), time.Minute)
	rn.resolved = "http"

	if _, err := rn.run("ls"); err == nil || !strings.Contains(err.Error(), "could not decode response") {
		t.Fatalf("run error = %v, want decode failure", err)
	}
}

func TestRunnerRetriesFailedRequests(t *testing.T) {
	rt := &recordingTransport{base: http.DefaultTransport, failHTTPS: true}
	rn := newTestRunner("example.invalid", &http.Client{Transport: rt}, time.Minute)
	rn.resolved = "https"
	rn.retryDelays = []time.Duration{0, 0, 0}

	if _, err := rn.send("ls"); err == nil {
		t.Fatal("send error = nil, want connection failure")
	}
	if got, want := rt.seen(), []string{"https", "https", "https", "https"}; !equalStrings(got, want) {
		t.Fatalf("attempts = %v, want %v (initial request plus 3 retries)", got, want)
	}
}

func TestRunnerRetriesServerErrors(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, "bad gateway")
			return
		}
		fmt.Fprint(w, `{"success":true,"output":"ok"}`)
	}))
	defer srv.Close()

	rn := newTestRunner(strings.TrimPrefix(srv.URL, "http://"), srv.Client(), time.Minute)
	rn.resolved = "http"
	rn.retryDelays = []time.Duration{0, 0, 0}

	if out, err := rn.send("ls"); err != nil || out != "ok" {
		t.Fatalf("send = %q, %v; want ok, nil", out, err)
	}
	if requests != 3 {
		t.Fatalf("requests = %d, want 3", requests)
	}
}

func TestRetryDelays(t *testing.T) {
	want := []time.Duration{time.Second, 3 * time.Second, 5 * time.Second}
	if !slices.Equal(retryDelays, want) {
		t.Fatalf("retryDelays = %v, want %v", retryDelays, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
