package extract

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func BenchmarkQualificationContainerStats(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"ascii", "Documentation preserves useful information. "},
		{"unicode", "中文 café العربية 🚀 "},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := &html.Node{Type: html.ElementNode, Data: "main"}
			for range 256 {
				p := &html.Node{Type: html.ElementNode, Data: "p"}
				root.AppendChild(p)
				p.AppendChild(&html.Node{Type: html.TextNode, Data: strings.Repeat(tc.text, 8)})
				a := &html.Node{Type: html.ElementNode, Data: "a"}
				p.AppendChild(a)
				a.AppendChild(&html.Node{Type: html.TextNode, Data: tc.text})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				text, linked, _, _, _, _, _ := containerStats(root)
				if text <= linked {
					b.Fatal("invalid counts")
				}
			}
		})
	}
}

func BenchmarkQualificationExtraction(b *testing.B) {
	for _, name := range []string{"article.html", "docs.html", "forum.html", "complex.html"} {
		b.Run(name, func(b *testing.B) {
			body, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				b.Fatal(err)
			}
			p := fixturePipeline(name, body, 12000)
			req := Request{URL: "https://example.com/fixtures/" + name, Diagnostics: true}
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			b.ResetTimer()
			for range b.N {
				r, err := p.Extract(context.Background(), req)
				if err != nil || r.CharacterSize > 12000 {
					b.Fatalf("%v", err)
				}
			}
		})
	}
}
