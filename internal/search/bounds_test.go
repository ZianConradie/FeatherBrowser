package search

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
)

func TestEngineQueryLengthAndUTF8Bounds(t *testing.T) {
	provider := &mockProvider{name: "p", categories: []string{CategoryGeneral}, response: results("p", "https://example.com/1")}
	engine := newTestEngine(t, testConfig(), provider)

	if _, err := engine.Search(context.Background(), Request{Query: string([]byte{0xff, 0xfe})}); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("invalid UTF-8 query error = %v, want ErrInvalidSearch", err)
	}
	if _, err := engine.Search(context.Background(), Request{Query: strings.Repeat("é", MaxQueryRunes+1)}); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("oversized query error = %v, want ErrInvalidSearch", err)
	}
	if _, err := engine.Search(context.Background(), Request{Query: strings.Repeat("é", MaxQueryRunes)}); err != nil {
		t.Fatalf("maximum-length query error = %v", err)
	}
	if provider.callCount() != 1 {
		t.Fatalf("provider calls = %d, want 1 (invalid queries must not reach providers)", provider.callCount())
	}
}

func TestAggregateSanitizesBoundedUntrustedFields(t *testing.T) {
	longTitle := "T\x00" + strings.Repeat("é", maxProviderTitleRunes+20)
	longDescription := "D\x07" + strings.Repeat("x", maxProviderDescription+20)
	results := aggregateResults([]aggregatedInput{{
		provider: "untrusted\x00provider",
		results: []ProviderResult{
			{Title: longTitle, URL: "https://example.com/1", Description: longDescription},
			{Title: "Oversized URL", URL: "https://example.com/" + strings.Repeat("a", maxResultURLBytes), Description: "skipped"},
		},
	}}, 10)
	if len(results) != 1 {
		t.Fatalf("aggregated results = %d, want 1 (oversized URL skipped)", len(results))
	}
	if !utf8.ValidString(results[0].Title) || !utf8.ValidString(results[0].Description) ||
		len([]rune(results[0].Title)) != maxProviderTitleRunes ||
		len([]rune(results[0].Description)) != maxProviderDescription ||
		strings.ContainsAny(results[0].Title+results[0].Description, "\x00\x07") {
		t.Fatalf("untrusted fields not sanitized/bounded: title runes=%d desc runes=%d", len([]rune(results[0].Title)), len([]rune(results[0].Description)))
	}
}

func TestDiskCacheConfigDirIdentity(t *testing.T) {
	cfg := testConfig()
	cfg.Cache.Dir = t.TempDir()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid cache dir rejected: %v", err)
	}
	cfg.Cache.Dir = "   "
	if err := cfg.Validate(); err == nil {
		t.Fatalf("whitespace cache dir accepted")
	}
	cfg.Cache.Dir = "bad\x00dir"
	if err := cfg.Validate(); err == nil {
		t.Fatalf("NUL cache dir accepted")
	}
	// Ensure config category check helper import remains useful.
	if !config.IsValidSearchCategory(CategoryGeneral) {
		t.Fatal("general category invalid")
	}
}
