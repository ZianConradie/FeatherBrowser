package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCacheCommands(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"FEATHERBROWSER_CACHE_DIR": dir}
	for _, args := range [][]string{{"cache", "stats", "--json"}, {"cache", "search", "--json", "absent"}, {"cache", "clear", "--expired", "--json"}} {
		code, out, stderr := executeCLI(args, env)
		if code != 0 || !json.Valid([]byte(out)) {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	code, _, stderr := executeCLI([]string{"cache", "diff", "--json", "only-one"}, env)
	if code != exitUsage || !json.Valid([]byte(stderr)) {
		t.Fatalf("invalid diff: %d %s", code, stderr)
	}
}

func TestCachePlainOutput(t *testing.T) {
	code, out, stderr := executeCLI([]string{"cache", "stats"}, map[string]string{"FEATHERBROWSER_CACHE_DIR": t.TempDir()})
	if code != 0 || !strings.Contains(out, "entries=") || stderr != "" {
		t.Fatalf("%d %q %q", code, out, stderr)
	}
}
