// Configuration comes from config.toml; if the file is missing on
// startup it is created with the default port.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const (
	configFileName = "config.toml"
	defaultPort    = 4325
	defaultCache   = 60 * time.Second
)

// Config holds the settings loaded from the config file.
type Config struct {
	Port     int
	Cache    time.Duration
	RAPIKey  string
	Commands []string
}

// configFile mirrors the TOML document. Pointer fields distinguish a missing
// setting from a zero value.
type configFile struct {
	Port     *int      `toml:"port"`
	Cache    *int      `toml:"cache"`
	RAPIKey  *string   `toml:"r_api_key"`
	Commands *[]string `toml:"commands"`
}

// LoadConfig reads the config file, creating it with defaults if missing.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := Config{Port: defaultPort, Cache: defaultCache, RAPIKey: "", Commands: []string{}}
		if writeErr := writeConfig(path, cfg); writeErr != nil {
			return cfg, writeErr
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}

	var file configFile
	if err := toml.Unmarshal(data, &file); err != nil {
		return Config{}, fmt.Errorf("could not parse %s: %w", configFileName, err)
	}

	if file.Port == nil {
		return Config{}, fmt.Errorf("no port setting found in %s", configFileName)
	}
	if *file.Port < 1 || *file.Port > 65535 {
		return Config{}, fmt.Errorf("port %d out of range (1-65535)", *file.Port)
	}
	if file.Cache == nil {
		return Config{}, fmt.Errorf("no cache setting found in %s", configFileName)
	}
	if *file.Cache < 0 {
		return Config{}, fmt.Errorf("cache %d must not be negative", *file.Cache)
	}
	if file.Commands == nil {
		return Config{}, fmt.Errorf("no commands setting found in %s", configFileName)
	}

	rapiKey := ""
	if file.RAPIKey != nil {
		rapiKey = *file.RAPIKey
	}
	return Config{
		Port:     *file.Port,
		Cache:    time.Duration(*file.Cache) * time.Second,
		RAPIKey:  rapiKey,
		Commands: *file.Commands,
	}, nil
}

func writeConfig(path string, cfg Config) error {
	cache := cfg.Cache
	if cache <= 0 {
		cache = defaultCache
	}
	file := struct {
		Port     int      `toml:"port"`
		Cache    int64    `toml:"cache"`
		RAPIKey  string   `toml:"r_api_key"`
		Commands []string `toml:"commands"`
	}{
		Port:     cfg.Port,
		Cache:    int64(cache / time.Second),
		RAPIKey:  cfg.RAPIKey,
		Commands: cfg.Commands,
	}
	data, err := toml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
