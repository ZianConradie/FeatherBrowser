package crawl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/extract"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
)

func options(raw string) Options {
	return Options{URL: raw, Scope: "domain", Order: "bfs", Engine: "http", MaxPages: 30, MaxDepth: 3, Workers: 4, MaxRequests: 200, MaxBytes: 32 << 20, MaxOutputChars: 65536, MaxDuration: 10 * time.Second, RequestTimeout: 2 * time.Second, MaxRedirects: 5, DisableSitemaps: true}
}
func testNetwork(t testing.TB, private bool) *network.Client {
	t.Helper()
	cfg := config.Default()
	cfg.Security.AllowPrivateNetwork = private
	n, e := network.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}
func runJob(t testing.TB, n Network, o Options) Result {
	t.Helper()
	j, e := Start(context.Background(), n, o, func(_ context.Context, f *extract.Fetched) (Page, error) {
		return Page{Title: f.FinalURL, Chars: len(f.Body), StorageStatus: "indexed"}, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	r, e := j.Wait(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func htmlPage(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, s)
}

func TestCrawlPoliciesAndDiscovery(t *testing.T) {
	var blocked, hidden atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /blocked\nAllow: /blocked/open\nSitemap: http://"+r.Host+"/map.xml\n")
		case "/map.xml":
			fmt.Fprintf(w, "<urlset><url><loc>http://%s/map-page</loc></url></urlset>", r.Host)
		case "/":
			htmlPage(w, `<title>Root</title><link rel="canonical" href="/"><a href="/a#x">A</a><a href="/a">A again</a><a href="/blocked">blocked</a><a href="/blocked/open">open</a><a href="/redir">redirect</a><a href="/quiet">quiet</a><a href="/dup">dup</a><a href="/same">same</a>`)
		case "/a":
			htmlPage(w, `<meta name="robots" content="noindex,nofollow"><a href="/hidden">hidden</a>`)
		case "/blocked":
			blocked.Add(1)
			htmlPage(w, "blocked")
		case "/hidden":
			hidden.Add(1)
		case "/redir":
			http.Redirect(w, r, "/blocked", 302)
		case "/quiet":
			w.Header().Set("Cache-Control", "private")
			htmlPage(w, "private")
		case "/dup", "/same":
			htmlPage(w, "identical content")
		default:
			htmlPage(w, r.URL.Path)
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.DisableSitemaps = false
	r := runJob(t, testNetwork(t, true), o)
	if r.State != "completed" || blocked.Load() != 0 || hidden.Load() != 0 {
		t.Fatalf("result %+v blocked=%d hidden=%d", r, blocked.Load(), hidden.Load())
	}
	pages := map[string]Page{}
	for _, p := range r.Index {
		pages[strings.TrimPrefix(p.URL, s.URL)] = p
	}
	if len(pages) != 7 || pages["/a"].StorageStatus != "noindex" || pages["/quiet"].StorageStatus != "private" || pages["/"].Canonical != s.URL+"/" || pages["/map-page"].URL == "" {
		t.Fatalf("pages %+v failures %+v", pages, r.Failures)
	}
	if pages["/dup"].DuplicateOf == "" && pages["/same"].DuplicateOf == "" {
		t.Fatal("missing content duplicate")
	}
	if len(r.Failures) != 2 {
		t.Fatalf("failures %+v", r.Failures)
	}
}
func TestLimitsScopeAndSecurity(t *testing.T) {
	var count atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		count.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://example.invalid/", 302)
			return
		}
		htmlPage(w, fmt.Sprintf(`<a href="/trap?n=%d">next</a><a href="/redirect">redirect</a>`, count.Load()))
	}))
	defer s.Close()
	o := options(s.URL)
	o.MaxPages = 4
	o.MaxDepth = 10
	o.DisableSitemaps = true
	r := runJob(t, testNetwork(t, true), o)
	if r.Attempted != 4 || r.Reason != "page_limit" || count.Load() > 4 {
		t.Fatalf("%+v count %d", r, count.Load())
	}
	o = options(s.URL)
	o.MaxDepth = 0
	r = runJob(t, testNetwork(t, true), o)
	if r.Attempted != 1 {
		t.Fatalf("depth %+v", r)
	}
	o = options(s.URL)
	o.MaxRequests = 1
	r = runJob(t, testNetwork(t, true), o)
	if r.State != "limited" || r.Reason != "resource_limit" {
		t.Fatalf("budget %+v", r)
	}
	r = runJob(t, testNetwork(t, false), options(s.URL))
	if len(r.Index) != 0 || len(r.Failures) == 0 {
		t.Fatalf("private access not blocked %+v", r)
	}
	sc, _ := makeScope("https://a.example.com/docs", "subtree")
	for _, u := range []string{"https://a.example.com/docs/../secret", "https://a.example.com/docs/%2e%2e/secret", "https://a.example.com/docs%2f..%2fsecret", "https://evil.example.com/docs"} {
		if sc.allows(u) {
			t.Errorf("allowed %s", u)
		}
	}
}
func TestRobotsRules(t *testing.T) {
	r := parseRobots([]byte("User-agent: *\nDisallow: /\nUser-agent: FeatherBrowser\nDisallow: /private\nAllow: /private/open\nDisallow: /x*end$\nDisallow: /caf%C3%A9\nCrawl-delay: 0.5\n"))
	for path, want := range map[string]bool{"/": true, "/%70rivate": false, "/private/open": true, "/x123end": false, "/x123end?q": true, "/café": false} {
		if got := r.allows("https://example.com" + path); got != want {
			t.Errorf("%s = %v want %v", path, got, want)
		}
	}
	if r.delay != 500*time.Millisecond {
		t.Fatal(r.delay)
	}
}
func TestPauseCancelAndConcurrency(t *testing.T) {
	entered := make(chan struct{}, 10)
	release := make(chan struct{})
	var active, peak atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			htmlPage(w, `<a href="/1">1</a><a href="/2">2</a><a href="/3">3</a><a href="/4">4</a>`)
			return
		}
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		entered <- struct{}{}
		select {
		case <-release:
			htmlPage(w, "done")
		case <-r.Context().Done():
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.Workers = 2
	j, e := Start(context.Background(), testNetwork(t, true), o, func(context.Context, *extract.Fetched) (Page, error) { return Page{}, nil })
	if e != nil {
		t.Fatal(e)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("workers did not start")
	}
	if !j.Pause() {
		t.Fatal("pause rejected")
	}
	close(release)
	deadline := time.After(3 * time.Second)
	for j.Snapshot().State != "paused" {
		select {
		case <-deadline:
			t.Fatal("did not pause")
		case <-time.After(time.Millisecond):
		}
	}
	if !j.Resume() {
		t.Fatal("resume rejected")
	}
	r, e := j.Wait(context.Background())
	if e != nil || r.Attempted != 5 || peak.Load() > 2 {
		t.Fatalf("%+v %v peak %d", r, e, peak.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	j, e = Start(ctx, testNetwork(t, true), o, func(context.Context, *extract.Fetched) (Page, error) { return Page{}, nil })
	if e != nil {
		t.Fatal(e)
	}
	r, _ = j.Wait(context.Background())
	if r.State != "canceled" {
		t.Fatalf("%+v", r)
	}
}
func TestFailureRecoveryAndPacing(t *testing.T) {
	var tries atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if tries.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		htmlPage(w, "recovered")
	}))
	defer s.Close()
	o := options(s.URL)
	o.Retries = 1
	o.Delay = 25 * time.Millisecond
	r := runJob(t, testNetwork(t, true), o)
	if len(r.Index) != 1 || tries.Load() != 2 || r.Requests != 3 {
		t.Fatalf("%+v tries %d", r, tries.Load())
	}
	tr := newTransport(testNetwork(t, true), scope{}, o)
	now := time.Unix(100, 0)
	if d := tr.paceDelay("host", now); d != 0 {
		t.Fatal(d)
	}
	if d := tr.paceDelay("host", now.Add(5*time.Millisecond)); d != 20*time.Millisecond {
		t.Fatalf("delay %v", d)
	}
	if d := tr.paceDelay("host", now.Add(25*time.Millisecond)); d != 0 {
		t.Fatal(d)
	}
}
func TestRelevanceAndSitemapParsing(t *testing.T) {
	links := linksFrom("https://example.com/", []byte(`<a href="/one">Climate <b>research</b></a><a rel="nofollow" href="/bad">bad</a>`), "")
	if len(links.links) != 1 || score(links.labels[links.links[0]], "climate research") != 2 {
		t.Fatalf("%+v", links)
	}
	for _, body := range []string{"<!DOCTYPE x><urlset/>", "<bad/>", "<urlset><url>"} {
		if _, _, e := parseSitemap([]byte(body), 10); e == nil {
			t.Errorf("accepted %q", body)
		}
	}
	locs, _, e := parseSitemap([]byte("<urlset><other><loc>bad</loc></other><url><loc>good</loc></url></urlset>"), 10)
	if e != nil || len(locs) != 1 || locs[0] != "good" {
		t.Fatalf("%v %v", locs, e)
	}
}
func FuzzNormalize(f *testing.F) {
	for _, s := range []string{"https://example.com/a#x", "http://127.0.0.1/", "file:///etc/passwd", "https://example.com/%2e%2e/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, e := Normalize(s)
		if e != nil {
			return
		}
		n2, e := Normalize(n)
		if e != nil || n != n2 {
			t.Fatalf("not idempotent %q %q %v", n, n2, e)
		}
	})
}
func FuzzRobots(f *testing.F) {
	f.Add([]byte("User-agent: *\nDisallow: /private"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 512<<10 {
			t.Skip()
		}
		r := parseRobots(b)
		_ = r.allows("https://example.com/private")
	})
}
func FuzzSitemap(f *testing.F) {
	f.Add([]byte("<urlset><url><loc>https://example.com/</loc></url></urlset>"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 512<<10 {
			t.Skip()
		}
		_, _, _ = parseSitemap(b, 100)
	})
}
func BenchmarkCrawlLocal(b *testing.B) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			htmlPage(w, `<a href="/a">a</a><a href="/b">b</a><a href="/c">c</a>`)
			return
		}
		htmlPage(w, r.URL.Path)
	}))
	defer s.Close()
	n := testNetwork(b, true)
	o := options(s.URL)
	o.DisableSitemaps = true
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := runJob(b, n, o)
		if len(r.Index) != 4 {
			b.Fatal(r)
		}
	}
}

