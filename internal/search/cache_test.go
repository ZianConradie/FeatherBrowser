package search

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestResponseCacheBoundsAndExpiry(t *testing.T) {
	cache := newResponseCache()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < maxCacheEntries+5; i++ {
		key := time.Duration(i).String() + "-key"
		response := Response{
			Query:     key,
			Results:   []Result{{Rank: 1, Title: key, URL: "https://example.com/" + key, Providers: []string{"p"}}},
			Providers: []ProviderStatus{{Provider: "p", Status: ProviderStatusOK}},
		}
		cache.put(key, response, now.Add(time.Duration(i)*time.Second), time.Hour)
	}
	// Adding entries beyond the bound evicts the oldest expiry, so total
	// entries never exceed the cap and the newest entry remains.
	if len(cache.entries) != maxCacheEntries {
		t.Fatalf("cache entries = %d, want %d", len(cache.entries), maxCacheEntries)
	}
	newestKey := time.Duration(maxCacheEntries+4).String() + "-key"
	if _, ok := cache.get(newestKey, now.Add(time.Duration(maxCacheEntries+4)*time.Second)); !ok {
		t.Fatalf("newest cache entry missing")
	}
	oldestKey := "0s-key"
	if _, ok := cache.get(oldestKey, now.Add(time.Second)); ok {
		t.Fatalf("oldest cache entry should have been evicted")
	}

	cache = newResponseCache()
	entryTime := now
	cache.put("k", Response{Query: "v", Results: []Result{{Title: "T", Providers: []string{"p"}}}}, entryTime, time.Hour)
	if _, ok := cache.get("k", entryTime.Add(time.Hour-time.Nanosecond)); !ok {
		t.Fatalf("entry expired before TTL")
	}
	if _, ok := cache.get("k", entryTime.Add(time.Hour)); ok {
		t.Fatalf("entry should expire exactly at TTL boundary")
	}
	if len(cache.entries) != 0 {
		t.Fatalf("expired entry was not removed")
	}
	cache.put("zero", Response{}, entryTime, 0)
	if len(cache.entries) != 0 {
		t.Fatalf("zero-TTL entry should not be cached")
	}
}

func TestCacheReplacementDoesNotEvictAnotherKey(t *testing.T) {
	c := newResponseCache()
	now := time.Now()
	for i := range maxCacheEntries {
		c.put(fmt.Sprint(i), Response{Query: "original"}, now, time.Hour)
	}
	c.put("500", Response{Query: "replacement"}, now, time.Hour)
	if len(c.entries) != maxCacheEntries {
		t.Fatalf("replacement changed size: %d", len(c.entries))
	}
	if r, ok := c.get("500", now); !ok || r.Query != "replacement" {
		t.Fatal("replacement missing")
	}
}
func TestCacheCopiesAreIsolatedConcurrent(t *testing.T) {
	c := newResponseCache()
	now := time.Now()
	input := Response{Results: []Result{{Title: "original", Providers: []string{"p"}}}}
	c.put("k", input, now, time.Hour)
	input.Results[0].Providers[0] = "changed"
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				r, ok := c.get("k", now)
				if !ok || r.Results[0].Title != "original" || r.Results[0].Providers[0] != "p" {
					t.Error("cache mutated")
					return
				}
				r.Results[0].Title = "local"
				r.Results[0].Providers[0] = "local"
			}
		}()
	}
	wg.Wait()
}
