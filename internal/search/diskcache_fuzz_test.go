package search

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
)

func FuzzDecodeDiskCacheRecord(f *testing.F) {
	valid := diskCacheRecord{
		Key:       "v1|5:query|",
		ExpiresAt: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC),
		Response: Response{
			Query:       "query",
			Mode:        ModeSelected,
			Category:    CategoryGeneral,
			Depth:       config.DepthStandard,
			MaxResults:  5,
			Results:     []Result{{Rank: 1, Title: "Title", URL: "https://example.com/", Providers: []string{"p"}}},
			RetrievedAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		},
	}
	seed, _ := json.Marshal(valid)
	f.Add(seed, valid.Key)
	f.Add([]byte(`{}`), valid.Key)
	f.Add([]byte(`not json`), valid.Key)
	f.Add([]byte(`{"key":"wrong","expires_at":"2026-12-22T00:00:00Z","response":{"query":"q","max_results":1,"results":[{"rank":1,"url":"https://example.com"}]}}`), valid.Key)

	f.Fuzz(func(t *testing.T, data []byte, key string) {
		record, ok := decodeDiskCacheRecord(data, key)
		if !ok {
			return
		}
		if record.Key != key || record.ExpiresAt.IsZero() || !validCachedResponse(record.Response) {
			t.Fatalf("accepted invalid record: %+v", record)
		}
		sanitized := sanitizeCachedResponse(record.Response)
		if len(sanitized.Results) != len(record.Response.Results) {
			t.Fatalf("sanitization changed result count")
		}
		for _, result := range sanitized.Results {
			if !utf8.ValidString(result.Title) || !utf8.ValidString(result.Description) ||
				len([]rune(result.Title)) > maxProviderTitleRunes ||
				len([]rune(result.Description)) > maxProviderDescription ||
				strings.ContainsAny(result.Title+result.Description, "\x00\x07") {
				t.Fatalf("unsafe sanitized result: %+v", result)
			}
			if _, _, valid := CanonicalizeURL(result.URL); !valid {
				t.Fatalf("sanitized result has invalid URL %q", result.URL)
			}
		}
	})
}