func TestSchedulingAndExternalScope(t *testing.T) {
	var externalHits atomic.Int32
	ext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		externalHits.Add(1)
		htmlPage(w, "external")
	}))
	defer ext.Close()
	external := strings.Replace(ext.URL, "127.0.0.1", "localhost", 1)
	root := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/":
			htmlPage(w, fmt.Sprintf(`<a href="/a">ordinary</a><a href="/b">Climate research</a><a href="%s/relevant">Climate</a><a href="%s/other">other</a>`, external, external))
		case "/a":
			htmlPage(w, `<a href="/a1">nested</a>`)
		default:
			htmlPage(w, r.URL.Path)
		}
	}))
	defer root.Close()
	n := testNetwork(t, true)
	for _, tc := range []struct {
		order, scope, query string
		want                []string
	}{
		{"bfs", "domain", "", []string{"/", "/a", "/b", "/a1"}},
		{"dfs", "domain", "", []string{"/", "/b", "/a", "/a1"}},
		{"relevance", "domain", "Climate research", []string{"/", "/b", "/a", "/a1"}},
	} {
		o := options(root.URL)
		o.Order = tc.order
		o.Scope = tc.scope
		o.Query = tc.query
		o.Workers = 1
		r := runJob(t, n, o)
		var got []string
		for _, p := range r.Index {
			got = append(got, strings.TrimPrefix(p.URL, root.URL))
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %v want %v", tc.order, got, tc.want)
		}
	}
	if externalHits.Load() != 0 {
		t.Fatal("domain scope escaped")
	}
	o := options(root.URL)
	o.Scope = "unrestricted"
	o.Query = "climate"
	o.Workers = 1
	r := runJob(t, n, o)
	if externalHits.Load() != 1 {
		t.Fatalf("external hits %d result %+v", externalHits.Load(), r)
	}
}

