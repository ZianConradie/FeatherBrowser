package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func executeCLI(args []string, env map[string]string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	lookup := func(key string) (string, bool) {
		if env == nil {
			return "", false
		}
		value, ok := env[key]
		return value, ok
	}
	code := run(args, &stdout, &stderr, lookup)
	return code, stdout.String(), stderr.String()
}

func TestHelpVersionAndUnknownCommand(t *testing.T) {
	code, stdout, stderr := executeCLI(nil, nil)
	if code != exitOK || !strings.Contains(stdout, "Usage:") || stderr != "" {
		t.Fatalf("no-args result = (%d, %q, %q)", code, stdout, stderr)
	}

	code, stdout, _ = executeCLI([]string{"version"}, nil)
	if code != exitOK || !strings.Contains(stdout, "featherbrowser 0.1.0-dev") {
		t.Fatalf("version result = (%d, %q)", code, stdout)
	}

	code, _, stderr = executeCLI([]string{"unknown"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "UNKNOWN_COMMAND") {
		t.Fatalf("unknown command result = (%d, %q)", code, stderr)
	}

	code, stdout, _ = executeCLI([]string{"config", "--help"}, nil)
	if code != exitOK || !strings.Contains(stdout, "Usage:") {
		t.Fatalf("config --help result = (%d, %q)", code, stdout)
	}
}

func TestConfigCommandPrecedenceAndJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	fileData := `
[network]
timeout = "5s"

[cache]
ttl = "2h"

[security]
offline = false

[logging]
level = "warn"
`
	if err := os.WriteFile(path, []byte(fileData), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"FEATHERBROWSER_NETWORK_TIMEOUT":  "6s",
		"FEATHERBROWSER_SECURITY_OFFLINE": "true",
		"FEATHERBROWSER_LOGGING_LEVEL":    "info",
	}
	code, stdout, stderr := executeCLI([]string{
		"config",
		"--json",
		"--config", path,
		"--timeout", "7s",
		"--offline=false",
		"--allow-private-network",
	}, env)
	if code != exitOK {
		t.Fatalf("config command exit = %d, stderr = %q", code, stderr)
	}
	var cfg config.Config
	if err := json.Unmarshal([]byte(stdout), &cfg); err != nil {
		t.Fatalf("config JSON invalid: %v\n%s", err, stdout)
	}
	if cfg.Network.Timeout.Duration().String() != "7s" {
		t.Errorf("timeout = %v, want 7s CLI override", cfg.Network.Timeout.Duration())
	}
	if cfg.Security.Offline {
		t.Errorf("offline = true, want false CLI override")
	}
	if !cfg.Security.AllowPrivateNetwork {
		t.Errorf("allow_private_network = false, want true CLI override")
	}
	if cfg.Logging.Level != "info" {
		t.Errorf("log level = %q, want info from environment", cfg.Logging.Level)
	}
	if cfg.Cache.TTL.Duration().String() != "2h0m0s" {
		t.Errorf("cache TTL = %v, want 2h from file", cfg.Cache.TTL.Duration())
	}
}

func TestConfigCommandTOMLAndEnvironmentPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[extract]\nmax_chars = 321\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"FEATHERBROWSER_CONFIG": path}
	code, stdout, stderr := executeCLI([]string{"config"}, env)
	if code != exitOK {
		t.Fatalf("config TOML exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "max_chars = 321") {
		t.Fatalf("config TOML output missing file value:\n%s", stdout)
	}
	if !strings.Contains(stdout, `ttl = "24h0m0s"`) {
		t.Fatalf("config TOML output missing default TTL:\n%s", stdout)
	}
}

