package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

type cliMockProvider struct {
	name     string
	results  []featherbrowser.ProviderResult
	err      error
	requests *[]featherbrowser.ProviderRequest
}

func (p *cliMockProvider) Name() string { return p.name }
func (p *cliMockProvider) Categories() []string {
	return []string{config.CategoryGeneral, config.CategoryDocs}
}
func (p *cliMockProvider) Search(ctx context.Context, request featherbrowser.ProviderRequest) (featherbrowser.ProviderResponse, error) {
	if p.requests != nil {
		*p.requests = append(*p.requests, request)
	}
	if err := ctx.Err(); err != nil {
		return featherbrowser.ProviderResponse{}, err
	}
	if p.err != nil {
		return featherbrowser.ProviderResponse{}, p.err
	}
	return featherbrowser.ProviderResponse{Results: p.results}, nil
}

func withSearchProviders(t *testing.T, providers ...featherbrowser.SearchProvider) {
	t.Helper()
	if providers == nil {
		providers = []featherbrowser.SearchProvider{}
	}
	previous := searchClientFactory
	searchClientFactory = func(cfg config.Config) (*featherbrowser.Client, error) {
		return featherbrowser.NewWithSearchProviders(cfg, providers)
	}
	t.Cleanup(func() { searchClientFactory = previous })
}

func executeCLI(args []string, env map[string]string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	cov := map[string]string{}
	if env != nil {
		for key, value := range env {
			cov[key] = value
		}
	}
	if _, ok := cov["FEATHERBROWSER_CACHE_DIR"]; !ok {
		// Keep CLI tests isolated from the real user cache directory.
		if dir, err := os.MkdirTemp("", "featherbrowser-cli-test-cache-"); err == nil {
			defer os.RemoveAll(dir)
			cov["FEATHERBROWSER_CACHE_DIR"] = dir
		}
	}
	lookup := func(key string) (string, bool) {
		value, ok := cov[key]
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

func TestInterfaceCommandsHelpAndRejectInvalidArguments(t *testing.T) {
	for _, command := range []string{"serve", "mcp", "batch"} {
		code, stdout, stderr := executeCLI([]string{command, "--help"}, nil)
		if code != exitOK || !strings.Contains(stdout, "Usage:") || stderr != "" {
			t.Fatalf("%s help = %d %q %q", command, code, stdout, stderr)
		}
		code, _, stderr = executeCLI([]string{command, "--unknown", "--json"}, nil)
		if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
			t.Fatalf("%s invalid args = %d %q", command, code, stderr)
		}
	}
}

func TestSearchCommandOwnsProviderAndEmployee(t *testing.T) {
	var received []featherbrowser.ProviderRequest
	provider := &cliMockProvider{
		name: "mock",
		results: []featherbrowser.ProviderResult{
			{Title: "Example Result", URL: "https://Example.com/path/?utm_source=x#frag", Description: "Useful description"},
		},
		requests: &received,
	}
	withSearchProviders(t, provider)

	code, stdout, stderr := executeCLI([]string{
		"search",
		"--mode", "selected",
		"--providers", "mock",
		"--category", "docs",
		"--depth", "deep",
		"--max-results", "3",
		"--attribution",
		"Never",
		"rewrite  this query",
	}, nil)
	if code != exitOK {
		t.Fatalf("search exit = %d, stderr = %q", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("search stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, "[1] Example Result\nhttps://example.com/path\nUseful description\nSource: mock") {
		t.Fatalf("compact output = %q", stdout)
	}
	if len(received) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(received))
	}
	if received[0].Query != "Never rewrite  this query" {
		t.Errorf("provider query = %q, want unchanged", received[0].Query)
	}
	if received[0].Category != "docs" || received[0].Depth != "deep" || received[0].MaxResults != 3 {
		t.Errorf("provider request = %+v", received[0])
	}
}

func TestSearchCommandJSONPartialAndForceRefresh(t *testing.T) {
	var received []featherbrowser.ProviderRequest
	good := &cliMockProvider{
		name: "good",
		results: []featherbrowser.ProviderResult{
			{Title: "Good", URL: "https://example.com/good", Description: "good result"},
		},
		requests: &received,
	}
	bad := &cliMockProvider{
		name: "bad",
		err:  featherbrowser.NewProviderError("HTTP_ERROR", "provider returned HTTP 503", true, nil),
	}
	withSearchProviders(t, good, bad)

	code, stdout, stderr := executeCLI([]string{"search", "--json", "--mode", "selected", "--providers", "good,bad", "example"}, nil)
	if code != exitOK {
		t.Fatalf("search JSON exit = %d, stderr = %q", code, stderr)
	}
	var response featherbrowser.SearchResponse
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatalf("search JSON invalid: %v\n%s", err, stdout)
	}
	if response.Query != "example" || !response.Partial || response.CacheStatus != "miss" {
		t.Errorf("search response = %+v", response)
	}
	if len(response.Results) != 1 || response.Results[0].Title != "Good" {
		t.Fatalf("search results = %+v", response.Results)
	}
	if response.RetrievedAt.IsZero() || len(response.Providers) != 2 {
		t.Errorf("search metadata = %+v", response)
	}
	if stderr != "" {
		t.Errorf("JSON search stderr = %q, want empty", stderr)
	}

	code, stdout, stderr = executeCLI([]string{"search", "--mode", "selected", "--providers", "good", "--force-refresh", "example"}, nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("force refresh result = (%d, %q)", code, stderr)
	}
	if !strings.Contains(stdout, "[1] Good") {
		t.Fatalf("force refresh output = %q", stdout)
	}
	if len(received) != 2 {
		t.Fatalf("provider calls after force refresh = %d, want 2", len(received))
	}
	if received[0].Query != "example" || received[1].Query != "example" {
		t.Errorf("query changed: %+v", received)
	}
}

