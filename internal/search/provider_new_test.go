package search

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
)

func TestFreeSerpProviderRequestAndResponse(t *testing.T) {
	query := `Go 1.24 "release" & notes`
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", req.Method)
		}
		if req.Header.Get("User-Agent") != UserAgent || req.Header.Get("Accept") != "application/json" || req.Header.Get("X-Agent") != UserAgent {
			t.Errorf("headers = %v", req.Header)
		}
		values := req.URL.Query()
		if values.Get("index") != "web" || values.Get("q") != query || values.Get("size") != "4" {
			t.Errorf("query params = %v", values)
		}
		_, _ = io.WriteString(w, `{
			"ok": true,
			"engine_fallback": false,
			"results": [
				{"url":"https://example.com/go","title":"Go \u0007 release","snippet":"<b>Go</b> &amp; notes"},
				{"url":"https://example.com/no-title","title":"","snippet":"skipped"},
				{"url":"https://example.com/second","title":"Second","snippet":"","ai_summary":"Summary fallback"}
			]
		}`)
	}))
	defer server.Close()
	provider := &FreeSerpProvider{client: newProviderTestClient(t), endpoint: server.URL + "/api.php"}
	response, err := provider.Search(context.Background(), ProviderRequest{Query: query, MaxResults: 4})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if requests.Load() != 1 || len(response.Results) != 2 {
		t.Fatalf("requests=%d results=%+v, want 1 and 2 results", requests.Load(), response.Results)
	}
	if response.Results[0].Title != "Go release" || response.Results[0].Description != "Go & notes" || response.Results[0].URL != "https://example.com/go" {
		t.Fatalf("first result = %+v", response.Results[0])
	}
	if response.Results[1].Description != "Summary fallback" {
		t.Fatalf("second result = %+v", response.Results[1])
	}
}

func TestFreeSerpProviderErrorsMalformedOfflineAndFallback(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		switch req.URL.Query().Get("q") {
		case "fallback":
			_, _ = io.WriteString(w, `{"ok":true,"engine_fallback":true,"results":[]}`)
		case "error":
			_, _ = io.WriteString(w, `{"ok":false,"error":{"message":"query too long"}}`)
		case "malformed":
			_, _ = io.WriteString(w, `{"ok":true,"results":`)
		case "bad-request":
			w.WriteHeader(http.StatusBadRequest)
		case "server":
			// Retry-After 0 exercises bounded retries without slowing tests.
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = io.WriteString(w, `{"ok":true,"results":[]}`)
		}
	}))
	defer server.Close()
	provider := &FreeSerpProvider{client: newProviderTestClient(t), endpoint: server.URL + "/api.php"}

	assertProviderError(t, mustProviderSearch(t, provider, "fallback"), "PROVIDER_UNAVAILABLE", true)
	assertProviderError(t, mustProviderSearch(t, provider, "error"), "PROVIDER_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "malformed"), "INVALID_PROVIDER_RESPONSE", false)
	assertProviderError(t, mustProviderSearch(t, provider, "bad-request"), "HTTP_ERROR", false)

	before := requests.Load()
	assertProviderError(t, mustProviderSearch(t, provider, "server"), "HTTP_ERROR", true)
	if requests.Load()-before != 3 {
		t.Fatalf("502 attempts = %d, want 3 bounded attempts", requests.Load()-before)
	}

	offlineCfg := config.Default()
	offlineCfg.Security.Offline = true
	offlineClient, err := network.New(offlineCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer offlineClient.Close()
	before = requests.Load()
	offlineProvider := &FreeSerpProvider{client: offlineClient, endpoint: server.URL + "/api.php"}
	assertProviderError(t, mustProviderSearch(t, offlineProvider, "offline"), "PROVIDER_UNAVAILABLE", false)
	if requests.Load() != before {
		t.Fatalf("offline FreeSerp request reached network")
	}
}

func TestTavilyProviderRequestAndResponse(t *testing.T) {
	query := `Go 1.24 "context" & cancel`
	var topicSeen atomic.Value
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", req.Method)
		}
		if req.Header.Get("User-Agent") != UserAgent || req.Header.Get("Accept") != "application/json" || req.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers = %v", req.Header)
		}
		if req.Header.Get("X-Tavily-Access-Mode") != "keyless" {
			t.Errorf("X-Tavily-Access-Mode = %q, want keyless", req.Header.Get("X-Tavily-Access-Mode"))
		}
		if req.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header present")
		}
		var payload tavilyRequest
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		topicSeen.Store(payload.Topic)
		if payload.Query != query || payload.MaxResults != 3 || payload.SearchDepth != "basic" || payload.IncludeAnswer || payload.IncludeRawContent || payload.IncludeImages {
			t.Errorf("request payload = %+v", payload)
		}
		_, _ = io.WriteString(w, `{"results":[
			{"title":"Go \u0000 release","url":"https://go.dev/doc","content":"<b>Go</b> &amp; context"},
			{"title":"","url":"https://example.com/skipped","content":"missing title"},
			{"title":"Second","url":"https://example.com/second","content":"","snippet":"Fallback snippet"}
		]}`)
	}))
	defer server.Close()
	provider := &TavilyProvider{client: newProviderTestClient(t), endpoint: server.URL + "/search"}
	response, err := provider.Search(context.Background(), ProviderRequest{Query: query, Category: CategoryGeneral, MaxResults: 3})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if requests.Load() != 1 || topicSeen.Load() != "general" || len(response.Results) != 2 {
		t.Fatalf("requests=%d topic=%v results=%+v", requests.Load(), topicSeen.Load(), response.Results)
	}
	if response.Results[0].Title != "Go release" || response.Results[0].Description != "<b>Go</b> &amp; context" || response.Results[0].URL != "https://go.dev/doc" {
		t.Fatalf("first result = %+v", response.Results[0])
	}
	if response.Results[1].Description != "Fallback snippet" {
		t.Fatalf("second result = %+v", response.Results[1])
	}

	if _, err := provider.Search(context.Background(), ProviderRequest{Query: query, Category: CategoryNews, MaxResults: 3}); err != nil {
		t.Fatalf("news Search() error = %v", err)
	}
	if topicSeen.Load() != "news" {
		t.Fatalf("news topic = %v, want news", topicSeen.Load())
	}
}

