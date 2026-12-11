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

// retryDelays are the waits before each retry of a failed request, measured
// from when the previous attempt finished. A request is retried once per
// delay, so it is attempted four times in total.
var retryDelays = []time.Duration{1 * time.Second, 3 * time.Second, 5 * time.Second}

// runner sends every configured command to the REST API and caches
// each response for the configured cache duration.
type runner struct {
	cache       time.Duration
	apiKey      string
	host        string
	forceHTTPS  bool
	client      *http.Client
	retryDelays []time.Duration
	mu          sync.Mutex
	sendMu      sync.Mutex
	entries     map[string]cacheEntry
	resolved    string
}

// transportError marks a failure to reach the server, as opposed to a
// response the API returned. Only transport errors trigger the http fallback.
type transportError struct {
	err error
}

func (e *transportError) Error() string { return e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

// serverError marks a 5xx response, which is retried like a transport error.
type serverError struct {
	status int
	body   string
}

func (e *serverError) Error() string {
	if e.body == "" {
		return fmt.Sprintf("server returned HTTP %d", e.status)
	}
	return fmt.Sprintf("server returned HTTP %d: %s", e.status, e.body)
}

// commandResponse is the JSON body returned by /api/command.
type commandResponse struct {
	Success bool   `json:"success"`
	Output  string `json:"output"`
}

// run sends the command to the REST API, prints "command -> output" and
// caches the output for the cache duration. When the request fails but the
// command already has cached output, the failure is logged and the cached
// output is returned instead.
func (rn *runner) run(command string) (string, error) {
	rn.mu.Lock()
	entry, cached := rn.entries[command]
	if cached && time.Now().Before(entry.expires) {
		rn.mu.Unlock()
		return entry.output, nil
	}
	rn.mu.Unlock()

	output, err := rn.send(command)
	if err != nil {
		if cached {
			log.Printf("command %q: %v; keeping cached output", command, err)
			return entry.output, nil
		}
		return "", fmt.Errorf("command %q: %w", command, err)
	}
	if output == "" {
		fmt.Println(command)
	} else {
		fmt.Printf("%s -> %s\n", command, output)
	}
	rn.mu.Lock()
	rn.entries[command] = cacheEntry{output: output, expires: time.Now().Add(rn.cache)}
	rn.mu.Unlock()
	return output, nil
}

// send posts the command to /api/command and returns response.output.
func (rn *runner) send(command string) (string, error) {
	rn.sendMu.Lock()
	defer rn.sendMu.Unlock()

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

// post sends payload to /api/command using scheme, retrying failed requests.
// Transport errors and 5xx responses are retried after each retry delay;
// anything else is returned immediately.
func (rn *runner) post(scheme string, payload []byte) (string, error) {
	delays := rn.retryDelays
	if delays == nil {
		delays = retryDelays
	}
	var err error
	for attempt := 0; attempt <= len(delays); attempt++ {
		if attempt > 0 {
			time.Sleep(delays[attempt-1])
		}
		var output string
		output, err = rn.postOnce(scheme, payload)
		if err == nil {
			return output, nil
		}
		if !retryable(err) {
			return "", err
		}
	}
	return "", err
}

// retryable reports whether err represents a failed request worth retrying.
func retryable(err error) bool {
	var transport *transportError
	if errors.As(err, &transport) {
		return true
	}
	var server *serverError
	return errors.As(err, &server)
}

// postOnce sends payload to /api/command using scheme and decodes the response.
func (rn *runner) postOnce(scheme string, payload []byte) (string, error) {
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
	if res.StatusCode >= http.StatusInternalServerError {
		return "", &serverError{status: res.StatusCode, body: strings.TrimSpace(string(body))}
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

// outputs returns the cached output of every configured command. Commands
// with no cached output map to nil.
func (rn *runner) outputs(commands []string) map[string]*string {
	rn.mu.Lock()
	defer rn.mu.Unlock()

	result := make(map[string]*string, len(commands))
	for _, command := range commands {
		if entry, ok := rn.entries[command]; ok {
			out := entry.output
			result[command] = &out
		} else {
			result[command] = nil
		}
	}
	return result
}
