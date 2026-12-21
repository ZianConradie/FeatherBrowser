package benchmarks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/extract"
)

func articleBody() []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Local First Extraction</title>
<meta name="author" content="Jordan Writer">
<meta property="article:published_time" content="2025-05-06T12:00:00Z">
<script>analytics();</script>
<style>.banner{color:red}</style>
</head>
<body>
<nav>
<a href="/home">Home</a>
<a href="/about">About</a>
<a href="/pricing">Pricing</a>
</nav>
<div class="cookie-banner">Accept all cookies</div>
<div class="sponsor">Buy this sponsored product</div>
<header>
<h1>Local First Extraction</h1>
</header>
<main class="article">
<section id="intro">
<h2>Why local first</h2>
<p>Local first extraction keeps documents private and deterministic. Output
depends only on the document and the request parameters; no remote parsing
service is used.</p>
</section>
<section id="features">
<h3>Reliable behavior</h3>
<p>The pipeline honors cancellation, bounded time and byte limits, and
context cancellation. Omissions are explicit rather than silent.</p>
<ul>
<li>Bounded output</li>
<li>Explicit omissions</li>
<li>Section retrieval</li>
</ul>
</section>
<section id="table">
<h3>Performance table</h3>
<table>
<thead>
<tr>
<th>Mode</th>
<th>Characters</th>
<th>Notes</th>
</tr>
</thead>
<tbody>
<tr>
<td>main</td>
<td>12000</td>
<td>Full article budget.</td>
</tr>
<tr>
<td>focused</td>
<td>4000</td>
<td>Bounded to the focused query.</td>
</tr>
</tbody>
</table>
</section>
<section id="code">
<h3>Code</h3>
<pre><code class="language-go">extractRequest := extract.Request{Mode: extract.ModeMain}</code></pre>
</section>
<section id="images">
<h3>Images</h3>
<p>The pipeline keeps image references as assured markdown or HTML image nodes,
with URL and alt attributes. E.g. <img src="https://example.com/images/diagram.png"
alt="Pipeline diagram">.</p>
</section>
<section id="links">
<h3>Links</h3>
<p>Read the <a href="https://example.com/docs/extract">extraction guide</a> for
details.</p>
</section>
</main>
<footer>
<p>Copyright footer.</p>
</footer>
<div class="related">
<h3>Related posts</h3>
<p>Other post.</p>
</div>
<section>
<h2>Comments</h2>
<p>Great post, thanks!</p>
</section>
</body>
</html>`)
}

func docsBody() []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Extraction API Reference</title>
<link rel="stylesheet" href="/assets/docs.css">
<script>initSidebar();</script>
</head>
<body>
<header>
<h1>Extraction Guide</h1>
<nav aria-label="Documentation">
<a href="/docs">Documentation Home</a>
<a href="/docs/install">Installation</a>
<a href="/docs/config">Configuration</a>
<a href="/docs/api">API Reference</a>
<a href="/search">Search docs</a>
</nav>
</header>
<main>
<section id="install">
<h2>Installation</h2>
<p>Install the binary with the module path:</p>
<pre><code class="language-bash">go install github.com/ZianConradie/FeatherBrowser/cmd/featherbrowser@latest</code></pre>
</section>
<section id="config">
<h2>Configuration</h2>
<p>Config is read from TOML, environment and command-line overrides. Format
selection controls output shape for extraction requests.</p>
<table>
<thead>
<tr><th>extract.format</th><th>markdown</th></tr>
</thead>
<tbody>
<tr><td>Output format</td><td>Markdown by default.</td></tr>
</tbody>
</table>
</section>
<section id="env">
<h3>Environment variables</h3>
<p>Environment variables follow the config key conventions.</p>
</section>
<section id="api">
<h2>API Reference</h2>
<h3>Modes</h3>
<p>The extraction API exposes several modes:</p>
<ul>
<li><code>raw</code>: original response.</li>
<li><code>full</code>: the entire cleaned document.</li>
<li><code>main</code>: the main content region.</li>
<li><code>focused</code>: content related to a query.</li>
</ul>
</main>
<footer>
<p>Documentation footer links</p>
</footer>
</body>
</html>`)
}

