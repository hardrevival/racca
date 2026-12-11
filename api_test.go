package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The margin and the "all commands" rule are the part of /fresh that is easy
// to get wrong, so they are the only behavior covered here.
func TestFreshHonorsCacheMarginForEveryCommand(t *testing.T) {
	rn := newTestRunner("example.invalid", http.DefaultClient, time.Minute)

	rn.entries["ls"] = cacheEntry{output: "out", expires: time.Now().Add(-10 * time.Second)}
	if !rn.fresh([]string{"ls"}) {
		t.Fatal("fresh() = false within the 25% margin, want true")
	}

	rn.entries["pwd"] = cacheEntry{output: "out", expires: time.Now().Add(-20 * time.Second)}
	if rn.fresh([]string{"ls", "pwd"}) {
		t.Fatal("fresh() = true when one command is past the margin, want false")
	}
}

func TestOutputsIncludesEveryCommandAndNullForMissing(t *testing.T) {
	rn := newTestRunner("example.invalid", http.DefaultClient, time.Minute)
	rn.entries["ls"] = cacheEntry{output: "out", expires: time.Now().Add(time.Minute)}

	got := rn.outputs([]string{"ls", "pwd"})
	if len(got) != 2 {
		t.Fatalf("len(outputs) = %d, want 2", len(got))
	}
	if got["ls"] == nil || *got["ls"] != "out" {
		t.Fatalf("outputs()[ls] = %v, want \"out\"", got["ls"])
	}
	if _, ok := got["pwd"]; !ok {
		t.Fatal("outputs()[pwd] missing, want null entry")
	}
	if got["pwd"] != nil {
		t.Fatalf("outputs()[pwd] = %v, want nil", *got["pwd"])
	}
}

func TestOutputsHandlerEncodesNullForMissingCommand(t *testing.T) {
	rn := newTestRunner("example.invalid", http.DefaultClient, time.Minute)
	rn.entries["ls"] = cacheEntry{output: "out", expires: time.Now().Add(time.Minute)}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/outputs", nil)
	newAPIHandler(rn, []string{"ls", "pwd"}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var body map[string]*string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("could not decode response: %v", err)
	}
	if len(body) != 2 {
		t.Fatalf("len(body) = %d, want 2", len(body))
	}
	if body["ls"] == nil || *body["ls"] != "out" {
		t.Fatalf("body[ls] = %v, want \"out\"", body["ls"])
	}
	if _, ok := body["pwd"]; !ok {
		t.Fatal("body[pwd] missing, want null entry")
	}
	if body["pwd"] != nil {
		t.Fatalf("body[pwd] = %v, want null", *body["pwd"])
	}
}
