package tests_test

import (
	"bytes"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestGoSourcesUseLFAndAreFormatted guards against platform line-ending drift
// (for example Windows checkouts with CRLF) that would make gofmt checks fail.
func TestGoSourcesUseLFAndAreFormatted(t *testing.T) {
	const root = ".."
	var offenders []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if bytes.Contains(data, []byte("\r")) {
			offenders = append(offenders, rel+": contains CR line endings")
			return nil
		}
		formatted, err := format.Source(data)
		if err != nil {
			offenders = append(offenders, rel+": go/format failed: "+err.Error())
			return nil
		}
		if !bytes.Equal(data, formatted) {
			offenders = append(offenders, rel+": not gofmt-formatted")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("Go source hygiene failures:\n%s", strings.Join(offenders, "\n"))
	}
}
