package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// cacheEntry holds a command's printed output until it expires.
type cacheEntry struct {
	output  string
	expires time.Time
}

// runner runs every configured command by printing it and caches
// each output for the configured cache duration.
type runner struct {
	cache   time.Duration
	mu      sync.Mutex
	entries map[string]cacheEntry
}

// run prints the command and caches its output for the cache duration.
func (rn *runner) run(command string) string {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if e, ok := rn.entries[command]; ok && time.Now().Before(e.expires) {
		return e.output
	}
	output := command
	fmt.Println(output)
	rn.entries[command] = cacheEntry{output: output, expires: time.Now().Add(rn.cache)}
	return output
}

func main() {
	// Load config, creating config.toml with a default port if missing.
	cfg, err := LoadConfig(configFileName)
	if err != nil {
		log.Fatalf("could not load %s: %v", configFileName, err)
	}

	if cfg.RAPIKey == "" {
		log.Fatalf("r_api_key is not set in %s, set it before starting", configFileName)
	}
	if !strings.HasPrefix(cfg.RAPIKey, "mcsapi") {
		log.Fatalf("r_api_key in %s does not start with \"mcsapi\"", configFileName)
	}

	rn := &runner{cache: cfg.Cache, entries: map[string]cacheEntry{}}

	// Run every command in config.toml before starting the API.
	for _, command := range cfg.Commands {
		rn.run(command)
	}

	// Re-run every command each time the cache duration expires.
	go func() {
		for {
			time.Sleep(rn.cache)
			for _, command := range cfg.Commands {
				rn.run(command)
			}
		}
	}()

	// GET /echo/{value} echoes the path value back as JSON.
	http.HandleFunc("GET /echo/{value}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"value": r.PathValue("value")})
	})

	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Println("listening on", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}
