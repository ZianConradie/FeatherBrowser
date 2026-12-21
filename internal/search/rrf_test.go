package search

import (
	"math"
	"reflect"
	"testing"
)

func TestAggregateResultsDedupAttributionAndOrdering(t *testing.T) {
	inputs := []aggregatedInput{
		{
			provider: "alpha",
			results: []ProviderResult{
				{Title: "A1", URL: "https://example.com/a1", Description: "alpha a1"},
				{Title: "Shared Alpha", URL: "https://www.example.com/shared/?utm_source=a#x", Description: "alpha shared"},
				{Title: "Dup A", URL: "https://example.com/a1", Description: "duplicate from same provider"},
				{Title: "Bad", URL: "javascript:alert(1)"},
			},
		},
		{
			provider: "beta",
			results: []ProviderResult{
				{Title: "Shared Beta", URL: "https://example.com/shared", Description: "beta shared"},
				{Title: "B1", URL: "https://example.com/b1", Description: ""},
			},
		},
		{
			provider: "gamma",
			results: []ProviderResult{
				{Title: "", URL: "https://example.com/g1", Description: ""},
			},
		},
	}

	first := aggregateResults(inputs, 10)
	second := aggregateResults(inputs, 10)
	if len(first) != 4 {
		t.Fatalf("results = %+v, want 4", first)
	}
	for i := range first {
		if first[i].Rank != i+1 {
			t.Fatalf("rank[%d] = %d", i, first[i].Rank)
		}
		if !reflect.DeepEqual(first[i], second[i]) {
			t.Fatalf("aggregation not deterministic at %d: %+v vs %+v", i, first[i], second[i])
		}
	}
	shared := first[0]
	if shared.URL != "https://example.com/shared" {
		t.Fatalf("shared URL = %q, want normalized beta source", shared.URL)
	}
	// beta supplies the better rank (1) for the canonical shared URL, so its
	// fields win while both providers contribute score and attribution.
	if shared.Title != "Shared Beta" || shared.Description != "beta shared" {
		t.Fatalf("shared source selection = %+v", shared)
	}
	if !sameStrings(shared.Providers, []string{"alpha", "beta"}) {
		t.Fatalf("shared providers = %v, want alpha,beta", shared.Providers)
	}
	wantShared := 1.0/(RRFConstant+1.0) + 1.0/(RRFConstant+2.0)
	if math.Abs(shared.Score-wantShared) > 1e-9 {
		t.Fatalf("shared score = %v, want %v", shared.Score, wantShared)
	}
	if len(shared.Providers) != 2 || shared.Provider != "beta" {
		t.Fatalf("shared attribution = %+v", shared)
	}
	// Duplicate URL from the same provider must not contribute twice.
	// a1 contributes only rank 1 from alpha, and beta b1 rank 2.
	var a1 Result
	for _, result := range first {
		if result.URL == "https://example.com/a1" {
			a1 = result
		}
	}
	if a1.Title != "A1" || a1.Score < 1.0/(RRFConstant+1.0)-1e-9 || a1.Score > 1.0/(RRFConstant+1.0)+1e-9 {
		t.Fatalf("a1 dedup score/title = %+v", a1)
	}
	if len(a1.Providers) != 1 || a1.Providers[0] != "alpha" {
		t.Fatalf("a1 providers = %v", a1.Providers)
	}

	limited := aggregateResults(inputs, 2)
	if len(limited) != 2 || limited[0].Rank != 1 || limited[1].Rank != 2 {
		t.Fatalf("limited results = %+v", limited)
	}
	if empty := aggregateResults(nil, 0); empty == nil || len(empty) != 0 {
		t.Fatalf("nil input results = %#v, want non-nil empty", empty)
	}
}

func TestAggregateResultsDeterministicTies(t *testing.T) {
	inputs := []aggregatedInput{
		{provider: "p", results: []ProviderResult{
			{Title: "Z", URL: "https://example.com/z"},
			{Title: "A", URL: "https://example.com/a"},
		}},
	}
	results := aggregateResults(inputs, 10)
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	// Both are rank 1 from a single provider and have equal scores? The same
	// provider cannot supply two rank-1 results; rank 1 beats rank 2.
	if results[0].URL != "https://example.com/z" || results[1].URL != "https://example.com/a" {
		t.Fatalf("rank ordering = %+v", results)
	}

	// Equal scores across providers tie-break by best rank, then canonical URL.
	ties := []aggregatedInput{
		{provider: "left", results: []ProviderResult{{Title: "Z", URL: "https://example.com/z"}}},
		{provider: "right", results: []ProviderResult{{Title: "A", URL: "https://example.com/a"}}},
	}
	results = aggregateResults(ties, 10)
	if len(results) != 2 || results[0].URL != "https://example.com/a" || results[1].URL != "https://example.com/z" {
		t.Fatalf("tie ordering = %+v", results)
	}
}

func FuzzAggregateResults(f *testing.F) {
	f.Add("https://example.com/a", "https://www.example.com/a?utm_source=x", "provider", "provider2")
	f.Add("javascript:alert(1)", "", "p", "q")
	f.Add("https://example.com:443/x/", "HTTPS://EXAMPLE.COM/x#frag", "alpha", "beta")
	f.Fuzz(func(t *testing.T, firstURL, secondURL, firstProvider, secondProvider string) {
		if firstProvider == "" {
			firstProvider = "p1"
		}
		if secondProvider == "" {
			secondProvider = "p2"
		}
		inputs := []aggregatedInput{
			{provider: firstProvider, results: []ProviderResult{{Title: "t1", URL: firstURL, Description: "d1"}}},
			{provider: secondProvider, results: []ProviderResult{{Title: "t2", URL: secondURL, Description: "d2"}}},
		}
		results := aggregateResults(inputs, 10)
		if len(results) > 2 {
			t.Fatalf("results exceed input count: %+v", results)
		}
		for i, result := range results {
			if result.Rank != i+1 {
				t.Fatalf("rank mismatch: %+v", results)
			}
			if result.URL == "" || result.Providers == nil {
				t.Fatalf("missing URL or attribution: %+v", result)
			}
		}
		again := aggregateResults(inputs, 10)
		if len(again) != len(results) {
			t.Fatalf("non-deterministic result count")
		}
		for i := range results {
			if !reflect.DeepEqual(results[i], again[i]) {
				t.Fatalf("non-deterministic result at %d: %+v vs %+v", i, results[i], again[i])
			}
		}
	})
}
