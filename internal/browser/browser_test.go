package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
	"github.com/ZianConradie/FeatherBrowser/internal/security"
)

func testNetwork(t testing.TB, allow, offline bool) *network.Client {
	t.Helper()
	cfg := config.Default()
	cfg.Security.AllowPrivateNetwork = allow
	cfg.Security.Offline = offline
	n, e := network.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { n.Close() })
	return n
}
func TestHTTPBoundaries(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>Test</title><h1>Hello</h1><a href='/next'>Next</a>"))
	}))
	defer server.Close()
	ctx := context.Background()
	s, e := Open(ctx, testNetwork(t, false, false), Options{Engine: "http"}, false, 5*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Navigate(ctx, "", server.URL); !errors.Is(e, security.ErrBlockedPrivateNetwork) {
		t.Fatalf("private: %v", e)
	}
	s.Close()
	s, e = Open(ctx, testNetwork(t, true, false), Options{Engine: "http"}, false, 5*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	snap, e := s.Navigate(ctx, "", server.URL)
	if e != nil || len(snap.Elements) != 1 {
		t.Fatalf("%+v %v", snap, e)
	}
	ref := snap.Elements[0].ID
	if _, e = s.Act(ctx, "", Action{Type: "click", Ref: ref}); !errors.Is(e, ErrAction) {
		t.Fatal(e)
	}
	if _, e = s.Act(ctx, "", Action{Type: "click", Ref: ref, Authorized: true}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Act(ctx, "", Action{Type: "click", Ref: ref, Authorized: true}); !errors.Is(e, ErrReference) {
		t.Fatal(e)
	}
	if _, e = s.Act(ctx, "", Action{Type: "back"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Act(ctx, "", Action{Type: "forward"}); e != nil {
		t.Fatal(e)
	}
	before := hits.Load()
	off, e := Open(ctx, testNetwork(t, true, true), Options{Engine: "http"}, true, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer off.Close()
	if _, e = off.Navigate(ctx, "", server.URL); !errors.Is(e, security.ErrOffline) {
		t.Fatal(e)
	}
	if hits.Load() != before {
		t.Fatal("offline request escaped")
	}
	if _, e = Open(ctx, testNetwork(t, true, true), Options{Engine: "chromium"}, true, time.Second); !errors.Is(e, security.ErrOffline) {
		t.Fatal(e)
	}
	if _, e = s.Navigate(ctx, "", "file:///etc/passwd"); !errors.Is(e, security.ErrInvalidURL) {
		t.Fatal(e)
	}
}
func TestChromiumIntegration(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("set FEATHERBROWSER_TEST_CHROMIUM to a sandbox-capable executable")
	}
	var blocked atomic.Int64
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { blocked.Add(1); w.Write([]byte("private")) }))
	defer private.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/next" {
			w.Write([]byte("<title>Next</title><h1>Next page</h1>"))
			return
		}
		w.Write([]byte("<title>Fixture</title><h1 id='h'>Before</h1><a href='/next'>Next</a><input placeholder='Name'><script>document.querySelector('h1').textContent='Rendered'</script>"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, e := Open(ctx, testNetwork(t, true, false), Options{Engine: "chromium", Headless: true, Executable: exe}, false, 45*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	snap, e := s.Navigate(ctx, "", srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	if snap.Title != "Fixture" || len(snap.Elements) < 2 {
		t.Fatalf("%+v", snap)
	}
	if _, e = s.Screenshot(ctx, ""); e != nil {
		t.Fatal(e)
	}
	tab, e := s.NewTab(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Navigate(ctx, tab, srv.URL+"/next"); e != nil {
		t.Fatal(e)
	}
	if e = s.CloseTab(tab); e != nil {
		t.Fatal(e)
	}
	if blocked.Load() != 0 {
		t.Fatal("private fixture was contacted")
	}
}

func TestHTTPHistoryAndSnapshotBounds(t *testing.T) {
	body := []byte("<title>" + strings.Repeat("界", 1000) + "</title><p>" + strings.Repeat("🙂", 60000) + "</p><a href='/next'>Next</a>")
	snap, _ := staticSnapshot("https://example.org/", body)
	if utf8.RuneCountInString(snap.Title) > 512 || utf8.RuneCountInString(snap.Text) > 50000 {
		t.Fatal("snapshot exceeds bounds")
	}
	s, err := Open(context.Background(), nil, Options{Engine: "http", Fetch: func(_ context.Context, u string) (string, []byte, bool, error) {
		return u, []byte("<a href='/next'>Next</a>"), false, nil
	}}, false, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(context.Background(), "", "https://example.org/")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 150; i++ {
		page, err = s.Act(context.Background(), "", Action{Type: "click", Ref: page.Elements[0].ID, Authorized: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(s.tabs["1"].history) > 100 {
		t.Fatalf("history length %d", len(s.tabs["1"].history))
	}
}
