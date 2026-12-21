package search

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
)

type mockProvider struct {
	name       string
	categories []string
	mu         sync.Mutex
	calls      int
	requests   []ProviderRequest
	response   ProviderResponse
	err        error
	onSearch   func(ctx context.Context, request ProviderRequest) (ProviderResponse, error)
}

func (p *mockProvider) Name() string { return p.name }

func (p *mockProvider) Categories() []string {
	return append([]string(nil), p.categories...)
}

func (p *mockProvider) Search(ctx context.Context, request ProviderRequest) (ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.requests = append(p.requests, request)
	onSearch := p.onSearch
	response := p.response
	err := p.err
	p.mu.Unlock()
	if onSearch != nil {
		return onSearch(ctx, request)
	}
	if err := ctx.Err(); err != nil {
		return ProviderResponse{}, err
	}
	if err != nil {
		return ProviderResponse{}, err
	}
	return response, nil
}

func (p *mockProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *mockProvider) lastRequest() ProviderRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		return ProviderRequest{}
	}
	return p.requests[len(p.requests)-1]
}

func testConfig() config.Config {
	cfg := config.Default()
	cfg.Logging.Level = config.LogError
	return cfg
}

func newTestEngine(t *testing.T, cfg config.Config, providers ...Provider) *Engine {
	t.Helper()
	engine, err := NewEngine(EngineOptions{Config: cfg, Providers: providers})
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	return engine
}

func results(prefix string, urls ...string) ProviderResponse {
	response := ProviderResponse{Results: make([]ProviderResult, 0, len(urls))}
	for index, url := range urls {
		response.Results = append(response.Results, ProviderResult{
			Title:       prefix + " result " + string(rune('A'+index)),
			URL:         url,
			Description: "description " + prefix,
		})
	}
	return response
}

func TestEngineSelectedModeAndCategoryAwareness(t *testing.T) {
	a := &mockProvider{name: "a", categories: []string{CategoryGeneral, CategoryDocs}, response: results("a", "https://example.com/a")}
	b := &mockProvider{name: "b", categories: []string{CategoryGeneral, CategoryNews}, response: results("b", "https://example.com/b")}
	engine := newTestEngine(t, testConfig(), a, b)

	response, err := engine.Search(context.Background(), Request{Query: "query", Mode: ModeSelected, Providers: []string{"a"}})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if a.callCount() != 1 || b.callCount() != 0 {
		t.Fatalf("calls = a:%d b:%d, want 1/0", a.callCount(), b.callCount())
	}
	if response.Mode != ModeSelected || response.Category != CategoryGeneral || response.Depth != "standard" || response.MaxResults != 10 {
		t.Fatalf("response defaults = %+v", response)
	}
	if len(response.Results) != 1 || response.Results[0].Provider != "a" || response.Partial {
		t.Fatalf("response = %+v", response)
	}

	response, err = engine.Search(context.Background(), Request{Query: "query", Mode: ModeSelected, Providers: []string{"a", "b"}, Category: CategoryNews})
	if err != nil {
		t.Fatalf("Search(category) error = %v", err)
	}
	if !response.Partial {
		t.Fatalf("partial = false, want true for unsupported selected provider: %+v", response)
	}
	if len(response.Results) != 1 || response.Results[0].Provider != "b" {
		t.Fatalf("category results = %+v", response.Results)
	}
	if last := b.lastRequest(); last.Category != CategoryNews || last.Depth != "standard" || last.MaxResults != 10 {
		t.Fatalf("provider request parameters = %+v", last)
	}
	var unsupported bool
	for _, status := range response.Providers {
		if status.Provider == "a" && status.Code == "UNSUPPORTED_CATEGORY" && status.Status == ProviderStatusError {
			unsupported = true
		}
	}
	if !unsupported {
		t.Fatalf("provider statuses = %+v, want a UNSUPPORTED_CATEGORY", response.Providers)
	}
}

