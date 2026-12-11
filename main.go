package main

import (
	"fmt"
	"log"
	"net/http"
	"time"
)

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

	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Println("listening on", addr)
	if err := http.ListenAndServe(addr, newAPIHandler(rn, cfg.Commands)); err != nil {
		log.Fatal(err)
	}
}
