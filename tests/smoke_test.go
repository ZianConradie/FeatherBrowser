package tests_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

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

	client, err := featherbrowser.New(cfg)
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
	if _, err := client.Search(context.Background(), featherbrowser.SearchRequest{Query: "test"}); err == nil {
		t.Fatalf("Search succeeded in Foundation milestone, want NOT_IMPLEMENTED")
	}
}