func TestEngineAllModeDeterministicFusion(t *testing.T) {
	a := &mockProvider{name: "a", categories: []string{CategoryGeneral}, response: results("a",
		"https://example.com/a1",
		"https://www.example.com/shared/?utm_source=x#frag",
	)}
	b := &mockProvider{name: "b", categories: []string{CategoryGeneral}, response: results("b",
		"https://example.com/b1",
		"https://example.com/shared?fbclid=123",
	)}
	c := &mockProvider{name: "c", categories: []string{CategoryGeneral}, response: results("c",
		"https://example.com/c1",
		"not a url",
		"https://user:pass@example.com/secret",
	)}
	engine := newTestEngine(t, testConfig(), c, a, b)

	for run := 0; run < 3; run++ {
		response, err := engine.Search(context.Background(), Request{
			Query:        "deterministic query",
			Mode:         ModeAll,
			MaxResults:   10,
			ForceRefresh: true,
		})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if response.Partial {
			t.Fatalf("response unexpectedly partial: %+v", response)
		}
		if len(response.Results) != 4 {
			t.Fatalf("results = %+v, want 4", response.Results)
		}
		first := response.Results[0]
		if first.URL != "https://www.example.com/shared" || !sameStrings(first.Providers, []string{"a", "b"}) {
			t.Fatalf("fused result = %+v, want canonical shared with attribution a,b", first)
		}
		if first.Provider != "a" {
			t.Fatalf("fused primary provider = %q, want a", first.Provider)
		}
		wantScore := 2.0 / (RRFConstant + 2.0)
		if diff := first.Score - wantScore; diff > 1e-9 || diff < -1e-9 {
			t.Fatalf("fused score = %v, want %v", first.Score, wantScore)
		}
		if response.Results[1].URL != "https://example.com/a1" ||
			response.Results[2].URL != "https://example.com/b1" ||
			response.Results[3].URL != "https://example.com/c1" {
			t.Fatalf("deterministic order changed: %+v", response.Results)
		}
		for index, result := range response.Results {
			if result.Rank != index+1 {
				t.Fatalf("rank = %d, want %d", result.Rank, index+1)
			}
		}
		if len(response.Providers) != 3 || response.Providers[0].Provider != "a" || response.Providers[2].Provider != "c" {
			t.Fatalf("provider statuses = %+v", response.Providers)
		}
		if a.callCount() != run+1 || b.callCount() != run+1 || c.callCount() != run+1 {
			t.Fatalf("force refresh calls = a:%d b:%d c:%d", a.callCount(), b.callCount(), c.callCount())
		}
	}

	_, err := engine.Search(context.Background(), Request{Query: "query", Mode: ModeAll, Category: CategoryImages})
	if !errors.Is(err, ErrNoProvider) {
		t.Fatalf("image search error = %v, want ErrNoProvider", err)
	}
}

func TestEngineQueryIsNeverRewrittenOrExpanded(t *testing.T) {
	provider := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine := newTestEngine(t, testConfig(), provider)
	query := "  Mixed CASE \"quoted\" AND (site:example.com) --flag  "
	response, err := engine.Search(context.Background(), Request{Query: query})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if provider.lastRequest().Query != query {
		t.Fatalf("provider query = %q, want exact %q", provider.lastRequest().Query, query)
	}
	if response.Query != query {
		t.Fatalf("response query = %q, want exact %q", response.Query, query)
	}
}

func TestEngineRequestValidationAndBounds(t *testing.T) {
	provider := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine := newTestEngine(t, testConfig(), provider)

	cases := []Request{
		{Query: "   "},
		{Query: "query", Mode: "bogus"},
		{Query: "query", Category: "bogus"},
		{Query: "query", Depth: "bogus"},
		{Query: "query", MaxResults: -1},
		{Query: "query", MaxResults: config.MaxSearchResults + 1},
		{Query: "query", Mode: ModeSelected},
		{Query: "query", Mode: ModeSelected, Providers: []string{"missing"}},
		{Query: "query", Mode: ModeAuto, Providers: []string{"p"}},
		{Query: "query", Mode: ModeAll, Providers: []string{"p"}},
	}
	for _, request := range cases {
		if _, err := engine.Search(context.Background(), request); !errors.Is(err, ErrInvalidSearch) {
			t.Fatalf("Search(%+v) error = %v, want ErrInvalidSearch", request, err)
		}
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider called %d times for invalid requests", provider.callCount())
	}
	if _, err := engine.Search(nil, Request{Query: "query"}); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("nil context error = %v, want ErrInvalidSearch", err)
	}
	if _, err := NewEngine(EngineOptions{Config: testConfig(), Providers: []Provider{provider, provider}}); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("duplicate provider error = %v, want ErrInvalidSearch", err)
	}
}

