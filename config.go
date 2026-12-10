// Configuration comes from config.toml; if the file is missing on
// startup it is created with the default port.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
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
	Commands []string
}

// LoadConfig reads the config file, creating it with defaults if missing.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := Config{Port: defaultPort, Cache: defaultCache, Commands: []string{}}
		if writeErr := writeConfig(path, cfg); writeErr != nil {
			return cfg, writeErr
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}

	port, err := parsePort(string(data))
	if err != nil {
		return Config{}, err
	}
	cache, err := parseCache(string(data))
	if err != nil {
		return Config{}, err
	}
	commands, err := parseCommands(string(data))
	if err != nil {
		return Config{}, err
	}
	return Config{Port: port, Cache: cache, Commands: commands}, nil
}

// parseCache extracts the "cache = <duration>" setting, accepting a bare
// number (seconds) or a number followed by s, m or h, ignoring comments.
func parseCache(content string) (time.Duration, error) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "cache" {
			continue
		}

		value = strings.TrimSpace(value)
		seconds, err := strconv.Atoi(value)
		if err == nil {
			return time.Duration(seconds) * time.Second, nil
		}

		unit := value[len(value)-1:]
		number := strings.TrimSpace(value[:len(value)-1])
		n, numErr := strconv.Atoi(number)
		if numErr != nil {
			return 0, fmt.Errorf("invalid cache value %q: expected a number or number with s, m or h suffix", value)
		}
		switch unit {
		case "s":
			return time.Duration(n) * time.Second, nil
		case "m":
			return time.Duration(n) * time.Minute, nil
		case "h":
			return time.Duration(n) * time.Hour, nil
		default:
			return 0, fmt.Errorf("invalid cache value %q: unknown unit %q, expected s, m or h", value, unit)
		}
	}
	return 0, fmt.Errorf("no cache setting found in %s", configFileName)
}

// parsePort extracts the "port = <number>" setting, ignoring comments.
func parsePort(content string) (int, error) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "port" {
			continue
		}

		port, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return 0, fmt.Errorf("invalid port value %q: %w", value, err)
		}
		if port < 1 || port > 65535 {
			return 0, fmt.Errorf("port %d out of range (1-65535)", port)
		}
		return port, nil
	}
	return 0, fmt.Errorf("no port setting found in %s", configFileName)
}

// parseCommands extracts the "commands = [...]" array setting, ignoring comments.
func parseCommands(content string) ([]string, error) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "commands" {
			continue
		}

		value = strings.TrimSpace(value)
		if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
			return nil, fmt.Errorf("invalid commands value %q: expected an array like [\"a\", \"b\"]", value)
		}
		inner := strings.TrimSpace(value[1 : len(value)-1])
		if inner == "" {
			return []string{}, nil
		}

		var commands []string
		for _, item := range strings.Split(inner, ",") {
			item = strings.TrimSpace(item)
			if len(item) < 2 || !strings.HasPrefix(item, "\"") || !strings.HasSuffix(item, "\"") {
				return nil, fmt.Errorf("invalid commands item %q: expected a quoted string", item)
			}
			commands = append(commands, item[1:len(item)-1])
		}
		return commands, nil
	}
	return []string{}, fmt.Errorf("no commands setting found in %s", configFileName)
}

// formatCache renders a duration as a number with s, m or h suffix.
func formatCache(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int64(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int64(d/time.Minute))
	}
	return fmt.Sprintf("%ds", int64(d/time.Second))
}

func writeConfig(path string, cfg Config) error {
	quoted := make([]string, len(cfg.Commands))
	for i, c := range cfg.Commands {
		quoted[i] = fmt.Sprintf("%q", c)
	}
	cache := cfg.Cache
	if cache <= 0 {
		cache = defaultCache
	}
	content := fmt.Sprintf("port = %d\ncache = %s\ncommands = [%s]\n", cfg.Port, formatCache(cache), strings.Join(quoted, ", "))
	return os.WriteFile(path, []byte(content), 0o644)
}
