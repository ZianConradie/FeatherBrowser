package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
)

func newProviderTestClient(t *testing.T) *network.Client {
	t.Helper()
	cfg := config.Default()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Network.Timeout = config.Duration(5 * 1e9)
	client, err := network.New(cfg)
	if err != nil {
		t.Fatalf("network.New() error = %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func assertProviderError(t *testing.T, err error, code string, retryable bool) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want ProviderError %s", code)
	}
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) {
		t.Fatalf("error = %T %v, want *ProviderError", err, err)
	}
	if providerErr.Code != code || providerErr.Retryable != retryable {
		t.Fatalf("ProviderError = %+v, want code=%s retryable=%v", providerErr, code, retryable)
	}
}

func TestDefaultProviderContract(t *testing.T) {
	providers := NewDefaultProviders(nil)
	if len(providers) != 6 {
		t.Fatalf("default providers = %d, want 6", len(providers))
	}
	engine, err := NewEngine(EngineOptions{Config: testConfig(), Providers: providers})
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"freeserp", "github", "stackexchange", "tavily", "wikinews", "wikipedia"}
	if !sameStrings(engine.ProviderNames(), wantOrder) {
		t.Fatalf("provider order = %v, want %v", engine.ProviderNames(), wantOrder)
	}
	seen := map[string]bool{}
	generalCount := 0
	for _, provider := range providers {
		name := provider.Name()
		if name == "" || seen[name] {
			t.Fatalf("invalid or duplicate provider name %q", name)
		}
		seen[name] = true
		categories := provider.Categories()
		if len(categories) == 0 {
			t.Fatalf("provider %q has no categories", name)
		}
		if providerSupports(provider, CategoryGeneral) {
			generalCount++
		}
	}
	if generalCount < 3 {
		t.Fatalf("general category providers = %d, want at least 3 (Wikipedia plus general web providers)", generalCount)
	}
}

func TestWikipediaProviderConstructorContract(t *testing.T) {
	provider := NewWikipediaProvider(nil)
	if provider.Name() != "wikipedia" || !strings.HasPrefix(provider.apiURL, "https://en.wikipedia.org/") {
		t.Fatalf("wikipedia constructor = %+v", provider)
	}
	if !sameStrings(provider.Categories(), []string{CategoryGeneral, CategoryDocs, CategoryDocumentation, CategoryAcademic}) {
		t.Fatalf("wikipedia categories = %v", provider.Categories())
	}
	// Categories must be returned as a defensive copy.
	categories := provider.Categories()
	categories[0] = "mutated"
	if provider.Categories()[0] != CategoryGeneral {
		t.Fatalf("categories slice was mutated")
	}
	news := NewWikinewsProvider(nil)
	if news.Name() != "wikinews" || !sameStrings(news.Categories(), []string{CategoryNews}) {
		t.Fatalf("wikinews constructor = %+v", news)
	}
}