func TestSearchCommandPersistentCacheAcrossInvocations(t *testing.T) {
	cacheDir := t.TempDir()
	var calls []featherbrowser.ProviderRequest
	provider := &cliMockProvider{
		name:     "mock",
		results:  []featherbrowser.ProviderResult{{Title: "First", URL: "https://example.com/first", Description: "first"}},
		requests: &calls,
	}
	withSearchProviders(t, provider)

	runSearch := func(env map[string]string, args ...string) featherbrowser.SearchResponse {
		t.Helper()
		code, stdout, stderr := executeCLI(append([]string{"search", "--json"}, args...), env)
		if code != exitOK {
			t.Fatalf("search %v exit = %d, stderr = %q", args, code, stderr)
		}
		var response featherbrowser.SearchResponse
		if err := json.Unmarshal([]byte(stdout), &response); err != nil {
			t.Fatalf("search %v JSON invalid: %v\n%s", args, err, stdout)
		}
		return response
	}
	env := map[string]string{"FEATHERBROWSER_CACHE_DIR": cacheDir}
	base := []string{"--mode", "selected", "--providers", "mock", "persistent query"}

	first := runSearch(env, base...)
	if first.CacheStatus != "miss" || first.Results[0].Title != "First" || len(calls) != 1 {
		t.Fatalf("first invocation = %+v, calls=%d", first, len(calls))
	}

	// A second CLI invocation (fresh client, same cache directory) hits disk.
	provider.results = []featherbrowser.ProviderResult{{Title: "Second", URL: "https://example.com/second", Description: "second"}}
	hit := runSearch(env, base...)
	if hit.CacheStatus != "hit" || hit.Results[0].Title != "First" || !hit.RetrievedAt.Equal(first.RetrievedAt) || len(calls) != 1 {
		t.Fatalf("second invocation = %+v, calls=%d", hit, len(calls))
	}

	// Force-refresh bypasses and replaces the persistent entry.
	forced := runSearch(env, "--mode", "selected", "--providers", "mock", "--force-refresh", "persistent query")
	if forced.CacheStatus != "bypass" || forced.Results[0].Title != "Second" || len(calls) != 2 {
		t.Fatalf("force refresh invocation = %+v, calls=%d", forced, len(calls))
	}
	refreshed := runSearch(env, base...)
	if refreshed.CacheStatus != "hit" || refreshed.Results[0].Title != "Second" || len(calls) != 2 {
		t.Fatalf("post-refresh invocation = %+v, calls=%d", refreshed, len(calls))
	}

	// Changed query and category are isolated cache identities.
	changedQuery := runSearch(env, "--mode", "selected", "--providers", "mock", "different query")
	if changedQuery.CacheStatus != "miss" || len(calls) != 3 {
		t.Fatalf("changed query invocation = %+v, calls=%d", changedQuery, len(calls))
	}
	changedCategory := runSearch(env, "--mode", "selected", "--providers", "mock", "--category", "docs", "persistent query")
	if changedCategory.CacheStatus != "miss" || len(calls) != 4 {
		t.Fatalf("changed category invocation = %+v, calls=%d", changedCategory, len(calls))
	}

	// Offline mode may read a local cache hit without making any provider call.
	offline := runSearch(env, append([]string{"--offline"}, base...)...)
	if offline.CacheStatus != "hit" || len(calls) != 4 {
		t.Fatalf("offline cached invocation = %+v, calls=%d", offline, len(calls))
	}

	// A different cache directory is isolated.
	otherDir := t.TempDir()
	isolated := runSearch(map[string]string{"FEATHERBROWSER_CACHE_DIR": otherDir}, base...)
	if isolated.CacheStatus != "miss" || len(calls) != 5 {
		t.Fatalf("isolated cache invocation = %+v, calls=%d", isolated, len(calls))
	}

	// Expiry is enforced across separate invocations.
	expiringDir := t.TempDir()
	expiringEnv := map[string]string{"FEATHERBROWSER_CACHE_DIR": expiringDir, "FEATHERBROWSER_CACHE_TTL": "1ns"}
	expired1 := runSearch(expiringEnv, base...)
	expired2 := runSearch(expiringEnv, base...)
	if expired1.CacheStatus != "miss" || expired2.CacheStatus != "miss" || len(calls) != 7 {
		t.Fatalf("expiring cache invocations = (%+v, %+v), calls=%d", expired1, expired2, len(calls))
	}
}

