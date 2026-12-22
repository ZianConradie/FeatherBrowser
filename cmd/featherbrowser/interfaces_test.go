package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBatchCLIAndJSONHelp(t *testing.T) {
	var out, errout bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runWithInput([]string{"batch", "--json", "--progress"}, strings.NewReader(`{"items":[{"method":"doctor","params":{}},{"method":"missing","params":{}}]}`), &out, &errout, env)
	if code != 0 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "UNKNOWN_COMMAND") || !strings.Contains(errout.String(), "progress") {
		t.Fatalf("%d %s %s", code, &out, &errout)
	}
	for _, args := range [][]string{{"serve", "--help", "--json"}, {"help", "crawl", "--json"}, {"config", "--help", "--json"}, {"help", "--json"}, {"version", "--json"}} {
		out.Reset()
		errout.Reset()
		code = runWithInput(args, strings.NewReader(""), &out, &errout, env)
		if code != 0 || !json.Valid(out.Bytes()) || errout.Len() != 0 {
			t.Fatalf("%v: %d %s %s", args, code, &out, &errout)
		}
	}
}

func TestBatchCLIRejectsMalformedInput(t *testing.T) {
	var out, errout bytes.Buffer
	code := runWithInput([]string{"batch", "--json"}, strings.NewReader(`{"items":null,"unexpected":1}`), &out, &errout, func(string) (string, bool) { return "", false })
	if code != exitUsage || out.Len() != 0 || !strings.Contains(errout.String(), "INVALID_ARGUMENT") {
		t.Fatalf("%d %s %s", code, &out, &errout)
	}
}

func TestAllCommandsProvideJSONHelp(t *testing.T) {
	env := func(string) (string, bool) { return "", false }
	for _, command := range []string{"search", "extract", "browse", "session", "crawl", "cache", "config", "doctor", "serve", "mcp", "batch", "version", "help"} {
		var out, errout bytes.Buffer
		code := runWithInput([]string{command, "--help", "--json"}, strings.NewReader(""), &out, &errout, env)
		if code != 0 || !json.Valid(out.Bytes()) || errout.Len() != 0 {
			t.Fatalf("%s: %d %s %s", command, code, &out, &errout)
		}
	}
}

func TestServeHTTPAndExternalGuard(t *testing.T) {
	var out, errout bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runWithInput([]string{"serve", "--listen", "0.0.0.0:0", "--json"}, strings.NewReader(""), &out, &errout, env)
	if code == 0 || !strings.Contains(errout.String(), "INVALID_CONFIG") {
		t.Fatalf("%d %s", code, &errout)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveHTTP(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ready")) }), "", "")
	}()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + listener.Addr().String())
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestMCPCLIStdoutIsProtocolOnly(t *testing.T) {
	var out, errout bytes.Buffer
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n")
	code := runWithInput([]string{"mcp", "--json"}, input, &out, &errout, func(string) (string, bool) { return "", false })
	if code != 0 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "supportedVersions") || errout.Len() != 0 {
		t.Fatalf("%d %s %s", code, &out, &errout)
	}
}

func TestReadBatchCancellation(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := readBatch(ctx, r); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read blocked")
	}
}

func TestServeHTTPDrainsBeforeReturning(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	done := make(chan error, 1)
	go func() {
		done <- serveHTTP(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-release; w.WriteHeader(200) }), "", "")
	}()
	response := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String())
		if err == nil {
			resp.Body.Close()
		}
		response <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		t.Fatalf("returned before draining: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown blocked")
	}
	if err := <-response; err != nil {
		t.Fatal(err)
	}
}