func TestMediaWikiProviderRequestAndResponse(t *testing.T) {
	var requests atomic.Int32
	query := "Go 1.24 \"release\" & notes"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", req.Method)
		}
		if got := req.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("User-Agent = %q, want %q", got, UserAgent)
		}
		if got := req.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		values := req.URL.Query()
		if values.Get("action") != "query" || values.Get("list") != "search" || values.Get("format") != "json" || values.Get("formatversion") != "2" {
			t.Errorf("api parameters = %v", values)
		}
		if values.Get("srsearch") != query {
			t.Errorf("srsearch = %q, want unchanged %q", values.Get("srsearch"), query)
		}
		if values.Get("srlimit") != "3" || values.Get("srprop") != "snippet|timestamp" {
			t.Errorf("search limit/props = %q/%q", values.Get("srlimit"), values.Get("srprop"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"query":{"search":[
			{"title":"Go (programming language)","snippet":"<span class=\"searchmatch\">Go</span> is &amp; compiled"},
			{"title":"","snippet":"skipped empty title"},
			{"title":"Go 1.24","snippet":"<b>Release</b> notes"}
		]}}`)
	}))
	defer server.Close()

	provider := newMediaWikiProvider("wikipedia", newProviderTestClient(t), server.URL+"/w/api.php", server.URL+"/wiki/", []string{CategoryGeneral})
	response, err := provider.Search(context.Background(), ProviderRequest{Query: query, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 3})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}
	if len(response.Results) != 2 {
		t.Fatalf("results = %+v, want 2", response.Results)
	}
	if response.Results[0].Title != "Go (programming language)" || response.Results[0].Description != "Go is & compiled" {
		t.Fatalf("first result = %+v", response.Results[0])
	}
	parsed, err := url.Parse(response.Results[0].URL)
	if err != nil || parsed.Path != "/wiki/Go_(programming_language)" {
		t.Fatalf("article URL = %q, err=%v", response.Results[0].URL, err)
	}
	if response.Results[1].Title != "Go 1.24" || response.Results[1].Description != "Release notes" {
		t.Fatalf("second result = %+v", response.Results[1])
	}
}

func TestMediaWikiProviderLimitsErrorsMalformedAndOffline(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		switch req.URL.Query().Get("srsearch") {
		case "malformed":
			_, _ = io.WriteString(w, `{"query":`)
		case "api-error":
			_, _ = io.WriteString(w, `{"error":{"code":"bad","info":"bad search"}}`)
		case "rate-limited":
			w.WriteHeader(http.StatusTooManyRequests)
		case "server-error":
			w.WriteHeader(http.StatusInternalServerError)
		case "bad-request":
			w.WriteHeader(http.StatusBadRequest)
		default:
			_, _ = io.WriteString(w, `{"query":{"search":[]}}`)
		}
	}))
	defer server.Close()
	provider := newMediaWikiProvider("wikipedia", newProviderTestClient(t), server.URL+"/w/api.php", server.URL+"/wiki/", []string{CategoryGeneral})

	assertProviderError(t, mustProviderSearch(t, provider, "malformed"), "INVALID_PROVIDER_RESPONSE", false)
	assertProviderError(t, mustProviderSearch(t, provider, "api-error"), "PROVIDER_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "rate-limited"), "RATE_LIMITED", true)
	assertProviderError(t, mustProviderSearch(t, provider, "server-error"), "HTTP_ERROR", true)
	assertProviderError(t, mustProviderSearch(t, provider, "bad-request"), "HTTP_ERROR", false)

	// Default limit and configured maximum limit.
	before := requests.Load()
	if _, err := provider.Search(context.Background(), ProviderRequest{Query: "limit check"}); err != nil {
		t.Fatalf("default limit search error = %v", err)
	}
	if requests.Load() != before+1 {
		t.Fatalf("default limit did not reach server")
	}
	if _, err := provider.Search(context.Background(), ProviderRequest{Query: "limit check", MaxResults: config.MaxSearchResults + 50}); err != nil {
		t.Fatalf("clamped limit search error = %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	assertProviderError(t, mustProviderSearchCtx(t, canceled, provider, "canceled"), "CANCELED", true)

	offlineCfg := config.Default()
	offlineCfg.Security.Offline = true
	offlineClient, err := network.New(offlineCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer offlineClient.Close()
	before = requests.Load()
	offlineProvider := newMediaWikiProvider("wikipedia", offlineClient, server.URL+"/w/api.php", server.URL+"/wiki/", []string{CategoryGeneral})
	assertProviderError(t, mustProviderSearch(t, offlineProvider, "offline"), "PROVIDER_UNAVAILABLE", false)
	if requests.Load() != before {
		t.Fatalf("offline provider reached the network")
	}
}

func mustProviderSearch(t *testing.T, provider Provider, query string) error {
	t.Helper()
	return mustProviderSearchCtx(t, context.Background(), provider, query)
}

func mustProviderSearchCtx(t *testing.T, ctx context.Context, provider Provider, query string) error {
	t.Helper()
	_, err := provider.Search(ctx, ProviderRequest{Query: query, MaxResults: 3})
	return err
}

func TestGitHubProviderRequestAndResponse(t *testing.T) {
	query := "language:go \"context\""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("User-Agent") != UserAgent ||
			req.Header.Get("Accept") != "application/vnd.github+json" ||
			req.Header.Get("X-GitHub-Api-Version") != "2022-11-28" {
			t.Errorf("headers = %v", req.Header)
		}
		values := req.URL.Query()
		if values.Get("q") != query || values.Get("per_page") != "4" {
			t.Errorf("query params = %v", values)
		}
		_, _ = io.WriteString(w, `{"total_count":3,"items":[
			{"full_name":"owner/repo","html_url":"https://github.com/owner/repo","description":"A repository"},
			{"full_name":"owner/no-desc","html_url":"https://github.com/owner/no-desc","description":null},
			{"full_name":"","html_url":"https://github.com/invalid","description":"missing name"}
		]}`)
	}))
	defer server.Close()
	provider := &GitHubProvider{client: newProviderTestClient(t), endpoint: server.URL + "/search/repositories"}
	response, err := provider.Search(context.Background(), ProviderRequest{Query: query, MaxResults: 4})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 2 {
		t.Fatalf("results = %+v", response.Results)
	}
	if response.Results[0].Title != "owner/repo" || response.Results[0].URL != "https://github.com/owner/repo" || response.Results[0].Description != "A repository" {
		t.Fatalf("first result = %+v", response.Results[0])
	}
	if response.Results[1].Title != "owner/no-desc" || response.Results[1].Description != "" {
		t.Fatalf("second result = %+v", response.Results[1])
	}
}

func TestGitHubProviderErrorsAndRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Query().Get("q") {
		case "rate-limit":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"API rate limit exceeded"}`)
		case "too-many":
			w.WriteHeader(http.StatusTooManyRequests)
		case "api-message":
			_, _ = io.WriteString(w, `{"message":"Validation Failed","items":[]}`)
		case "malformed":
			_, _ = io.WriteString(w, `not json`)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	provider := &GitHubProvider{client: newProviderTestClient(t), endpoint: server.URL + "/search/repositories"}
	assertProviderError(t, mustProviderSearch(t, provider, "rate-limit"), "RATE_LIMITED", true)
	assertProviderError(t, mustProviderSearch(t, provider, "too-many"), "RATE_LIMITED", true)
	assertProviderError(t, mustProviderSearch(t, provider, "api-message"), "PROVIDER_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "malformed"), "INVALID_PROVIDER_RESPONSE", false)
	assertProviderError(t, mustProviderSearch(t, provider, "server"), "HTTP_ERROR", true)
}

func TestStackExchangeProviderRequestAndResponse(t *testing.T) {
	query := "go context cancel"
	longBody := strings.Repeat("word ", 100) + "tail"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("User-Agent") != UserAgent || req.Header.Get("Accept") != "application/json" {
			t.Errorf("headers = %v", req.Header)
		}
		values := req.URL.Query()
		if values.Get("q") != query || values.Get("site") != "stackoverflow" || values.Get("pagesize") != "5" ||
			values.Get("filter") != "withbody" || values.Get("order") != "desc" || values.Get("sort") != "relevance" {
			t.Errorf("query params = %v", values)
		}
		payload := map[string]any{
			"items": []map[string]any{
				{"title": "How to &lt;cancel&gt;?", "link": "https://stackoverflow.com/q/1", "body": "<p>Use <code>context</code>.</p>", "excerpt": ""},
				{"title": "Long question", "link": "https://stackoverflow.com/q/2", "body": "<p>" + longBody + "</p>", "excerpt": ""},
				{"title": "", "link": "https://stackoverflow.com/q/3", "body": "missing title"},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer server.Close()
	provider := &StackExchangeProvider{client: newProviderTestClient(t), endpoint: server.URL + "/2.3/search/advanced", site: "stackoverflow"}
	response, err := provider.Search(context.Background(), ProviderRequest{Query: query, MaxResults: 5})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 2 {
		t.Fatalf("results = %+v", response.Results)
	}
	if response.Results[0].Title != "How to <cancel>?" || response.Results[0].URL != "https://stackoverflow.com/q/1" ||
		response.Results[0].Description != "Use context ." {
		t.Fatalf("first result = %+v", response.Results[0])
	}
	second := response.Results[1]
	if !utf8.ValidString(second.Description) || utf8.RuneCountInString(second.Description) > 300 || !strings.HasSuffix(second.Description, "…") {
		t.Fatalf("truncated description = %q (runes=%d)", second.Description, utf8.RuneCountInString(second.Description))
	}
}

func TestStackExchangeProviderErrorsAndOffline(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		switch req.URL.Query().Get("q") {
		case "throttle":
			_, _ = io.WriteString(w, `{"error_id":502,"error_name":"throttle_violation","error_message":"too many requests"}`)
		case "api-error":
			_, _ = io.WriteString(w, `{"error_id":400,"error_name":"bad_parameter","error_message":"bad parameter"}`)
		case "malformed":
			_, _ = io.WriteString(w, `{"items":`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	provider := &StackExchangeProvider{client: newProviderTestClient(t), endpoint: server.URL + "/2.3/search/advanced", site: "stackoverflow"}
	assertProviderError(t, mustProviderSearch(t, provider, "throttle"), "RATE_LIMITED", true)
	assertProviderError(t, mustProviderSearch(t, provider, "api-error"), "PROVIDER_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "malformed"), "INVALID_PROVIDER_RESPONSE", false)
	assertProviderError(t, mustProviderSearch(t, provider, "unavailable"), "HTTP_ERROR", true)

	offlineCfg := config.Default()
	offlineCfg.Security.Offline = true
	offlineClient, err := network.New(offlineCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer offlineClient.Close()
	before := requests.Load()
	offlineProvider := &StackExchangeProvider{client: offlineClient, endpoint: server.URL + "/2.3/search/advanced", site: "stackoverflow"}
	assertProviderError(t, mustProviderSearch(t, offlineProvider, "offline"), "PROVIDER_UNAVAILABLE", false)
	if requests.Load() != before {
		t.Fatalf("offline provider reached server")
	}
}