func forumBody() []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>How do I bound extraction? - Example Forum</title>
<meta name="author" content="Forum User">
</head>
<body>
<nav>
<a href="/home">Forum Home</a>
<a href="/categories">Categories</a>
<a href="/settings">Settings</a>
</nav>
<main>
<article>
<h1>How do I bound extraction?</h1>
<p>Posted by Forum User.</p>
<h2>Original question</h2>
<p>How does FeatherBrowser keep extracted output within a character budget?</p>
<h2>Accepted answer</h2>
<p>FeatherBrowser marks omitted sections explicitly instead of blind truncation.
Use <code>MaxChars</code> to set the budget.</p>
<pre><code class="language-go">req.MaxChars = 4000</code></pre>
<h2>Follow-up reply</h2>
<p>Pagination is also available with the <code>Page</code> field.</p>
</article>
</main>
<footer>
<p>Forum footer copyright</p>
</footer>
<div class="sidebar">
<h3>Other thread</h3>
<p>Another discussion.</p>
</div>
</main>
</body>
</html>`)
}

func complexBody() []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>复杂布局与多语言测试</title>
<meta name="author" content="测试作者">
<meta property="article:published_time" content="2025-01-15">
</head>
<body>
<div class="nav">
<a href="/home">首页</a>
<a href="/about">关于</a>
</div>
<div class="ads">购买广告产品</div>
<div class="cookie">Cookie consent text</div>
<main>
<article>
<h1>复杂布局与多语言测试</h1>
<p>本地优先提取可以保留中文、العربية、日本語 and emoji 🚀 content without rewriting.</p>
<p>Nested paragraphs survive structural cleanup with <a href="https://example.org/ref">reference link</a>.</p>
<blockquote>
<p>Quoted guidance: retain source wording.</p>
</blockquote>
<ul>
<li>外层项目
<ul>
<li>嵌套项目</li>
</ul>
</li>
<li>第二个项目</li>
</ul>
<table>
<thead>
<tr><th>العربية</th><th>استخراج محلي</th></tr>
</thead>
<tbody>
<tr><td>عربي</td><td>نعم</td></tr>
</tbody>
</table>
<pre><code class="language-python">def extract(text):
    return text</code></pre>
<p>图片：<img src="https://cdn.example.org/photo.jpg" alt="示例图片"></p>
</article>
</main>
<footer>
<p>页脚版权</p>
</footer>
</body>
</html>`)
}

func notesBody() []byte {
	// Raw string literals cannot contain backticks, so the markdown code fence
	// is built from pieces using a regular string with escaped backticks.
	return []byte("# Feather Field Notes\n\nIntro paragraph with **emphasis** and a [guide link](/guide).\n\n## Lists\n\n- First item\n  - Nested item\n- Second item\n\n## Table\n\n| Budget | 4000 |\n| Format | markdown |\n\n## Code\n\n" + "`" + "`" + "`go\nfmt.Println(\"notes\")\n" + "`" + "`" + "`\n\n## Quote\n\n> Preserve quoted wording.\n\n![Cover image](/cover.png \"Cover title\")\n")
}

func sampleText() []byte {
	return []byte("Feather Plain Sample\n\nThis is the first paragraph of a plain text document.\nIt spans two lines.\n\nThis is the second paragraph with Unicode: café 中文 🚀.\n\nFinal paragraph.\n")
}

func dataJSON() []byte {
	return []byte(`{
  "title": "Structured Data Report",
  "author": "Data Team",
  "datePublished": "2025-02-01",
  "items": [
    {"name": "Alpha", "value": 2},
    {"name": "Beta", "value": 3}
  ],
  "metrics": {"documents": 42},
  "tags": ["extraction", "local"]
}`)
}

