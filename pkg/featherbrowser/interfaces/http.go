package interfaces

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

// HTTPOptions controls the local API. A token is required for non-loopback
// listeners. Browser cross-origin requests are rejected even with a token.
type HTTPOptions struct {
	Token         string
	External      bool
	MaxConcurrent int
	Timeout       time.Duration
}

func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// HTTPHandler owns process-local session and crawl handles. Close it before
// closing the client to release outstanding resources.
type HTTPHandler struct {
	handler http.Handler
	handles *handles
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.handler.ServeHTTP(w, r) }
func (h *HTTPHandler) Close()                                           { h.handles.close() }

func NewHTTPHandler(c *fb.Client, opts HTTPOptions) (*HTTPHandler, error) {
	if c == nil || opts.Token != "" && len(opts.Token) < 32 || opts.External && len(opts.Token) < 32 || opts.MaxConcurrent < 0 || opts.MaxConcurrent > 64 || opts.Timeout < 0 || opts.Timeout > 30*time.Minute {
		return nil, invalid("invalid HTTP options; external access requires a token of at least 32 bytes")
	}
	if opts.MaxConcurrent == 0 {
		opts.MaxConcurrent = 8
	}
	if opts.Timeout == 0 {
		opts.Timeout = 5 * time.Minute
	}
	slots := make(chan struct{}, opts.MaxConcurrent)
	handles := newHandles()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, err error) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": asError(err)})
		}
		if opts.External && r.TLS == nil {
			fail(http.StatusForbidden, fb.NewError("FORBIDDEN", "TLS required for external access", false, nil))
			return
		}
		if !opts.External {
			peer, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || !loopbackHost(peer) || !loopbackHost(r.Host) {
				fail(http.StatusForbidden, fb.NewError("FORBIDDEN", "loopback access required", false, nil))
				return
			}
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				fail(http.StatusForbidden, fb.NewError("FORBIDDEN", "cross-origin request rejected", false, nil))
				return
			}
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			if u.Scheme != scheme {
				fail(http.StatusForbidden, fb.NewError("FORBIDDEN", "origin scheme mismatch", false, nil))
				return
			}
		}
		if opts.Token != "" {
			supplied := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare([]byte(supplied), []byte(opts.Token)) != 1 {
				fail(http.StatusUnauthorized, fb.NewError("UNAUTHORIZED", "valid bearer token required", false, nil))
				return
			}
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			fail(http.StatusMethodNotAllowed, fb.NewError("INVALID_ARGUMENT", "use POST", false, nil))
			return
		}
		if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
			fail(http.StatusUnsupportedMediaType, invalid("Content-Type must be application/json"))
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail(http.StatusTooManyRequests, fb.NewError("RATE_LIMITED", "server concurrency limit reached", true, nil))
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxMessageBytes))
		if err != nil {
			fail(http.StatusRequestEntityTooLarge, invalid("request body too large or unreadable"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), opts.Timeout)
		defer cancel()
		method := strings.TrimPrefix(r.URL.Path, "/v1/")
		if !strings.HasPrefix(r.URL.Path, "/v1/") || strings.Contains(method, "/") {
			fail(http.StatusNotFound, fb.NewError("UNKNOWN_COMMAND", "unknown endpoint", false, nil))
			return
		}
		var result any
		if value, handleErr, ok := handles.execute(ctx, c, method, data); ok {
			if handleErr != nil {
				fail(errorStatus(handleErr), handleErr)
				return
			}
			_ = json.NewEncoder(w).Encode(value)
			return
		}
		if method == "batch" {
			var req BatchRequest
			if err = Decode(data, &req); err == nil {
				if r.Header.Get("Accept") == "application/x-ndjson" {
					// Validate before sending streaming headers.
					if len(req.Items) < 1 || len(req.Items) > 32 || req.Workers < 0 || req.Workers > 8 {
						fail(http.StatusBadRequest, invalid("batch requires 1–32 items and 0–8 workers"))
						return
					}
					w.Header().Set("Content-Type", "application/x-ndjson")
					enc := json.NewEncoder(w)
					flush := func() {
						if f, ok := w.(http.Flusher); ok {
							f.Flush()
						}
					}
					result, err = RunBatch(ctx, c, req, func(p fb.BatchProgress) { _ = enc.Encode(map[string]any{"progress": p}); flush() })
					if err != nil {
						_ = enc.Encode(map[string]any{"error": asError(err)})
					} else {
						_ = enc.Encode(map[string]any{"result": result})
					}
					flush()
					return
				}
				result, err = RunBatch(ctx, c, req, nil)
			}
		} else if method == "crawl" && r.Header.Get("Accept") == "application/x-ndjson" {
			// Start validation before committing the streaming response.
			started := false
			var enc *json.Encoder
			stream := func() {
				if !started {
					w.Header().Set("Content-Type", "application/x-ndjson")
					enc = json.NewEncoder(w)
					started = true
				}
			}
			flush := func() {
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
			result, err = runCrawlProgress(ctx, c, data, func(p CrawlProgress) {
				stream()
				_ = enc.Encode(map[string]any{"progress": p})
				flush()
			})
			if err != nil && !started {
				fail(errorStatus(err), err)
				return
			}
			stream()
			if err != nil {
				_ = enc.Encode(map[string]any{"error": asError(err), "partial": result})
			} else {
				_ = enc.Encode(map[string]any{"result": result})
			}
			flush()
			return
		} else {
			result, err = Execute(ctx, c, Operation{Method: method, Params: data})
		}
		if err != nil {
			if partial, ok := result.(fb.CrawlResponse); ok && partial.State != "" {
				w.WriteHeader(errorStatus(err))
				_ = json.NewEncoder(w).Encode(map[string]any{"error": asError(err), "partial": partial})
			} else {
				fail(errorStatus(err), err)
			}
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	})
	return &HTTPHandler{handler: handler, handles: handles}, nil
}

func asError(err error) *fb.Error {
	var e *fb.Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.Canceled) {
		return fb.NewError("CANCELED", "operation canceled", false, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fb.NewError("TIMEOUT", "operation timed out", true, err)
	}
	return fb.NewError("INTERNAL_ERROR", "operation failed", false, err)
}

func errorStatus(err error) int {
	switch asError(err).Code {
	case "INVALID_ARGUMENT":
		return http.StatusBadRequest
	case "UNKNOWN_COMMAND", "STORAGE_NOT_FOUND", "HANDLE_NOT_FOUND":
		return http.StatusNotFound
	case "PRIVATE_NETWORK_BLOCKED", "OFFLINE", "FORBIDDEN", "ACTION_DENIED":
		return http.StatusForbidden
	case "CANCELED":
		return 499
	case "TIMEOUT":
		return http.StatusGatewayTimeout
	case "RATE_LIMITED":
		return http.StatusTooManyRequests
	default:
		return http.StatusBadGateway
	}
}
