package extract

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type countingFetcher struct {
	calls int
}

func (f *countingFetcher) Fetch(ctx context.Context, rawURL string) (*Fetched, error) {
	f.calls++
	return &Fetched{URL: rawURL, FinalURL: rawURL, ContentType: "text/plain", Body: []byte("hello")}, nil
}

func TestRawModeReturnsOriginalBytes(t *testing.T) {
	body := loadFixture(t, "article.html")
	url := "https://example.com/fixtures/article.html"
	pipeline := fixturePipeline("article.html", body, 12000)

	response, err := pipeline.Extract(context.Background(), Request{URL: url, Mode: ModeRaw, Format: FormatHTML, Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if response.Mode != ModeRaw || response.Format != FormatHTML {
		t.Errorf("mode/format = %q/%q", response.Mode, response.Format)
	}
	if response.Content != string(body) {
		t.Errorf("raw content differs from original body")
	}
	if !strings.HasPrefix(response.DocumentID, "doc_") || !strings.HasPrefix(response.Revision, "rev_") {
		t.Errorf("raw provenance IDs missing: %q %q", response.DocumentID, response.Revision)
	}
	if response.Diagnostics == nil || response.Diagnostics.RawEncoding != "utf-8" || response.Diagnostics.Method != "raw" {
		t.Errorf("raw diagnostics = %+v", response.Diagnostics)
	}
	if response.Diagnostics.OriginalBytes != len(body) || response.Diagnostics.OutputChars != len([]rune(string(body))) {
		t.Errorf("raw diagnostics sizes = %+v", response.Diagnostics)
	}

	binary := []byte{0x00, 0x01, 0x02, 0xff, 0xfe}
	binaryPipeline := NewPipeline(staticFetcher{fetched: &Fetched{
		URL: "https://example.com/blob.bin", FinalURL: "https://example.com/blob.bin",
		ContentType: "application/octet-stream", Body: binary,
	}}, FormatMarkdown, 12000)
	binaryResponse, err := binaryPipeline.Extract(context.Background(), Request{URL: "https://example.com/blob.bin", Mode: ModeRaw, Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if binaryResponse.Content != base64.StdEncoding.EncodeToString(binary) {
		t.Errorf("binary raw content = %q, want base64", binaryResponse.Content)
	}
	if binaryResponse.Diagnostics == nil || binaryResponse.Diagnostics.RawEncoding != "base64" {
		t.Errorf("binary raw encoding = %+v", binaryResponse.Diagnostics)
	}
}

func TestRawModeBudgetNeverExceeded(t *testing.T) {
	body := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	pipeline := NewPipeline(staticFetcher{fetched: &Fetched{
		URL: "https://example.com/raw", FinalURL: "https://example.com/raw",
		ContentType: "text/plain", Body: body,
	}}, FormatMarkdown, 12000)
	response, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/raw", Mode: ModeRaw, MaxChars: 20, Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if runeLen(response.Content) > 20 {
		t.Errorf("raw budget exceeded: %d > 20 (%q)", runeLen(response.Content), response.Content)
	}
	if !response.Omitted || len(response.Omissions) != 1 || response.Omissions[0].Reason != OmitBudget {
		t.Errorf("raw omission metadata = %+v", response)
	}
	if response.Diagnostics == nil || !response.Diagnostics.TruncatedByBudget {
		t.Errorf("raw diagnostics = %+v", response.Diagnostics)
	}

	tiny, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/raw", Mode: ModeRaw, MaxChars: 3})
	if err != nil {
		t.Fatal(err)
	}
	if runeLen(tiny.Content) > 3 {
		t.Errorf("tiny raw budget exceeded: %d (%q)", runeLen(tiny.Content), tiny.Content)
	}
}

func TestModesSelectDifferentContent(t *testing.T) {
	html := `<!doctype html><html><head><title>Modes</title></head><body>
	<article><h1>Primary Article</h1><p>Primary article body text remains intact.</p>
	<h2>Details</h2><p>Details are part of the article container.</p></article>
	<section class="extra"><h2>Appendix</h2><p>Extra material outside the article container.</p></section>
	</body></html>`
	pipeline := testPipeline(html, "text/html")

	main, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/page", Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if main.Mode != ModeMain || !strings.Contains(main.Content, "Primary article body text remains intact.") {
		t.Errorf("main mode = %+v", main)
	}
	if strings.Contains(main.Content, "Extra material outside") {
		t.Errorf("main mode should exclude appendix:\n%s", main.Content)
	}
	if main.Diagnostics == nil || main.Diagnostics.Method != "article" {
		t.Errorf("main strategy = %+v", main.Diagnostics)
	}

	full, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/page", Mode: ModeFull, Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if full.Mode != ModeFull {
		t.Errorf("full mode = %q", full.Mode)
	}
	if !strings.Contains(full.Content, "Extra material outside the article container.") {
		t.Errorf("full mode should include appendix:\n%s", full.Content)
	}
	if full.Diagnostics == nil || full.Diagnostics.Method != "full" {
		t.Errorf("full strategy = %+v", full.Diagnostics)
	}

	// A non-empty query selects focused mode only when mode is unspecified.
	implicit, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/page", Query: "Primary Article", Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if implicit.Mode != ModeFocused || implicit.Diagnostics == nil || implicit.Diagnostics.QueryMatched == nil || !*implicit.Diagnostics.QueryMatched {
		t.Errorf("implicit focused mode = %+v", implicit)
	}

	explicitMain, err := pipeline.Extract(context.Background(), Request{URL: "https://example.com/page", Mode: ModeMain, Query: "Primary Article"})
	if err != nil {
		t.Fatal(err)
	}
	if explicitMain.Mode != ModeMain || strings.Contains(explicitMain.Content, "section omitted") {
		t.Errorf("explicit main with query should ignore query: %+v", explicitMain)
	}
}

