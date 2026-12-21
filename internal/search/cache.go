package search

import (
	"sync"
	"time"
)

const maxCacheEntries = 1024

type cacheEntry struct {
	response  Response
	expiresAt time.Time
}

type responseCache struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
}

func newResponseCache() *responseCache {
	return &responseCache{entries: make(map[string]cacheEntry)}
}

func (c *responseCache) get(key string, now time.Time) (Response, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return Response{}, false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.entries, key)
		return Response{}, false
	}
	return cloneResponse(entry.response), true
}

func (c *responseCache) put(key string, response Response, now time.Time, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxCacheEntries {
		var oldestKey string
		var oldestExpiry time.Time
		for entryKey, entry := range c.entries {
			if oldestKey == "" || entry.expiresAt.Before(oldestExpiry) ||
				(entry.expiresAt.Equal(oldestExpiry) && entryKey < oldestKey) {
				oldestKey = entryKey
				oldestExpiry = entry.expiresAt
			}
		}
		if oldestKey != "" {
			delete(c.entries, oldestKey)
		}
	}
	c.entries[key] = cacheEntry{
		response:  cloneResponse(response),
		expiresAt: now.Add(ttl),
	}
}

func cloneResponse(response Response) Response {
	cloned := response
	cloned.Results = make([]Result, len(response.Results))
	for i, result := range response.Results {
		cloned.Results[i] = result
		cloned.Results[i].Providers = append([]string(nil), result.Providers...)
	}
	if response.Providers != nil {
		cloned.Providers = append([]ProviderStatus(nil), response.Providers...)
	}
	return cloned
}
