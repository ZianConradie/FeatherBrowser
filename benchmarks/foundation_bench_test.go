package benchmarks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
	"github.com/ZianConradie/FeatherBrowser/internal/security"
)

// These benchmarks cover the Milestone 1 shared foundations. They use local
// in-process data and loopback test servers only; they do not perform live
// Internet requests and are not performance targets or superiority claims.

func BenchmarkConfigDefaultsValidate(b *testing.B) {
	cfg := config.Default()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := cfg.Validate(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkConfigLoadWithTOMLAndOverrides(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte("[network]\ntimeout = \"5s\"\nmax_response_bytes = 4096\n[logging]\nlevel = \"info\"\n")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		b.Fatal(err)
	}
	getenv := func(key string) (string, bool) {
		if key == "FEATHERBROWSER_NETWORK_TIMEOUT" {
			return "6s", true
		}
		return "", false
	}
	timeout := 7 * time.Second
	opts := config.LoadOptions{
		ConfigFile: path,
		Getenv:     getenv,
		Overrides:  config.Overrides{NetworkTimeout: &timeout},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cfg, err := config.Load(opts)
		if err != nil {
			b.Fatal(err)
		}
		if cfg.Network.Timeout.Duration() != timeout {
			b.Fatalf("unexpected timeout %v", cfg.Network.Timeout.Duration())
		}
	}
}

func BenchmarkConfigJSONMarshal(b *testing.B) {
	cfg := config.Default()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(cfg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValidateURL(b *testing.B) {
	raw := "https://example.com:8443/docs/page?q=test#section"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := security.ValidateURL(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIsBlockedIP(b *testing.B) {
	addrs := []netip.Addr{
		netip.MustParseAddr("8.8.8.8"),
		netip.MustParseAddr("1.1.1.1"),
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("10.0.0.1"),
		netip.MustParseAddr("169.254.1.1"),
		netip.MustParseAddr("2606:4700:4700::1111"),
		netip.MustParseAddr("fc00::1"),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, addr := range addrs {
			_ = security.IsBlockedIP(addr)
		}
	}
}

func BenchmarkLocalHTTPGet(b *testing.B) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("local benchmark response"))
	}))
	defer server.Close()

	cfg := config.Default()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Network.Timeout = config.Duration(5 * time.Second)
	client, err := network.New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	defer client.Close()

	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response, err := client.Get(ctx, server.URL)
		if err != nil {
			b.Fatal(err)
		}
		if string(response.Body) != "local benchmark response" {
			b.Fatalf("unexpected body %q", response.Body)
		}
	}
	b.StopTimer()
}
