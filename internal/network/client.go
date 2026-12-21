// Package network is FeatherBrowser's shared networking foundation. All
// capability modules are expected to route HTTP requests through this client.
package network

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/security"
)

// Sentinel errors for network operations.
var (
	ErrInvalidRequest       = errors.New("invalid network request")
	ErrResponseTooLarge     = errors.New("response exceeds configured maximum bytes")
	ErrDecompressedTooLarge = errors.New("decompressed response exceeds configured maximum bytes")
	ErrUnsupportedEncoding  = errors.New("unsupported content encoding")
	ErrDecodeResponse       = errors.New("unable to decode response")
	ErrTooManyRedirects     = errors.New("maximum redirects exceeded")
	ErrInvalidRedirect      = errors.New("invalid redirect target")
)

// Request describes one bounded HTTP request.
type Request struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
}

// Response is a bounded HTTP response. Non-2xx status codes are returned as
// responses rather than transport errors so callers can report partial
// results and status details explicitly.
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
	URL        string
	Duration   time.Duration
}

// Client is a bounded, security-aware HTTP client.
type Client struct {
	httpClient *http.Client
	policy     security.Policy
	limits     config.NetworkConfig
	semaphore  chan struct{}
}

// New builds a networking client from a validated configuration.
func New(cfg config.Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	policy := security.Policy{
		Offline:             cfg.Security.Offline,
		AllowPrivateNetwork: cfg.Security.AllowPrivateNetwork,
		TLSCAFile:           cfg.Security.TLSCAFile,
	}
	tlsConfig, err := policy.TLSConfig()
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		// Proxy handling is intentionally not enabled in Milestone 1. When
		// added, proxy connections must use the same policy validation.
		Proxy:                 nil,
		DialContext:           policy.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          cfg.Network.MaxConcurrent * 2,
		MaxIdleConnsPerHost:   cfg.Network.MaxConcurrent,
		MaxConnsPerHost:       cfg.Network.MaxConcurrent,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   cfg.Network.Timeout.Duration(),
		ResponseHeaderTimeout: cfg.Network.Timeout.Duration(),
		ExpectContinueTimeout: time.Second,
		TLSClientConfig:       tlsConfig,
		// Compression is decoded manually so decompression expansion is
		// bounded independently from downloaded response bytes.
		DisableCompression: true,
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > cfg.Network.MaxRedirects {
				return ErrTooManyRedirects
			}
			if _, err := security.ValidateURL(req.URL.String()); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidRedirect, err)
			}
			return nil
		},
	}
	return &Client{
		httpClient: client,
		policy:     policy,
		limits:     cfg.Network,
		semaphore:  make(chan struct{}, cfg.Network.MaxConcurrent),
	}, nil
}

// Close releases idle connections held by the client.
func (c *Client) Close() error {
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
	return nil
}

// Get performs a GET request with the shared client.
func (c *Client) Get(ctx context.Context, rawURL string) (*Response, error) {
	return c.Do(ctx, Request{Method: http.MethodGet, URL: rawURL})
}

// Do performs a bounded HTTP request. It honors context cancellation, a
// per-request timeout, offline mode, private-network blocking, redirect limits,
// concurrency limits, response byte limits and decompression expansion limits.
func (c *Client) Do(ctx context.Context, request Request) (*Response, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: nil context", ErrInvalidRequest)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.policy.CheckOffline(); err != nil {
		return nil, err
	}
	parsed, err := security.ValidateURL(request.URL)
	if err != nil {
		return nil, err
	}
	method := request.Method
	if method == "" {
		method = http.MethodGet
	}
	if request.Body != nil && len(request.Body) == 0 {
		request.Body = nil
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if timeout := c.limits.Timeout.Duration(); timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	httpReq, err := http.NewRequestWithContext(reqCtx, method, parsed.String(), bytes.NewReader(request.Body))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	for key, values := range request.Headers {
		for _, value := range values {
			httpReq.Header.Add(key, value)
		}
	}
	if _, ok := httpReq.Header["Accept-Encoding"]; !ok {
		httpReq.Header.Set("Accept-Encoding", "gzip")
	}

	select {
	case c.semaphore <- struct{}{}:
		defer func() { <-c.semaphore }()
	case <-reqCtx.Done():
		return nil, normalizeTransportError(reqCtx.Err())
	}

	start := time.Now()
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, normalizeTransportError(err)
	}
	defer resp.Body.Close()

	if resp.ContentLength > c.limits.MaxResponseBytes {
		return nil, fmt.Errorf("%w: content length %d exceeds %d", ErrResponseTooLarge, resp.ContentLength, c.limits.MaxResponseBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limitPlusOne(c.limits.MaxResponseBytes)))
	if err != nil {
		return nil, normalizeTransportError(err)
	}
	if int64(len(raw)) > c.limits.MaxResponseBytes {
		return nil, fmt.Errorf("%w: maximum %d bytes", ErrResponseTooLarge, c.limits.MaxResponseBytes)
	}

	body, err := decodeBody(raw, resp.Header.Get("Content-Encoding"), c.limits.MaxDecompressedBytes)
	if err != nil {
		return nil, err
	}

	return &Response{
		StatusCode: resp.StatusCode,
		Headers:    resp.Header.Clone(),
		Body:       body,
		URL:        resp.Request.URL.String(),
		Duration:   time.Since(start),
	}, nil
}

func normalizeTransportError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("request timed out: %w", err)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("request canceled: %w", err)
	}
	// Preserve wrapped sentinel errors from the redirect policy while keeping
	// the underlying transport detail available to callers.
	return err
}

func limitPlusOne(maxBytes int64) int64 {
	if maxBytes == math.MaxInt64 {
		return maxBytes
	}
	return maxBytes + 1
}

func decodeBody(raw []byte, encoding string, maxDecompressed int64) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	encoding = strings.ToLower(strings.TrimSpace(encoding))
	switch encoding {
	case "", "identity":
		return raw, nil
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDecodeResponse, err)
		}
		defer reader.Close()
		decoded, err := io.ReadAll(io.LimitReader(reader, limitPlusOne(maxDecompressed)))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDecodeResponse, err)
		}
		if int64(len(decoded)) > maxDecompressed {
			return nil, fmt.Errorf("%w: maximum %d bytes", ErrDecompressedTooLarge, maxDecompressed)
		}
		return decoded, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedEncoding, encoding)
	}
}