func TestSearchCommandConcurrentInvocationsSharedCache(t *testing.T) {
	cacheDir := t.TempDir()
	provider := &cliMockProvider{
		name:    "mock",
		results: []featherbrowser.ProviderResult{{Title: "Concurrent", URL: "https://example.com/concurrent", Description: "shared"}},
	}
	withSearchProviders(t, provider)
	env := map[string]string{"FEATHERBROWSER_CACHE_DIR": cacheDir}
	var wg sync.WaitGroup
	errs := make(chan error, 4*3)
	for worker := 0; worker < 4; worker++ {
		for i := 0; i < 3; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				code, stdout, stderr := executeCLI([]string{"search", "--json", "--mode", "selected", "--providers", "mock", "concurrent query"}, env)
				if code != exitOK {
					errs <- fmt.Errorf("exit=%d stderr=%s", code, stderr)
					return
				}
				var response featherbrowser.SearchResponse
				if err := json.Unmarshal([]byte(stdout), &response); err != nil {
					errs <- err
					return
				}
				if response.Query != "concurrent query" || len(response.Results) != 1 || response.Results[0].Title != "Concurrent" {
					errs <- fmt.Errorf("unexpected response %+v", response)
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent CLI invocation error: %v", err)
	}
}

func TestSearchCommandAllowsFlagsAfterQuery(t *testing.T) {
	var received []featherbrowser.ProviderRequest
	provider := &cliMockProvider{
		name:     "mock",
		results:  []featherbrowser.ProviderResult{{Title: "T", URL: "https://example.com/", Description: "D"}},
		requests: &received,
	}
	withSearchProviders(t, provider)

	code, stdout, stderr := executeCLI([]string{
		"search", "literal query", "--json", "--mode", "selected", "--providers", "mock", "--category", "docs", "--depth", "quick", "--max-results", "2",
	}, nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("interleaved search = (%d, %q)", code, stderr)
	}
	var response featherbrowser.SearchResponse
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatalf("interleaved search JSON invalid: %v\n%s", err, stdout)
	}
	if response.Query != "literal query" || len(received) != 1 || received[0].Query != "literal query" {
		t.Fatalf("interleaved query changed: response=%+v request=%+v", response, received)
	}
	if received[0].Category != "docs" || received[0].Depth != "quick" || received[0].MaxResults != 2 {
		t.Fatalf("interleaved parameters = %+v", received[0])
	}
}

