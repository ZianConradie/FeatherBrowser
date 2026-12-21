package extract

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestXMLMixedContentSourceOrder(t *testing.T) {
	input := ParseInput{Body: []byte("<root>Before <em>middle</em> after.</root>")}
	parsed, err := (XMLParser{}).Parse(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	content := renderBlocksMarkdown(parsed.Blocks)
	before, middle, after := strings.Index(content, "Before"), strings.Index(content, "middle"), strings.Index(content, "after.")
	if before < 0 || middle <= before || after <= middle {
		t.Fatalf("mixed content out of order: %q", content)
	}
}

func TestXMLRejectsMultipleRootsAndOutsideText(t *testing.T) {
	for _, body := range []string{"<a/><b/>", "<a/>trailing", "leading<a/>"} {
		_, err := (XMLParser{}).Parse(context.Background(), ParseInput{Body: []byte(body)})
		if !errors.Is(err, ErrParse) {
			t.Errorf("%q: expected parse error, got %v", body, err)
		}
	}
}

func TestXMLFeedMixedContent(t *testing.T) {
	input := ParseInput{Body: []byte("<feed><entry><title>Entry</title><content>Before <em>middle</em> after.</content></entry></feed>")}
	parsed, err := (XMLParser{}).Parse(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(renderBlocksMarkdown(parsed.Blocks), "Before middle after.") {
		t.Fatalf("feed text reordered: %q", renderBlocksMarkdown(parsed.Blocks))
	}
}

func TestBudgetFallbackMarksOmission(t *testing.T) {
	state := optimizeState{renderer: PlainRenderer{}, maxChars: 35}
	content, err := state.fitContent(context.Background(), nil, strings.Repeat("界", 100))
	if err != nil || runeLen(content) > 35 || !strings.Contains(content, "omitted") || len(state.omissions) == 0 {
		t.Fatalf("content=%q omissions=%v error=%v", content, state.omissions, err)
	}
}
