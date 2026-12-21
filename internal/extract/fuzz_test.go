package extract

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

func FuzzHTMLPipeline(f *testing.F) {
	f.Add([]byte(`<html><body><nav>menu</nav><article><h1>Title</h1><p>Body text with <a href="/x">link</a>.</p></article><script>x()</script></body></html>`), uint16(512))
	if data, err := os.ReadFile(filepath.Join("testdata", "article.html")); err == nil {
		f.Add(data, uint16(200))
	}
	f.Add([]byte("<html><body><article><p>unterminated"), uint16(1))
	f.Add([]byte("<article><h1>中文 🚀</h1><table><tr><td>a</td><td>b</td></tr></table></article>"), uint16(64))
	f.Fuzz(func(t *testing.T, body []byte, budgetArg uint16) {
		if len(body) > 1<<20 {
			return
		}
		budget := int(budgetArg%4096) + 1
		format := []string{FormatMarkdown, FormatPlain, FormatJSON, FormatHTML}[int(budgetArg)%4]
		pipeline := NewPipeline(staticFetcher{fetched: &Fetched{
			URL:         "https://example.com/fuzz",
			FinalURL:    "https://example.com/fuzz",
			ContentType: "text/html; charset=utf-8",
			Body:        body,
		}}, FormatMarkdown, 12000)
		pipeline.Now = func() time.Time { return time.Unix(0, 0).UTC() }
		response, err := pipeline.Extract(context.Background(), Request{
			URL: "https://example.com/fuzz", Format: format, MaxChars: budget,
		})
		if err != nil {
			return
		}
		if response.CharacterSize != runeLen(response.Content) {
			t.Fatalf("character size mismatch: %d vs %d", response.CharacterSize, runeLen(response.Content))
		}
		if response.CharacterSize > budget {
			t.Fatalf("budget exceeded: %d > %d", response.CharacterSize, budget)
		}
		if !utf8.ValidString(response.Content) {
			t.Fatalf("invalid UTF-8 output")
		}
		switch format {
		case FormatJSON:
			if !json.Valid([]byte(response.Content)) {
				t.Fatalf("invalid JSON output: %q", response.Content)
			}
		case FormatHTML:
			if _, err := html.Parse(strings.NewReader(response.Content)); err != nil {
				t.Fatalf("invalid HTML output: %v", err)
			}
		}
	})
}

