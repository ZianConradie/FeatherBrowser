package extract

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

// Build a small, valid PDF with either a plain or a FlateDecode content stream.
func testPDFWithStream(t *testing.T, content []byte, compressed bool) []byte {
	t.Helper()
	stream := content
	filter := ""
	if compressed {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		stream = buf.Bytes()
		filter = " /Filter /FlateDecode"
	}
	objects := [][]byte{
		[]byte("<< /Type /Catalog /Pages 2 0 R >>"),
		[]byte("<< /Type /Pages /Kids [3 0 R] /Count 1 >>"),
		[]byte("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>"),
		[]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
		append(append([]byte(fmt.Sprintf("<< /Length %d%s >>\nstream\n", len(stream), filter)), stream...), []byte("\nendstream")...),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(obj)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return out.Bytes()
}

func TestPDFCompressedStreamPreservesText(t *testing.T) {
	content := []byte("BT /F1 12 Tf 72 720 Td (First line) Tj 0 -18 Td (Second line) Tj ET\n" + strings.Repeat("% comment\n", 4096))
	var plain []Block
	for _, compressed := range []bool{false, true} {
		result, err := (PDFParser{}).Parse(context.Background(), ParseInput{Body: testPDFWithStream(t, content, compressed)})
		if err != nil {
			t.Fatal(err)
		}
		if compressed {
			if renderBlocksMarkdown(result.Blocks) != renderBlocksMarkdown(plain) {
				t.Fatalf("compressed text differs: %+v vs %+v", result.Blocks, plain)
			}
		} else {
			plain = result.Blocks
			requireContains(t, "PDF text", renderBlocksMarkdown(plain), "First line", "Second line")
		}
	}
}

func TestPDFReaderAndReconstructionCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := pdfContextReader{ctx: ctx, src: bytes.NewReader([]byte("abc"))}
	buf := make([]byte, 1)
	if n, err := reader.ReadAt(buf, 0); n != 1 || err != nil {
		t.Fatalf("initial read: %d %v", n, err)
	}
	cancel()
	if n, err := reader.ReadAt(buf, 0); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: %d %v", n, err)
	}
	if _, err := reconstructPDFText(ctx, []pdf.Text{{S: "text"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled reconstruction: %v", err)
	}
}

func TestPDFReconstructionPreservesBaselineOrder(t *testing.T) {
	runs := []pdf.Text{
		{X: 20, Y: 100, FontSize: 12, W: 5, S: "B"},
		{X: 10, Y: 100, FontSize: 12, W: 5, S: "A"},
		{X: 10, Y: 80, FontSize: 12, W: 5, S: "C"},
	}
	got, err := reconstructPDFText(context.Background(), runs)
	if err != nil || got != "A B\nC" {
		t.Fatalf("got %q, %v", got, err)
	}
}
