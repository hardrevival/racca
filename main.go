package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// cacheEntry holds a command's response until it expires.
type cacheEntry struct {
	output  string
	expires time.Time
}

// runner sends every configured command to the REST API and caches
// each response for the configured cache duration.
type runner struct {
	cache   time.Duration
	apiKey  string
	address string
	client  *http.Client
	mu      sync.Mutex
	entries map[string]cacheEntry
}

// run sends the command to the REST API, prints the response and caches
// it for the cache duration.
func (rn *runner) run(command string) string {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if e, ok := rn.entries[command]; ok && time.Now().Before(e.expires) {
		return e.output
	}
	output := rn.send(command)
	fmt.Printf("%s -> %s\n", command, output)
	rn.entries[command] = cacheEntry{output: output, expires: time.Now().Add(rn.cache)}
	return output
}

// send posts the command to /api/command and returns the response body.
func (rn *runner) send(command string) string {
	payload, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		return fmt.Sprintf("could not encode command: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, rn.address+"/api/command", bytes.NewReader(payload))
	if err != nil {
		return fmt.Sprintf("could not build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+rn.apiKey)

	res, err := rn.client.Do(req)
	if err != nil {
		return fmt.Sprintf("request failed: %v", err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Sprintf("could not read response: %v", err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Sprintf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body))
}

// apiAddress adds the http scheme to a configured host[:port] address.
func apiAddress(address string) string {
	if strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://") {
		return strings.TrimRight(address, "/")
	}
	return "http://" + strings.TrimRight(address, "/")
}

func main() {
	// Load config, creates config.toml with a default port if missing.
	cfg, err := LoadConfig(configFileName)
	if err != nil {
		log.Fatalf("could not load %s:\n%v", configFileName, err)
	}

	rn := &runner{
		cache:   cfg.Cache,
		apiKey:  cfg.RAPIKey,
		address: apiAddress(cfg.RestAPIAddress),
		client:  &http.Client{Timeout: 30 * time.Second},
		entries: map[string]cacheEntry{},
	}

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