func TestSearchCommandErrorsAndHelp(t *testing.T) {
	withSearchProviders(t)

	code, stdout, stderr := executeCLI([]string{"search", "--help"}, nil)
	if code != exitOK || !strings.Contains(stdout, "Usage:") || !strings.Contains(stdout, "--providers") || stderr != "" {
		t.Fatalf("search help = (%d, %q, %q)", code, stdout, stderr)
	}

	code, _, stderr = executeCLI([]string{"search"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("missing query = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"search", "--json", "--mode", "selected", "--providers", "missing", "query"}, nil)
	if code != exitUsage || !strings.Contains(stderr, `"error":"INVALID_ARGUMENT"`) {
		t.Fatalf("unknown provider = (%d, %q)", code, stderr)
	}

	code, stdout, stderr = executeCLI([]string{"search", "--json", "--mode", "selected", "--providers", "", "query"}, nil)
	if code != exitUsage || stdout != "" || !strings.Contains(stderr, `"error":"INVALID_ARGUMENT"`) {
		t.Fatalf("empty providers = (%d, %q, %q)", code, stdout, stderr)
	}

	code, _, stderr = executeCLI([]string{"search", "--max-results", "0", "query"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("zero max results = (%d, %q)", code, stderr)
	}
}

func TestSearchCommandPartialPlainWarningAndNoProvider(t *testing.T) {
	var calls []featherbrowser.ProviderRequest
	good := &cliMockProvider{name: "good", results: []featherbrowser.ProviderResult{{Title: "T", URL: "https://example.com", Description: "D"}}, requests: &calls}
	bad := &cliMockProvider{name: "bad", err: featherbrowser.NewProviderError("RATE_LIMITED", "rate limited", true, nil)}
	withSearchProviders(t, good, bad)

	code, stdout, stderr := executeCLI([]string{"search", "--mode", "selected", "--providers", "good,bad", "query"}, nil)
	if code != exitOK || !strings.Contains(stdout, "[1] T") || !strings.Contains(stderr, "warning: provider bad failed: RATE_LIMITED") {
		t.Fatalf("partial plain result = (%d, %q, %q)", code, stdout, stderr)
	}

	withSearchProviders(t)
	code, _, stderr = executeCLI([]string{"search", "--json", "query"}, nil)
	if code != exitFailure || !strings.Contains(stderr, `"error":"NO_PROVIDER"`) {
		t.Fatalf("no provider result = (%d, %q)", code, stderr)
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

func extractFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>CLI Extraction</title></head><body>
			<nav>Home Pricing</nav>
			<article><h1>CLI Extraction</h1>
			<p>First paragraph stays intact.</p>
			<h2>Performance table</h2><p>Performance details.</p>
			<h2>Budget section</h2><p>Character budget details.</p>
			</article>
			<div class="comments"><h3>Comments</h3><p>A useful comment.</p></div>
			<div class="cookie-banner">Accept cookies</div>
			<footer>Footer copyright</footer></body></html>`))
		case "/missing":
			http.Error(w, "missing", http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestExtractCommandContentAndOptions(t *testing.T) {
	server := extractFixtureServer(t)
	url := server.URL + "/article"
	common := []string{"--allow-private-network"}

	code, stdout, stderr := executeCLI(append([]string{"extract"}, append(common, url)...), nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("extract default = (%d, %q)", code, stderr)
	}
	if !strings.Contains(stdout, "# CLI Extraction") || !strings.Contains(stdout, "First paragraph stays intact.") {
		t.Fatalf("default output missing content: %q", stdout)
	}
	for _, bad := range []string{"Home Pricing", "Accept cookies", "Footer copyright", "A useful comment"} {
		if strings.Contains(stdout, bad) {
			t.Errorf("default output should exclude %q: %q", bad, stdout)
		}
	}

	// Flags may follow the URL; comments/navigation are opt-in overrides.
	code, stdout, stderr = executeCLI([]string{"extract", url, "--allow-private-network", "--format", "plain", "--include-comments", "--include-navigation"}, nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("extract overrides = (%d, %q)", code, stderr)
	}
	if strings.Contains(stdout, "# CLI Extraction") || strings.Contains(stdout, "Accept cookies") || strings.Contains(stdout, "Footer copyright") {
		t.Errorf("plain/overrides output = %q", stdout)
	}
	if !strings.Contains(stdout, "A useful comment.") || !strings.Contains(stdout, "Pricing") {
		t.Errorf("overrides missing comments or navigation: %q", stdout)
	}

	// Focused query + budget + JSON response envelope.
	code, stdout, stderr = executeCLI([]string{"extract", "--json", url, "--allow-private-network", "--query", "character budget", "--max-chars", "400", "--diagnostics"}, nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("extract focused JSON = (%d, %q)", code, stderr)
	}
	var response featherbrowser.ExtractResponse
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatalf("extract JSON invalid: %v\n%s", err, stdout)
	}
	if response.Mode != featherbrowser.ExtractModeFocused || response.Format != featherbrowser.ExtractFormatMarkdown {
		t.Errorf("focused response mode/format = %q/%q", response.Mode, response.Format)
	}
	if response.CharacterSize > 400 || !response.Omitted || response.Diagnostics == nil {
		t.Errorf("focused response = %+v", response)
	}
	if !strings.Contains(response.Content, "Budget section") || !strings.Contains(response.Content, "section omitted") {
		t.Errorf("focused content = %q", response.Content)
	}

	// Section retrieval and pagination.
	code, stdout, stderr = executeCLI([]string{"extract", "--json", url, "--allow-private-network"}, nil)
	if code != exitOK {
		t.Fatalf("base JSON = (%d, %q)", code, stderr)
	}
	response = featherbrowser.ExtractResponse{}
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Sections) < 3 {
		t.Fatalf("sections = %+v", response.Sections)
	}
	sectionID := response.Sections[1].ID
	code, stdout, stderr = executeCLI([]string{"extract", "--json", url, "--allow-private-network", "--section", sectionID}, nil)
	if code != exitOK {
		t.Fatalf("section retrieval = (%d, %q)", code, stderr)
	}
	response = featherbrowser.ExtractResponse{}
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(response.Content, "Performance table") || strings.Contains(response.Content, "# CLI Extraction") {
		t.Errorf("section output = %q", response.Content)
	}

	code, stdout, stderr = executeCLI([]string{"extract", "--json", url, "--allow-private-network", "--max-chars", "120", "--page", "1"}, nil)
	if code != exitOK {
		t.Fatalf("page 1 = (%d, %q)", code, stderr)
	}
	response = featherbrowser.ExtractResponse{}
	if err := json.Unmarshal([]byte(stdout), &response); err != nil {
		t.Fatal(err)
	}
	if response.Page != 1 || response.TotalPages < 2 || response.CharacterSize > 120 {
		t.Errorf("page response = %+v", response)
	}

	// Diagnostics go to stderr in plain mode, stdout remains content only.
	code, stdout, stderr = executeCLI([]string{"extract", url, "--allow-private-network", "--diagnostics"}, nil)
	if code != exitOK {
		t.Fatalf("diagnostics plain = (%d, %q)", code, stderr)
	}
	if strings.Contains(stdout, "original_bytes") {
		t.Errorf("diagnostics leaked to stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `"original_bytes"`) || !strings.Contains(stderr, `"method"`) {
		t.Errorf("diagnostics stderr = %q", stderr)
	}

	// Raw mode returns original bytes.
	code, stdout, stderr = executeCLI([]string{"extract", url, "--allow-private-network", "--mode", "raw", "--format", "html"}, nil)
	if code != exitOK || stderr != "" {
		t.Fatalf("raw mode = (%d, %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "<!doctype html>") || !strings.Contains(stdout, "Accept cookies") {
		t.Errorf("raw output = %q", stdout)
	}
}

func TestExtractCommandErrorsAndHelp(t *testing.T) {
	server := extractFixtureServer(t)
	url := server.URL + "/article"

	code, stdout, stderr := executeCLI([]string{"extract", "--help"}, nil)
	if code != exitOK || !strings.Contains(stdout, "Usage:") || !strings.Contains(stdout, "--max-chars") || stderr != "" {
		t.Fatalf("extract help = (%d, %q, %q)", code, stdout, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("missing URL = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--json", url}, nil)
	if code != exitFailure || !strings.Contains(stderr, "PRIVATE_NETWORK_BLOCKED") {
		t.Fatalf("private network blocked = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--json", "--offline", "--allow-private-network", url}, nil)
	if code != exitFailure || !strings.Contains(stderr, `"error":"OFFLINE"`) {
		t.Fatalf("offline extract = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--allow-private-network", "--max-chars", "0", url}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("zero max chars = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--allow-private-network", "--page", "0", url}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("zero page = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--json", "--allow-private-network", server.URL + "/missing"}, nil)
	if code != exitFailure || !strings.Contains(stderr, `"error":"HTTP_ERROR"`) {
		t.Fatalf("HTTP error = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--json", "--allow-private-network", "--mode", "focused", url}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("focused without query = (%d, %q)", code, stderr)
	}

	code, _, stderr = executeCLI([]string{"extract", "--json", "--allow-private-network", url, "--section", "sec_missing"}, nil)
	if code != exitUsage || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("unknown section = (%d, %q)", code, stderr)
	}
}
