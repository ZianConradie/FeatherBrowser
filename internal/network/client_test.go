package network

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/security"
)

func testConfig() config.Config {
	cfg := config.Default()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Network.Timeout = config.Duration(2 * time.Second)
	cfg.Network.MaxResponseBytes = 1 << 20
	cfg.Network.MaxDecompressedBytes = 1 << 20
	cfg.Network.MaxRedirects = 2
	cfg.Network.MaxConcurrent = 4
	return cfg
}

func newTestClient(t *testing.T, cfg config.Config) *Client {
	t.Helper()
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestGetLocalSuccessAndPostRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			if string(body) != "payload" {
				t.Errorf("request body = %q, want payload", body)
			}
			if r.Header.Get("X-Test") != "yes" {
				t.Errorf("request header X-Test = %q, want yes", r.Header.Get("X-Test"))
			}
			w.Header().Set("X-Response", "ok")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("created"))
			return
		}
		w.Header().Set("X-Response", "ok")
		_, _ = w.Write([]byte("hello"))
	}))
	defer server.Close()

	client := newTestClient(t, testConfig())
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}
	if string(response.Body) != "hello" {
		t.Errorf("body = %q, want hello", response.Body)
	}
	if response.Headers.Get("X-Response") != "ok" {
		t.Errorf("response header missing")
	}
	if response.URL != server.URL+"/" && response.URL != server.URL {
		t.Errorf("response URL = %q, want %q", response.URL, server.URL)
	}
	if response.Duration < 0 {
		t.Errorf("response duration must not be negative")
	}

	request := Request{
		Method:  http.MethodPost,
		URL:     server.URL,
		Headers: http.Header{"X-Test": []string{"yes"}},
		Body:    []byte("payload"),
	}
	response, err = client.Do(context.Background(), request)
	if err != nil {
		t.Fatalf("Do(POST) error = %v", err)
	}
	if response.StatusCode != http.StatusCreated || string(response.Body) != "created" {
		t.Errorf("POST response = (%d, %q), want (201, created)", response.StatusCode, response.Body)
	}
}

func TestNon2xxReturnedAsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := newTestClient(t, testConfig())
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.StatusCode)
	}
}

func TestOfflineBlocksAllRequests(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("should not be reached"))
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Security.Offline = true
	client := newTestClient(t, cfg)

	_, err := client.Get(context.Background(), server.URL)
	if !errors.Is(err, security.ErrOffline) {
		t.Fatalf("offline Get error = %v, want ErrOffline", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("offline client made %d HTTP requests, want 0", hits.Load())
	}
}

func TestPrivateNetworkBlockedByDefault(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("should not be reached"))
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Security.AllowPrivateNetwork = false
	client := newTestClient(t, cfg)

	_, err := client.Get(context.Background(), server.URL)
	if !errors.Is(err, security.ErrBlockedPrivateNetwork) {
		t.Fatalf("private-network Get error = %v, want ErrBlockedPrivateNetwork", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked client made %d HTTP requests, want 0", hits.Load())
	}
}

func TestTLSVerificationAndCustomCA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secure"))
	}))
	defer server.Close()

	cfg := testConfig()
	client := newTestClient(t, cfg)
	if _, err := client.Get(context.Background(), server.URL); err == nil {
		t.Fatalf("self-signed TLS server accepted without configured CA")
	}

	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(caFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Security.TLSCAFile = caFile
	client = newTestClient(t, cfg)
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get() with configured CA error = %v", err)
	}
	if string(response.Body) != "secure" {
		t.Fatalf("body = %q, want secure", response.Body)
	}
}

func TestResponseSizeLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chunked" {
			w.(http.Flusher).Flush()
		}
		_, _ = w.Write(bytes.Repeat([]byte("a"), 64))
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Network.MaxResponseBytes = 16
	client := newTestClient(t, cfg)
	for _, path := range []string{"/", "/chunked"} {
		_, err := client.Get(context.Background(), server.URL+path)
		if !errors.Is(err, ErrResponseTooLarge) {
			t.Errorf("Get(%s) error = %v, want ErrResponseTooLarge", path, err)
		}
	}
}

