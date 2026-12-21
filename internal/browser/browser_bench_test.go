package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
	"unicode/utf8"
)

// BenchmarkBrowser uses the same local page and network policy for both tiers.
// Chromium is opt-in and requires a sandbox-capable installed executable.
func BenchmarkBrowser(b *testing.B) {
	fixture, err := os.ReadFile("testdata/compatibility.html")
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()
	n := testNetwork(b, true, false)
	for _, engine := range []string{"http", "chromium"} {
		b.Run(engine, func(b *testing.B) {
			exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
			if engine == "chromium" && exe == "" {
				b.Skip("set FEATHERBROWSER_TEST_CHROMIUM")
			}
			opts := Options{Engine: engine, Headless: true, Executable: exe, MaxRedirects: 5}
			ctx := context.Background()
			b.Run("cold-open-close", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					s, err := Open(ctx, n, opts, false, 15*time.Second)
					if err != nil {
						b.Fatal(err)
					}
					if err = s.Close(); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("warm-navigation", func(b *testing.B) {
				s, err := Open(ctx, n, opts, false, 15*time.Second)
				if err != nil {
					b.Fatal(err)
				}
				defer s.Close()
				b.ReportAllocs()
				b.ResetTimer()
				var chars int
				for i := 0; i < b.N; i++ {
					snap, err := s.Navigate(ctx, "", srv.URL+"/")
					if err != nil {
						b.Fatal(err)
					}
					chars += utf8.RuneCountInString(snap.Text)
				}
				b.ReportMetric(float64(chars)/float64(b.N), "text-chars/op")
			})
			b.Run("link-interaction", func(b *testing.B) {
				s, err := Open(ctx, n, opts, false, 15*time.Second)
				if err != nil {
					b.Fatal(err)
				}
				defer s.Close()
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					b.StopTimer()
					snap, err := s.Navigate(ctx, "", srv.URL+"/")
					if err != nil {
						b.Fatal(err)
					}
					var ref string
					for _, e := range snap.Elements {
						if e.Role == "link" {
							ref = e.ID
							break
						}
					}
					if ref == "" {
						b.Fatal("missing link")
					}
					b.StartTimer()
					if _, err = s.Act(ctx, "", Action{Type: "click", Ref: ref, Authorized: true}); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

func FuzzStaticBrowserSnapshot(f *testing.F) {
	f.Add([]byte("<title>Example</title><a href='/next'>Next</a>"))
	f.Add([]byte("<script>bad</script><a href='file:///tmp'>file</a>"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			t.Skip()
		}
		s, refs := staticSnapshot("https://example.org/", data)
		if utf8.RuneCountInString(s.Text) > 50000 || len(s.Elements) > 200 {
			t.Fatal("snapshot exceeds limits")
		}
		for _, e := range s.Elements {
			if refs[e.ID] == "" {
				t.Fatal("missing reference")
			}
		}
	})
}

// TestBrowserResourceProbe is an opt-in workload for the Linux process-tree
// sampler in benchmarks/browser_resources.py.
func TestBrowserResourceProbe(t *testing.T) {
	engine := os.Getenv("FEATHERBROWSER_RESOURCE_PROBE")
	if engine == "" {
		t.Skip("resource probe is opt-in")
	}
	fixture, err := os.ReadFile("testdata/compatibility.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()
	s, err := Open(context.Background(), testNetwork(t, true, false), Options{Engine: engine, Headless: true, Executable: os.Getenv("FEATHERBROWSER_TEST_CHROMIUM"), MaxRedirects: 5}, false, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Navigate(context.Background(), "", srv.URL); err != nil {
		t.Fatal(err)
	}
	fmt.Println("PROBE_PHASE idle")
	time.Sleep(time.Second)
	fmt.Println("PROBE_PHASE active")
	end := time.Now().Add(2 * time.Second)
	for time.Now().Before(end) {
		if _, err = s.Navigate(context.Background(), "", srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("PROBE_PHASE done")
}