func TestOutputBytesAndDurationLimits(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		if r.URL.Path == "/" {
			var b strings.Builder
			for i := 0; i < 100; i++ {
				fmt.Fprintf(&b, `<a href="/p%d">link</a>`, i)
			}
			htmlPage(w, b.String())
			return
		}
		htmlPage(w, r.URL.Path)
	}))
	defer s.Close()
	n := testNetwork(t, true)
	o := options(s.URL)
	o.MaxOutputChars = 1024
	r := runJob(t, n, o)
	if r.State != "limited" || !r.OutputTruncated {
		t.Fatalf("output %+v", r)
	}
	o = options(s.URL)
	o.MaxBytes = 20
	r = runJob(t, n, o)
	if r.Bytes > 20 || len(r.Index) != 0 {
		t.Fatalf("bytes %+v", r)
	}
	o = options(s.URL + "/slow")
	o.MaxDuration = 50 * time.Millisecond
	r = runJob(t, n, o)
	if r.State != "limited" || r.Reason != "duration_limit" {
		t.Fatalf("duration %+v", r)
	}
}

func TestRobotsFailClosedAndRedirectScope(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	root := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			htmlPage(w, `<a href="/go">go</a>`)
			return
		}
		http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1), 302)
	}))
	defer root.Close()
	r := runJob(t, testNetwork(t, true), options(root.URL))
	if hits.Load() != 0 || len(r.Failures) != 1 || r.Failures[0].Code != "OUT_OF_SCOPE" {
		t.Fatalf("%+v hits %d", r, hits.Load())
	}
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(503)
			return
		}
		hits.Add(1)
	}))
	defer denied.Close()
	r = runJob(t, testNetwork(t, true), options(denied.URL))
	if hits.Load() != 0 || r.Reason != "root_denied" {
		t.Fatalf("%+v", r)
	}
}

