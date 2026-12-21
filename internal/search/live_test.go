//go:build live

package search

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
)

// Live provider tests are explicitly opt-in and excluded from ordinary test
// runs by the "live" build tag. Enable with:
//
//	FEATHERBROWSER_LIVE_TESTS=1 go test -tags=live ./internal/search -run TestLive -v
func liveProviders(t *testing.T) (*Engine, func()) {
	t.Helper()
	if os.Getenv("FEATHERBROWSER_LIVE_TESTS") != "1" {
		t.Skip("set FEATHERBROWSER_LIVE_TESTS=1 and use -tags=live to run live provider tests")
	}
	cfg := config.Default()
	cfg.Network.Timeout = config.Duration(20 * time.Second)
	client, err := network.New(cfg)
	if err != nil {
		t.Fatalf("network.New() error = %v", err)
	}
	providerList := NewDefaultProviders(client)
	engine, err := NewEngine(EngineOptions{Config: cfg, Providers: providerList})
	if err != nil {
		_ = client.Close()
		t.Fatalf("NewEngine() error = %v", err)
	}
	return engine, func() { _ = client.Close() }
}

func TestLiveWikipediaAndWikinews(t *testing.T) {
	engine, cleanup := liveProviders(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	response, err := engine.Search(ctx, Request{
		Query:      "Go programming language",
		Mode:       ModeSelected,
		Providers:  []string{"wikipedia"},
		Category:   CategoryGeneral,
		MaxResults: 3,
	})
	if err != nil {
		t.Fatalf("wikipedia live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("wikipedia live search returned no results")
	}

	response, err = engine.Search(ctx, Request{
		Query:      "technology",
		Mode:       ModeSelected,
		Providers:  []string{"wikinews"},
		Category:   CategoryNews,
		MaxResults: 3,
	})
	if err != nil {
		t.Fatalf("wikinews live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("wikinews live search returned no results")
	}
}

func TestLiveGitHubAndStackExchange(t *testing.T) {
	engine, cleanup := liveProviders(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	response, err := engine.Search(ctx, Request{
		Query:      "language:go context cancellation",
		Mode:       ModeSelected,
		Providers:  []string{"github"},
		Category:   CategoryRepositories,
		MaxResults: 5,
	})
	if err != nil {
		t.Fatalf("github live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("github live search returned no results")
	}

	response, err = engine.Search(ctx, Request{
		Query:      "go context cancellation",
		Mode:       ModeSelected,
		Providers:  []string{"stackexchange"},
		Category:   CategoryCode,
		MaxResults: 5,
	})
	if err != nil {
		t.Fatalf("stackexchange live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("stackexchange live search returned no results")
	}
}

func TestLiveFreeSerpAndTavily(t *testing.T) {
	engine, cleanup := liveProviders(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	response, err := engine.Search(ctx, Request{
		Query:      "Go programming language",
		Mode:       ModeSelected,
		Providers:  []string{"freeserp"},
		Category:   CategoryGeneral,
		MaxResults: 3,
	})
	if err != nil {
		t.Fatalf("freeserp live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("freeserp live search returned no results")
	}

	response, err = engine.Search(ctx, Request{
		Query:      "Go programming language",
		Mode:       ModeSelected,
		Providers:  []string{"tavily"},
		Category:   CategoryGeneral,
		MaxResults: 3,
	})
	if err != nil {
		var allErr *AllProvidersError
		if errors.As(err, &allErr) && len(allErr.Statuses) == 1 && allErr.Statuses[0].Code == "RATE_LIMITED" {
			t.Logf("tavily keyless endpoint rate-limited this IP; provider correctly surfaced RATE_LIMITED")
			return
		}
		t.Fatalf("tavily live search error = %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatalf("tavily live search returned no results")
	}
}
