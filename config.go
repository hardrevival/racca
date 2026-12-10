// Configuration comes from config.toml; if the file is missing on
// startup it is created with the default port.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	configFileName = "config.toml"
	defaultPort    = 4325
)

// Config holds the settings loaded from the config file.
type Config struct {
	Port     int
	Commands []string
}

// LoadConfig reads the config file, creating it with defaults if missing.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := Config{Port: defaultPort, Commands: []string{}}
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
	commands, err := parseCommands(string(data))
	if err != nil {
		return Config{}, err
	}
	return Config{Port: port, Commands: commands}, nil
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

func writeConfig(path string, cfg Config) error {
	quoted := make([]string, len(cfg.Commands))
	for i, c := range cfg.Commands {
		quoted[i] = fmt.Sprintf("%q", c)
	}
	content := fmt.Sprintf("port = %d\ncommands = [%s]\n", cfg.Port, strings.Join(quoted, ", "))
	return os.WriteFile(path, []byte(content), 0o644)
}