func feedXML() []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
<channel>
<title>Feather Updates</title>
<item>
<title>Milestone Three</title>
<link>https://example.com/m3</link>
<description>Extraction pipeline **delivered**.</description>
<pubDate>Mon, 06 May 2025 12:00:00 GMT</pubDate>
<category>release</category>
</item>
<item>
<title>Milestone Two</title>
<link>https://example.com/m2</link>
<description>Search foundation completed.</description>
</item>
</channel>
</rss>`)
}

func atomXML() []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<title>Feather Atom Feed</title>
<entry>
<title>Atom Entry</title>
<link href="https://example.com/atom-entry"/>
<author><name>Atom Author</name></author>
<published>2025-05-07T10:00:00Z</published>
<content>Atom content paragraph.</content>
</entry>
</feed>`)
}

func sampleCSV() []byte {
	return []byte("name,category,notes\nAlpha, One,articles,Quoted, comma\nBeta,articles,\nGamma,forums,Multi word note\n")
}

// docxFixture produces a minimal deterministic DOCX archive for benchmarking.
func docxData() []byte {
	if data, err := os.ReadFile(filepath.Join("..", "internal", "extract", "testdata", "sample.docx")); err == nil {
		return data
	}
	return []byte("PK\x03\x04" + strings.Repeat("x", 100))
}

func pptxData() []byte {
	if data, err := os.ReadFile(filepath.Join("..", "internal", "extract", "testdata", "slides.pptx")); err == nil {
		return data
	}
	return []byte("PK\x03\x04" + strings.Repeat("x", 100))
}

func reportDocxBody() []byte {
	// Inline deterministic DOCX body matching the corpus expectation.
	return []byte("# Quarterly Extraction Report\n\n## Summary\n\nFeatherBrowser processed all documents locally.\n\nSee [the documentation](https://example.com/docs) for details.\n\n- First bullet\n- Second bullet\n\n| Metric | Value |\n| Documents | 42 |\n\n[Image: Extraction chart]\n")
}

func slidesPPTXBody() []byte {
	return []byte("## Local First Slides\n\nClosing paragraph\n\n- Fast extraction\n- Deterministic budgets\n\n[Image: Slide diagram alt]\n\n## Results\n\n| Metric | Value |\n| Slides | 2 |\n")
}

func samplePDFBody() []byte {
	if data, err := os.ReadFile(filepath.Join("..", "internal", "extract", "testdata", "sample.pdf")); err == nil {
		return data
	}
	return []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n4 0 obj\n<< /Length 58 >>\nstream\nBT\n/F1 12 Tf\n72 720 Td\n(Feather PDF Sample) Tj\n0 -24 Td\n(This PDF document tests local text extraction.) Tj\n0 -24 Td\n(It preserves paragraphs from page one.) Tj\nET\nendstream\nendobj\n5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\nxref\n0 6\n0000000000 65535 f\n0000000010 00000 n\n0000000053 00000 n\n0000000096 00000 n\n0000000175 00000 n\n0000000305 00000 n\ntrailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n394\n%%EOF")
}

func latin1Body() []byte {
	return []byte("<!doctype html>\n<html><head><meta charset=\"iso-8859-1\"><title>Café Page</title></head>\n<body>\n<h1>Café Page</h1>\n<p>Résumé of naïve extraction.</p>\n</body>\n</html>")
}

// Benchmarks run the full extraction pipeline on deterministic fixtures and
// record in-process behavior. They are local, not Internet measurements.

type staticFetcher struct {
	fetched *extract.Fetched
	err     error
}

