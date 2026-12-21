package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCrawlCLI(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>CLI guide</title><p>Useful local information</p>")
	}))
	defer s.Close()
	code, out, errout := executeCLI([]string{"crawl", s.URL, "--json", "--allow-private-network", "--max-depth", "0", "--no-sitemaps", "--private", "--delay", "0s"}, nil)
	var r struct {
		Index []struct {
			URL           string `json:"url"`
			StorageStatus string `json:"storage_status"`
		} `json:"index"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &r) != nil || len(r.Index) != 1 || r.Index[0].StorageStatus != "private" || errout != "" {
		t.Fatalf("%d %q %q", code, out, errout)
	}
	code, _, errout = executeCLI([]string{"crawl", "--json", "--order", "relevance", s.URL}, nil)
	if code == 0 || !strings.Contains(errout, "INVALID_ARGUMENT") {
		t.Fatalf("%d %q", code, errout)
	}
	code, out, _ = executeCLI([]string{"crawl", "--help"}, nil)
	if code != 0 || !strings.Contains(out, "--max-depth") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestCrawlSessionCommands(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer s.Close()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	c, e := fb.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	old := browserInput
	defer func() { browserInput = old }()
	browserInput = strings.NewReader(fmt.Sprintf("{\"op\":\"start\",\"request\":{\"url\":%q}}\n{\"op\":\"status\",\"id\":1}\n{\"op\":\"pause\",\"id\":1}\n{\"op\":\"resume\",\"id\":1}\n{\"op\":\"cancel\",\"id\":1}\n{\"op\":\"wait\",\"id\":1}\n{\"op\":\"unknown\",\"id\":9}\n{\"op\":\"status\",\"extra\":1}\n{\"op\":\"close\"}\n", s.URL))
	var out, errout bytes.Buffer
	if code := crawlSession(context.Background(), c, &out, &errout); code != 0 {
		t.Fatalf("code %d: %s", code, errout.String())
	}
	dec := json.NewDecoder(&out)
	var replies []map[string]any
	for {
		var r map[string]any
		e := dec.Decode(&r)
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		replies = append(replies, r)
	}
	if len(replies) != 9 || replies[0]["id"] != float64(1) || replies[6]["error"] == nil || replies[7]["error"] == nil || replies[8]["closed"] != true {
		t.Fatalf("%+v", replies)
	}
	if _, ok := replies[7]["error"].(map[string]any); !ok {
		t.Fatalf("unstructured error: %+v", replies[7])
	}
	code, _, errtext := executeCLI([]string{"crawl", "session", "--max-pages", "2"}, nil)
	if code == 0 || !strings.Contains(errtext, "set crawl options") {
		t.Fatalf("%d %q", code, errtext)
	}
}
