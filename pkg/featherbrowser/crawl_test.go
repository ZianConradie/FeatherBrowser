package featherbrowser_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func TestCrawlStoredRecallAndPrivate(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><title>Local guide</title><article><h1>Local guide</h1><p>Useful source information about local testing and storage.</p></article></html>`)
	}))
	defer s.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = t.TempDir()
	c, e := fb.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	depth := 0
	delay := fb.Duration(0)
	r, e := c.Crawl(context.Background(), fb.CrawlRequest{URL: s.URL, MaxDepth: &depth, Delay: &delay})
	if e != nil || len(r.Index) != 1 {
		t.Fatalf("%+v %v", r, e)
	}
	p := r.Index[0]
	if p.DocumentID == "" || p.Revision == "" || p.StorageStatus != "indexed" {
		t.Fatalf("%+v", p)
	}
	doc, e := c.Recall(context.Background(), p.DocumentID, p.Revision)
	if e != nil || doc.Text == "" || doc.URL != p.URL {
		t.Fatalf("%+v %v", doc, e)
	}
	j, e := c.StartCrawl(context.Background(), fb.CrawlRequest{URL: s.URL + "/private", MaxDepth: &depth, Delay: &delay, Private: true})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, e = j.Wait(ctx)
	if e != nil || len(r.Index) != 1 || r.Index[0].StorageStatus != "private" || r.Index[0].DocumentID != "" {
		t.Fatalf("%+v %v", r, e)
	}
	if _, e = c.Recall(ctx, p.DocumentID, ""); e != nil {
		t.Fatal(e)
	}
}

func TestCrawlSearchSeedsPreservesQuery(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><p>Source material for local testing.</p>", r.URL.Path)
	}))
	defer s.Close()
	provider := &publicMockProvider{name: "mock", results: []fb.ProviderResult{{Title: "Seed", URL: s.URL + "/seed"}}}
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Enabled = false
	c, e := fb.NewWithSearchProviders(cfg, []fb.SearchProvider{provider})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	delay := fb.Duration(0)
	q := "  exact   query  "
	r, e := c.Crawl(context.Background(), fb.CrawlRequest{URL: s.URL, Search: &fb.SearchRequest{Query: q}, Delay: &delay, DisableSitemaps: true})
	if e != nil || len(r.Index) != 2 || provider.last.Query != q {
		t.Fatalf("%+v %v query %q", r, e, provider.last.Query)
	}
	if _, e = c.StartCrawl(context.Background(), fb.CrawlRequest{URL: s.URL, Private: true, Search: &fb.SearchRequest{Query: q}}); e == nil {
		t.Fatal("private search accepted")
	}
}

func TestCrawlClearDuringFetch(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Generation</title><p>Generation recovery marker.</p>")
	}))
	defer s.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = t.TempDir()
	c, e := fb.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	delay := fb.Duration(0)
	depth := 0
	req := fb.CrawlRequest{URL: s.URL, MaxDepth: &depth, Delay: &delay, DisableSitemaps: true}
	j, e := c.StartCrawl(context.Background(), req)
	if e != nil {
		t.Fatal(e)
	}
	defer j.Cancel()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("fetch did not start")
	}
	if e = c.ClearCache(context.Background(), false); e != nil {
		t.Fatal(e)
	}
	close(release)
	r, e := j.Wait(context.Background())
	if e != nil || len(r.Index) != 1 || r.Index[0].StorageStatus != "not_indexed" || r.Index[0].DocumentID != "" {
		t.Fatalf("%+v %v", r, e)
	}
	r, e = c.Crawl(context.Background(), req)
	if e != nil || len(r.Index) != 1 || r.Index[0].StorageStatus != "indexed" {
		t.Fatalf("recovery %+v %v", r, e)
	}
}

func TestCrawlProcessTermination(t *testing.T) {
	if os.Getenv("FEATHER_CRAWL_CHILD") == "1" {
		cfg := fb.DefaultConfig()
		cfg.Security.AllowPrivateNetwork = true
		cfg.Cache.Dir = os.Getenv("FEATHER_CRAWL_DIR")
		c, e := fb.New(cfg)
		if e != nil {
			t.Fatal(e)
		}
		defer c.Close()
		delay := fb.Duration(0)
		_, e = c.Crawl(context.Background(), fb.CrawlRequest{URL: os.Getenv("FEATHER_CRAWL_URL"), Delay: &delay, DisableSitemaps: true})
		if e != nil {
			t.Fatal(e)
		}
		t.Fatal("child unexpectedly finished")
	}
	entered := make(chan struct{}, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/slow":
			entered <- struct{}{}
			<-r.Context().Done()
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<title>Journal marker</title><p>Recoverable journal marker.</p><a href="/slow">slow</a>`)
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCrawlProcessTermination$")
	cmd.Env = append(os.Environ(), "FEATHER_CRAWL_CHILD=1", "FEATHER_CRAWL_DIR="+dir, "FEATHER_CRAWL_URL="+s.URL)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = cmd.Process.Kill() }()
	select {
	case <-entered:
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("child did not reach second page: %s", output.String())
	}
	if e = cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	_ = cmd.Wait()
	cfg := fb.DefaultConfig()
	cfg.Cache.Dir = dir
	c, e := fb.New(cfg)
	if e != nil {
		t.Fatalf("reopen after termination: %v", e)
	}
	defer c.Close()
	matches, e := c.LocalSearch(context.Background(), "Recoverable journal marker", 10)
	if e != nil || len(matches) != 1 {
		t.Fatalf("recovery matches=%+v err=%v", matches, e)
	}
	doc, e := c.Recall(context.Background(), matches[0].DocumentID, matches[0].Revision)
	if e != nil || doc.Text == "" {
		t.Fatalf("recovery doc=%+v err=%v", doc, e)
	}
}

func TestCrawlRevokesPreviouslyStoredRestrictedContent(t *testing.T) {
	var restricted atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if restricted.Load() && r.URL.Path == "/" {
			w.Header().Add("Cache-Control", "public")
			w.Header().Add("Cache-Control", "no-store")
		}
		fmt.Fprint(w, `<title>Restricted marker</title><p>Previously public material.</p>`)
	}))
	defer s.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = t.TempDir()
	c, e := fb.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	delay := fb.Duration(0)
	depth := 0
	req := fb.CrawlRequest{URL: s.URL, MaxDepth: &depth, Delay: &delay, DisableSitemaps: true}
	r, e := c.Crawl(context.Background(), req)
	if e != nil || len(r.Index) != 1 || r.Index[0].DocumentID == "" {
		t.Fatalf("%+v %v", r, e)
	}
	id := r.Index[0].DocumentID
	restricted.Store(true)
	req.Private = true
	r, e = c.Crawl(context.Background(), req)
	if e != nil || len(r.Index) != 1 {
		t.Fatalf("%+v %v", r, e)
	}
	if _, e = c.Recall(context.Background(), id, ""); e != nil {
		t.Fatalf("private crawl changed public storage: %v", e)
	}
	req.Private = false
	r, e = c.Crawl(context.Background(), req)
	if e != nil || len(r.Index) != 1 || r.Index[0].StorageStatus != "private" {
		t.Fatalf("%+v %v", r, e)
	}
	if _, e = c.Recall(context.Background(), id, ""); e == nil {
		t.Fatal("restricted document remains stored")
	}
}
