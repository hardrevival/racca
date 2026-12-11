// The API routes exposed by the racca server.
package main

import (
	"encoding/json"
	"net/http"
)

// newAPIHandler registers every API route and returns the handler.
func newAPIHandler() http.Handler {
	mux := http.NewServeMux()

	// GET /echo/{value} echoes the path value back as JSON.
	mux.HandleFunc("GET /echo/{value}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"value": r.PathValue("value")})
	})

	return mux
}