func TestTavilyProviderErrorsMalformedOfflineAndBounds(t *testing.T) {
	var requests atomic.Int32
	longTitle := strings.Repeat("t", maxProviderTitleRunes+50)
	longContent := strings.Repeat("é", maxProviderDescription+50)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		var payload tavilyRequest
		_ = json.NewDecoder(req.Body).Decode(&payload)
		switch payload.Query {
		case "rate-limited":
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case "api-error":
			w.WriteHeader(http.StatusBadRequest)
		case "detail-error":
			_, _ = io.WriteString(w, `{"detail":{"error":"query rejected"}}`)
		case "malformed":
			_, _ = io.WriteString(w, `{"results":`)
		case "long":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{"title": longTitle, "url": "https://example.com/long", "content": longContent}},
			})
		default:
			_, _ = io.WriteString(w, `{"results":[]}`)
		}
	}))
	defer server.Close()
	provider := &TavilyProvider{client: newProviderTestClient(t), endpoint: server.URL + "/search"}

	before := requests.Load()
	assertProviderError(t, mustProviderSearch(t, provider, "rate-limited"), "RATE_LIMITED", true)
	if requests.Load()-before != 3 {
		t.Fatalf("429 attempts = %d, want 3 bounded attempts", requests.Load()-before)
	}
	assertProviderError(t, mustProviderSearch(t, provider, "api-error"), "HTTP_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "detail-error"), "PROVIDER_ERROR", false)
	assertProviderError(t, mustProviderSearch(t, provider, "malformed"), "INVALID_PROVIDER_RESPONSE", false)

	response, err := provider.Search(context.Background(), ProviderRequest{Query: "long", Category: CategoryGeneral, MaxResults: 1})
	if err != nil {
		t.Fatalf("long Search() error = %v", err)
	}
	if len(response.Results) != 1 {
		t.Fatalf("long results = %d, want 1", len(response.Results))
	}
	title := response.Results[0].Title
	description := response.Results[0].Description
	if utf8.RuneCountInString(title) > maxProviderTitleRunes || !utf8.ValidString(title) || !strings.HasSuffix(title, "…") {
		t.Fatalf("bounded title = %q (runes=%d)", title, utf8.RuneCountInString(title))
	}
	if utf8.RuneCountInString(description) > maxProviderDescription || !utf8.ValidString(description) || !strings.HasSuffix(description, "…") {
		t.Fatalf("bounded description runes=%d valid=%v", utf8.RuneCountInString(description), utf8.ValidString(description))
	}

	offlineCfg := config.Default()
	offlineCfg.Security.Offline = true
	offlineClient, err := network.New(offlineCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer offlineClient.Close()
	before = requests.Load()
	offlineProvider := &TavilyProvider{client: offlineClient, endpoint: server.URL + "/search"}
	assertProviderError(t, mustProviderSearch(t, offlineProvider, "offline"), "PROVIDER_UNAVAILABLE", false)
	if requests.Load() != before {
		t.Fatalf("offline Tavily request reached network")
	}
}

func TestStackExchangeProviderHonorsBackoff(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := requests.Add(1)
		if n == 1 {
			_, _ = io.WriteString(w, `{"backoff":60,"items":[{"title":"First","link":"https://stackoverflow.com/q/1","body":"<p>body</p>"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer server.Close()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	provider := &StackExchangeProvider{
		client:   newProviderTestClient(t),
		endpoint: server.URL + "/2.3/search/advanced",
		site:     "stackoverflow",
		now:      func() time.Time { return now },
	}
	response, err := provider.Search(context.Background(), ProviderRequest{Query: "go", MaxResults: 3})
	if err != nil || len(response.Results) != 1 {
		t.Fatalf("first Search() = (%+v, %v), want 1 result", response, err)
	}
	assertProviderError(t, mustProviderSearch(t, provider, "go"), "RATE_LIMITED", true)
	if requests.Load() != 1 {
		t.Fatalf("backoff allowed %d requests, want 1", requests.Load())
	}
	now = now.Add(61 * time.Second)
	if _, err := provider.Search(context.Background(), ProviderRequest{Query: "go", MaxResults: 3}); err != nil {
		t.Fatalf("Search() after backoff error = %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests after backoff = %d, want 2", requests.Load())
	}
}

func TestSanitizeTextAndUTF8Boundaries(t *testing.T) {
	if got := sanitizeText("  a\u0000b\tc\nd\u007f  ", 0); got != "a b c d" {
		t.Fatalf("sanitizeText() = %q", got)
	}
	multibyte := strings.Repeat("é", 40000) // 80000 bytes, truncation at 64 KiB boundary
	cleaned := cleanHTMLText("<b>" + multibyte + "</b>")
	if !utf8.ValidString(cleaned) {
		t.Fatalf("cleanHTMLText produced invalid UTF-8 at byte truncation boundary")
	}
	if got := sanitizeText("abcde", 3); got != "ab…" {
		t.Fatalf("sanitizeText truncation = %q, want ab…", got)
	}
	if got := truncateUTF8Bytes("aé", 2); got != "a" {
		t.Fatalf("truncateUTF8Bytes = %q, want a", got)
	}
}

func TestNewProviderConstructors(t *testing.T) {
	free := NewFreeSerpProvider(nil)
	if free.Name() != "freeserp" || !strings.HasPrefix(free.endpoint, "https://freeserp.ai/") || !sameStrings(free.Categories(), []string{CategoryGeneral}) {
		t.Fatalf("FreeSerp constructor = %+v", free)
	}
	tavily := NewTavilyProvider(nil)
	if tavily.Name() != "tavily" || !strings.HasPrefix(tavily.endpoint, "https://api.tavily.com/") || !sameStrings(tavily.Categories(), []string{CategoryGeneral, CategoryNews}) {
		t.Fatalf("Tavily constructor = %+v", tavily)
	}
}