func TestEngineConcurrentExecution(t *testing.T) {
	cfg := testConfig()
	cfg.Network.MaxConcurrent = 2
	started := make(chan string, 2)
	release := make(chan struct{})
	makeProvider := func(name string) *mockProvider {
		return &mockProvider{
			name:       name,
			categories: []string{CategoryGeneral},
			onSearch: func(ctx context.Context, request ProviderRequest) (ProviderResponse, error) {
				started <- name
				<-release
				return results(name, "https://example.com/"+name), nil
			},
		}
	}
	a, b := makeProvider("a"), makeProvider("b")
	engine := newTestEngine(t, cfg, a, b)

	done := make(chan error, 1)
	var response Response
	go func() {
		var err error
		response, err = engine.Search(context.Background(), Request{Query: "query", Mode: ModeAll})
		done <- err
	}()

	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case name := <-started:
			seen[name] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("providers did not start concurrently: %v", seen)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 2 {
		t.Fatalf("results = %+v", response.Results)
	}
}

func TestEnginePartialAndAllProviderFailures(t *testing.T) {
	bad := &mockProvider{
		name:       "bad",
		categories: []string{CategoryGeneral},
		err:        NewProviderError("RATE_LIMITED", "provider returned HTTP 429", true, nil),
	}
	good := &mockProvider{name: "good", categories: []string{CategoryGeneral}, response: results("good", "https://example.com/good")}
	engine := newTestEngine(t, testConfig(), bad, good)

	response, err := engine.Search(context.Background(), Request{Query: "query", Mode: ModeAll})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if !response.Partial || len(response.Results) != 1 || len(response.Results[0].Providers) != 1 {
		t.Fatalf("partial response = %+v", response)
	}
	var badStatus ProviderStatus
	for _, status := range response.Providers {
		if status.Provider == "bad" {
			badStatus = status
		}
	}
	if badStatus.Status != ProviderStatusError || badStatus.Code != "RATE_LIMITED" || !badStatus.Retryable {
		t.Fatalf("bad status = %+v", badStatus)
	}

	// Partial responses must not be cached or hide the repeated provider failure.
	second, err := engine.Search(context.Background(), Request{Query: "query", Mode: ModeAll})
	if err != nil {
		t.Fatalf("second Search() error = %v", err)
	}
	if second.CacheStatus != CacheStatusMiss || !second.Partial {
		t.Fatalf("second response = %+v", second)
	}
	if bad.callCount() != 2 || good.callCount() != 2 {
		t.Fatalf("calls after partial = bad:%d good:%d, want 2/2", bad.callCount(), good.callCount())
	}

	allBad := &mockProvider{
		name:       "allbad",
		categories: []string{CategoryGeneral},
		err:        NewProviderError("HTTP_ERROR", "provider returned HTTP 503", true, nil),
	}
	allBadEngine := newTestEngine(t, testConfig(), allBad)
	_, err = allBadEngine.Search(context.Background(), Request{Query: "query", Mode: ModeAll})
	if !errors.Is(err, ErrAllProvidersFailed) {
		t.Fatalf("all failed error = %v, want ErrAllProvidersFailed", err)
	}
	var allErr *AllProvidersError
	if !errors.As(err, &allErr) || !allErr.Retryable || len(allErr.Statuses) != 1 {
		t.Fatalf("AllProvidersError = %#v", allErr)
	}
	if allBad.callCount() != 1 {
		t.Fatalf("failed response should not be cached; calls = %d", allBad.callCount())
	}

	nonRetryable := &mockProvider{
		name:       "bad",
		categories: []string{CategoryGeneral},
		err:        NewProviderError("PROVIDER_ERROR", "bad query", false, nil),
	}
	nonRetryableEngine := newTestEngine(t, testConfig(), nonRetryable)
	_, err = nonRetryableEngine.Search(context.Background(), Request{Query: "query", Mode: ModeAll})
	if !errors.As(err, &allErr) || allErr.Retryable {
		t.Fatalf("non-retryable AllProvidersError = %#v (err=%v)", allErr, err)
	}
}