func FuzzJSONParser(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"title":"T","author":"A","items":[1,2,3],"nested":{"x":"y"}}`),
		[]byte(`[1,2,{"a":true}]`),
		[]byte(`{"a":`),
		[]byte(`""`),
		[]byte(`null`),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<20 {
			return
		}
		parsed, err := JSONParser{}.Parse(context.Background(), ParseInput{Body: body, MediaType: "application/json"})
		if err != nil {
			if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected JSON parse error type: %v", err)
			}
			return
		}
		if parsed == nil {
			t.Fatal("nil parsed document without error")
		}
		doc := &Document{URL: "https://example.com/fuzz", Blocks: parsed.Blocks, Omissions: parsed.Omissions}
		Normalize(doc)
		for _, section := range doc.Sections {
			if section.StartBlock < 0 || section.EndBlock < section.StartBlock || section.EndBlock > len(doc.Blocks) {
				t.Fatalf("invalid section range: %+v", section)
			}
		}
	})
}

func FuzzXMLParser(f *testing.F) {
	seeds := [][]byte{
		[]byte(`<?xml version="1.0"?><root><title>T</title><item>value</item></root>`),
		[]byte(`<rss version="2.0"><channel><title>Feed</title><item><title>Post</title><description>Text</description></item></channel></rss>`),
		[]byte(`<root><broken></root>`),
		[]byte(`<a b="1" c="2">text</a>`),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<20 {
			return
		}
		parsed, err := XMLParser{}.Parse(context.Background(), ParseInput{Body: body, MediaType: "application/xml"})
		if err != nil {
			if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected XML parse error type: %v", err)
			}
			return
		}
		if parsed == nil {
			t.Fatal("nil parsed document without error")
		}
	})
}

func FuzzCSVParser(f *testing.F) {
	seeds := [][]byte{
		[]byte("name,value\nalpha,1\nbeta,2\n"),
		[]byte("a,b\n\"quoted, comma\",\"multi\nline\"\n"),
		[]byte("a,b\n\"unterminated\n"),
		[]byte("single\n"),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<20 {
			return
		}
		parsed, err := CSVParser{}.Parse(context.Background(), ParseInput{Body: body, MediaType: "text/csv"})
		if err != nil {
			if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected CSV parse error type: %v", err)
			}
			return
		}
		if parsed != nil {
			for _, block := range parsed.Blocks {
				if len(block.Rows) > 20000 {
					t.Fatalf("CSV row bound exceeded: %d", len(block.Rows))
				}
				for _, row := range block.Rows {
					if len(row) > 512 {
						t.Fatalf("CSV cell bound exceeded: %d", len(row))
					}
				}
			}
		}
	})
}

func FuzzMarkdownAndTextParser(f *testing.F) {
	seeds := [][]byte{
		[]byte("# Heading\n\nParagraph with **bold** and [link](/x).\n\n- a\n  - b\n\n```go\nfmt.Println()\n```\n"),
		[]byte("---\ntitle: T\ndate: 2025-01-01\n---\n# T\n\nText.\n"),
		[]byte(""),
		[]byte("plain text line\nanother line\n\nsecond paragraph"),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<20 {
			return
		}
		for _, parser := range []FormatParser{MarkdownParser{}, TextParser{}} {
			parsed, err := parser.Parse(context.Background(), ParseInput{Body: body, MediaType: "text/plain"})
			if err != nil {
				if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) {
					t.Fatalf("unexpected parser error type: %v", err)
				}
				continue
			}
			if parsed == nil {
				t.Fatal("nil parsed document without error")
			}
		}
	})
}

func FuzzOfficeParsers(f *testing.F) {
	f.Add([]byte("not a zip"))
	f.Add([]byte("PK\x03\x04"))
	if data, err := os.ReadFile(filepath.Join("testdata", "sample.docx")); err == nil {
		f.Add(data)
	}
	if data, err := os.ReadFile(filepath.Join("testdata", "slides.pptx")); err == nil {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 512<<10 {
			return
		}
		for _, parser := range []FormatParser{DOCXParser{}, PPTXParser{}} {
			parsed, err := parser.Parse(context.Background(), ParseInput{Body: body, MediaType: "application/octet-stream"})
			if err != nil {
				if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) {
					t.Fatalf("unexpected office parser error type: %v", err)
				}
				continue
			}
			if parsed != nil && len(parsed.Blocks) > 100000 {
				t.Fatalf("unbounded office blocks: %d", len(parsed.Blocks))
			}
		}
	})
}

func FuzzPDFParser(f *testing.F) {
	f.Add([]byte("not a pdf"))
	f.Add([]byte("%PDF-1.7\n%%EOF"))
	if data, err := os.ReadFile(filepath.Join("testdata", "sample.pdf")); err == nil {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 256<<10 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		parsed, err := PDFParser{}.Parse(ctx, ParseInput{Body: body, MediaType: "application/pdf"})
		if err != nil {
			if !errors.Is(err, ErrParse) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("unexpected PDF parser error type: %v", err)
			}
			return
		}
		if parsed != nil && len(parsed.Blocks) > 100000 {
			t.Fatalf("unbounded PDF blocks: %d", len(parsed.Blocks))
		}
	})
}

func FuzzDocumentIdentity(f *testing.F) {
	f.Add("https://example.com/path?q=1#frag")
	f.Add("HTTPS://EXAMPLE.COM:443/")
	f.Add("not a url")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 4096 {
			return
		}
		first := documentID(raw)
		normalized := normalizeDocumentURL(raw)
		if again := normalizeDocumentURL(normalized); again != normalized {
			t.Fatalf("normalization is not idempotent: %q -> %q", normalized, again)
		}
		if documentID(normalized) != first {
			t.Fatalf("canonical URL has a different document ID")
		}
		section := Section{ID: sectionID(raw, 1, 0), Title: strings.ToValidUTF8(raw, "\uFFFD")}
		data, err := json.Marshal(section)
		if err != nil || !json.Valid(data) {
			t.Fatalf("invalid serialized section: %v", err)
		}
		var decoded Section
		if err := json.Unmarshal(data, &decoded); err != nil || decoded.ID != section.ID || decoded.Title != section.Title {
			t.Fatalf("section round trip failed: %v", err)
		}
	})
}
