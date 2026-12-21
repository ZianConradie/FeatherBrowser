package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfigIsValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default configuration invalid: %v", err)
	}
	if cfg.Cache.TTL.Duration() != 24*time.Hour {
		t.Fatalf("approved default cache TTL = %v, want 24h", cfg.Cache.TTL.Duration())
	}
	if cfg.Security.AllowPrivateNetwork {
		t.Fatalf("private network access must be blocked by default")
	}
	if cfg.Security.Offline {
		t.Fatalf("offline mode must be disabled by default")
	}
	if cfg.Search.Mode != SearchModeAuto || cfg.Search.Category != CategoryGeneral {
		t.Fatalf("default search mode/category = %q/%q, want auto/general", cfg.Search.Mode, cfg.Search.Category)
	}
}

func TestSearchModeAndCategoryConfiguration(t *testing.T) {
	cfg, err := ParseTOML([]byte("[search]\nmode = \"all\"\ncategory = \"code\"\nmax_results = 100\ndepth = \"quick\"\n"))
	if err != nil {
		t.Fatalf("ParseTOML() error = %v", err)
	}
	if cfg.Search.Mode != SearchModeAll || cfg.Search.Category != CategoryCode || cfg.Search.MaxResults != MaxSearchResults || cfg.Search.Depth != DepthQuick {
		t.Fatalf("search config = %+v", cfg.Search)
	}

	mode := "selected"
	category := "documentation"
	maxResults := 25
	cfg, err = Load(LoadOptions{
		Getenv: func(key string) (string, bool) {
			switch key {
			case "FEATHERBROWSER_SEARCH_MODE":
				return " all ", true
			case "FEATHERBROWSER_SEARCH_CATEGORY":
				return " news ", true
			case "FEATHERBROWSER_SEARCH_MAX_RESULTS":
				return "42", true
			}
			return "", false
		},
		Overrides: Overrides{
			SearchMode:       &mode,
			SearchCategory:   &category,
			SearchMaxResults: &maxResults,
		},
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Search.Mode != "selected" || cfg.Search.Category != "documentation" || cfg.Search.MaxResults != 25 {
		t.Fatalf("override search config = %+v", cfg.Search)
	}

	cfg, err = Load(LoadOptions{Getenv: func(key string) (string, bool) {
		switch key {
		case "FEATHERBROWSER_SEARCH_MODE":
			return " all ", true
		case "FEATHERBROWSER_SEARCH_CATEGORY":
			return " news ", true
		case "FEATHERBROWSER_SEARCH_MAX_RESULTS":
			return "42", true
		}
		return "", false
	}})
	if err != nil {
		t.Fatalf("Load(env) error = %v", err)
	}
	if cfg.Search.Mode != "all" || cfg.Search.Category != "news" || cfg.Search.MaxResults != 42 {
		t.Fatalf("environment search config = %+v", cfg.Search)
	}
}

func TestSearchConfigurationValidation(t *testing.T) {
	tests := []string{
		"[search]\nmode = \"bogus\"\n",
		"[search]\ncategory = \"bogus\"\n",
		"[search]\nmax_results = 0\n",
		"[search]\nmax_results = 101\n",
	}
	for _, data := range tests {
		if _, err := ParseTOML([]byte(data)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("ParseTOML(%q) error = %v, want ErrInvalidConfig", data, err)
		}
	}
}

func TestLoadPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	fileData := `
[network]
timeout = "5s"
max_response_bytes = 4096

[security]
offline = false
allow_private_network = false

[logging]
level = "warn"

[extract]
max_chars = 500

[cache]
ttl = "2h"
`
	if err := os.WriteFile(path, []byte(fileData), 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		"FEATHERBROWSER_NETWORK_TIMEOUT":                "6s",
		"FEATHERBROWSER_SECURITY_OFFLINE":               "true",
		"FEATHERBROWSER_LOGGING_LEVEL":                  "info",
		"FEATHERBROWSER_NETWORK_MAX_DECOMPRESSED_BYTES": "8192",
		"FEATHERBROWSER_SEARCH_DEPTH":                   "quick",
		"FEATHERBROWSER_CONFIG":                         path,
	}
	getenv := func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
	cliTimeout := 7 * time.Second
	cliPrivate := true
	cliDepth := "deep"

	cfg, err := Load(LoadOptions{
		ConfigFile: path,
		Getenv:     getenv,
		Overrides: Overrides{
			NetworkTimeout:      &cliTimeout,
			AllowPrivateNetwork: &cliPrivate,
			SearchDepth:         &cliDepth,
		},
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	// CLI/request overrides win over environment and file.
	if cfg.Network.Timeout.Duration() != 7*time.Second {
		t.Errorf("timeout = %v, want 7s CLI override", cfg.Network.Timeout.Duration())
	}
	if !cfg.Security.AllowPrivateNetwork {
		t.Errorf("allow_private_network = false, want true CLI override")
	}
	if cfg.Search.Depth != "deep" {
		t.Errorf("search depth = %q, want deep CLI override", cfg.Search.Depth)
	}
	// Environment wins over file.
	if !cfg.Security.Offline {
		t.Errorf("offline = false, want true environment override")
	}
	if cfg.Logging.Level != "info" {
		t.Errorf("logging level = %q, want info environment override", cfg.Logging.Level)
	}
	if cfg.Network.MaxDecompressedBytes != 8192 {
		t.Errorf("max decompressed = %d, want 8192 environment override", cfg.Network.MaxDecompressedBytes)
	}
	// File wins over defaults.
	if cfg.Network.MaxResponseBytes != 4096 {
		t.Errorf("max response = %d, want 4096 file value", cfg.Network.MaxResponseBytes)
	}
	if cfg.Extract.MaxChars != 500 {
		t.Errorf("max chars = %d, want 500 file value", cfg.Extract.MaxChars)
	}
	if cfg.Cache.TTL.Duration() != 2*time.Hour {
		t.Errorf("cache TTL = %v, want 2h file value", cfg.Cache.TTL.Duration())
	}
	// Untouched fields remain at defaults.
	if cfg.Network.MaxConcurrent != Default().Network.MaxConcurrent {
		t.Errorf("max concurrent = %d, want default %d", cfg.Network.MaxConcurrent, Default().Network.MaxConcurrent)
	}
	if cfg.Network.MaxRedirects != Default().Network.MaxRedirects {
		t.Errorf("max redirects = %d, want default %d", cfg.Network.MaxRedirects, Default().Network.MaxRedirects)
	}
}

func TestLoadNoConfigUsesDefaults(t *testing.T) {
	cfg, err := Load(LoadOptions{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg != Default() {
		t.Fatalf("configuration without overrides differs from defaults")
	}
}

func TestLoadTOMLPreservesUntouchedNestedDefaults(t *testing.T) {
	cfg, err := ParseTOML([]byte("[network]\ntimeout = \"10s\"\n"))
	if err != nil {
		t.Fatalf("ParseTOML() error = %v", err)
	}
	if cfg.Network.Timeout.Duration() != 10*time.Second {
		t.Errorf("timeout = %v, want 10s", cfg.Network.Timeout.Duration())
	}
	if cfg.Network.MaxResponseBytes != Default().Network.MaxResponseBytes {
		t.Errorf("max response bytes changed from default: got %d", cfg.Network.MaxResponseBytes)
	}
	if cfg.Search.Depth != DepthStandard {
		t.Errorf("search depth = %q, want default standard", cfg.Search.Depth)
	}
}

func TestLoadEnvironmentConfigPathAndCLIOverride(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "env.toml")
	cliPath := filepath.Join(dir, "cli.toml")
	if err := os.WriteFile(envPath, []byte("[extract]\nmax_chars = 111\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cliPath, []byte("[extract]\nmax_chars = 222\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) (string, bool) {
		if key == "FEATHERBROWSER_CONFIG" {
			return envPath, true
		}
		return "", false
	}

	cfg, err := Load(LoadOptions{Getenv: getenv})
	if err != nil {
		t.Fatalf("Load(env path) error = %v", err)
	}
	if cfg.Extract.MaxChars != 111 {
		t.Errorf("env config path max chars = %d, want 111", cfg.Extract.MaxChars)
	}

	cfg, err = Load(LoadOptions{ConfigFile: cliPath, Getenv: getenv})
	if err != nil {
		t.Fatalf("Load(cli path) error = %v", err)
	}
	if cfg.Extract.MaxChars != 222 {
		t.Errorf("cli config path max chars = %d, want 222", cfg.Extract.MaxChars)
	}
}

func TestMalformedConfiguration(t *testing.T) {
	tests := []struct {
		name string
		data string
		want error
	}{
		{name: "invalid toml", data: "[network\n", want: ErrInvalidConfig},
		{name: "unknown key", data: "[network]\nnot_a_field = 1\n", want: ErrUnknownConfig},
		{name: "unknown table", data: "[unknown]\nfield = 1\n", want: ErrUnknownConfig},
		{name: "invalid duration", data: "[network]\ntimeout = \"soon\"\n", want: ErrInvalidConfig},
		{name: "zero timeout", data: "[network]\ntimeout = \"0s\"\n", want: ErrInvalidConfig},
		{name: "negative limit", data: "[network]\nmax_response_bytes = -1\n", want: ErrInvalidConfig},
		{name: "invalid depth", data: "[search]\ndepth = \"infinite\"\n", want: ErrInvalidConfig},
		{name: "invalid mode", data: "[search]\nmode = \"magic\"\n", want: ErrInvalidConfig},
		{name: "invalid category", data: "[search]\ncategory = \"spaceships\"\n", want: ErrInvalidConfig},
		{name: "too many results", data: "[search]\nmax_results = 101\n", want: ErrInvalidConfig},
		{name: "invalid format", data: "[extract]\nformat = \"docx\"\n", want: ErrInvalidConfig},
		{name: "zero max chars", data: "[extract]\nmax_chars = 0\n", want: ErrInvalidConfig},
		{name: "zero cache ttl", data: "[cache]\nttl = \"0s\"\n", want: ErrInvalidConfig},
		{name: "empty browser engine", data: "[browser]\nengine = \"\"\n", want: ErrInvalidConfig},
		{name: "invalid log level", data: "[logging]\nlevel = \"verbose\"\n", want: ErrInvalidConfig},
		{name: "invalid max concurrent", data: "[network]\nmax_concurrent = 0\n", want: ErrInvalidConfig},
		{name: "negative max redirects", data: "[network]\nmax_redirects = -1\n", want: ErrInvalidConfig},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseTOML([]byte(tt.data))
			if err == nil {
				t.Fatalf("ParseTOML() succeeded, want error")
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("ParseTOML() error = %v, want errors.Is(%v)", err, tt.want)
			}
		})
	}
}

func TestLoadFileErrorsAndLimits(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.toml")
	if _, err := Load(LoadOptions{ConfigFile: missing, Getenv: func(string) (string, bool) { return "", false }}); !errors.Is(err, ErrConfigRead) {
		t.Fatalf("missing file error = %v, want ErrConfigRead", err)
	}

	large := filepath.Join(dir, "large.toml")
	if err := os.WriteFile(large, []byte(strings.Repeat("#", MaxConfigFileBytes+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(LoadOptions{ConfigFile: large, Getenv: func(string) (string, bool) { return "", false }}); !errors.Is(err, ErrConfigTooLarge) {
		t.Fatalf("oversized file error = %v, want ErrConfigTooLarge", err)
	}
}

func TestAllEnvironmentOverrides(t *testing.T) {
	env := map[string]string{
		"FEATHERBROWSER_NETWORK_TIMEOUT":                "11s",
		"FEATHERBROWSER_NETWORK_MAX_RESPONSE_BYTES":     "1234",
		"FEATHERBROWSER_NETWORK_MAX_DECOMPRESSED_BYTES": "2345",
		"FEATHERBROWSER_NETWORK_MAX_REDIRECTS":          "3",
		"FEATHERBROWSER_NETWORK_MAX_CONCURRENT":         "5",
		"FEATHERBROWSER_SECURITY_OFFLINE":               "true",
		"FEATHERBROWSER_SECURITY_ALLOW_PRIVATE_NETWORK": "true",
		"FEATHERBROWSER_SECURITY_TLS_CA_FILE":           "custom-ca.pem",
		"FEATHERBROWSER_SEARCH_DEPTH":                   "deep",
		"FEATHERBROWSER_SEARCH_MAX_RESULTS":             "42",
		"FEATHERBROWSER_EXTRACT_FORMAT":                 "json",
		"FEATHERBROWSER_EXTRACT_MAX_CHARS":              "777",
		"FEATHERBROWSER_CACHE_ENABLED":                  "false",
		"FEATHERBROWSER_CACHE_TTL":                      "12h",
		"FEATHERBROWSER_BROWSER_ENGINE":                 "chromium",
		"FEATHERBROWSER_BROWSER_HEADLESS":               "false",
		"FEATHERBROWSER_LOGGING_LEVEL":                  "debug",
	}
	getenv := func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
	cfg, err := Load(LoadOptions{Getenv: getenv})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Network.Timeout.Duration() != 11*time.Second {
		t.Errorf("timeout = %v, want 11s", cfg.Network.Timeout.Duration())
	}
	if cfg.Network.MaxResponseBytes != 1234 || cfg.Network.MaxDecompressedBytes != 2345 {
		t.Errorf("byte limits = (%d, %d), want (1234, 2345)", cfg.Network.MaxResponseBytes, cfg.Network.MaxDecompressedBytes)
	}
	if cfg.Network.MaxRedirects != 3 || cfg.Network.MaxConcurrent != 5 {
		t.Errorf("redirect/concurrency limits = (%d, %d), want (3, 5)", cfg.Network.MaxRedirects, cfg.Network.MaxConcurrent)
	}
	if !cfg.Security.Offline || !cfg.Security.AllowPrivateNetwork || cfg.Security.TLSCAFile != "custom-ca.pem" {
		t.Errorf("security overrides = %+v", cfg.Security)
	}
	if cfg.Search.Depth != "deep" || cfg.Search.MaxResults != 42 {
		t.Errorf("search overrides = %+v", cfg.Search)
	}
	if cfg.Extract.Format != "json" || cfg.Extract.MaxChars != 777 {
		t.Errorf("extract overrides = %+v", cfg.Extract)
	}
	if cfg.Cache.Enabled || cfg.Cache.TTL.Duration() != 12*time.Hour {
		t.Errorf("cache overrides = %+v", cfg.Cache)
	}
	if cfg.Browser.Engine != "chromium" || cfg.Browser.Headless {
		t.Errorf("browser overrides = %+v", cfg.Browser)
	}
	if cfg.Logging.Level != "debug" {
		t.Errorf("logging level = %q, want debug", cfg.Logging.Level)
	}
}

func TestAllRequestOverrides(t *testing.T) {
	timeout := 9 * time.Second
	maxResponse := int64(111)
	maxDecompressed := int64(222)
	maxRedirects := 3
	maxConcurrent := 4
	offline := true
	allowPrivate := true
	tlsCAFile := "override-ca.pem"
	depth := "quick"
	maxResults := 7
	format := "html"
	maxChars := 333
	cacheEnabled := false
	cacheTTL := 5 * time.Hour
	engine := "chromium"
	headless := false
	logLevel := "trace"

	cfg, err := Load(LoadOptions{
		Getenv: func(string) (string, bool) { return "", false },
		Overrides: Overrides{
			NetworkTimeout:              &timeout,
			NetworkMaxResponseBytes:     &maxResponse,
			NetworkMaxDecompressedBytes: &maxDecompressed,
			NetworkMaxRedirects:         &maxRedirects,
			NetworkMaxConcurrent:        &maxConcurrent,
			Offline:                     &offline,
			AllowPrivateNetwork:         &allowPrivate,
			TLSCAFile:                   &tlsCAFile,
			SearchDepth:                 &depth,
			SearchMaxResults:            &maxResults,
			ExtractFormat:               &format,
			ExtractMaxChars:             &maxChars,
			CacheEnabled:                &cacheEnabled,
			CacheTTL:                    &cacheTTL,
			BrowserEngine:               &engine,
			BrowserHeadless:             &headless,
			LoggingLevel:                &logLevel,
		},
	})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Network.Timeout.Duration() != timeout || cfg.Network.MaxResponseBytes != maxResponse ||
		cfg.Network.MaxDecompressedBytes != maxDecompressed || cfg.Network.MaxRedirects != maxRedirects ||
		cfg.Network.MaxConcurrent != maxConcurrent {
		t.Errorf("network overrides = %+v", cfg.Network)
	}
	if cfg.Security.Offline != offline || cfg.Security.AllowPrivateNetwork != allowPrivate || cfg.Security.TLSCAFile != tlsCAFile {
		t.Errorf("security overrides = %+v", cfg.Security)
	}
	if cfg.Search.Depth != depth || cfg.Search.MaxResults != maxResults {
		t.Errorf("search overrides = %+v", cfg.Search)
	}
	if cfg.Extract.Format != format || cfg.Extract.MaxChars != maxChars {
		t.Errorf("extract overrides = %+v", cfg.Extract)
	}
	if cfg.Cache.Enabled != cacheEnabled || cfg.Cache.TTL.Duration() != cacheTTL {
		t.Errorf("cache overrides = %+v", cfg.Cache)
	}
	if cfg.Browser.Engine != engine || cfg.Browser.Headless != headless {
		t.Errorf("browser overrides = %+v", cfg.Browser)
	}
	if cfg.Logging.Level != logLevel {
		t.Errorf("logging level = %q, want %q", cfg.Logging.Level, logLevel)
	}
}

func TestConfigJSONRoundTrip(t *testing.T) {
	cfg := Default()
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded != cfg {
		t.Fatalf("JSON round-trip changed configuration: got %+v, want %+v", decoded, cfg)
	}
}

func TestEnvironmentParseErrors(t *testing.T) {
	keys := []string{
		"FEATHERBROWSER_NETWORK_TIMEOUT",
		"FEATHERBROWSER_NETWORK_MAX_RESPONSE_BYTES",
		"FEATHERBROWSER_NETWORK_MAX_DECOMPRESSED_BYTES",
		"FEATHERBROWSER_NETWORK_MAX_REDIRECTS",
		"FEATHERBROWSER_NETWORK_MAX_CONCURRENT",
		"FEATHERBROWSER_SECURITY_OFFLINE",
		"FEATHERBROWSER_SECURITY_ALLOW_PRIVATE_NETWORK",
		"FEATHERBROWSER_SEARCH_MAX_RESULTS",
		"FEATHERBROWSER_SEARCH_MODE",
		"FEATHERBROWSER_SEARCH_CATEGORY",
		"FEATHERBROWSER_EXTRACT_MAX_CHARS",
		"FEATHERBROWSER_CACHE_ENABLED",
		"FEATHERBROWSER_CACHE_TTL",
		"FEATHERBROWSER_BROWSER_HEADLESS",
	}
	for _, key := range keys {
		key := key
		t.Run(key, func(t *testing.T) {
			getenv := func(name string) (string, bool) {
				if name == key {
					return "not-a-valid-value", true
				}
				return "", false
			}
			if _, err := Load(LoadOptions{Getenv: getenv}); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("env parse error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestDurationJSONRoundTrip(t *testing.T) {
	cfg := Default()
	cfg.Network.Timeout = Duration(5 * time.Second)
	data, err := cfg.Network.Timeout.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `"5s"` {
		t.Fatalf("duration JSON = %s, want \"5s\"", data)
	}
	var parsed Duration
	if err := parsed.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}
	if parsed.Duration() != 5*time.Second {
		t.Fatalf("parsed duration = %v, want 5s", parsed.Duration())
	}
}
