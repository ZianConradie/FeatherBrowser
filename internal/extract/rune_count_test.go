package extract

import (
	"context"
	"golang.org/x/net/html"
	"strings"
	"sync"
	"testing"
)

func TestContainerStatsUnicodeCounts(t *testing.T) {
	root := &html.Node{Type: html.ElementNode, Data: "main"}
	root.AppendChild(&html.Node{Type: html.TextNode, Data: "中文🚀"})
	a := &html.Node{Type: html.ElementNode, Data: "a"}
	root.AppendChild(a)
	a.AppendChild(&html.Node{Type: html.TextNode, Data: "éع"})
	text, linked, _, _, _, _, _ := containerStats(root)
	if text != 5 || linked != 2 {
		t.Fatalf("text=%d linked=%d", text, linked)
	}
	for _, s := range []string{"", "abc", "中文🚀", "\xffa"} {
		if runeLen(s) != len([]rune(s)) {
			t.Fatalf("count mismatch for %q", s)
		}
	}
}

func TestIterativeTextRuneCountMatchesConcatenation(t *testing.T) {
	root := &html.Node{Type: html.ElementNode, Data: "a"}
	root.AppendChild(&html.Node{Type: html.TextNode, Data: "中文"})
	script := &html.Node{Type: html.ElementNode, Data: "script"}
	root.AppendChild(script)
	script.AppendChild(&html.Node{Type: html.TextNode, Data: "excluded"})
	root.AppendChild(&html.Node{Type: html.TextNode, Data: "\xc3"})
	root.AppendChild(&html.Node{Type: html.TextNode, Data: "\xa9"})
	if got, want := iterativeTextRuneCount(root), runeLen(iterativeText(root)); got != want {
		t.Fatalf("got %d want %d", got, want)
	}
}

// Eight allocations were measured for this 256-link fixture after the
// optimization on the recorded Go/Linux baseline (264 before). This gate
// detects allocation regressions without depending on runner timing.
func TestQualificationContainerAllocationBudget(t *testing.T) {
	root := &html.Node{Type: html.ElementNode, Data: "main"}
	for range 256 {
		p := &html.Node{Type: html.ElementNode, Data: "p"}
		root.AppendChild(p)
		p.AppendChild(&html.Node{Type: html.TextNode, Data: "Documentation preserves useful information. "})
		a := &html.Node{Type: html.ElementNode, Data: "a"}
		p.AppendChild(a)
		a.AppendChild(&html.Node{Type: html.TextNode, Data: "Documentation preserves useful information. "})
	}
	allocations := testing.AllocsPerRun(20, func() { containerStats(root) })
	if allocations > 8 {
		t.Fatalf("container stats allocations %.0f exceed measured budget 8", allocations)
	}
}

func TestQualificationConcurrentBoundedExtraction(t *testing.T) {
	body := []byte("<html><main>" + strings.Repeat("<section><h2>Guide</h2><p>中文 useful content 🚀</p></section>", 300) + "</main></html>")
	p := fixturePipeline("article.html", body, 1000)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 3 {
				r, err := p.Extract(context.Background(), Request{URL: "https://example.com/large", MaxChars: 1000})
				if err != nil || r.CharacterSize > 1000 {
					t.Errorf("bounded extraction: %v", err)
					return
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := p.Extract(ctx, Request{URL: "https://example.com/large"}); err == nil {
				t.Error("canceled extraction succeeded")
			}
		}()
	}
	wg.Wait()
}
