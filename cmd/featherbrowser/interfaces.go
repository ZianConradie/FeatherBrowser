package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser/interfaces"
)

func interfaceHelp(w io.Writer, command string) {
	switch command {
	case "serve":
		fmt.Fprintln(w, `Usage: featherbrowser serve [options]
Run the local HTTP API. Default listen address is 127.0.0.1:8787.
  --listen HOST:PORT       TCP address
  --tls-cert PATH          TLS certificate for HTTPS
  --tls-key PATH           TLS private key for HTTPS
Non-loopback listeners require HTTPS and FEATHERBROWSER_API_TOKEN
(at least 32 bytes). Set the token to require authentication on loopback too.
Common configuration options and --json are supported.
See docs/interfaces.md for endpoints and security boundaries.`)
	case "mcp":
		fmt.Fprintln(w, `Usage: featherbrowser mcp [options]
Serve MCP over newline-delimited JSON on stdin/stdout.
Diagnostics go to stderr. Common configuration options are supported.
See docs/interfaces.md for protocol version and tools.`)
	case "batch":
		fmt.Fprintln(w, `Usage: featherbrowser batch [--progress] [--json] [options]
Read one JSON batch object from stdin. Results are JSON on stdout.
  --progress              Write completed-item progress to stderr
See docs/interfaces.md for the batch schema.`)
	}
}

func runInterfaceCommand(command string, args []string, input io.Reader, stdout, stderr io.Writer, env func(string) (string, bool)) int {
	flags := &commonFlags{}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	var listen, cert, key string
	var progress bool
	switch command {
	case "serve":
		fs.StringVar(&listen, "listen", "127.0.0.1:8787", "listen address")
		fs.StringVar(&cert, "tls-cert", "", "TLS certificate")
		fs.StringVar(&key, "tls-key", "", "TLS private key")
	case "batch":
		fs.BoolVar(&progress, "progress", false, "write progress to stderr")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			interfaceHelp(stdout, command)
			return exitOK
		}
		writeError(stderr, jsonRequested(args), fb.NewError("INVALID_ARGUMENT", err.Error(), false, err))
		return exitUsage
	}
	if fs.NArg() != 0 {
		writeError(stderr, flags.json, fb.NewError("INVALID_ARGUMENT", "unexpected positional arguments", false, nil))
		return exitUsage
	}
	flags.visited = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	cfg, err := loadConfig(flags, env)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	client, err := fb.New(cfg)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	defer client.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch command {
	case "mcp":
		err = interfaces.ServeMCP(ctx, client, input, stdout)
	case "batch":
		var data []byte
		data, err = readBatch(ctx, input)
		if err == nil && len(data) > interfaces.MaxMessageBytes {
			err = fb.NewError("INVALID_ARGUMENT", "batch input exceeds 1 MiB", false, nil)
		}
		var req interfaces.BatchRequest
		if err == nil {
			err = interfaces.Decode(data, &req)
		}
		var results []fb.BatchItem[any]
		var report func(fb.BatchProgress)
		if progress {
			report = func(p fb.BatchProgress) { _ = json.NewEncoder(stderr).Encode(map[string]any{"progress": p}) }
		}
		if err == nil {
			results, err = interfaces.RunBatch(ctx, client, req, report)
		}
		if err == nil {
			err = json.NewEncoder(stdout).Encode(results)
		}
	case "serve":
		token, _ := env("FEATHERBROWSER_API_TOKEN")
		if token != "" && len(token) < 32 {
			err = fb.NewError("INVALID_CONFIG", "API token must contain at least 32 bytes", false, nil)
			break
		}
		if (cert == "") != (key == "") {
			err = fb.NewError("INVALID_ARGUMENT", "provide both --tls-cert and --tls-key", false, nil)
			break
		}
		var listener net.Listener
		listener, err = net.Listen("tcp", listen)
		if err != nil {
			break
		}
		addr, ok := listener.Addr().(*net.TCPAddr)
		external := !ok || !addr.IP.IsLoopback()
		if external && (len(token) < 32 || cert == "") {
			listener.Close()
			err = fb.NewError("INVALID_CONFIG", "non-loopback listening requires TLS and FEATHERBROWSER_API_TOKEN of at least 32 bytes", false, nil)
			break
		}
		var handler *interfaces.HTTPHandler
		handler, err = interfaces.NewHTTPHandler(client, interfaces.HTTPOptions{Token: token, External: external})
		if err != nil {
			listener.Close()
			break
		}
		defer handler.Close()
		if flags.json {
			_ = json.NewEncoder(stderr).Encode(map[string]string{"status": "listening", "address": listener.Addr().String()})
		} else {
			fmt.Fprintf(stderr, "HTTP API listening on %s\n", listener.Addr())
		}
		err = serveHTTP(ctx, listener, handler, cert, key)
	}
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		var apiErr *fb.Error
		if errors.As(err, &apiErr) && apiErr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	return exitOK
}

func readBatch(ctx context.Context, input io.Reader) ([]byte, error) {
	stop := context.AfterFunc(ctx, func() {
		if c, ok := input.(io.Closer); ok {
			_ = c.Close()
		}
	})
	defer stop()
	data, err := io.ReadAll(io.LimitReader(input, interfaces.MaxMessageBytes+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return data, err
}

func serveHTTP(ctx context.Context, listener net.Listener, handler http.Handler, cert, key string) error {
	defer listener.Close()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 6 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	done := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if server.Shutdown(shutdown) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	var err error
	if cert != "" {
		err = server.ServeTLS(listener, cert, key)
	} else {
		err = server.Serve(listener)
	}
	close(done)
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
