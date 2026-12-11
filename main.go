package main

import (
	"bytes"
	"encoding/json"
	"errors"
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
	cache      time.Duration
	apiKey     string
	host       string
	forceHTTPS bool
	client     *http.Client
	mu         sync.Mutex
	entries    map[string]cacheEntry
	resolved   string
}

// transportError marks a failure to reach the server, as opposed to a
// response the API returned. Only transport errors trigger the http fallback.
type transportError struct {
	err error
}

func (e *transportError) Error() string { return e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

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

	// An explicit scheme is never configured; reuse the scheme that worked
	// before, otherwise prefer https and only fall back to http when the
	// https connection itself fails.
	if rn.resolved != "" {
		return rn.post(rn.resolved, payload)
	}

	output, httpsErr := rn.post("https", payload)
	if httpsErr == nil {
		rn.resolved = "https"
		return output, nil
	}
	var transport *transportError
	if !errors.As(httpsErr, &transport) {
		return "", httpsErr
	}
	if rn.forceHTTPS {
		return "", fmt.Errorf("https request failed and https is enforced: %w", httpsErr)
	}
	output, httpErr := rn.post("http", payload)
	if httpErr != nil {
		return "", fmt.Errorf("https request failed (%v) and http request failed: %w", httpsErr, httpErr)
	}
	rn.resolved = "http"
	return output, nil
}

// post sends payload to /api/command using scheme and decodes the response.
func (rn *runner) post(scheme string, payload []byte) (string, error) {
	req, err := http.NewRequest(http.MethodPost, scheme+"://"+rn.host+"/api/command", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("could not build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+rn.apiKey)

	res, err := rn.client.Do(req)
	if err != nil {
		return "", &transportError{err: fmt.Errorf("%s request failed: %w", scheme, err)}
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

// trimAddress removes a trailing slash from the configured host[:port] address.
func trimAddress(address string) string {
	return strings.TrimRight(address, "/")
}

func main() {
	// Load config, creates config.toml with a default port if missing.
	cfg, err := LoadConfig(configFileName)
	if err != nil {
		log.Fatalf("could not load %s:\n%v", configFileName, err)
	}

	rn := &runner{
		cache:      cfg.Cache,
		apiKey:     cfg.RAPIKey,
		host:       trimAddress(cfg.RestAPIAddress),
		forceHTTPS: cfg.ForceHTTPS,
		client:     &http.Client{Timeout: 30 * time.Second},
		entries:    map[string]cacheEntry{},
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
