package storage

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Both layouts index the same text and commit metadata through the same store.
// The sidecar prototype syncs each new immutable compressed file before the
// metadata transaction and removes the previous file after commit.
func BenchmarkLayout(b *testing.B) {
	ctx := context.Background()
	text := strings.Repeat("Documentation section: reliability preserves useful information.\n", 512)
	body := []byte(text)
	for _, layout := range []string{"inline", "sidecar"} {
		b.Run(layout+"/write", func(b *testing.B) {
			dir := b.TempDir()
			s, err := Open(ctx, Options{Dir: dir, MaxBytes: 64 << 20, MaxEntries: 100, Revisions: 2})
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			var prev string
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				data := body
				if layout == "sidecar" {
					compressed, digest, err := pack(body)
					if err != nil {
						b.Fatal(err)
					}
					file, err := os.CreateTemp(dir, "blob-")
					if err != nil {
						b.Fatal(err)
					}
					if _, err = file.Write(compressed); err != nil {
						b.Fatal(err)
					}
					if err = file.Sync(); err != nil {
						b.Fatal(err)
					}
					if err = file.Close(); err != nil {
						b.Fatal(err)
					}
					data = []byte(filepath.Base(file.Name()) + " " + digest)
					if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "rev", Data: data, Text: text}); err != nil {
						b.Fatal(err)
					}
					if prev != "" {
						if err = os.Remove(prev); err != nil {
							b.Fatal(err)
						}
					}
					prev = file.Name()
					continue
				}
				if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "rev", Data: data, Text: text}); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
		})
		b.Run(layout+"/read", func(b *testing.B) {
			dir := b.TempDir()
			s, err := Open(ctx, Options{Dir: dir, MaxBytes: 64 << 20, MaxEntries: 100, Revisions: 2})
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			data := body
			if layout == "sidecar" {
				compressed, digest, err := pack(body)
				if err != nil {
					b.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, "blob"), compressed, 0600); err != nil {
					b.Fatal(err)
				}
				data = []byte("blob " + digest)
			}
			if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "rev", Data: data, Text: text}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				r, err := s.Get(ctx, "document", "doc", "rev", true)
				if err != nil {
					b.Fatal(err)
				}
				data := r.Data
				if layout == "sidecar" {
					var name, digest string
					if _, err = fmt.Sscan(string(data), &name, &digest); err != nil {
						b.Fatal(err)
					}
					compressed, err := os.ReadFile(filepath.Join(dir, name))
					if err != nil {
						b.Fatal(err)
					}
					data, err = unpack(compressed, digest)
					if err != nil {
						b.Fatal(err)
					}
				}
				if !bytes.Equal(data, body) {
					b.Fatal("payload mismatch")
				}
			}
			b.StopTimer()
		})
	}
}
func BenchmarkStoreSearch(b *testing.B) {
	ctx := context.Background()
	s, err := Open(ctx, Options{MaxBytes: 64 << 20, MaxEntries: 1000, Revisions: 2})
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 100; i++ {
		if err = s.Put(ctx, Record{Kind: "document", Key: fmt.Sprint(i), Revision: "r", Data: []byte("document"), Text: fmt.Sprintf("Searchable documentation section %d", i)}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err = s.Search(ctx, "documentation", 10); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
}