func TestChromiumCrawlGuard(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	var blocked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /blocked\n")
		case "/blocked":
			blocked.Add(1)
			htmlPage(w, "blocked")
		case "/":
			htmlPage(w, `<title>Root</title><script src="/private.js"></script><script>fetch('/blocked').catch(()=>{});fetch('/submit',{method:'POST'}).catch(()=>{})</script><a href="/next">next</a>`)
		case "/submit":
			blocked.Add(1)
		case "/private.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.Header().Add("Cache-Control", "public")
			w.Header().Add("Cache-Control", "private")
			fmt.Fprint(w, "window.fixture = true;")
		default:
			w.Header().Add("X-Robots-Tag", "index")
			w.Header().Add("X-Robots-Tag", "noindex")
			htmlPage(w, "<title>Next</title><p>Next page</p>")
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.Engine = "chromium"
	o.BrowserExecutable = exe
	o.Workers = 1
	o.MaxPages = 2
	o.RequestTimeout = 30 * time.Second
	o.MaxDuration = 90 * time.Second
	o.DisableSitemaps = true
	r := runJob(t, testNetwork(t, true), o)
	if blocked.Load() != 0 || len(r.Index) != 2 {
		t.Fatalf("blocked=%d result=%+v", blocked.Load(), r)
	}
	if r.Index[0].StorageStatus != "private" || !r.Index[1].NoIndex {
		t.Fatalf("browser policy headers: %+v", r.Index)
	}
}

