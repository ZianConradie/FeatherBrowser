package search

import (
	"context"
	"fmt"
	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/storage"
	"sync/atomic"
	"testing"
	"time"
)

func qualificationResponse() Response {
	r := Response{}
	for i := range 20 {
		r.Results = append(r.Results, Result{Rank: i + 1, Title: fmt.Sprint("Result ", i), URL: fmt.Sprintf("https://example.com/%d", i), Providers: []string{"alpha", "beta"}})
	}
	return r
}
func BenchmarkQualificationCacheHit(b *testing.B) {
	c := newResponseCache()
	now := time.Now()
	c.put("key", qualificationResponse(), now, time.Hour)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			r, ok := c.get("key", now)
			if !ok || len(r.Results) != 20 {
				b.Error("cache miss")
				return
			}
		}
	})
}
func BenchmarkQualificationRanking(b *testing.B) {
	inputs := make([]aggregatedInput, 3)
	for i := range inputs {
		inputs[i].provider = fmt.Sprint("p", i)
		for j := range 50 {
			inputs[i].results = append(inputs[i].results, ProviderResult{Title: fmt.Sprint("Title ", j), URL: fmt.Sprintf("https://example.com/%d", j), Description: "Local deterministic result"})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if len(aggregateResults(inputs, 20)) != 20 {
			b.Fatal("wrong result count")
		}
	}
}

func BenchmarkQualificationSearchModes(b *testing.B) {
	for _, mode := range []string{"cold", "warm", "refresh", "persistent", "reopen", "parallel-warm"} {
		b.Run(mode, func(b *testing.B) {
			cfg := config.Default()
			cfg.Cache.Enabled = true
			cfg.Cache.Dir = ""
			var store *storage.Store
			var dir string
			if mode == "persistent" || mode == "reopen" {
				dir = b.TempDir()
				var err error
				store, err = storage.Open(context.Background(), storage.Options{Dir: dir, MaxBytes: 64 << 20, MaxEntries: 1000, Revisions: 2})
				if err != nil {
					b.Fatal(err)
				}
				defer func() { _ = store.Close() }()
			}
			p := &mockProvider{name: "fixture", categories: []string{CategoryGeneral}, response: results("fixture", "https://example.org/a", "https://example.org/b")}
			makeEngine := func() *Engine {
				e, err := NewEngine(EngineOptions{Config: cfg, Providers: []Provider{p}, Store: store})
				if err != nil {
					b.Fatal(err)
				}
				return e
			}
			e := makeEngine()
			req := Request{Query: "exact fixture query", Mode: ModeSelected, Providers: []string{"fixture"}}
			if mode != "cold" && mode != "refresh" {
				if _, err := e.Search(context.Background(), req); err != nil {
					b.Fatal(err)
				}
			}
			if mode == "reopen" {
				if err := store.Close(); err != nil {
					b.Fatal(err)
				}
				var err error
				store, err = storage.Open(context.Background(), storage.Options{Dir: dir, MaxBytes: 64 << 20, MaxEntries: 1000, Revisions: 2})
				if err != nil {
					b.Fatal(err)
				}
				e = makeEngine()
			}
			if mode == "refresh" {
				req.ForceRefresh = true
			}
			var hits atomic.Int64
			call := func() {
				r, err := e.Search(context.Background(), req)
				if err != nil || len(r.Results) != 2 {
					b.Errorf("search: %v", err)
					return
				}
				if r.CacheStatus == CacheStatusHit {
					hits.Add(1)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			if mode == "parallel-warm" {
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						call()
					}
				})
			} else {
				for range b.N {
					if mode == "cold" {
						e = makeEngine()
					}
					call()
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(hits.Load())/float64(b.N), "hit/op")
		})
	}
}
