package featherbrowser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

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
	client, err := featherbrowser.New(featherbrowser.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()

	if _, err := client.Search(ctx, featherbrowser.SearchRequest{Query: "test"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Search error = %v, want ErrNotImplemented", err)
	}
	if _, err := client.Extract(ctx, featherbrowser.ExtractRequest{URL: "https://example.com"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Extract error = %v, want ErrNotImplemented", err)
	}
	if _, err := client.Browse(ctx, featherbrowser.BrowseRequest{URL: "https://example.com"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Browse error = %v, want ErrNotImplemented", err)
	}
	if _, err := client.Crawl(ctx, featherbrowser.CrawlRequest{URL: "https://example.com"}); !errors.Is(err, featherbrowser.ErrNotImplemented) {
		t.Fatalf("Crawl error = %v, want ErrNotImplemented", err)
	}

	var apiErr *featherbrowser.Error
	_, err = client.Search(ctx, featherbrowser.SearchRequest{Query: "test"})
	if !errors.As(err, &apiErr) || apiErr.Code != "NOT_IMPLEMENTED" || apiErr.Retryable {
		t.Fatalf("structured not-implemented error = %#v", apiErr)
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
	foundNotImplemented := false
	for _, check := range report.Checks {
		if check.Status == "not_implemented" {
			foundNotImplemented = true
		}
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
