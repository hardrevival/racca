package main

import (
	"net/http"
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