func (f staticFetcher) Fetch(ctx context.Context, rawURL string) (*extract.Fetched, error) {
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

func makePipeline(body []byte, contentType string, maxChars int) *extract.Pipeline {
	return extract.NewPipeline(staticFixtureFetcher(body, contentType), extract.FormatMarkdown, maxChars)
}

func staticFixtureFetcher(body []byte, contentType string) extract.Fetcher {
	return staticFetcher{fetched: &extract.Fetched{
		URL:         "https://example.com/fixture",
		FinalURL:    "https://example.com/fixture",
		ContentType: contentType,
		Body:        body,
		Duration:    1 * time.Millisecond,
	}}
}

func BenchmarkExtractArticleMarkdown(b *testing.B) {
	p := makePipeline(articleBody(), "text/html", 12000)
	for i := 0; i < b.N; i++ {
		_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/article.html"})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExtractDocsFocused(b *testing.B) {
	p := makePipeline(docsBody(), "text/html", 12000)
	qr := extract.Request{URL: "https://example.com/docs.html", Format: extract.FormatMarkdown, Query: "installation"}
	for i := 0; i < b.N; i++ {
		resp, err := p.Extract(context.Background(), qr)
		if err != nil {
			b.Fatal(err)
		}
		if !resp.Omitted {
			b.Fatalf("expected omitted for focused extraction, got %+v", resp)
		}
	}
}

func BenchmarkExtractHTMLBudget(b *testing.B) {
	p := makePipeline(complexBody(), "text/html", 400)
	for i := 0; i < b.N; i++ {
		resp, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/complex.html"})
		if err != nil {
			b.Fatal(err)
		}
		if resp.CharacterSize > 400 {
			b.Fatalf("budget exceeded: %d > 400, content: %q", resp.CharacterSize, resp.Content)
		}
	}
}

func BenchmarkExtractPaginationPage(b *testing.B) {
	p := makePipeline(docsBody(), "text/html", 300)
	for i := 0; i < b.N; i++ {
		resp, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/docs.html", Page: 2, MaxChars: 300})
		if err != nil {
			b.Fatalf("extract: %v", err)
		}
		if resp.CharacterSize > 300 {
			b.Fatalf("page budget exceeded: %d > 300", resp.CharacterSize)
		}
	}
}

func BenchmarkExtractJSONBudget(b *testing.B) {
	p := extract.NewPipeline(staticFixtureFetcher(dataJSON(), "application/json"), extract.FormatJSON, 600)
	for i := 0; i < b.N; i++ {
		resp, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/data.json", Format: extract.FormatJSON, MaxChars: 600})
		if err != nil {
			b.Fatal(err)
		}
		if resp.CharacterSize > 600 {
			b.Fatalf("json budget exceeded: %d > 600", resp.CharacterSize)
		}
		if !isJSON(resp.Content) {
			b.Fatalf("response not valid JSON: %q", resp.Content)
		}
	}
}

func isJSON(s string) bool {
	return json.Valid([]byte(s))
}

func BenchmarkExtractCorpusFormats(b *testing.B) {
	b.Run("html", func(b *testing.B) {
		p := makePipeline(articleBody(), "text/html", 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/article.html"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("markdown", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(notesBody(), "text/markdown; charset=utf-8"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/notes.md"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("text", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(sampleText(), "text/plain; charset=utf-8"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/sample.txt"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("json", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(dataJSON(), "application/json"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/data.json"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("xml", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(feedXML(), "application/xml"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/feed.xml"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("csv", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(sampleCSV(), "text/csv; charset=utf-8"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/table.csv"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("docx", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(docxData(), "application/vnd.openxmlformats-officedocument.wordprocessingml.document"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/sample.docx"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("pptx", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(pptxData(), "application/vnd.openxmlformats-officedocument.presentationml.presentation"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/slides.pptx"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("pdf", func(b *testing.B) {
		p := extract.NewPipeline(staticFixtureFetcher(samplePDFBody(), "application/pdf"), extract.FormatMarkdown, 12000)
		for i := 0; i < b.N; i++ {
			_, err := p.Extract(context.Background(), extract.Request{URL: "https://example.com/sample.pdf"})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}
