// The API routes exposed by the racca server.
package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// freshnessMarginPercent is how much longer than the cache duration cached
// output may live before it counts as old. Refreshing every command takes time
// and small network problems delay it, so data just past the cache duration is
// still treated as current.
const freshnessMarginPercent = 25

// fresh reports whether every command has cached output no older than the
// cache duration plus freshnessMarginPercent. A command with no cached output
// is never fresh.
func (rn *runner) fresh(commands []string) bool {
	rn.mu.Lock()
	defer rn.mu.Unlock()

	margin := rn.cache * time.Duration(freshnessMarginPercent) / 100
	now := time.Now()
	for _, command := range commands {
		entry, ok := rn.entries[command]
		if !ok || !now.Before(entry.expires.Add(margin)) {
			return false
		}
	}
	return true
}

// newAPIHandler registers every API route and returns the handler.
func newAPIHandler(rn *runner, commands []string) http.Handler {
	mux := http.NewServeMux()

	// GET /echo/{value} echoes the path value back as JSON.
	mux.HandleFunc("GET /echo/{value}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"value": r.PathValue("value")})
	})

	// GET /fresh reports whether all cached command output is still fresh.
	mux.HandleFunc("GET /fresh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(rn.fresh(commands))
	})

	// GET /outputs returns the cached output of every configured command.
	mux.HandleFunc("GET /outputs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(rn.outputs(commands))
	})

	return mux
}
