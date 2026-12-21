package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func TestBrowserCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Fixture</title><p>Hello</p><a href='/next'>Next</a>")
	}))
	defer srv.Close()
	args := []string{"browse", srv.URL, "--json", "--allow-private-network", "--cache-dir", t.TempDir()}
	code, out, stderr := executeCLI(args, nil)
	var p fb.BrowserSnapshot
	if code != exitOK || json.Unmarshal([]byte(out), &p) != nil || p.Title != "Fixture" {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	code, _, stderr = executeCLI([]string{"browse", "--json", "file:///etc/passwd"}, nil)
	if code == exitOK || !strings.Contains(stderr, "INVALID_ARGUMENT") {
		t.Fatalf("%d %s", code, stderr)
	}
	code, _, stderr = executeCLI([]string{"browse", "--json", "--engine", "missing", srv.URL}, nil)
	if code == exitOK || !strings.Contains(stderr, "BROWSER_UNAVAILABLE") {
		t.Fatalf("%d %s", code, stderr)
	}
}
func TestBrowserSessionCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Session</title><p>Hello</p>")
	}))
	defer srv.Close()
	old := browserInput
	browserInput = strings.NewReader(fmt.Sprintf("{\"op\":\"navigate\",\"url\":%q}\n{\"op\":\"act\",\"action\":{\"type\":\"click\"}}\n{\"op\":\"read\"}\n{\"op\":\"close\"}\n", srv.URL))
	defer func() { browserInput = old }()
	code, out, stderr := executeCLI([]string{"session", "--allow-private-network", "--cache-dir", t.TempDir()}, nil)
	if code != exitOK || strings.Count(out, "\n") != 4 || !strings.Contains(out, "ACTION_DENIED") || !strings.Contains(out, "Session") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}

func TestBrowserSessionRejectsTrailingJSON(t *testing.T) {
	cfg := fb.DefaultConfig()
	cfg.Cache.Enabled = false
	client, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.OpenBrowser(context.Background(), fb.BrowserOptions{Engine: "http"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var out, stderr bytes.Buffer
	code := browserLines(context.Background(), session, strings.NewReader("{\"op\":\"close\"} {\"op\":\"read\"}\n{\"op\":\"read\"}\n"), &out, &stderr)
	if code != exitOK || !strings.Contains(out.String(), "INVALID_ARGUMENT") || strings.Count(out.String(), "\n") != 2 {
		t.Fatalf("%d %s %s", code, out.String(), stderr.String())
	}
}

func TestBrowserSessionInputCancellation(t *testing.T) {
	cfg := fb.DefaultConfig()
	cfg.Cache.Enabled = false
	client, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.OpenBrowser(context.Background(), fb.BrowserOptions{Engine: "http"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan int, 1)
	go func() { result <- browserLines(ctx, session, reader, io.Discard, io.Discard) }()
	cancel()
	select {
	case code := <-result:
		if code != exitFailure {
			t.Fatalf("exit %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("input read did not cancel")
	}
}

func TestBrowserCLITransportErrorRedactsURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := srv.URL
	srv.Close()
	code, _, stderr := executeCLI([]string{"browse", "--json", "--allow-private-network", "--cache-dir", t.TempDir(), address + "/?access_token=secret-audit"}, nil)
	if code == exitOK || strings.Contains(stderr, "secret-audit") || !strings.Contains(stderr, "NETWORK_ERROR") {
		t.Fatalf("unexpected error output: %d %s", code, stderr)
	}
}