func TestEngineCancellationAndDeadline(t *testing.T) {
	started := make(chan struct{})
	provider := &mockProvider{
		name:       "slow",
		categories: []string{CategoryGeneral},
		onSearch: func(ctx context.Context, request ProviderRequest) (ProviderResponse, error) {
			close(started)
			<-ctx.Done()
			return ProviderResponse{}, ctx.Err()
		},
	}
	engine := newTestEngine(t, testConfig(), provider)

	canceled, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := engine.Search(canceled, Request{Query: "query"})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Search() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Search did not return after cancellation")
	}

	preCanceled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := engine.Search(preCanceled, Request{Query: "query"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled error = %v, want context.Canceled", err)
	}

	started2 := make(chan struct{})
	timeoutProvider := &mockProvider{
		name:       "timeout",
		categories: []string{CategoryGeneral},
		onSearch: func(ctx context.Context, request ProviderRequest) (ProviderResponse, error) {
			close(started2)
			<-ctx.Done()
			return ProviderResponse{}, ctx.Err()
		},
	}
	timeoutEngine := newTestEngine(t, testConfig(), timeoutProvider)
	deadline, cancel3 := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel3()
	_, err := timeoutEngine.Search(deadline, Request{Query: "query"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v, want context.DeadlineExceeded", err)
	}
}

func TestEngineAdaptiveSelectionAndStats(t *testing.T) {
	a := &mockProvider{name: "a", categories: []string{CategoryGeneral}, response: results("a", "https://example.com/a1")}
	b := &mockProvider{name: "b", categories: []string{CategoryGeneral}, response: results("b", "https://example.com/b1", "https://example.com/b2")}
	c := &mockProvider{name: "c", categories: []string{CategoryGeneral}, response: results("c", "https://example.com/c1", "https://example.com/c2", "https://example.com/c3")}
	cfg := testConfig()
	cfg.Search.Depth = config.DepthQuick
	cfg.Search.Mode = ModeAuto
	engine := newTestEngine(t, cfg, c, b, a)

	response, err := engine.Search(context.Background(), Request{Query: "query", MaxResults: 3})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(response.Results) != 3 {
		t.Fatalf("results = %+v, want 3", response.Results)
	}
	if a.callCount() != 1 || b.callCount() != 1 || c.callCount() != 0 {
		t.Fatalf("quick expansion calls = a:%d b:%d c:%d, want 1/1/0", a.callCount(), b.callCount(), c.callCount())
	}
	stats := engine.ProviderStats()
	if len(stats) != 3 || stats[0].Name != "a" || stats[0].Requests != 1 || stats[0].Successes != 1 || !stats[0].Healthy {
		t.Fatalf("stats = %+v", stats)
	}
	if stats[0].Availability != 2.0/3.0 {
		t.Fatalf("availability = %v, want 2/3", stats[0].Availability)
	}

	// Explicitly demote "a" as unhealthy through two recorded failures. Auto
	// selection must prefer the healthy provider and avoid calling "a".
	demoted := &mockProvider{name: "a", categories: []string{CategoryGeneral}, response: results("a", "https://example.com/a1")}
	healthy := &mockProvider{name: "b", categories: []string{CategoryGeneral}, response: results("b", "https://example.com/b1")}
	engine2 := newTestEngine(t, cfg, demoted, healthy)
	engine2.stats.record("a", false, 0, 2*time.Millisecond)
	engine2.stats.record("a", false, 0, 2*time.Millisecond)
	snapshot := engine2.stats.snapshot("a")
	if snapshot.Healthy || snapshot.Failures != 2 || snapshot.Successes != 0 {
		t.Fatalf("demoted snapshot = %+v", snapshot)
	}
	response, err = engine2.Search(context.Background(), Request{Query: "adaptive query", MaxResults: 1})
	if err != nil {
		t.Fatalf("Search(adaptive) error = %v", err)
	}
	if len(response.Results) != 1 || response.Results[0].Provider != "b" {
		t.Fatalf("adaptive results = %+v", response.Results)
	}
	if demoted.callCount() != 0 || healthy.callCount() != 1 {
		t.Fatalf("adaptive calls = a:%d b:%d, want 0/1", demoted.callCount(), healthy.callCount())
	}

	// Malformed provider error classification stays stable and bounded.
	if code, retryable, _ := classifyProviderFailure(context.Canceled); code != "CANCELED" || !retryable {
		t.Fatalf("classifyProviderFailure(context.Canceled) = %q/%v", code, retryable)
	}
	if code, _, message := classifyProviderFailure(errors.New(string(make([]byte, 0)) + "plain error")); code != "PROVIDER_UNAVAILABLE" || message == "" {
		t.Fatalf("classifyProviderFailure(plain) = %q/%q", code, message)
	}
}

func TestEngineCacheIdentityExpiryBypassAndDisabled(t *testing.T) {
	cfg := testConfig()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.FixedZone("test", 2*60*60))
	clock := func() time.Time { return now }
	provider := &mockProvider{name: "p", categories: []string{CategoryGeneral, CategoryDocs}, response: results("p", "https://example.com/1")}
	engine, err := NewEngine(EngineOptions{Config: cfg, Providers: []Provider{provider}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Query: "cache query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}

	first, err := engine.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("first Search() error = %v", err)
	}
	if first.CacheStatus != CacheStatusMiss || provider.callCount() != 1 || !first.RetrievedAt.Equal(now.UTC()) {
		t.Fatalf("first response = %+v", first)
	}
	firstTimestamp := first.RetrievedAt

	// Returning a cached response must not expose the internal cache copy.
	first.Results[0].Title = "mutated"
	first.Results[0].Providers = append(first.Results[0].Providers, "evil")

	now = now.Add(time.Hour)
	second, err := engine.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("second Search() error = %v", err)
	}
	if second.CacheStatus != CacheStatusHit || provider.callCount() != 1 || !second.RetrievedAt.Equal(firstTimestamp) {
		t.Fatalf("second response = %+v, calls=%d", second, provider.callCount())
	}
	if second.Results[0].Title != "p result A" || len(second.Results[0].Providers) != 1 {
		t.Fatalf("cache clone leaked mutation: %+v", second.Results[0])
	}
	second.Results[0].Title = "mutated again"
	third, err := engine.Search(context.Background(), request)
	if err != nil || third.Results[0].Title != "p result A" {
		t.Fatalf("third cache response = %+v, err=%v", third, err)
	}

	// Every effective request dimension participates in exact-request identity.
	variants := []Request{
		{Query: "cache query 2", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5},
		{Query: "cache query", Mode: ModeAll, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5},
		{Query: "cache query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryDocs, Depth: config.DepthStandard, MaxResults: 5},
		{Query: "cache query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthQuick, MaxResults: 5},
		{Query: "cache query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 6},
	}
	for index, variant := range variants {
		response, err := engine.Search(context.Background(), variant)
		if err != nil {
			t.Fatalf("variant %d error = %v", index, err)
		}
		if response.CacheStatus != CacheStatusMiss {
			t.Fatalf("variant %d cache status = %q, want miss", index, response.CacheStatus)
		}
	}

	// Force refresh bypasses the cache and refreshes the cached entry.
	provider.response = results("p2", "https://example.com/new")
	forced, err := engine.Search(context.Background(), Request{Query: "cache query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5, ForceRefresh: true})
	if err != nil {
		t.Fatalf("force refresh error = %v", err)
	}
	if forced.CacheStatus != CacheStatusBypass || forced.Results[0].Title != "p2 result A" {
		t.Fatalf("force refresh response = %+v", forced)
	}
	cached, err := engine.Search(context.Background(), request)
	if err != nil || cached.CacheStatus != CacheStatusHit || cached.Results[0].Title != "p2 result A" {
		t.Fatalf("post-refresh cache = %+v, err=%v", cached, err)
	}

	// Entries expire at the configured TTL boundary.
	now = now.Add(24*time.Hour - time.Nanosecond)
	if near, err := engine.Search(context.Background(), request); err != nil || near.CacheStatus != CacheStatusHit {
		t.Fatalf("pre-expiry response = %+v, err=%v", near, err)
	}
	now = now.Add(time.Nanosecond)
	expired, err := engine.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("expired search error = %v", err)
	}
	if expired.CacheStatus != CacheStatusMiss {
		t.Fatalf("expired cache status = %q, want miss", expired.CacheStatus)
	}

	disabledCfg := testConfig()
	disabledCfg.Cache.Enabled = false
	disabledProvider := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	disabledEngine := newTestEngine(t, disabledCfg, disabledProvider)
	for i := 0; i < 2; i++ {
		response, err := disabledEngine.Search(context.Background(), Request{Query: "q", Mode: ModeSelected, Providers: []string{"p"}})
		if err != nil {
			t.Fatal(err)
		}
		if response.CacheStatus != CacheStatusDisabled {
			t.Fatalf("disabled cache status = %q", response.CacheStatus)
		}
	}
	if disabledProvider.callCount() != 2 {
		t.Fatalf("disabled cache calls = %d, want 2", disabledProvider.callCount())
	}
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
