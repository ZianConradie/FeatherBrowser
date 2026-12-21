package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
)

func diskTestConfig(dir string) config.Config {
	cfg := testConfig()
	cfg.Cache.Dir = dir
	return cfg
}

func diskTestResponse(query string) Response {
	return Response{
		Query:       query,
		Mode:        ModeSelected,
		Category:    CategoryGeneral,
		Depth:       config.DepthStandard,
		MaxResults:  5,
		Results:     []Result{{Rank: 1, Title: "Title", URL: "https://example.com/1", Description: "Desc", Provider: "p", Providers: []string{"p"}}},
		RetrievedAt: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
		CacheStatus: CacheStatusMiss,
		Providers:   []ProviderStatus{{Provider: "p", Status: ProviderStatusOK, Results: 1}},
	}
}

func TestDiskCachePersistsAcrossEnginesAndIsolatesRequests(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	request := Request{Query: "disk query", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}

	p1 := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine1, err := NewEngine(EngineOptions{Config: diskTestConfig(dir), Providers: []Provider{p1}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	first, err := engine1.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("engine1 Search() error = %v", err)
	}
	if first.CacheStatus != CacheStatusMiss || p1.callCount() != 1 {
		t.Fatalf("first response = %+v, calls=%d", first, p1.callCount())
	}

	p2 := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p2", "https://example.com/2")}
	engine2, err := NewEngine(EngineOptions{Config: diskTestConfig(dir), Providers: []Provider{p2}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	hit, err := engine2.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("engine2 Search() error = %v", err)
	}
	if hit.CacheStatus != CacheStatusHit || p2.callCount() != 0 {
		t.Fatalf("disk cache hit = %+v, calls=%d, want hit with no provider call", hit, p2.callCount())
	}
	if hit.Results[0].Title != "p result A" || !hit.RetrievedAt.Equal(first.RetrievedAt) {
		t.Fatalf("cached response changed: %+v", hit)
	}
	// Mutating the cached response must not affect later hits.
	hit.Results[0].Title = "mutated"
	hitAgain, err := engine2.Search(context.Background(), request)
	if err != nil || hitAgain.Results[0].Title != "p result A" {
		t.Fatalf("cached clone leaked mutation: %+v, err=%v", hitAgain, err)
	}

	// A changed request identity misses the disk cache.
	changed := request
	changed.Query = "different query"
	miss, err := engine2.Search(context.Background(), changed)
	if err != nil {
		t.Fatalf("changed Search() error = %v", err)
	}
	if miss.CacheStatus != CacheStatusMiss || p2.callCount() != 1 {
		t.Fatalf("changed request cache = %+v, calls=%d, want miss", miss, p2.callCount())
	}

	// Force refresh bypasses and refreshes the disk entry.
	p2.response = results("refreshed", "https://example.com/3")
	forced, err := engine2.Search(context.Background(), Request{
		Query: request.Query, Mode: request.Mode, Providers: request.Providers,
		Category: request.Category, Depth: request.Depth, MaxResults: request.MaxResults, ForceRefresh: true,
	})
	if err != nil {
		t.Fatalf("force refresh error = %v", err)
	}
	if forced.CacheStatus != CacheStatusBypass || forced.Results[0].Title != "refreshed result A" || p2.callCount() != 2 {
		t.Fatalf("force refresh = %+v, calls=%d", forced, p2.callCount())
	}
	p3 := &mockProvider{name: "p", categories: []string{CategoryGeneral}}
	engine3, err := NewEngine(EngineOptions{Config: diskTestConfig(dir), Providers: []Provider{p3}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	refreshedHit, err := engine3.Search(context.Background(), request)
	if err != nil || refreshedHit.CacheStatus != CacheStatusHit || refreshedHit.Results[0].Title != "refreshed result A" || p3.callCount() != 0 {
		t.Fatalf("post-refresh disk hit = %+v, err=%v, calls=%d", refreshedHit, err, p3.callCount())
	}
}

func TestDiskCacheExpiryTTLAndNoCacheOnFailureOrPartial(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cfg := diskTestConfig(dir)
	cfg.Cache.TTL = config.Duration(time.Hour)
	request := Request{Query: "expiring", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}

	p1 := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine1, err := NewEngine(EngineOptions{Config: cfg, Providers: []Provider{p1}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine1.Search(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache files = %d, err=%v, want 1", len(entries), err)
	}

	now = now.Add(time.Hour)
	p2 := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("fresh", "https://example.com/2")}
	engine2, err := NewEngine(EngineOptions{Config: cfg, Providers: []Provider{p2}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	expired, err := engine2.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("expired Search() error = %v", err)
	}
	if expired.CacheStatus != CacheStatusMiss || p2.callCount() != 1 || expired.Results[0].Title != "fresh result A" {
		t.Fatalf("expired response = %+v, calls=%d", expired, p2.callCount())
	}
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache files after expiry refresh = %d, err=%v, want 1", len(entries), err)
	}

	// Partial success is never cached.
	partialDir := t.TempDir()
	good := &mockProvider{name: "good", categories: []string{CategoryGeneral}, response: results("good", "https://example.com/good")}
	bad := &mockProvider{name: "bad", categories: []string{CategoryGeneral}, err: NewProviderError("HTTP_ERROR", "failed", true, nil)}
	partialCfg := diskTestConfig(partialDir)
	partialRequest := Request{Query: "partial", Mode: ModeSelected, Providers: []string{"good", "bad"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}
	partialEngine, err := NewEngine(EngineOptions{Config: partialCfg, Providers: []Provider{good, bad}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		response, err := partialEngine.Search(context.Background(), partialRequest)
		if err != nil || !response.Partial || response.CacheStatus != CacheStatusMiss {
			t.Fatalf("partial search %d = (%+v, %v), want miss partial", i, response, err)
		}
	}
	if good.callCount() != 2 || bad.callCount() != 2 {
		t.Fatalf("partial cache calls = good:%d bad:%d, want 2/2", good.callCount(), bad.callCount())
	}
	if entries, err := os.ReadDir(partialDir); err == nil && len(entries) != 0 {
		t.Fatalf("partial failure wrote %d cache files", len(entries))
	}

	// Complete failure is never cached.
	failDir := t.TempDir()
	failing := &mockProvider{name: "p", categories: []string{CategoryGeneral}, err: NewProviderError("HTTP_ERROR", "failed", true, nil)}
	failEngine, err := NewEngine(EngineOptions{Config: diskTestConfig(failDir), Providers: []Provider{failing}})
	if err != nil {
		t.Fatal(err)
	}
	failRequest := Request{Query: "fail", Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}
	for i := 0; i < 2; i++ {
		if _, err := failEngine.Search(context.Background(), failRequest); !errors.Is(err, ErrAllProvidersFailed) {
			t.Fatalf("failed search %d error = %v, want ErrAllProvidersFailed", i, err)
		}
	}
	if failing.callCount() != 2 {
		t.Fatalf("failed search calls = %d, want 2", failing.callCount())
	}
	if entries, err := os.ReadDir(failDir); err == nil && len(entries) != 0 {
		t.Fatalf("failed search wrote %d cache files", len(entries))
	}
}

func TestDiskCacheDisabledDoesNotTouchDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache-should-not-exist")
	cfg := diskTestConfig(dir)
	cfg.Cache.Enabled = false
	provider := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine, err := NewEngine(EngineOptions{Config: cfg, Providers: []Provider{provider}})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Query: "disabled", Mode: ModeSelected, Providers: []string{"p"}}
	for i := 0; i < 2; i++ {
		response, err := engine.Search(context.Background(), request)
		if err != nil || response.CacheStatus != CacheStatusDisabled {
			t.Fatalf("disabled search = (%+v, %v)", response, err)
		}
	}
	if provider.callCount() != 2 {
		t.Fatalf("disabled cache calls = %d, want 2", provider.callCount())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("disabled cache created directory: err=%v", err)
	}
}

func TestDiskCacheRejectsCorruptOversizedWrongKeyExpiredAndPartialRecords(t *testing.T) {
	dir := t.TempDir()
	cache := newDiskCache(dir)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	key := "v1|5:query|"
	path := cache.path(key)
	if filepath.Dir(path) != dir || strings.Contains(filepath.Base(path), "/") || strings.Contains(filepath.Base(path), "query") {
		t.Fatalf("cache path is not isolated hash filename: %q", path)
	}
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	marshal := func(record diskCacheRecord) []byte {
		t.Helper()
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	write([]byte("not json"))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("corrupt record returned hit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("corrupt record was not removed: %v", err)
	}

	write(bytes.Repeat([]byte("a"), maxDiskCacheRecordSize+1))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("oversized record returned hit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("oversized record was not removed: %v", err)
	}

	valid := diskTestResponse("query")
	write(marshal(diskCacheRecord{Key: "different-key", ExpiresAt: now.Add(time.Hour), Response: valid}))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("wrong-key record returned hit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("wrong-key record was not removed: %v", err)
	}

	write(marshal(diskCacheRecord{Key: key, ExpiresAt: now, Response: valid}))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("expired record returned hit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expired record was not removed: %v", err)
	}

	partial := valid
	partial.Partial = true
	write(marshal(diskCacheRecord{Key: key, ExpiresAt: now.Add(time.Hour), Response: partial}))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("partial record returned hit")
	}

	badURL := valid
	badURL.Results = []Result{{Rank: 1, Title: "t", URL: "file:///etc/passwd"}}
	write(marshal(diskCacheRecord{Key: key, ExpiresAt: now.Add(time.Hour), Response: badURL}))
	if _, _, ok := cache.get(key, now); ok {
		t.Fatal("invalid-URL record returned hit")
	}

	// Valid records with untrusted settings are sanitized and bounded on load.
	untrusted := valid
	untrusted.Results = []Result{{
		Rank: 1, Title: "bad\x00title" + strings.Repeat("x", maxProviderTitleRunes+10),
		URL: "https://Example.com/path/?utm_source=x#frag", Description: "d\x07esc" + strings.Repeat("é", maxProviderDescription+10),
		Provider: "p\x00", Providers: []string{"p\x00"},
	}}
	untrusted.Providers[0].Error = "err\x00" + strings.Repeat("z", 600)
	write(marshal(diskCacheRecord{Key: key, ExpiresAt: now.Add(time.Hour), Response: untrusted}))
	got, _, ok := cache.get(key, now)
	if !ok {
		t.Fatal("sanitizable valid record missed")
	}
	if strings.ContainsAny(got.Results[0].Title+got.Results[0].Description, "\x00\x07") ||
		len([]rune(got.Results[0].Title)) > maxProviderTitleRunes ||
		len([]rune(got.Results[0].Description)) > maxProviderDescription ||
		got.Results[0].Title != sanitizeText(got.Results[0].Title, maxProviderTitleRunes) ||
		got.Results[0].URL != "https://example.com/path" ||
		len([]rune(got.Providers[0].Error)) > maxProviderDescription {
		t.Fatalf("loaded record was not sanitized: %+v", got)
	}
}

func TestDiskCacheBoundsPrunesEntriesBytesAndStaleTempFiles(t *testing.T) {
	dir := t.TempDir()
	cache := newDiskCache(dir)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	for i := 0; i < maxDiskCacheEntries+20; i++ {
		name := filepath.Join(dir, strings.Repeat("a", 64)+"-"+time.Duration(i).String()+".json")
		if err := os.WriteFile(name, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	staleTemp := filepath.Join(dir, ".tmp-stale")
	recentTemp := filepath.Join(dir, ".tmp-recent")
	for _, path := range []string{staleTemp, recentTemp} {
		if err := os.WriteFile(path, []byte("temp"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(staleTemp, now.Add(-2*maxDiskCacheFileAge), now.Add(-2*maxDiskCacheFileAge)); err != nil {
		t.Fatal(err)
	}
	cache.pruneLocked(now)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	jsonCount := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			jsonCount++
		}
	}
	if jsonCount > maxDiskCacheEntries {
		t.Fatalf("json entries after prune = %d, want <= %d", jsonCount, maxDiskCacheEntries)
	}
	if _, err := os.Stat(staleTemp); !os.IsNotExist(err) {
		t.Fatalf("stale temp file was not removed: %v", err)
	}
	if _, err := os.Stat(recentTemp); err != nil {
		t.Fatalf("recent temp file removed: %v", err)
	}

	// Byte bound: oversized .json files are pruned oldest first.
	byteDir := t.TempDir()
	byteCache := newDiskCache(byteDir)
	for i := 0; i < 10; i++ {
		name := filepath.Join(byteDir, strings.Repeat("b", 60)+"-"+time.Duration(i).String()+".json")
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(2 << 20); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(-time.Duration(i) * time.Minute)
		if err := os.Chtimes(name, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	byteCache.pruneLocked(now)
	entries, err = os.ReadDir(byteDir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	if total > maxDiskCacheBytes {
		t.Fatalf("cache bytes after prune = %d, want <= %d", total, maxDiskCacheBytes)
	}
}

func TestDiskCacheConcurrentAccess(t *testing.T) {
	dir := t.TempDir()
	cache := newDiskCache(dir)
	now := time.Now()
	response := diskTestResponse("concurrent")
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				key := "v1|key|" + string(rune('a'+worker))
				cache.put(key, response, now, time.Hour)
				if _, _, ok := cache.get(key, now); !ok {
					t.Errorf("concurrent get missed key %q", key)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
}

func TestDiskCacheRejectsInvalidIdentityFields(t *testing.T) {
	dir := t.TempDir()
	cache := newDiskCache(dir)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	key := "v1|validation|"
	base := diskTestResponse("query")
	mutations := []struct {
		name   string
		mutate func(*Response)
	}{
		{"zero retrieved_at", func(r *Response) { r.RetrievedAt = time.Time{} }},
		{"oversized query", func(r *Response) { r.Query = strings.Repeat("é", MaxQueryRunes+1) }},
		{"invalid mode", func(r *Response) { r.Mode = "bogus" }},
		{"invalid category", func(r *Response) { r.Category = "bogus" }},
		{"invalid depth", func(r *Response) { r.Depth = "bogus" }},
		{"too many results", func(r *Response) { r.Results = append(r.Results, r.Results[0]) }},
		{"out-of-order rank", func(r *Response) { r.Results[0].Rank = 2 }},
	}
	for _, tc := range mutations {
		response := base
		tc.mutate(&response)
		data, err := json.Marshal(diskCacheRecord{Key: key, ExpiresAt: now.Add(time.Hour), Response: response})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cache.path(key), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := cache.get(key, now); ok {
			t.Fatalf("invalid record (%s) returned hit", tc.name)
		}
	}
}

func TestDiskCacheConcurrentEnginesShareDirectory(t *testing.T) {
	dir := t.TempDir()
	request := func(query string) Request {
		return Request{Query: query, Mode: ModeSelected, Providers: []string{"p"}, Category: CategoryGeneral, Depth: config.DepthStandard, MaxResults: 5}
	}
	const workers = 6
	engines := make([]*Engine, workers)
	for worker := 0; worker < workers; worker++ {
		provider := &mockProvider{
			name:       "p",
			categories: []string{CategoryGeneral},
			response:   results("p"+string(rune('0'+worker)), "https://example.com/"+string(rune('a'+worker))),
		}
		engine, err := NewEngine(EngineOptions{Config: diskTestConfig(dir), Providers: []Provider{provider}})
		if err != nil {
			t.Fatal(err)
		}
		engines[worker] = engine
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for worker, engine := range engines {
		for _, query := range []string{"shared query", "worker query " + string(rune('0'+worker))} {
			wg.Add(1)
			go func(engine *Engine, query string) {
				defer wg.Done()
				for i := 0; i < 5; i++ {
					response, err := engine.Search(context.Background(), request(query))
					if err != nil {
						errs <- err
						return
					}
					if response.Query != query || len(response.Results) == 0 {
						errs <- errors.New("invalid concurrent response")
						return
					}
				}
			}(engine, query)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent engine search error: %v", err)
	}
	// The shared key must be readable by a fresh engine after concurrent writes.
	finalProvider := &mockProvider{name: "p", categories: []string{CategoryGeneral}}
	finalEngine, err := NewEngine(EngineOptions{Config: diskTestConfig(dir), Providers: []Provider{finalProvider}})
	if err != nil {
		t.Fatal(err)
	}
	hit, err := finalEngine.Search(context.Background(), request("shared query"))
	if err != nil || hit.CacheStatus != CacheStatusHit || finalProvider.callCount() != 0 {
		t.Fatalf("post-concurrency disk hit = (%+v, %v), calls=%d", hit, err, finalProvider.callCount())
	}
}