func TestFallbackSitemapAndCredentialURLs(t *testing.T) {
	for _, raw := range []string{"https://example.com/?access_token=secret", "https://user:pass@example.com/", "https://example.com/?X-Amz-Signature=secret"} {
		if _, e := Normalize(raw); e == nil {
			t.Errorf("accepted credential URL")
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/sitemap.xml":
			fmt.Fprintf(w, "<urlset><url><loc>http://%s/discovered</loc></url></urlset>", r.Host)
		default:
			htmlPage(w, r.URL.Path)
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.DisableSitemaps = false
	r := runJob(t, testNetwork(t, true), o)
	if len(r.Index) != 2 {
		t.Fatalf("%+v", r)
	}
	rules := parseRobots([]byte("User-agent: *\nCrawl-delay: 999999\n"))
	if rules.allows(s.URL) {
		t.Fatal("ignored excessive crawl delay")
	}
}

func TestPauseDuringSitemapDiscovery(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var second atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprintf(w, "User-agent: *\nSitemap: http://%s/first.xml\nSitemap: http://%s/second.xml\n", r.Host, r.Host)
		case "/first.xml":
			entered <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "<urlset/>")
		case "/second.xml":
			second.Add(1)
			fmt.Fprint(w, "<urlset/>")
		default:
			htmlPage(w, "<title>Root</title>")
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.DisableSitemaps = false
	j, e := Start(context.Background(), testNetwork(t, true), o, func(context.Context, *extract.Fetched) (Page, error) { return Page{}, nil })
	if e != nil {
		t.Fatal(e)
	}
	defer j.Cancel()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("sitemap did not start")
	}
	if !j.Pause() {
		t.Fatal("pause rejected")
	}
	close(release)
	deadline := time.After(3 * time.Second)
	for j.Snapshot().State != "paused" {
		select {
		case <-deadline:
			t.Fatal("did not pause")
		case <-time.After(time.Millisecond):
		}
	}
	if second.Load() != 0 {
		t.Fatal("dispatched another sitemap while paused")
	}
	j.Resume()
	r, e := j.Wait(context.Background())
	if e != nil || r.State != "completed" || second.Load() != 1 {
		t.Fatalf("%+v %v second %d", r, e, second.Load())
	}
}

func TestDepthRediscoveryAndMultiplePolicyHeaders(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/":
			htmlPage(w, `<a href="/a">a</a><a href="/b">b</a><a href="/private">private</a><a href="/noindex">noindex</a>`)
		case "/a":
			htmlPage(w, `<a href="/x">x</a>`)
		case "/b":
			htmlPage(w, `<a href="/c">c</a>`)
		case "/c":
			htmlPage(w, `<a href="/x">x</a>`)
		case "/x":
			htmlPage(w, `<a href="/y">y</a>`)
		case "/private":
			w.Header().Add("Cache-Control", "public")
			w.Header().Add("Cache-Control", "private")
			htmlPage(w, "private")
		case "/noindex":
			w.Header().Add("X-Robots-Tag", "index")
			w.Header().Add("X-Robots-Tag", "noindex")
			htmlPage(w, "noindex")
		default:
			htmlPage(w, r.URL.Path)
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.Order = "dfs"
	o.MaxDepth = 3
	r := runJob(t, testNetwork(t, true), o)
	pages := map[string]Page{}
	for _, p := range r.Index {
		pages[strings.TrimPrefix(p.URL, s.URL)] = p
	}
	if pages["/y"].URL == "" || pages["/x"].Depth != 2 || pages["/private"].StorageStatus != "private" || !pages["/noindex"].NoIndex {
		t.Fatalf("incorrect depth or policy handling: %+v", pages)
	}
}

func TestProgressCancellationAndRetryAfter(t *testing.T) {
	entered := make(chan struct{}, 1)
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/":
			htmlPage(w, `<a href="/slow">slow</a><a href="/other">other</a>`)
		case "/slow":
			entered <- struct{}{}
			<-r.Context().Done()
		default:
			hits.Add(1)
			htmlPage(w, "other")
		}
	}))
	defer s.Close()
	o := options(s.URL)
	o.Workers = 2
	j, e := Start(context.Background(), testNetwork(t, true), o, func(context.Context, *extract.Fetched) (Page, error) { return Page{}, nil })
	if e != nil {
		t.Fatal(e)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		j.Cancel()
		t.Fatal("request did not start")
	}
	snap := j.Snapshot()
	if snap.Attempted != 3 || snap.InFlight != 2 || snap.Pending != 0 {
		j.Cancel()
		t.Fatalf("progress %+v", snap)
	}
	j.Cancel()
	r, e := j.Wait(context.Background())
	if e != nil || r.State != "canceled" || r.InFlight != 0 {
		t.Fatalf("%+v %v", r, e)
	}
	tr := newTransport(testNetwork(t, true), scope{}, o)
	tr.observeRetryAfter("https://example.com", "60")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if e := tr.pace(ctx, "https://example.com"); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatalf("cooldown bypassed: %v", e)
	}
}

