package extract

import (
	"context"
	"strings"
	"testing"
	"time"
)

type staticFetcher struct {
	fetched *Fetched
	err     error
}

func (f staticFetcher) Fetch(ctx context.Context, rawURL string) (*Fetched, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	copied := *f.fetched
	if copied.URL == "" {
		copied.URL = rawURL
	}
	if copied.FinalURL == "" {
		copied.FinalURL = copied.URL
	}
	return &copied, nil
}

func testPipeline(body, contentType string) *Pipeline {
	p := NewPipeline(staticFetcher{fetched: &Fetched{
		URL:         "https://example.com/page",
		FinalURL:    "https://example.com/page",
		ContentType: contentType,
		Body:        []byte(body),
		Duration:    5 * time.Millisecond,
	}}, FormatMarkdown, 12000)
	p.Now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	return p
}

func TestPipelineSmokeArticle(t *testing.T) {
	body := `<!doctype html><html><head><title>Sample Article</title>
<meta name="author" content="Ada Example"><meta property="article:published_time" content="2025-04-03"></head>
<body>
<nav><a href="/home">Home</a><a href="/about">About</a></nav>
<div class="cookie-banner">We use cookies</div>
<article>
<h1>Sample Article</h1>
<p>This is the opening paragraph with a <a href="/docs">link to docs</a>.</p>
<h2>Details</h2>
<p>Second paragraph with <strong>bold</strong> text and an image <img src="/pic.png" alt="A diagram">.</p>
<pre><code class="language-go">fmt.Println("hi")</code></pre>
</article>
<footer>Copyright footer</footer>
<script>alert('x')</script>
</body></html>`
	response, err := testPipeline(body, "text/html; charset=utf-8").Extract(context.Background(), Request{URL: "https://example.com/page"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Title != "Sample Article" || response.Author != "Ada Example" || response.PublishedAt != "2025-04-03" {
		t.Fatalf("metadata = %+v", response)
	}
	for _, want := range []string{"# Sample Article", "opening paragraph", "[link to docs](https://example.com/docs)", "## Details", "**bold**", "![A diagram](https://example.com/pic.png)", "```go"} {
		if !strings.Contains(response.Content, want) {
			t.Errorf("content missing %q:\n%s", want, response.Content)
		}
	}
	for _, bad := range []string{"We use cookies", "Copyright footer", "Home", "alert"} {
		if strings.Contains(response.Content, bad) {
			t.Errorf("content should not contain %q:\n%s", bad, response.Content)
		}
	}
	if response.CharacterSize != len([]rune(response.Content)) || response.Content == "" {
		t.Errorf("character size = %d, runes = %d", response.CharacterSize, len([]rune(response.Content)))
	}
	if len(response.Sections) != 2 {
		t.Fatalf("sections = %+v", response.Sections)
	}
	if !strings.HasPrefix(response.DocumentID, "doc_") || !strings.HasPrefix(response.Revision, "rev_") {
		t.Errorf("ids = %q %q", response.DocumentID, response.Revision)
	}
}
