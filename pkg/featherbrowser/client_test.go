package featherbrowser_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

type publicMockProvider struct {
	name    string
	results []featherbrowser.ProviderResult
	err     error
	last    featherbrowser.ProviderRequest
}

func (p *publicMockProvider) Name() string { return p.name }
func (p *publicMockProvider) Categories() []string {
	return []string{"general", "docs", "code", "news", "academic", "documentation", "repositories"}
}
func (p *publicMockProvider) Search(ctx context.Context, request featherbrowser.ProviderRequest) (featherbrowser.ProviderResponse, error) {
	if err := ctx.Err(); err != nil {
		return featherbrowser.ProviderResponse{}, err
	}
	p.last = request
	if p.err != nil {
		return featherbrowser.ProviderResponse{}, p.err
	}
	return featherbrowser.ProviderResponse{Results: p.results}, nil
}

func TestNewAndDefaultConfig(t *testing.T) {
	cfg := featherbrowser.DefaultConfig()
	client, err := featherbrowser.New(cfg)
	if err != nil {
		t.Fatalf("New(default) error = %v", err)
	}
	defer client.Close()
	if client.Config().Cache.TTL.Duration().String() != "24h0m0s" {
		t.Fatalf("default cache TTL = %v", client.Config().Cache.TTL.Duration())
	}
}

func TestNewRejectsInvalidConfigAndTLSFile(t *testing.T) {
	cfg := featherbrowser.DefaultConfig()
	cfg.Search.Depth = "invalid"
	if _, err := featherbrowser.New(cfg); err == nil {
		t.Fatal("New(invalid config) succeeded, want error")
	} else {
		var apiErr *featherbrowser.Error
		if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_CONFIG" {
			t.Fatalf("invalid config error = %#v, want INVALID_CONFIG", err)
		}
	}

	cfg = featherbrowser.DefaultConfig()
	cfg.Security.TLSCAFile = "/path/that/does/not/exist.pem"
	if _, err := featherbrowser.New(cfg); err == nil {
		t.Fatal("New(missing CA) succeeded, want error")
	}
}

func TestCapabilitySkeletonsAndContext(t *testing.T) {
	mock := &publicMockProvider{name: "mock", results: []featherbrowser.ProviderResult{{Title: "T", URL: "https://example.com/", Description: "D"}}}
	client, err := featherbrowser.NewWithSearchProviders(featherbrowser.DefaultConfig(), []featherbrowser.SearchProvider{mock})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()

	response, err := client.Search(ctx, featherbrowser.SearchRequest{Query: "test"})
	if err != nil {
		t.Fatalf("Search error = %v", err)
	}
	if len(response.Results) != 1 || response.Results[0].URL != "https://example.com/" {
		t.Fatalf("Search response = %+v", response)
	}
	if mock.last.Query != "test" {
		t.Fatalf("provider query = %q, want test", mock.last.Query)
	}
	if len(client.SearchProviderStats()) != 1 || client.SearchProviderStats()[0].Requests != 1 {
		t.Fatalf("provider stats = %+v", client.SearchProviderStats())
	}

	if _, err := client.Browse(ctx, featherbrowser.BrowseRequest{URL: "https://example.com"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Browse error = %v, want ErrNotImplemented", err)
	}
	if _, err := client.Crawl(ctx, featherbrowser.CrawlRequest{URL: "https://example.com"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Crawl error = %v, want ErrNotImplemented", err)
	}

	var apiErr *featherbrowser.Error
	_, err = client.Extract(ctx, featherbrowser.ExtractRequest{URL: "not-a-url"})
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" || apiErr.Retryable {
		t.Fatalf("structured invalid extract error = %#v", apiErr)
	}
	_, err = client.Extract(nil, featherbrowser.ExtractRequest{URL: "https://example.com"})
	if !errors.As(err, &apiErr) || apiErr.Code != "CANCELED" && apiErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("nil context Extract error = %#v", apiErr)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.Search(canceled, featherbrowser.SearchRequest{Query: "test"})
	if !errors.Is(err, context.Canceled) || !errors.As(err, &apiErr) || apiErr.Code != "CANCELED" {
		t.Fatalf("canceled Search error = %#v, want wrapped context.Canceled", err)
	}
	_, err = client.Search(nil, featherbrowser.SearchRequest{Query: "test"})
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("nil context error = %#v, want INVALID_ARGUMENT", err)
	}
}

