package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadAnchoringAndCancellation(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	if err := writeDownload(ctx, dir, "file.txt", []byte("original")); err != nil {
		t.Fatal(err)
	}
	if err := writeDownload(ctx, dir, "file.txt", []byte("replacement")); err == nil {
		t.Fatal("overwrote file")
	}
	data, err := os.ReadFile(filepath.Join(dir, "file.txt"))
	if err != nil || string(data) != "original" {
		t.Fatalf("%q %v", data, err)
	}
	for _, name := range []string{"../escape", "a/b", `a\b`, "CON.txt", "bad.", ""} {
		if err := writeDownload(ctx, dir, name, []byte("x")); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := writeDownload(canceled, dir, "canceled", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "canceled")); !os.IsNotExist(err) {
		t.Fatal("created canceled download")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err == nil {
		if err = writeDownload(ctx, link, "via-link", []byte("x")); err == nil {
			t.Fatal("accepted symlink directory")
		}
	}
}
