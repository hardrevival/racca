package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
)

func main() {
	// Load config, creating config.toml with a default port if missing.
	cfg, err := LoadConfig(configFileName)
	if err != nil {
		log.Fatalf("could not load %s: %v", configFileName, err)
	}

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