func TestDecompressionLimitsAndEncodings(t *testing.T) {
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(bytes.Repeat([]byte("a"), 5000)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(compressed.Bytes())
		case "/gzip-small":
			w.Header().Set("Content-Encoding", "gzip")
			var small bytes.Buffer
			smallWriter := gzip.NewWriter(&small)
			_, _ = smallWriter.Write([]byte("small gzip"))
			_ = smallWriter.Close()
			_, _ = w.Write(small.Bytes())
		case "/bad-gzip":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write([]byte("not gzip"))
		case "/empty-gzip":
			w.Header().Set("Content-Encoding", "gzip")
		case "/unsupported":
			w.Header().Set("Content-Encoding", "br")
			_, _ = w.Write([]byte("encoded"))
		}
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Network.MaxDecompressedBytes = 100
	client := newTestClient(t, cfg)
	if _, err := client.Get(context.Background(), server.URL+"/gzip"); !errors.Is(err, ErrDecompressedTooLarge) {
		t.Fatalf("gzip bomb error = %v, want ErrDecompressedTooLarge", err)
	}

	cfg.Network.MaxDecompressedBytes = 1 << 20
	client = newTestClient(t, cfg)
	response, err := client.Get(context.Background(), server.URL+"/gzip-small")
	if err != nil {
		t.Fatalf("small gzip error = %v", err)
	}
	if string(response.Body) != "small gzip" {
		t.Fatalf("decoded gzip body = %q", response.Body)
	}
	response, err = client.Get(context.Background(), server.URL+"/empty-gzip")
	if err != nil {
		t.Fatalf("empty gzip body error = %v", err)
	}
	if len(response.Body) != 0 {
		t.Fatalf("empty gzip body = %q, want empty", response.Body)
	}
	if _, err := client.Get(context.Background(), server.URL+"/bad-gzip"); !errors.Is(err, ErrDecodeResponse) {
		t.Fatalf("malformed gzip error = %v, want ErrDecodeResponse", err)
	}
	if _, err := client.Get(context.Background(), server.URL+"/unsupported"); !errors.Is(err, ErrUnsupportedEncoding) {
		t.Fatalf("unsupported encoding error = %v, want ErrUnsupportedEncoding", err)
	}
}

func TestMaximumInt64LimitsDoNotOverflow(t *testing.T) {
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gzip" {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(compressed.Bytes())
			return
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Network.MaxResponseBytes = math.MaxInt64
	cfg.Network.MaxDecompressedBytes = math.MaxInt64
	client := newTestClient(t, cfg)
	for _, path := range []string{"/", "/gzip"} {
		response, err := client.Get(context.Background(), server.URL+path)
		if err != nil {
			t.Fatalf("Get(%s) error = %v", path, err)
		}
		if string(response.Body) != "hello" {
			t.Fatalf("Get(%s) body = %q, want hello", path, response.Body)
		}
	}
}

func TestCloseReleasesIdleConnections(t *testing.T) {
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	}
	server.Start()
	defer server.Close()

	client := newTestClient(t, testConfig())
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if string(response.Body) != "ok" {
		t.Fatalf("body = %q, want ok", response.Body)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close() did not release the idle connection")
	}
}

type blockingRoundTripper struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (rt *blockingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.calls.Add(1) == 1 {
		close(rt.started)
		<-rt.release
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("ok")),
		Request:    req,
	}, nil
}

func TestTimeoutCoversSemaphoreWait(t *testing.T) {
	cfg := testConfig()
	cfg.Network.MaxConcurrent = 1
	cfg.Network.Timeout = config.Duration(150 * time.Millisecond)
	client := newTestClient(t, cfg)
	rt := &blockingRoundTripper{started: make(chan struct{}), release: make(chan struct{})}
	client.httpClient.Transport = rt
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(rt.release) }) }
	defer release()

	firstDone := make(chan error, 1)
	go func() {
		_, err := client.Get(context.Background(), "https://example.com/")
		firstDone <- err
	}()
	select {
	case <-rt.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not start")
	}

	secondDone := make(chan error, 1)
	go func() {
		_, err := client.Get(context.Background(), "https://example.com/")
		secondDone <- err
	}()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("queued request error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued request did not time out while waiting for the concurrency slot")
	}

	release()
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not finish after release")
	}
}

func TestRedirectLimitsAndValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/one":
			http.Redirect(w, r, "/two", http.StatusFound)
		case "/two":
			http.Redirect(w, r, "/three", http.StatusFound)
		case "/three":
			_, _ = w.Write([]byte("done"))
		case "/bad":
			w.Header().Set("Location", "ftp://example.com/file")
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Network.MaxRedirects = 1
	client := newTestClient(t, cfg)
	if _, err := client.Get(context.Background(), server.URL+"/one"); !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("redirect limit error = %v, want ErrTooManyRedirects", err)
	}
	if _, err := client.Get(context.Background(), server.URL+"/bad"); !errors.Is(err, ErrInvalidRedirect) {
		t.Fatalf("invalid redirect error = %v, want ErrInvalidRedirect", err)
	}

	cfg.Network.MaxRedirects = 2
	client = newTestClient(t, cfg)
	response, err := client.Get(context.Background(), server.URL+"/one")
	if err != nil {
		t.Fatalf("allowed redirects error = %v", err)
	}
	if string(response.Body) != "done" {
		t.Fatalf("redirect final body = %q, want done", response.Body)
	}
	if !strings.HasSuffix(response.URL, "/three") {
		t.Fatalf("final URL = %q, want /three", response.URL)
	}
}

func TestCancellationTimeoutAndNilContext(t *testing.T) {
	var hits atomic.Int32
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	client := newTestClient(t, testConfig())
	if _, err := client.Do(nil, Request{URL: server.URL}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("nil context error = %v, want ErrInvalidRequest", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Get(canceledCtx, server.URL); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled Get error = %v, want context.Canceled", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("pre-canceled request reached server %d times", hits.Load())
	}

	inFlightCtx, cancelInFlight := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := client.Get(inFlightCtx, server.URL)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive in-flight request")
	}
	cancelInFlight()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("in-flight cancellation error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled request did not return")
	}

	cfg := testConfig()
	cfg.Network.Timeout = config.Duration(100 * time.Millisecond)
	timeoutClient := newTestClient(t, cfg)
	if _, err := timeoutClient.Get(context.Background(), server.URL); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v, want context.DeadlineExceeded", err)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	var hits atomic.Int32
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			close(firstStarted)
			<-release
		} else {
			close(secondStarted)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	cfg := testConfig()
	cfg.Network.MaxConcurrent = 1
	client := newTestClient(t, cfg)

	firstDone := make(chan error, 1)
	go func() {
		_, err := client.Get(context.Background(), server.URL)
		firstDone <- err
	}()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not start")
	}

	secondDone := make(chan error, 1)
	go func() {
		_, err := client.Get(context.Background(), server.URL)
		secondDone <- err
	}()
	select {
	case <-secondStarted:
		t.Fatal("second request bypassed concurrency limit")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first request error = %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second request error = %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("server hits = %d, want 2", hits.Load())
	}
}

func TestBoundedRetriesAndRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		switch r.URL.Path {
		case "/retry-503":
			if n == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("ok"))
		case "/retry-429-zero":
			if n == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte("ok"))
		case "/always-503":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/huge-retry-after":
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/wait-cancel":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			select {
			case started <- struct{}{}:
			default:
			}
		case "/read-only-post":
			if n == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := newTestClient(t, testConfig())
	response, err := client.Get(context.Background(), server.URL+"/retry-503")
	if err != nil || response.StatusCode != http.StatusOK || attempts.Load() != 2 {
		t.Fatalf("GET 503 retry = (%+v, %v), attempts=%d, want 200 after 2", response, err, attempts.Load())
	}

	attempts.Store(0)
	response, err = client.Get(context.Background(), server.URL+"/retry-429-zero")
	if err != nil || response.StatusCode != http.StatusOK || attempts.Load() != 2 {
		t.Fatalf("GET 429 Retry-After 0 = (%+v, %v), attempts=%d, want 200 after 2", response, err, attempts.Load())
	}

	attempts.Store(0)
	response, err = client.Get(context.Background(), server.URL+"/always-503")
	if err != nil || response.StatusCode != http.StatusServiceUnavailable || attempts.Load() != maxNetworkAttempts {
		t.Fatalf("GET persistent 503 = (%+v, %v), attempts=%d, want max %d", response, err, attempts.Load(), maxNetworkAttempts)
	}

	attempts.Store(0)
	begin := time.Now()
	// Use a separate client so the intentionally huge Retry-After does not put
	// the shared test host into a long-lived cooldown for later cases.
	hugeClient := newTestClient(t, testConfig())
	response, err = hugeClient.Get(context.Background(), server.URL+"/huge-retry-after")
	if err != nil || response.StatusCode != http.StatusTooManyRequests || attempts.Load() != 1 {
		t.Fatalf("GET huge Retry-After = (%+v, %v), attempts=%d, want immediate single 429", response, err, attempts.Load())
	}
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("huge Retry-After blocked for %v", elapsed)
	}
	if _, err := hugeClient.Get(context.Background(), server.URL+"/retry-503"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("post-cooldown request error = %v, want ErrRateLimited", err)
	}

	attempts.Store(0)
	request := Request{Method: http.MethodPost, URL: server.URL + "/always-503", Body: []byte("state")}
	response, err = client.Do(context.Background(), request)
	if err != nil || response.StatusCode != http.StatusServiceUnavailable || attempts.Load() != 1 {
		t.Fatalf("state-changing POST retried: (%+v, %v), attempts=%d", response, err, attempts.Load())
	}

	attempts.Store(0)
	request = Request{Method: http.MethodPost, URL: server.URL + "/read-only-post", Body: []byte("search"), ReadOnly: true}
	response, err = client.Do(context.Background(), request)
	if err != nil || response.StatusCode != http.StatusOK || attempts.Load() != 2 {
		t.Fatalf("read-only POST retry = (%+v, %v), attempts=%d, want 200 after 2", response, err, attempts.Load())
	}

	attempts.Store(0)
	response, err = client.Get(context.Background(), server.URL+"/not-found")
	if err != nil || response.StatusCode != http.StatusNotFound || attempts.Load() != 1 {
		t.Fatalf("404 retry = (%+v, %v), attempts=%d, want single 404", response, err, attempts.Load())
	}

	castCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := client.Get(castCtx, server.URL+"/wait-cancel")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive Retry-After request")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation during Retry-After wait = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not stop during Retry-After wait")
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{"", 0, false},
		{"-1", 0, false},
		{"bogus", 0, false},
		{"0", 0, true},
		{"3", 3 * time.Second, true},
		{now.Add(2 * time.Second).Format(http.TimeFormat), 2 * time.Second, true},
		{now.Add(-time.Minute).Format(http.TimeFormat), 0, true},
		{"9999999999999999999", maxRetryAfterWait + time.Second, true},
	}
	for _, tc := range cases {
		got, ok := parseRetryAfter(tc.value, now)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseRetryAfter(%q) = (%v, %v), want (%v, %v)", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMalformedRequests(t *testing.T) {
	client := newTestClient(t, testConfig())
	if _, err := client.Get(context.Background(), "ftp://example.com/file"); !errors.Is(err, security.ErrInvalidURL) {
		t.Fatalf("unsupported scheme error = %v, want ErrInvalidURL", err)
	}
	if _, err := client.Get(context.Background(), ""); !errors.Is(err, security.ErrInvalidURL) {
		t.Fatalf("empty URL error = %v, want ErrInvalidURL", err)
	}
	if _, err := client.Do(context.Background(), Request{Method: "BAD METHOD", URL: "http://example.com"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid method error = %v, want ErrInvalidRequest", err)
	}
}
