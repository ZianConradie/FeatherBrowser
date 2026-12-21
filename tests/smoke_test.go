package tests_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

type smokeProvider struct{}

func (smokeProvider) Name() string         { return "smoke" }
func (smokeProvider) Categories() []string { return []string{"general"} }
func (smokeProvider) Search(ctx context.Context, request featherbrowser.ProviderRequest) (featherbrowser.ProviderResponse, error) {
	if err := ctx.Err(); err != nil {
		return featherbrowser.ProviderResponse{}, err
	}
	return featherbrowser.ProviderResponse{Results: []featherbrowser.ProviderResult{
		{Title: "Fixture Result", URL: "https://example.com/fixture", Description: "fixture result"},
	}}, nil
}

func TestFoundationFixturePrecedenceAndPublicClient(t *testing.T) {
	fixture := filepath.Join("testdata", "config.toml")
	env := func(key string) (string, bool) {
		if key == "FEATHERBROWSER_NETWORK_TIMEOUT" {
			return "6s", true
		}
		return "", false
	}
	cfg, err := featherbrowser.LoadConfig(featherbrowser.LoadOptions{
		ConfigFile: fixture,
		Getenv:     env,
	})
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.Network.Timeout.Duration() != 6*time.Second {
		t.Fatalf("timeout = %v, want environment override 6s", cfg.Network.Timeout.Duration())
	}
	if cfg.Cache.TTL.Duration() != 2*time.Hour {
		t.Fatalf("cache TTL = %v, want fixture value 2h", cfg.Cache.TTL.Duration())
	}
	if cfg.Security.Offline || cfg.Security.AllowPrivateNetwork {
		t.Fatalf("security defaults must keep offline off and private networks blocked")
	}

	client, err := featherbrowser.NewWithSearchProviders(cfg, []featherbrowser.SearchProvider{smokeProvider{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer client.Close()
	report, err := client.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if !report.FoundationReady {
		t.Fatalf("foundation should be ready")
	}
	response, err := client.Search(context.Background(), featherbrowser.SearchRequest{Query: "fixture query"})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 1 || response.Results[0].Title != "Fixture Result" || response.CacheStatus != "miss" {
		t.Fatalf("Search() response = %+v", response)
	}
}
