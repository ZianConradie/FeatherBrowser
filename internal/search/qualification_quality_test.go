package search

import (
	"context"
	"testing"
)

// Human judgments for fixed, synthetic provider results. Scores assess fusion
// only and do not establish the reliability or freshness of live providers.
func TestQualificationSearchAssessment(t *testing.T) {
	cases := []struct {
		query    string
		relevant map[string]bool
		inputs   []aggregatedInput
	}{
		{"Go context cancellation", map[string]bool{"https://example.org/context": true, "https://example.org/cancel": true}, []aggregatedInput{
			{"docs", []ProviderResult{{"Context", "https://example.org/context", "Cancellation API"}, {"Other", "https://example.org/other", "Unrelated"}}},
			{"code", []ProviderResult{{"Cancel", "https://example.org/cancel", "Cancellation example"}, {"Context", "https://example.org/context?utm_source=test", "Context API"}}},
		}},
		{"SQLite transaction isolation", map[string]bool{"https://example.org/transactions": true}, []aggregatedInput{
			{"docs", []ProviderResult{{"Transactions", "https://example.org/transactions", "Isolation"}, {"Unrelated", "https://example.org/other", "Other"}}},
			{"code", []ProviderResult{{"Transactions", "https://example.org/transactions", "Isolation"}}},
		}},
	}
	for _, tc := range cases {
		results := aggregateResults(tc.inputs, 10)
		seen := map[string]bool{}
		relevant := 0
		for _, r := range results {
			_, key, ok := CanonicalizeURL(r.URL)
			if !ok || seen[key] {
				t.Fatalf("%s invalid or duplicate %s", tc.query, r.URL)
			}
			seen[key] = true
			if tc.relevant[r.URL] {
				relevant++
			}
		}
		if len(results) == 0 || !tc.relevant[results[0].URL] || relevant != len(tc.relevant) {
			t.Fatalf("%s results=%+v", tc.query, results)
		}
		t.Logf("query=%q relevant=%d/%d first=%s duplicates=0", tc.query, relevant, len(results), results[0].URL)
	}
}

func TestQualificationProviderReliability(t *testing.T) {
	good := &mockProvider{name: "docs", categories: []string{CategoryGeneral}, response: results("docs", "https://example.org/context")}
	failed := &mockProvider{name: "unavailable", categories: []string{CategoryGeneral}, err: NewProviderError("RATE_LIMITED", "fixture rate limit", true, nil)}
	e := newTestEngine(t, testConfig(), good, failed)
	r, err := e.Search(context.Background(), Request{Query: "Go context cancellation", Mode: ModeSelected, Providers: []string{"docs", "unavailable"}})
	if err != nil || !r.Partial || len(r.Results) != 1 || r.RetrievedAt.IsZero() {
		t.Fatalf("%+v %v", r, err)
	}
	stats := e.ProviderStats()
	if len(stats) != 2 || stats[0].Successes != 1 || stats[1].Failures != 1 {
		t.Fatalf("%+v", stats)
	}
	t.Log("fixture: one provider succeeded, one rate-limited; retrieval timestamp available, source publication freshness unknown")
}
