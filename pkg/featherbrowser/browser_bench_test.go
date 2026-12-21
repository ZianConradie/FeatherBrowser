package featherbrowser_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

// BenchmarkBrowserPublic measures the actual client API with the cache in
// memory. Each concurrent batch opens four independent sessions.
func BenchmarkBrowserPublic(b *testing.B) {
	fixture := `<title>Documentation</title><main><h1>Guide</h1><p>Useful content.</p><a href="/next">Next</a></main>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, fixture)
	}))
	defer srv.Close()
	for _, engine := range []string{"http", "chromium"} {
		b.Run(engine, func(b *testing.B) {
			exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
			if engine == "chromium" && exe == "" {
				b.Skip("set FEATHERBROWSER_TEST_CHROMIUM")
			}
			cfg := fb.DefaultConfig()
			cfg.Security.AllowPrivateNetwork = true
			client, err := fb.New(cfg)
			if err != nil {
				b.Fatal(err)
			}
			defer client.Close()
			opts := fb.BrowserOptions{Engine: engine, Executable: exe}
			ctx := context.Background()
			b.Run("session-create-close", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					s, err := client.OpenBrowser(ctx, opts)
					if err != nil {
						b.Fatal(err)
					}
					if err = s.Close(); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("navigate-extract", func(b *testing.B) {
				s, err := client.OpenBrowser(ctx, opts)
				if err != nil {
					b.Fatal(err)
				}
				defer s.Close()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err = s.Navigate(ctx, "", srv.URL); err != nil {
						b.Fatal(err)
					}
					if _, err = s.Extract(ctx, "", fb.ExtractRequest{Format: "plain"}); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("four-concurrent-sessions", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var wg sync.WaitGroup
					errs := make(chan error, 4)
					for j := 0; j < 4; j++ {
						wg.Add(1)
						go func() {
							defer wg.Done()
							s, err := client.OpenBrowser(ctx, opts)
							if err != nil {
								errs <- err
								return
							}
							defer s.Close()
							if _, err = s.Navigate(ctx, "", srv.URL); err != nil {
								errs <- err
								return
							}
							if _, err = s.Extract(ctx, "", fb.ExtractRequest{Format: "plain"}); err != nil {
								errs <- err
							}
						}()
					}
					wg.Wait()
					close(errs)
					for err := range errs {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// TestBrowserPublicResourceProbe supplies idle and active phases for the
// Linux process-tree sampler. It is excluded from ordinary test runs.
func TestBrowserPublicResourceProbe(t *testing.T) {
	engine := os.Getenv("FEATHERBROWSER_RESOURCE_PROBE")
	if engine == "" {
		t.Skip("resource probe is opt-in")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Guide</title><main><h1>Useful content</h1><p>Details.</p></main>")
	}))
	defer srv.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	c, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	var sessions []*fb.BrowserSession
	for i := 0; i < 4; i++ {
		s, err := c.OpenBrowser(ctx, fb.BrowserOptions{Engine: engine, Executable: os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err = s.Navigate(ctx, "", srv.URL); err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, s)
	}
	fmt.Println("PROBE_PHASE idle")
	time.Sleep(time.Second)
	fmt.Println("PROBE_PHASE active")
	deadline := time.Now().Add(2 * time.Second)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for _, s := range sessions {
		wg.Add(1)
		go func(s *fb.BrowserSession) {
			defer wg.Done()
			for time.Now().Before(deadline) {
				if _, err := s.Navigate(ctx, "", srv.URL); err != nil {
					errs <- err
					return
				}
				if _, err := s.Extract(ctx, "", fb.ExtractRequest{Format: "plain"}); err != nil {
					errs <- err
					return
				}
			}
		}(s)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	fmt.Println("PROBE_PHASE done")
}
