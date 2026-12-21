package featherbrowser_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func TestBrowserAPIStorageAndLifecycle(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Local</title><h1>Useful text</h1><a href='/next'>Next</a>")
	}))
	defer srv.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = t.TempDir()
	client, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	s, err := client.OpenBrowser(ctx, fb.BrowserOptions{Engine: "http"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Navigate(ctx, "", srv.URL)
	if err != nil || page.Title != "Local" || len(page.Elements) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	if _, err = s.Act(ctx, "", fb.BrowserAction{Type: "click", Ref: page.Elements[0].ID}); err == nil {
		t.Fatal("unauthorized click")
	}
	r, err := s.ExtractAndStore(ctx, "", fb.ExtractRequest{Format: "plain"})
	if err != nil || r.StorageStatus != "indexed" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = client.Recall(ctx, r.DocumentID, r.Revision); err != nil {
		t.Fatal(err)
	}
	tab, err := s.NewTab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Navigate(ctx, tab, srv.URL+"/next"); err != nil {
		t.Fatal(err)
	}
	if err = s.CloseTab(ctx, tab); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Screenshot(ctx, ""); err == nil {
		t.Fatal("HTTP screenshot succeeded")
	}
	if err = s.Download(ctx, srv.URL, t.TempDir(), "x", false); err == nil {
		t.Fatal("unauthorized download")
	}
	dir := t.TempDir()
	if err = s.Download(ctx, srv.URL, dir, "../bad", true); err == nil {
		t.Fatal("path traversal")
	}
	if err = s.Download(ctx, srv.URL, dir, "safe.txt", true); err != nil {
		t.Fatal(err)
	}
	if err = s.Download(ctx, srv.URL, dir, "safe.txt", true); err == nil {
		t.Fatal("overwrote file")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(ctx, "", ""); err == nil {
		t.Fatal("closed session read")
	}
	off := cfg
	off.Security.Offline = true
	offline, err := fb.New(off)
	if err != nil {
		t.Fatal(err)
	}
	defer offline.Close()
	before := hits.Load()
	b, err := offline.Browse(ctx, fb.BrowseRequest{URL: srv.URL})
	if err != nil || !b.Page.Stale {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err = offline.OpenBrowser(ctx, fb.BrowserOptions{Engine: "chromium", Executable: "does-not-exist"}); err == nil {
		t.Fatal("offline Chromium opened")
	}
	if hits.Load() != before {
		t.Fatal("offline network request")
	}
	private, err := client.OpenBrowser(ctx, fb.BrowserOptions{Private: true})
	if err != nil {
		t.Fatal(err)
	}
	defer private.Close()
	if _, err = private.Navigate(ctx, "", srv.URL+"/private"); err != nil {
		t.Fatal(err)
	}
	pr, err := private.ExtractAndStore(ctx, "", fb.ExtractRequest{})
	if err != nil || pr.StorageStatus == "indexed" {
		t.Fatalf("%+v %v", pr, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = client.OpenBrowser(canceled, fb.BrowserOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation %v", err)
	}
}

func TestChromiumPersistentProfile(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "persist", Value: "yes", Path: "/", MaxAge: 3600})
		}
		fmt.Fprint(w, r.Header.Get("Cookie"))
	}))
	defer srv.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	c, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	profile := t.TempDir()
	if err := os.Chmod(profile, 0700); err != nil {
		t.Fatal(err)
	}
	opts := fb.BrowserOptions{Engine: "chromium", Executable: exe, ProfileDir: profile}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, err := c.OpenBrowser(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Navigate(ctx, "", srv.URL+"/set"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Navigate(ctx, "", srv.URL+"/who"); err != nil || !strings.Contains(p.Text, "persist=yes") {
		t.Fatalf("cookie before close: %+v %v", p, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	// Report only counts and flags to diagnose platform-specific persistence
	// failures. Never log cookie names, values or encryption material.
	for _, relative := range []string{"Default/Network/Cookies", "Default/Cookies"} {
		path := filepath.Join(profile, filepath.FromSlash(relative))
		if _, err := os.Stat(path); err != nil {
			continue
		}
		db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
		if err != nil {
			t.Logf("cookie database unavailable: %v", err)
			continue
		}
		var total, persistent, encrypted, plaintext int
		err = db.QueryRow("SELECT count(*), coalesce(sum(is_persistent != 0),0), coalesce(sum(length(encrypted_value) > 0),0), coalesce(sum(length(value) > 0),0) FROM cookies").Scan(&total, &persistent, &encrypted, &plaintext)
		_ = db.Close()
		t.Logf("cookie database counts total=%d persistent=%d encrypted=%d plaintext=%d query_error=%v", total, persistent, encrypted, plaintext, err)
	}
	lifetime, end := context.WithCancel(ctx)
	defer end()
	s, err = c.OpenBrowser(lifetime, opts)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Navigate(ctx, "", srv.URL+"/who")
	if err != nil || !strings.Contains(p.Text, "persist=yes") {
		t.Fatalf("%+v %v", p, err)
	}
	// Session cancellation must also shut down gracefully before reuse.
	end()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = c.OpenBrowser(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err = s.Navigate(ctx, "", srv.URL+"/who")
	if err != nil || !strings.Contains(p.Text, "persist=yes") {
		t.Fatalf("cookie after cancellation: %+v %v", p, err)
	}
}

func TestBrowserCloseCancelsInFlightNavigation(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	cfg := fb.DefaultConfig()
	cfg.Cache.Enabled = false
	cfg.Security.AllowPrivateNetwork = true
	client, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s, err := client.OpenBrowser(context.Background(), fb.BrowserOptions{Engine: "http"})
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := s.Navigate(context.Background(), "", srv.URL); result <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("navigation did not start")
	}
	closed := make(chan struct{})
	go func() { _ = s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close did not cancel navigation")
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("navigation unexpectedly succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("navigation still running")
	}
}

func TestChromiumInteractionNotIndexed(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<input placeholder="Name" oninput="document.querySelector('p').textContent=this.value"><p>Public</p>`)
	}))
	defer srv.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = t.TempDir()
	c, err := fb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := c.OpenBrowser(ctx, fb.BrowserOptions{Engine: "chromium", Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(ctx, "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Elements) == 0 {
		t.Fatal("missing input")
	}
	if _, err = s.Act(ctx, "", fb.BrowserAction{Type: "type", Ref: page.Elements[0].ID, Value: "private input", Authorized: true}); err != nil {
		t.Fatal(err)
	}
	result, err := s.ExtractAndStore(ctx, "", fb.ExtractRequest{})
	if err != nil || result.StorageStatus == "indexed" {
		t.Fatalf("%+v %v", result, err)
	}
}