func TestConfigErrorsAreStructured(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(path, []byte("[network\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := executeCLI([]string{"config", "--json", "--config", path}, nil)
	if code != exitFailure {
		t.Fatalf("malformed config exit = %d, want %d", code, exitFailure)
	}
	if !strings.Contains(stderr, `"error":"INVALID_CONFIG"`) {
		t.Fatalf("malformed config stderr = %q", stderr)
	}

	code, _, stderr = executeCLI([]string{"config", "--timeout", "soon"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("invalid timeout result = (%d, %q)", code, stderr)
	}
}

func TestDoctorCommand(t *testing.T) {
	code, stdout, stderr := executeCLI([]string{"doctor", "--json"}, nil)
	if code != exitOK {
		t.Fatalf("doctor exit = %d, stderr = %q", code, stderr)
	}
	var report featherbrowser.DoctorReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("doctor JSON invalid: %v\n%s", err, stdout)
	}
	if !report.FoundationReady || len(report.Checks) == 0 {
		t.Fatalf("doctor report = %#v", report)
	}

	code, stdout, _ = executeCLI([]string{"doctor"}, nil)
	if code != exitOK || !strings.Contains(stdout, "Foundation ready: true") {
		t.Fatalf("plain doctor result = (%d, %q)", code, stdout)
	}
}

func TestStubCommandsReturnStructuredNotImplemented(t *testing.T) {
	code, _, stderr := executeCLI([]string{"search", "--json", "query"}, nil)
	if code != exitNotImplemented {
		t.Fatalf("search stub exit = %d, want %d", code, exitNotImplemented)
	}
	if !strings.Contains(stderr, `"error":"NOT_IMPLEMENTED"`) {
		t.Fatalf("search stub stderr = %q", stderr)
	}
	code, _, stderr = executeCLI([]string{"extract", "https://example.com"}, nil)
	if code != exitNotImplemented || !strings.Contains(stderr, "NOT_IMPLEMENTED") {
		t.Fatalf("extract stub result = (%d, %q)", code, stderr)
	}
}

func TestConfigCommandAllCommonFlags(t *testing.T) {
	code, stdout, stderr := executeCLI([]string{
		"config",
		"--json",
		"--timeout", "9s",
		"--max-response-bytes", "1111",
		"--max-decompressed-bytes", "2222",
		"--max-redirects", "3",
		"--max-concurrent", "4",
		"--tls-ca-file", "ca.pem",
		"--log-level", "debug",
		"--offline",
		"--allow-private-network",
	}, nil)
	if code != exitOK {
		t.Fatalf("config flags exit = %d, stderr = %q", code, stderr)
	}
	var cfg config.Config
	if err := json.Unmarshal([]byte(stdout), &cfg); err != nil {
		t.Fatalf("config JSON invalid: %v\n%s", err, stdout)
	}
	if cfg.Network.Timeout.Duration().String() != "9s" || cfg.Network.MaxResponseBytes != 1111 ||
		cfg.Network.MaxDecompressedBytes != 2222 || cfg.Network.MaxRedirects != 3 || cfg.Network.MaxConcurrent != 4 {
		t.Errorf("network flags = %+v", cfg.Network)
	}
	if !cfg.Security.Offline || !cfg.Security.AllowPrivateNetwork || cfg.Security.TLSCAFile != "ca.pem" {
		t.Errorf("security flags = %+v", cfg.Security)
	}
	if cfg.Logging.Level != "debug" {
		t.Errorf("logging level = %q, want debug", cfg.Logging.Level)
	}
}

func TestFlagParseErrorsUseJSONWhenRequested(t *testing.T) {
	code, stdout, stderr := executeCLI([]string{"config", "--json", "--unknown-flag"}, nil)
	if code != exitUsage {
		t.Fatalf("parse error exit = %d, want %d", code, exitUsage)
	}
	if stdout != "" {
		t.Fatalf("parse error stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, `"error":"INVALID_ARGUMENT"`) {
		t.Fatalf("parse error stderr = %q, want JSON INVALID_ARGUMENT", stderr)
	}

	code, _, stderr = executeCLI([]string{"config", "--unknown-flag"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") || strings.HasPrefix(stderr, "{") {
		t.Fatalf("plain parse error result = (%d, %q)", code, stderr)
	}
}