func TestSearchErrorsAreStable(t *testing.T) {
	cfg := featherbrowser.DefaultConfig()
	client, err := featherbrowser.NewWithSearchProviders(cfg, []featherbrowser.SearchProvider{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	var apiErr *featherbrowser.Error
	_, err = client.Search(context.Background(), featherbrowser.SearchRequest{Query: "test"})
	if !errors.As(err, &apiErr) || apiErr.Code != "NO_PROVIDER" {
		t.Fatalf("no provider error = %#v", err)
	}
	_, err = client.Search(context.Background(), featherbrowser.SearchRequest{Query: ""})
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("empty query error = %#v", err)
	}

	failing := &publicMockProvider{name: "failing", err: featherbrowser.NewError("HTTP_ERROR", "provider returned HTTP 503", true, nil)}
	client2, err := featherbrowser.NewWithSearchProviders(cfg, []featherbrowser.SearchProvider{failing})
	if err != nil {
		t.Fatal(err)
	}
	defer client2.Close()
	_, err = client2.Search(context.Background(), featherbrowser.SearchRequest{Query: "test"})
	apiErr = nil
	if !errors.As(err, &apiErr) || apiErr.Code != "SEARCH_FAILED" || !apiErr.Retryable {
		t.Fatalf("all failed error = %#v", err)
	}
}

func TestDoctorReport(t *testing.T) {
	client, err := featherbrowser.New(featherbrowser.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	report, err := client.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if !report.FoundationReady {
		t.Fatalf("foundation should be ready in Milestone 1")
	}
	if len(report.Checks) == 0 {
		t.Fatalf("doctor report has no checks")
	}
	foundSearch := false
	foundNotImplemented := false
	for _, check := range report.Checks {
		if check.Name == "search providers" && check.Status == "available" {
			foundSearch = true
		}
		if check.Status == "not_implemented" {
			foundNotImplemented = true
		}
	}
	if !foundSearch {
		t.Fatalf("doctor report should report search providers available: %+v", report.Checks)
	}
	if !foundNotImplemented {
		t.Fatalf("doctor report should identify later-milestone capabilities as not_implemented")
	}
	if _, err := client.Doctor(nil); err == nil {
		t.Fatalf("Doctor(nil) succeeded, want error")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Doctor(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Doctor(canceled) error = %v, want context.Canceled", err)
	}
}

func TestLoadConfigPublicAlias(t *testing.T) {
	cfg, err := featherbrowser.LoadConfig(featherbrowser.LoadOptions{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.Search.Depth != "standard" {
		t.Fatalf("default search depth = %q, want standard", cfg.Search.Depth)
	}
}

func TestLoadConfigReturnsStructuredErrors(t *testing.T) {
	dir := t.TempDir()
	noEnv := func(string) (string, bool) { return "", false }

	_, err := featherbrowser.LoadConfig(featherbrowser.LoadOptions{
		ConfigFile: filepath.Join(dir, "missing.toml"),
		Getenv:     noEnv,
	})
	var apiErr *featherbrowser.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "CONFIG_READ_ERROR" || apiErr.Retryable {
		t.Fatalf("missing config error = %#v, want structured CONFIG_READ_ERROR", err)
	}

	bad := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(bad, []byte("[network\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = featherbrowser.LoadConfig(featherbrowser.LoadOptions{ConfigFile: bad, Getenv: noEnv})
	apiErr = nil
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_CONFIG" || apiErr.Retryable {
		t.Fatalf("malformed config error = %#v, want structured INVALID_CONFIG", err)
	}
}

func TestDurationAndSectionAliasesAreUsable(t *testing.T) {
	cfg := featherbrowser.DefaultConfig()
	cfg.Network = featherbrowser.NetworkConfig{
		Timeout:              featherbrowser.Duration(5 * time.Second),
		MaxResponseBytes:     cfg.Network.MaxResponseBytes,
		MaxDecompressedBytes: cfg.Network.MaxDecompressedBytes,
		MaxRedirects:         cfg.Network.MaxRedirects,
		MaxConcurrent:        cfg.Network.MaxConcurrent,
	}
	cfg.Search = featherbrowser.SearchConfig{Depth: "deep", MaxResults: 5}
	client, err := featherbrowser.New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer client.Close()
	if client.Config().Network.Timeout.Duration() != 5*time.Second {
		t.Fatalf("timeout = %v, want 5s", client.Config().Network.Timeout.Duration())
	}
	if client.Config().Search != cfg.Search {
		t.Fatalf("search config = %+v, want %+v", client.Config().Search, cfg.Search)
	}
}

func TestExtractPublicAPIWithLocalServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Client Page</title></head><body>
		<nav>Home Pricing</nav><article><h1>Client Page</h1><p>Public API extraction works locally.</p>
		<h2>Details</h2><p>Second section text.</p></article><footer>Footer noise</footer></body></html>`))
	}))
	defer server.Close()

	cfg := featherbrowser.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Extract.Format = featherbrowser.ExtractFormatPlain
	cfg.Extract.MaxChars = 500
	client, err := featherbrowser.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	response, err := client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL})
	if err != nil {
		t.Fatalf("Extract error = %v", err)
	}
	if response.Format != featherbrowser.ExtractFormatPlain || response.Mode != featherbrowser.ExtractModeMain {
		t.Fatalf("extract defaults = %q/%q", response.Format, response.Mode)
	}
	if response.CharacterSize > 500 || response.CharacterSize == 0 {
		t.Fatalf("character size = %d", response.CharacterSize)
	}
	for _, want := range []string{"Client Page", "Public API extraction works locally.", "Details"} {
		if !strings.Contains(response.Content, want) {
			t.Errorf("content missing %q: %s", want, response.Content)
		}
	}
	for _, bad := range []string{"Home Pricing", "Footer noise"} {
		if strings.Contains(response.Content, bad) {
			t.Errorf("content should not contain %q: %s", bad, response.Content)
		}
	}
	if response.DocumentID == "" || response.Revision == "" || response.RetrievedAt.IsZero() {
		t.Errorf("missing provenance: %+v", response)
	}

	maxChars := 80
	bounded, err := client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL, MaxChars: maxChars})
	if err != nil {
		t.Fatal(err)
	}
	if bounded.CharacterSize > maxChars {
		t.Fatalf("budget exceeded: %d > %d", bounded.CharacterSize, maxChars)
	}

	focused, err := client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL, Query: "second section"})
	if err != nil {
		t.Fatal(err)
	}
	if focused.Mode != featherbrowser.ExtractModeFocused {
		t.Errorf("focused mode = %q", focused.Mode)
	}

	// Offline mode prevents the request before it reaches the server.
	offlineCfg := cfg
	offlineCfg.Security.Offline = true
	offline, err := featherbrowser.New(offlineCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer offline.Close()
	_, err = offline.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL})
	var apiErr *featherbrowser.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "OFFLINE" {
		t.Fatalf("offline extract error = %#v", err)
	}

	// Structured errors for invalid options and unsupported formats.
	_, err = client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL, Mode: "bogus"})
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("invalid mode error = %#v", err)
	}
	_, err = client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: server.URL, Sections: []string{"sec_missing"}})
	if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" {
		t.Fatalf("unknown section error = %#v", err)
	}

	binary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0x00, 0x01, 0x02, 0xff})
	}))
	defer binary.Close()
	_, err = client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: binary.URL})
	if !errors.As(err, &apiErr) || apiErr.Code != "UNSUPPORTED_FORMAT" {
		t.Fatalf("unsupported format error = %#v", err)
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer notFound.Close()
	_, err = client.Extract(context.Background(), featherbrowser.ExtractRequest{URL: notFound.URL})
	if !errors.As(err, &apiErr) || apiErr.Code != "HTTP_ERROR" || apiErr.Retryable {
		t.Fatalf("HTTP status error = %#v", err)
	}
}
