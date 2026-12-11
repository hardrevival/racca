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

// commandResponse is the JSON body returned by /api/command.
type commandResponse struct {
	Success bool   `json:"success"`
	Output  string `json:"output"`
}

// run sends the command to the REST API, prints "command -> output" and
// caches the output for the cache duration. It returns an error when the
// request fails or the API reports success as false.
func (rn *runner) run(command string) (string, error) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if e, ok := rn.entries[command]; ok && time.Now().Before(e.expires) {
		return e.output, nil
	}
	output, err := rn.send(command)
	if err != nil {
		return "", fmt.Errorf("command %q: %w", command, err)
	}
	if output == "" {
		fmt.Println(command)
	} else {
		fmt.Printf("%s -> %s\n", command, output)
	}
	rn.entries[command] = cacheEntry{output: output, expires: time.Now().Add(rn.cache)}
	return output, nil
}

// send posts the command to /api/command and returns response.output.
func (rn *runner) send(command string) (string, error) {
	payload, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		return "", fmt.Errorf("could not encode command: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, rn.address+"/api/command", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("could not build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+rn.apiKey)

	res, err := rn.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("could not read response: %w", err)
	}

	var response commandResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("could not decode response (HTTP %d): %w", res.StatusCode, err)
	}
	if !response.Success {
		return "", fmt.Errorf("API reported failure: %s", response.Output)
	}
	return response.Output, nil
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
		if _, err := rn.run(command); err != nil {
			log.Println(err)
		}
	}

	// Re-run every command each time the cache duration expires.
	go func() {
		for {
			time.Sleep(rn.cache)
			for _, command := range cfg.Commands {
				if _, err := rn.run(command); err != nil {
					log.Println(err)
				}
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
