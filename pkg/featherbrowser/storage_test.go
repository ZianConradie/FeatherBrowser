package featherbrowser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func storageClient(t *testing.T, cfg Config) *Client {
	t.Helper()
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func TestHTTPValidationRevisionsOffline(t *testing.T) {
	var version atomic.Int32
	version.Store(1)
	var calls atomic.Int32
	var mu sync.Mutex
	var headers []http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		mu.Lock()
		headers = append(headers, r.Header.Clone())
		mu.Unlock()
		v := version.Load()
		w.Header().Set("Content-Type", "text/plain")
		if r.URL.Path == "/etag" {
			etag := fmt.Sprintf(`"v%d"`, v)
			w.Header().Set("ETag", etag)
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(304)
				return
			}
		} else {
			modified := fmt.Sprintf("Mon, 02 Jan 2006 15:04:0%d GMT", v)
			w.Header().Set("Last-Modified", modified)
			if r.Header.Get("If-Modified-Since") == modified {
				w.WriteHeader(304)
				return
			}
		}
		fmt.Fprintf(w, "# Guide\n\nUseful information version %d\n", v)
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Revisions = 2
	c := storageClient(t, cfg)
	ctx := context.Background()
	get := func(path string) ExtractResponse {
		t.Helper()
		r, err := c.Extract(ctx, ExtractRequest{URL: server.URL + path, Format: "plain", Diagnostics: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := get("/etag")
	second := get("/etag")
	if first.CacheStatus != "miss" || second.CacheStatus != "validated" || !second.Diagnostics.CacheHit {
		t.Fatalf("%+v %+v", first, second)
	}
	version.Store(2)
	changed := get("/etag")
	if changed.Revision == first.Revision {
		t.Fatal("revision did not change")
	}
	revs, err := c.Revisions(ctx, first.DocumentID)
	if err != nil || len(revs) != 2 {
		t.Fatalf("%v %v", revs, err)
	}
	diff, err := c.DiffDocuments(ctx, first.DocumentID, first.Revision, changed.Revision)
	if err != nil || !strings.Contains(strings.Join(diff.Added, " "), "version 2") || !strings.Contains(strings.Join(diff.Removed, " "), "version 1") {
		t.Fatalf("%+v %v", diff, err)
	}
	if _, err = c.DiffDocuments(ctx, first.DocumentID, "", changed.Revision); err == nil {
		t.Fatal("missing baseline accepted")
	}
	if _, err = c.DiffDocuments(ctx, first.DocumentID, "rev_missing", changed.Revision); err == nil {
		t.Fatal("unknown baseline accepted")
	}
	lm := get("/modified")
	lm2 := get("/modified")
	if lm2.CacheStatus != "validated" {
		t.Fatalf("%+v %+v", lm, lm2)
	}
	mu.Lock()
	if headers[1].Get("If-None-Match") == "" || headers[len(headers)-1].Get("If-Modified-Since") == "" {
		t.Fatal("missing validators")
	}
	mu.Unlock()
	matches, err := c.LocalSearch(ctx, "Useful information", 10)
	if err != nil || len(matches) < 2 {
		t.Fatalf("%+v %v", matches, err)
	}
	offlineCfg := cfg
	offlineCfg.Security.Offline = true
	offline := storageClient(t, offlineCfg)
	before := calls.Load()
	cached, err := offline.Extract(ctx, ExtractRequest{URL: server.URL + "/etag", Format: "plain"})
	if err != nil || cached.CacheStatus != "offline" || !cached.Stale || cached.Revision != changed.Revision {
		t.Fatalf("%+v %v", cached, err)
	}
	if _, err = offline.Extract(ctx, ExtractRequest{URL: server.URL + "/missing"}); err == nil {
		t.Fatal("offline miss succeeded")
	}
	if _, err = offline.Browse(ctx, BrowseRequest{URL: server.URL}); err == nil {
		t.Fatal("browser stub succeeded")
	}
	if calls.Load() != before {
		t.Fatal("offline made a network request")
	}
	if err = offline.ClearCache(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Recall(ctx, first.DocumentID, first.Revision); err == nil {
		t.Fatal("clear did not remove revision")
	}
}
func TestPrivateAndNoStoreIsolation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		if r.URL.Path == "/no-store" {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.URL.Path == "/private" {
			w.Header().Set("Cache-Control", "private")
		}
		fmt.Fprint(w, "confidential ", r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Security.AllowPrivateNetwork = true
	c := storageClient(t, cfg)
	ctx := context.Background()
	req := ExtractRequest{URL: srv.URL + "/private", Authorization: "Bearer secret"}
	a, err := c.Extract(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Recall(ctx, a.DocumentID, a.Revision); err == nil {
		t.Fatal("private document entered shared index")
	}
	if matches, err := c.LocalSearch(ctx, "confidential", 10); err != nil || len(matches) != 0 {
		t.Fatalf("%+v %v", matches, err)
	}
	req.Authorization = "Bearer other"
	b, err := c.Extract(ctx, req)
	if err != nil || a.Revision == b.Revision {
		t.Fatalf("%+v %v", b, err)
	}
	for _, path := range []string{"/no-store", "/private"} {
		r, err := c.Extract(ctx, ExtractRequest{URL: srv.URL + path})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.Recall(ctx, r.DocumentID, r.Revision); err == nil {
			t.Fatal("unshareable response indexed")
		}
	}
	cfg.Security.Offline = true
	other := storageClient(t, cfg)
	if _, err = other.Extract(ctx, req); err == nil {
		t.Fatal("private response persisted across clients")
	}
	if _, err = c.Extract(ctx, ExtractRequest{URL: srv.URL, Authorization: "bad\nheader"}); err == nil {
		t.Fatal("accepted invalid auth")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = c.Extract(canceled, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestStatelessAndPrivateModes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello world") }))
	defer srv.Close()
	for _, mode := range []string{"stateless", "private"} {
		t.Run(mode, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Cache.Mode = mode
			cfg.Cache.Dir = t.TempDir()
			cfg.Security.AllowPrivateNetwork = true
			c := storageClient(t, cfg)
			r, err := c.Extract(context.Background(), ExtractRequest{URL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Recall(context.Background(), r.DocumentID, r.Revision)
			if mode == "stateless" && err == nil || mode == "private" && err != nil {
				t.Fatalf("recall: %v", err)
			}
			cfg.Security.Offline = true
			other := storageClient(t, cfg)
			if _, err = other.Extract(context.Background(), ExtractRequest{URL: srv.URL}); err == nil {
				t.Fatal("memory persisted")
			}
		})
	}
}
func TestSearchStaleOffline(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Cache.TTL = Duration(time.Nanosecond)
	provider := &testStorageProvider{}
	c, err := NewWithSearchProviders(cfg, []SearchProvider{provider})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	req := SearchRequest{Query: "exact query", Mode: "selected", Providers: []string{"storage"}}
	if _, err = c.Search(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	cfg.Security.Offline = true
	d, err := NewWithSearchProviders(cfg, []SearchProvider{provider})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	result, err := d.Search(context.Background(), req)
	if err != nil || !result.Stale || result.CacheStatus != "hit" || provider.calls.Load() != 1 {
		t.Fatalf("%+v %v calls=%d", result, err, provider.calls.Load())
	}
	req.Query = "different"
	if _, err = d.Search(context.Background(), req); err == nil || provider.calls.Load() != 1 {
		t.Fatalf("offline miss: %v", err)
	}
}

type testStorageProvider struct{ calls atomic.Int32 }

func (*testStorageProvider) Name() string         { return "storage" }
func (*testStorageProvider) Categories() []string { return []string{"general"} }
func (p *testStorageProvider) Search(ctx context.Context, r ProviderRequest) (ProviderResponse, error) {
	p.calls.Add(1)
	return ProviderResponse{Results: []ProviderResult{{Title: "Example", URL: "https://example.com/"}}}, nil
}

func TestRevisionReversionAndRetention(t *testing.T) {
	var version atomic.Int32
	version.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", version.Load()))
		if r.Header.Get("If-None-Match") == w.Header().Get("ETag") {
			w.WriteHeader(304)
			return
		}
		fmt.Fprintf(w, "Document version %d", version.Load())
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Revisions = 2
	c := storageClient(t, cfg)
	ctx := context.Background()
	fetch := func() ExtractResponse {
		t.Helper()
		r, err := c.Extract(ctx, ExtractRequest{URL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := fetch()
	version.Store(2)
	second := fetch()
	version.Store(1)
	again := fetch()
	if first.Revision != again.Revision || first.Revision == second.Revision {
		t.Fatal("unexpected revisions")
	}
	latest, err := c.Recall(ctx, first.DocumentID, "")
	if err != nil || latest.Revision != first.Revision {
		t.Fatalf("%+v %v", latest, err)
	}
	version.Store(3)
	third := fetch()
	revs, err := c.Revisions(ctx, first.DocumentID)
	if err != nil || len(revs) != 2 || revs[0] != third.Revision || revs[1] != first.Revision {
		t.Fatalf("%v %v", revs, err)
	}
}
func TestAuthorizationRemovedAcrossOrigins(t *testing.T) {
	var received atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(r.Header.Get("Authorization") != "")
		fmt.Fprint(w, "redirect target")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	cfg := DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	c := storageClient(t, cfg)
	if _, err := c.Extract(context.Background(), ExtractRequest{URL: source.URL, Authorization: "Bearer secret"}); err != nil {
		t.Fatal(err)
	}
	if received.Load() {
		t.Fatal("authorization forwarded to another origin")
	}
}

func TestNoStoreRemovesPreviouslyIndexedDocumentAfterHTTPExpiry(t *testing.T) {
	var noStore atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if noStore.Load() {
			w.Header().Set("Cache-Control", "no-store")
		}
		fmt.Fprint(w, "Previously indexed sensitive text")
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Cache.TTL = Duration(time.Nanosecond)
	cfg.Security.AllowPrivateNetwork = true
	c := storageClient(t, cfg)
	ctx := context.Background()
	first, err := c.Extract(ctx, ExtractRequest{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if first.StorageStatus != "indexed" {
		t.Fatalf("%+v", first)
	}
	if err = c.ClearCache(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Recall(ctx, first.DocumentID, first.Revision); err != nil {
		t.Fatal(err)
	}
	noStore.Store(true)
	if _, err = c.Extract(ctx, ExtractRequest{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Recall(ctx, first.DocumentID, first.Revision); err == nil {
		t.Fatal("no-store left previously indexed document accessible")
	}
}

func TestStorageModesDoNotWritePrivateDataToDisk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "private marker") }))
	defer srv.Close()
	for _, mode := range []string{"private", "stateless", "auto"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "must-not-exist")
			cfg := DefaultConfig()
			cfg.Cache.Dir = dir
			cfg.Cache.Mode = mode
			cfg.Security.AllowPrivateNetwork = true
			c, err := NewWithSearchProviders(cfg, []SearchProvider{&testStorageProvider{}})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			req := ExtractRequest{URL: srv.URL, Private: mode != "auto", Authorization: "Bearer secret"}
			if _, err := c.Extract(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			if mode != "auto" {
				_, err = c.Search(context.Background(), SearchRequest{Query: "private query", Mode: "selected", Providers: []string{"storage"}})
				if err != nil {
					t.Fatal(err)
				}
			}
			stats, err := c.CacheStats(context.Background())
			if mode == "auto" && (err != nil || stats.Entries != 0) {
				t.Fatalf("shared entries %+v %v", stats, err)
			}
			if mode != "auto" {
				if _, err = os.Stat(dir); !os.IsNotExist(err) {
					t.Fatalf("unexpected persistent directory: %v", err)
				}
			}
		})
	}
}

func TestOfflineCachedBodyHonorsCurrentLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, strings.Repeat("a", 1024)) }))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Security.AllowPrivateNetwork = true
	online := storageClient(t, cfg)
	if _, err := online.Extract(context.Background(), ExtractRequest{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	cfg.Security.Offline = true
	cfg.Network.MaxDecompressedBytes = 100
	offline := storageClient(t, cfg)
	_, err := offline.Extract(context.Background(), ExtractRequest{URL: srv.URL})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "DECOMPRESSED_TOO_LARGE" {
		t.Fatalf("expected size limit, got %v", err)
	}
}
func TestLocalSearchInvalidInput(t *testing.T) {
	c := storageClient(t, DefaultConfig())
	for _, q := range []string{"", "a\x00b", strings.Repeat("x", 4097)} {
		_, err := c.LocalSearch(context.Background(), q, 10)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != "INVALID_ARGUMENT" {
			t.Fatalf("%q: %v", q, err)
		}
	}
}

func TestNoStoreErrorResponsePurgesOldDocument(t *testing.T) {
	var deny atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if deny.Load() {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, "formerly public")
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	c := storageClient(t, cfg)
	ctx := context.Background()
	first, err := c.Extract(ctx, ExtractRequest{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	deny.Store(true)
	if _, err = c.Extract(ctx, ExtractRequest{URL: srv.URL}); err == nil {
		t.Fatal("expected forbidden")
	}
	if _, err = c.Recall(ctx, first.DocumentID, first.Revision); err == nil {
		t.Fatal("no-store error left indexed document")
	}
}

func TestNoStoreWinsAgainstOlderInflightWrite(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if n.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "old content")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, "private now")
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Cache.Dir = t.TempDir()
	cfg.Security.AllowPrivateNetwork = true
	c := storageClient(t, cfg)
	other := storageClient(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	type result struct {
		r   ExtractResponse
		err error
	}
	done := make(chan result, 1)
	go func() { r, e := c.Extract(ctx, ExtractRequest{URL: srv.URL}); done <- result{r, e} }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, err := other.Extract(ctx, ExtractRequest{URL: srv.URL})
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	old := <-done
	if old.err != nil {
		t.Fatal(old.err)
	}
	if _, err = c.Recall(ctx, old.r.DocumentID, old.r.Revision); err == nil {
		t.Fatal("older in-flight response repopulated withdrawn document")
	}
	cfg.Security.Offline = true
	offline := storageClient(t, cfg)
	if _, err = offline.Extract(ctx, ExtractRequest{URL: srv.URL}); err == nil {
		t.Fatal("older in-flight response repopulated HTTP cache")
	}
}

func TestDoctorReportsStorageMode(t *testing.T) {
	for _, mode := range []string{"private", "stateless"} {
		t.Run(mode, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Cache.Mode = mode
			cfg.Cache.Dir = filepath.Join(t.TempDir(), "unused")
			c := storageClient(t, cfg)
			r, err := c.Doctor(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, check := range r.Checks {
				if check.Name == "search cache" && strings.Contains(check.Detail, cfg.Cache.Dir) {
					t.Fatal("reported unused directory")
				}
				if mode == "stateless" && check.Name == "local storage" && check.Status != "disabled" {
					t.Fatalf("%+v", check)
				}
			}
		})
	}
}
