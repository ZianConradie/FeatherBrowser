package extract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// Manually selected source statements and page furniture from the corpus.
// These gates protect useful content and exclusions independently of timing.
func TestQualificationExtractionQuality(t *testing.T) {
	cases := []struct {
		name       string
		keep, drop []string
	}{
		{"article.html", []string{"Processing locally keeps documents private and deterministic.", "Deterministic output", "Pipeline diagram"}, []string{"Accept all cookies", "Buy this sponsored product", "Great post, thanks!"}},
		{"docs.html", []string{"Installation", "API Reference", "extract.format"}, []string{"Documentation Home", "Search docs", "Documentation footer links"}},
		{"forum.html", []string{"Accepted answer", "MaxChars"}, []string{"Forum Home", "Forum footer copyright"}},
		{"complex.html", []string{"中文", "العربية", "def extract(text):"}, []string{"购买广告产品", "Cookie consent text", "页脚版权"}},
	}
	expected := map[string]string{"article.html": "46a5e7b29aded6edb5b06b444dab06177081f14814cbf0b89bf0f17546a0a27d", "docs.html": "c6469cc65a14ee929134fd590342f2021233c9a19cf10ee1609523d3a46757e0", "forum.html": "c9d905c308f7e7d3acdf13b25a96f1c0ce7c1b44b27b7ed08e40be1354e24702", "complex.html": "9dbdddb73a5f6acd20186bfa706d934ce87f1f55db9880c66fc87674c7f04ba7"}
	var records []map[string]any
	for _, tc := range cases {
		body := loadFixture(t, tc.name)
		response, err := fixturePipeline(tc.name, body, 12000).Extract(context.Background(), Request{URL: "https://example.com/fixtures/" + tc.name})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range tc.keep {
			if !strings.Contains(response.Content, s) {
				t.Errorf("%s missing %q", tc.name, s)
			}
		}
		for _, s := range tc.drop {
			if strings.Contains(response.Content, s) {
				t.Errorf("%s retained %q", tc.name, s)
			}
		}
		if utf8.RuneCountInString(response.Content) > 12000 {
			t.Errorf("%s exceeded budget", tc.name)
		}
		digest := sha256.Sum256([]byte(response.Content))
		if hex.EncodeToString(digest[:]) != expected[tc.name] {
			t.Errorf("%s output changed from reviewed baseline", tc.name)
		}
		t.Logf("%s source_chars=%d output_chars=%d retained=%d/%d removed=%d/%d sha256=%s", tc.name, utf8.RuneCount(body), utf8.RuneCountInString(response.Content), len(tc.keep), len(tc.keep), len(tc.drop), len(tc.drop), hex.EncodeToString(digest[:]))
		records = append(records, map[string]any{"name": tc.name, "source": string(body), "output": response.Content})
	}
	if path := os.Getenv("FEATHERBROWSER_QUALITY_EXPORT"); path != "" {
		data, err := json.Marshal(records)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