func TestFocusedModeDeterministicWithContextAndOmissions(t *testing.T) {
	url := "https://example.com/fixtures/docs.html"
	pipeline := fixturePipeline("docs.html", loadFixture(t, "docs.html"), 12000)
	request := Request{URL: url, Query: "environment variables", Diagnostics: true}

	first, err := pipeline.Extract(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pipeline.Extract(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Content != second.Content {
		t.Fatalf("focused extraction not deterministic")
	}
	if first.Mode != ModeFocused || !first.Omitted {
		t.Fatalf("focused response mode/omitted = %q/%v", first.Mode, first.Omitted)
	}
	if first.Diagnostics == nil || first.Diagnostics.QueryMatched == nil || !*first.Diagnostics.QueryMatched {
		t.Fatalf("focused diagnostics = %+v", first.Diagnostics)
	}
	requireContains(t, "focused docs", first.Content,
		"## Configuration",
		"### Environment variables",
		"Use FEATHERBROWSER_EXTRACT_FORMAT and FEATHERBROWSER_EXTRACT_MAX_CHARS to override configuration.")
	requireAbsent(t, "focused docs", first.Content,
		"# Extraction Guide", "## Installation", "## API Reference", "### Modes",
		"go install github.com/ZianConradie", "The Go client exposes an Extract method")
	requireContains(t, "focused omissions", first.Content, `[... section omitted: "Extraction Guide" (not-relevant`)
	var omittedSections, keptSections int
	for _, section := range first.Sections {
		if section.Omitted {
			omittedSections++
		} else {
			keptSections++
		}
	}
	if omittedSections != 4 || keptSections != 2 {
		t.Errorf("focused section flags = %+v", first.Sections)
	}
	for _, omission := range first.Omissions {
		if omission.Reason != OmitFocused || !omission.Marker || omission.Partial {
			t.Errorf("focused omission = %+v", omission)
		}
	}

	// Case differences are handled deterministically without rewriting text.
	upper, err := pipeline.Extract(context.Background(), Request{URL: url, Mode: ModeFocused, Query: "ENVIRONMENT VARIABLES"})
	if err != nil {
		t.Fatal(err)
	}
	if upper.Content != first.Content {
		t.Errorf("case-insensitive focus should select the same sections")
	}
	// The source paragraph is preserved verbatim, not paraphrased.
	if !strings.Contains(first.Content, "Use FEATHERBROWSER_EXTRACT_FORMAT and FEATHERBROWSER_EXTRACT_MAX_CHARS to override configuration.") {
		t.Errorf("focused output rewrote source wording")
	}

	noMatch, err := pipeline.Extract(context.Background(), Request{URL: url, Query: "zzzz-unmatched-token", Diagnostics: true})
	if err != nil {
		t.Fatal(err)
	}
	if !noMatch.Omitted || noMatch.Diagnostics == nil || noMatch.Diagnostics.QueryMatched == nil || *noMatch.Diagnostics.QueryMatched {
		t.Errorf("no-match focused diagnostics = %+v", noMatch.Diagnostics)
	}
	requireAbsent(t, "no match", noMatch.Content, "# Extraction Guide", "## Installation")
	if strings.Count(noMatch.Content, "section omitted") != len(noMatch.Sections) {
		t.Errorf("no-match output should mark every omitted section:\n%s", noMatch.Content)
	}
}

func TestSectionRetrievalAndStableIdentity(t *testing.T) {
	url := "https://example.com/fixtures/article.html"
	body := loadFixture(t, "article.html")
	pipeline := fixturePipeline("article.html", body, 12000)
	base, err := pipeline.Extract(context.Background(), Request{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Sections) < 3 {
		t.Fatalf("sections = %+v", base.Sections)
	}
	section := base.Sections[1]
	selected, err := pipeline.Extract(context.Background(), Request{URL: url, Sections: []string{section.ID}})
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, "section retrieval", selected.Content, "## Why local first", "Bounded character budgets")
	requireAbsent(t, "section retrieval", selected.Content,
		"# Local First Extraction", "Performance table", "Performance table", "extraction guide")
	if !selected.Omitted || len(selected.Omissions) != 2 {
		t.Errorf("section retrieval omissions = %+v", selected.Omissions)
	}
	for _, omission := range selected.Omissions {
		if omission.Reason != OmitSectionFilter || omission.Marker {
			t.Errorf("section-filter omission = %+v", omission)
		}
	}
	if !selected.Sections[0].Omitted || selected.Sections[1].Omitted || !selected.Sections[2].Omitted {
		t.Errorf("selected section flags = %+v", selected.Sections)
	}

	// Multiple requested sections are emitted in document order regardless of
	// request order.
	multiple, err := pipeline.Extract(context.Background(), Request{URL: url, Sections: []string{base.Sections[2].ID, base.Sections[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	firstIndex := strings.Index(multiple.Content, "# Local First Extraction")
	lastIndex := strings.Index(multiple.Content, "## Performance table")
	if firstIndex < 0 || lastIndex < 0 || firstIndex > lastIndex {
		t.Errorf("multi-section order mismatch:\n%s", multiple.Content)
	}

	if _, err := pipeline.Extract(context.Background(), Request{URL: url, Sections: []string{"sec_doesnotexist"}}); !errors.Is(err, ErrUnknownSection) {
		t.Errorf("unknown section error = %v, want ErrUnknownSection", err)
	}

	again, err := pipeline.Extract(context.Background(), Request{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	if again.DocumentID != base.DocumentID || again.Revision != base.Revision {
		t.Errorf("IDs not stable: %q/%q vs %q/%q", again.DocumentID, again.Revision, base.DocumentID, base.Revision)
	}
	for index := range base.Sections {
		if again.Sections[index].ID != base.Sections[index].ID {
			t.Errorf("section ID changed: %q vs %q", again.Sections[index].ID, base.Sections[index].ID)
		}
	}

	// Same URL with different content keeps the document ID and changes the
	// revision (future differential extraction prerequisite).
	changedBody := append([]byte(nil), body...)
	changedBody = append(changedBody, []byte("\n<!-- revision change -->")...)
	changed, err := fixturePipeline("article.html", changedBody, 12000).Extract(context.Background(), Request{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	if changed.DocumentID != base.DocumentID {
		t.Errorf("document ID changed across revisions: %q vs %q", changed.DocumentID, base.DocumentID)
	}
	if changed.Revision == base.Revision {
		t.Errorf("revision unchanged after body change")
	}
	// URL fragments do not affect the stable document identity.
	if documentID("https://EXAMPLE.com/fixtures/article.html#comments") != base.DocumentID {
		t.Errorf("normalized document ID mismatch for case/fragment variant")
	}
}

func TestValidationCancellationAndFetcherErrors(t *testing.T) {
	pipeline := testPipeline("hello", "text/plain")
	url := "https://example.com/page"

	invalid := []struct {
		name    string
		request Request
		want    error
	}{
		{"missing url", Request{}, ErrInvalidRequest},
		{"invalid url", Request{URL: "not-a-url"}, ErrInvalidRequest},
		{"invalid format", Request{URL: url, Format: "pdf"}, ErrInvalidFormat},
		{"invalid mode", Request{URL: url, Mode: "turbo"}, ErrInvalidMode},
		{"focused without query", Request{URL: url, Mode: ModeFocused}, ErrInvalidRequest},
		{"focused blank query", Request{URL: url, Mode: ModeFocused, Query: "   "}, ErrInvalidRequest},
		{"negative budget", Request{URL: url, MaxChars: -1}, ErrInvalidBudget},
		{"negative page", Request{URL: url, Page: -1}, ErrInvalidPage},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := pipeline.Extract(context.Background(), tc.request); !errors.Is(err, tc.want) {
				t.Errorf("Extract error = %v, want %v", err, tc.want)
			}
		})
	}

	fetcher := &countingFetcher{}
	countingPipeline := NewPipeline(fetcher, FormatMarkdown, 12000)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := countingPipeline.Extract(canceled, Request{URL: url}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled error = %v, want context.Canceled", err)
	}
	if fetcher.calls != 0 {
		t.Errorf("fetcher called %d times for canceled context", fetcher.calls)
	}

	if _, err := countingPipeline.Extract(nil, Request{URL: url}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("nil context error = %v", err)
	}

	// Fetch errors propagate without losing sentinel causes.
	boom := errors.New("network down")
	failing := NewPipeline(staticFetcher{err: boom}, FormatMarkdown, 12000)
	if _, err := failing.Extract(context.Background(), Request{URL: url}); !errors.Is(err, boom) {
		t.Errorf("fetch error = %v, want wrapped network down", err)
	}
	nilFetched := NewPipeline(staticFetcher{fetched: &Fetched{}}, FormatMarkdown, 12000)
	// staticFetcher dereferences fetched; use a dedicated nil fetcher instead.
	nilFetcherPipeline := NewPipeline(nilFetcher{}, FormatMarkdown, 12000)
	if _, err := nilFetcherPipeline.Extract(context.Background(), Request{URL: url}); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("nil fetched error = %v, want ErrInvalidRequest", err)
	}
	_ = nilFetched

	parserFailure := NewPipeline(staticFetcher{fetched: &Fetched{
		URL: "https://example.com/bad.json", FinalURL: "https://example.com/bad.json",
		ContentType: "application/json", Body: []byte("{not json"),
	}}, FormatMarkdown, 12000)
	if _, err := parserFailure.Extract(context.Background(), Request{URL: "https://example.com/bad.json"}); !errors.Is(err, ErrParse) {
		t.Errorf("parse error = %v, want ErrParse", err)
	}

	unsupported := NewPipeline(staticFetcher{fetched: &Fetched{
		URL: "https://example.com/blob.bin", FinalURL: "https://example.com/blob.bin",
		ContentType: "application/octet-stream", Body: []byte{0x00, 0x01, 0x02},
	}}, FormatMarkdown, 12000)
	if _, err := unsupported.Extract(context.Background(), Request{URL: "https://example.com/blob.bin"}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("unsupported format error = %v, want ErrUnsupportedFormat", err)
	}
}

type nilFetcher struct{}

func (nilFetcher) Fetch(ctx context.Context, rawURL string) (*Fetched, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, nil
}

func TestHTTPStatusErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		status    int
		retryable bool
	}{
		{429, true},
		{503, true},
		{404, false},
		{403, false},
	} {
		err := &HTTPStatusError{StatusCode: tc.status, Retryable: tc.retryable}
		if !errors.Is(err, ErrHTTPStatus) {
			t.Errorf("status %d not wrapping ErrHTTPStatus", tc.status)
		}
		if err.Retryable != tc.retryable {
			t.Errorf("status %d retryable = %v", tc.status, err.Retryable)
		}
	}
}

func TestNilParsedAndWrongParserErrors(t *testing.T) {
	// Ensure custom stage replacement remains independently testable.
	parsed, err := parseWith([]FormatParser{stubParser{}}, InputText, context.Background(), ParseInput{Body: []byte("x")})
	if !errors.Is(err, ErrParse) || parsed != nil {
		t.Errorf("nil parser result = %+v, %v; want ErrParse", parsed, err)
	}
	if _, err := parseWith(DefaultParsers(), "unknown", context.Background(), ParseInput{}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("unknown parser error = %v", err)
	}
}

type stubParser struct{}

func (stubParser) Formats() []string { return []string{InputText} }
func (stubParser) Parse(ctx context.Context, input ParseInput) (*Parsed, error) {
	return nil, nil
}

func TestFixtureContentTypeHelpers(t *testing.T) {
	// Keep fixture helper expectations anchored to actual testdata files.
	for _, name := range []string{"article.html", "docs.html", "forum.html", "complex.html", "repository.html", "notes.md", "sample.txt", "data.json", "feed.xml", "atom.xml", "table.csv", "sample.docx", "slides.pptx", "sample.pdf", "latin1.html"} {
		if _, err := os.Stat("testdata/" + name); err != nil {
			t.Errorf("missing fixture %s: %v", name, err)
		}
	}
	_ = time.Second
}