func TestDeniedRootDoesNotDispatchSeedsOrSitemaps(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprintf(w, "User-agent: *\nDisallow: /denied\nSitemap: http://%s/map.xml\n", r.Host)
			return
		}
		hits.Add(1)
		htmlPage(w, "unexpected")
	}))
	defer s.Close()
	o := options(s.URL + "/denied")
	o.DisableSitemaps = false
	o.Seeds = []string{s.URL + "/seed"}
	r := runJob(t, testNetwork(t, true), o)
	if hits.Load() != 0 || r.Reason != "root_denied" || len(r.Failures) != 1 || r.Failures[0].Code != "ROBOTS_DENIED" {
		t.Fatalf("%+v hits=%d", r, hits.Load())
	}
}

func TestRedirectLoopAndFailureDetails(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/a":
			http.Redirect(w, r, "/b", 302)
		case "/b":
			http.Redirect(w, r, "/a", 302)
		case "/error":
			w.WriteHeader(503)
		default:
			htmlPage(w, `<a href="/a">loop</a><a href="/error">error</a>`)
		}
	}))
	defer s.Close()
	r := runJob(t, testNetwork(t, true), options(s.URL))
	codes := map[string]Failure{}
	for _, f := range r.Failures {
		codes[f.Code] = f
	}
	if codes["REDIRECT"].URL == "" || codes["HTTP_ERROR"].StatusCode != 503 || !codes["HTTP_ERROR"].Retryable {
		t.Fatalf("%+v", r)
	}
}

type fixtureNetwork struct {
	origin      string
	allow, deny Network
}

func (n fixtureNetwork) Do(ctx context.Context, q network.Request) (*network.Response, error) {
	if origin(q.URL) == n.origin {
		return n.allow.Do(ctx, q)
	}
	return n.deny.Do(ctx, q)
}

func TestRedirectToPrivateDestinationBlocked(t *testing.T) {
	var privateHits atomic.Int32
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { privateHits.Add(1) }))
	defer private.Close()
	target := strings.Replace(private.URL, "127.0.0.1", "localhost", 1)
	root := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/":
			htmlPage(w, `<a href="/redirect">redirect</a>`)
		case "/redirect":
			http.Redirect(w, r, "/hop", 302)
		case "/hop":
			http.Redirect(w, r, target+"/secret", 302)
		}
	}))
	defer root.Close()
	n := fixtureNetwork{origin(root.URL), testNetwork(t, true), testNetwork(t, false)}
	o := options(root.URL)
	o.Scope = "unrestricted"
	o.Query = "localhost"
	r := runJob(t, n, o)
	if privateHits.Load() != 0 || len(r.Failures) != 1 || r.Failures[0].Code != "PRIVATE_NETWORK_BLOCKED" {
		t.Fatalf("%+v private hits=%d", r, privateHits.Load())
	}
}

func TestEncodedPathCannotBypassRobots(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
			return
		}
		hits.Add(1)
		htmlPage(w, "unexpected")
	}))
	defer s.Close()
	for _, path := range []string{"/public/%2e%2e/private/secret", "/private%2fsecret", "/public/%252e%252e/private/secret", "/private%5csecret"} {
		if _, e := Normalize(s.URL + path); e == nil {
			t.Errorf("accepted ambiguous path %s", path)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("unexpected request")
	}
}

func FuzzRobotsPath(f *testing.F) {
	for _, s := range []string{"/a%2fb", "/caf%C3%A9", "/%%34%31", "/private*"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 8192 {
			t.Skip()
		}
		n := robotsPath(s)
		if again := robotsPath(n); again != n {
			t.Fatalf("not stable: %q -> %q -> %q", s, n, again)
		}
	})
}

func TestCrawlHTMLCharsetLinks(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
			_, _ = w.Write([]byte("<a href=\"/caf\xe9\">caf\xe9</a>"))
			return
		}
		htmlPage(w, "<p>Destination</p>")
	}))
	defer s.Close()
	r := runJob(t, testNetwork(t, true), options(s.URL))
	if len(r.Index) != 2 || r.Index[1].URL != s.URL+"/caf%C3%A9" {
		t.Fatalf("%+v", r)
	}
}
