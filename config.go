// Configuration comes from config.toml; if the file is missing on
// startup it is created with the default port.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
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
	Port           int
	Cache          time.Duration
	RAPIKey        string
	RestAPIAddress string
	ForceHTTPS     bool
	Commands       []string
}

// configFile mirrors the TOML document. Pointer fields distinguish a missing
// setting from a zero value.
type configFile struct {
	Port           *int      `toml:"port"`
	Cache          *int      `toml:"cache"`
	RAPIKey        *string   `toml:"restapi_key"`
	RestAPIAddress *string   `toml:"restapi_address"`
	ForceHTTPS     *bool     `toml:"restapi_force_https"`
	Commands       *[]string `toml:"commands"`
}

// LoadConfig reads the config file, creating it with defaults if missing.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := Config{Port: defaultPort, Cache: defaultCache, RAPIKey: "", RestAPIAddress: "", Commands: []string{}}
		if writeErr := writeConfig(path, cfg); writeErr != nil {
			return Config{}, writeErr
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return Config{}, err
	}

	var file configFile
	if err := toml.Unmarshal(data, &file); err != nil {
		return Config{}, fmt.Errorf("could not parse %s: %w", configFileName, err)
	}

	// Collect every invalid entry.
	var errs []error

	if file.Port == nil {
		errs = append(errs, fmt.Errorf("no port setting found in %s", configFileName))
	} else if *file.Port < 1 || *file.Port > 65535 {
		errs = append(errs, fmt.Errorf("port %d out of range (1-65535)", *file.Port))
	}
	if file.Cache == nil {
		errs = append(errs, fmt.Errorf("no cache setting found in %s", configFileName))
	} else if *file.Cache < 0 {
		errs = append(errs, fmt.Errorf("cache %d must not be negative", *file.Cache))
	}
	if file.Commands == nil {
		errs = append(errs, fmt.Errorf("no commands setting found in %s", configFileName))
	}

	rapiKey := ""
	if file.RAPIKey != nil {
		rapiKey = *file.RAPIKey
	}
	if rapiKey == "" {
		errs = append(errs, fmt.Errorf("restapi_key is not set in %s, set it before starting", configFileName))
	} else if !strings.HasPrefix(rapiKey, "mcsapi") {
		errs = append(errs, fmt.Errorf("restapi_key in %s does not start with \"mcsapi\"", configFileName))
	}

	restAPIAddress := ""
	if file.RestAPIAddress != nil {
		restAPIAddress = *file.RestAPIAddress
	}
	if restAPIAddress == "" {
		errs = append(errs, fmt.Errorf("no restapi_address setting found in %s", configFileName))
	} else if err := validateRestAPIAddress(restAPIAddress); err != nil {
		errs = append(errs, fmt.Errorf("invalid restapi_address in %s: %w", configFileName, err))
	}

	forceHTTPS := false
	if file.ForceHTTPS != nil {
		forceHTTPS = *file.ForceHTTPS
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}

	return Config{
		Port:           *file.Port,
		Cache:          time.Duration(*file.Cache) * time.Second,
		RAPIKey:        rapiKey,
		RestAPIAddress: restAPIAddress,
		ForceHTTPS:     forceHTTPS,
		Commands:       *file.Commands,
	}, nil
}

// validateRestAPIAddress checks that addr is either an ip:port or host:port
// pair, or a bare domain name or IP address with no port. An http:// or
// https:// prefix is not allowed.
func validateRestAPIAddress(addr string) error {
	if strings.Contains(addr, "://") {
		return fmt.Errorf("%q must not include an http:// or https:// prefix", addr)
	}
	raw := addr
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		// No port given: accept a bare domain name or IP address.
		host = strings.TrimSuffix(raw, "/")
		port = ""
	}
	if host == "" {
		return fmt.Errorf("%q has an empty host", addr)
	}
	if !isValidHost(host) {
		return fmt.Errorf("%q has an invalid host", addr)
	}
	if port == "" {
		return nil
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("%q has an invalid port %q (1-65535)", addr, port)
	}
	return nil
}

// isValidHost reports whether host is an IP address or a valid domain name.
func isValidHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		for i, r := range label {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			case r == '-' && i != 0 && i != len(label)-1:
			default:
				return false
			}
		}
	}
	return true
}

func writeConfig(path string, cfg Config) error {
	cache := cfg.Cache
	if cache <= 0 {
		cache = defaultCache
	}
	file := struct {
		Port           int      `toml:"port"`
		Cache          int64    `toml:"cache"`
		RAPIKey        string   `toml:"restapi_key"`
		RestAPIAddress string   `toml:"restapi_address" comment:"Address of the RestAPI, ip:port or a domain. Do not include http:// or https://. https is tried first, then http unless restapi_force_https is set."`
		ForceHTTPS     bool     `toml:"restapi_force_https" comment:"Require https and fail instead of falling back to http."`
		Commands       []string `toml:"commands"`
	}{
		Port:           cfg.Port,
		Cache:          int64(cache / time.Second),
		RAPIKey:        cfg.RAPIKey,
		RestAPIAddress: cfg.RestAPIAddress,
		ForceHTTPS:     cfg.ForceHTTPS,
		Commands:       cfg.Commands,
	}
	data, err := toml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
