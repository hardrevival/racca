package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), configFileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestLoadConfigReportsAllErrorsAtOnce(t *testing.T) {
	path := writeConfigFile(t, "port = 70000\n"+
		"cache = -5\n"+
		"restapi_key = 'badkey'\n"+
		"restapi_address = 'a b c'\n")

	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("LoadConfig returned nil error, want multiple errors")
	}

	want := strings.Join([]string{
		"port 70000 out of range (1-65535)",
		"cache -5 must not be negative",
		"no commands setting found in config.toml",
		`restapi_key in config.toml does not start with "mcsapi"`,
		`invalid restapi_address in config.toml: "a b c" has an invalid host`,
	}, "\n")
	if got := err.Error(); got != want {
		t.Errorf("error = %q\nwant      %q", got, want)
	}
}

func TestLoadConfigForceHTTPS(t *testing.T) {
	path := writeConfigFile(t, "port = 4325\n"+
		"cache = 60\n"+
		"restapi_key = 'mcsapi_test'\n"+
		"restapi_address = 'example.com'\n"+
		"restapi_force_https = true\n"+
		"commands = []\n")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig returned error: %v", err)
	}
	if !cfg.ForceHTTPS {
		t.Error("ForceHTTPS = false, want true")
	}
}

func TestLoadConfigRejectsSchemePrefix(t *testing.T) {
	path := writeConfigFile(t, "port = 4325\n"+
		"cache = 60\n"+
		"restapi_key = 'mcsapi_test'\n"+
		"restapi_address = 'http://example.com'\n"+
		"commands = []\n")

	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("LoadConfig returned nil error, want scheme-prefix rejection")
	}
	if !strings.Contains(err.Error(), "must not include an http:// or https:// prefix") {
		t.Errorf("error = %q, want scheme-prefix rejection", err)
	}
}

func TestLoadConfigEmptyFileReportsAllMissingEntries(t *testing.T) {
	path := writeConfigFile(t, "")

	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("LoadConfig returned nil error, want missing-entry errors")
	}

	want := strings.Join([]string{
		"no port setting found in config.toml",
		"no cache setting found in config.toml",
		"no commands setting found in config.toml",
		"restapi_key is not set in config.toml, set it before starting",
		"no restapi_address setting found in config.toml",
	}, "\n")
	if got := err.Error(); got != want {
		t.Errorf("error = %q\nwant      %q", got, want)
	}
}

// TestMainPrintsAllErrorsAndExits runs the real main in a child process and
// checks that every config error is printed and the app never starts serving.
func TestMainPrintsAllErrorsAndExits(t *testing.T) {
	const runMainEnv = "RACCA_TEST_RUN_MAIN"
	if os.Getenv(runMainEnv) == "1" {
		main()
		return
	}

	dir := t.TempDir()
	content := "port = 70000\n" +
		"cache = -5\n" +
		"restapi_key = 'badkey'\n" +
		"restapi_address = 'a b c'\n"
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainPrintsAllErrorsAndExits$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), runMainEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("main exited successfully, want non-zero exit; output:\n%s", out)
	}
	if ctx.Err() != nil {
		t.Fatalf("main did not exit before timeout; output:\n%s", out)
	}

	got := string(out)
	for _, want := range []string{
		"could not load config.toml:",
		"port 70000 out of range (1-65535)",
		"cache -5 must not be negative",
		"no commands setting found in config.toml",
		`restapi_key in config.toml does not start with "mcsapi"`,
		`invalid restapi_address in config.toml: "a b c" has an invalid host`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output does not contain %q; output:\n%s", want, got)
		}
	}
	if strings.Contains(got, "listening on") {
		t.Errorf("app started listening despite invalid config; output:\n%s", got)
	}
}
