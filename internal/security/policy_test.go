package security

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsBlockedIP(t *testing.T) {
	tests := []struct {
		address string
		blocked bool
	}{
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"2606:4700:4700::1111", false},
		{"127.0.0.1", true},
		{"::1", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"192.168.1.1", true},
		{"fc00::1", true},
		{"169.254.1.1", true},
		{"fe80::1", true},
		{"0.0.0.0", true},
		{"::", true},
		{"224.0.0.1", true},
		{"0.1.2.3", true},
		{"100.64.0.1", true},
		{"192.0.2.1", true},
		{"192.88.99.1", true},
		{"198.18.0.1", true},
		{"100::1", true},
		{"64:ff9b::7f00:1", true},
		{"64:ff9b:1::1", true},
		{"2001::1", true},
		{"2001:2::1", true},
		{"2001:10::1", true},
		{"2001:20::1", true},
		{"2002:7f00:1::", true},
		{"2001:db8::1", true},
		{"2001:4860:4860::8888", false},
		{"::ffff:127.0.0.1", true},
		{"::ffff:8.8.8.8", false},
	}
	for _, tt := range tests {
		addr := netip.MustParseAddr(tt.address)
		if got := IsBlockedIP(addr); got != tt.blocked {
			t.Errorf("IsBlockedIP(%s) = %v, want %v", tt.address, got, tt.blocked)
		}
	}
	if !IsBlockedIP(netip.Addr{}) {
		t.Errorf("invalid address must be blocked")
	}
}

func TestValidateURL(t *testing.T) {
	valid := []struct {
		input string
		want  string
	}{
		{"HTTP://EXAMPLE.COM:8080/Path?Q=1#Frag", "http://example.com:8080/Path?Q=1#Frag"},
		{"https://example.com", "https://example.com"},
		{"http://[::1]:8080/a", "http://[::1]:8080/a"},
	}
	for _, tt := range valid {
		got, err := ValidateURL(tt.input)
		if err != nil {
			t.Errorf("ValidateURL(%q) error = %v", tt.input, err)
			continue
		}
		if got.String() != tt.want {
			t.Errorf("ValidateURL(%q) = %q, want %q", tt.input, got.String(), tt.want)
		}
	}

	invalid := []string{
		"",
		" https://example.com",
		"https://example.com ",
		"ftp://example.com/file",
		"file:///etc/passwd",
		"http:opaque",
		"http:///missing-host",
		"http://example.com:99999/",
		"http://example.com:abc/",
		"http://exa mple.com/",
		"://bad",
	}
	for _, input := range invalid {
		if got, err := ValidateURL(input); err == nil {
			t.Errorf("ValidateURL(%q) succeeded with %v, want error", input, got)
		} else if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("ValidateURL(%q) error = %v, want ErrInvalidURL", input, err)
		}
	}
}

func TestOfflineCheck(t *testing.T) {
	if err := (Policy{}).CheckOffline(); err != nil {
		t.Fatalf("default policy offline check = %v, want nil", err)
	}
	if err := (Policy{Offline: true}).CheckOffline(); !errors.Is(err, ErrOffline) {
		t.Fatalf("offline policy check = %v, want ErrOffline", err)
	}
}

func TestTLSConfig(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	cfg, err := (Policy{}).TLSConfig()
	if err != nil {
		t.Fatalf("default TLSConfig error = %v", err)
	}
	if cfg.InsecureSkipVerify {
		t.Fatalf("TLS verification must be enabled by default")
	}
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLS min version = %v, want TLS 1.2", cfg.MinVersion)
	}
	if cfg.RootCAs != nil {
		t.Fatalf("default TLS config should use system roots")
	}

	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(caFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = (Policy{TLSCAFile: caFile}).TLSConfig()
	if err != nil {
		t.Fatalf("custom CA TLSConfig error = %v", err)
	}
	if cfg.RootCAs == nil {
		t.Fatalf("custom CA TLS config missing root pool")
	}

	if _, err := (Policy{TLSCAFile: filepath.Join(dir, "missing.pem")}).TLSConfig(); !errors.Is(err, ErrInvalidTLS) {
		t.Fatalf("missing CA error = %v, want ErrInvalidTLS", err)
	}
	badCA := filepath.Join(dir, "bad.pem")
	if err := os.WriteFile(badCA, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (Policy{TLSCAFile: badCA}).TLSConfig(); !errors.Is(err, ErrInvalidTLS) {
		t.Fatalf("invalid CA error = %v, want ErrInvalidTLS", err)
	}
	overSizedCA := filepath.Join(dir, "large.pem")
	if err := os.WriteFile(overSizedCA, bytes.Repeat([]byte("a"), maxCAFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (Policy{TLSCAFile: overSizedCA}).TLSConfig(); !errors.Is(err, ErrInvalidTLS) {
		t.Fatalf("oversized CA error = %v, want ErrInvalidTLS", err)
	}
}

func TestDialContextOfflineAndPrivate(t *testing.T) {
	if _, err := (Policy{Offline: true}).DialContext(context.Background(), "tcp", "nonexistent.invalid:80"); !errors.Is(err, ErrOffline) {
		t.Fatalf("offline dial error = %v, want ErrOffline", err)
	}
	if _, err := (Policy{}).DialContext(context.Background(), "tcp", "127.0.0.1:80"); !errors.Is(err, ErrBlockedPrivateNetwork) {
		t.Fatalf("literal loopback dial error = %v, want ErrBlockedPrivateNetwork", err)
	}
	if _, err := (Policy{}).DialContext(context.Background(), "tcp", "10.1.2.3:443"); !errors.Is(err, ErrBlockedPrivateNetwork) {
		t.Fatalf("private dial error = %v, want ErrBlockedPrivateNetwork", err)
	}
	if _, err := (Policy{}).DialContext(context.Background(), "tcp", "localhost:80"); !errors.Is(err, ErrBlockedPrivateNetwork) {
		t.Fatalf("localhost dial error = %v, want ErrBlockedPrivateNetwork", err)
	}
}

func TestDialContextHonorsCancellationAndRejectsInvalidAddress(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, address := range []string{"127.0.0.1:80", "nonexistent.invalid:80"} {
		if _, err := (Policy{}).DialContext(canceled, "tcp", address); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled dial(%q) error = %v, want context.Canceled", address, err)
		}
	}

	policy := Policy{AllowPrivateNetwork: true}
	if _, err := policy.DialContext(context.Background(), "udp", "127.0.0.1:80"); !errors.Is(err, ErrInvalidAddress) {
		t.Fatalf("unsupported network error = %v, want ErrInvalidAddress", err)
	}
	for _, address := range []string{"127.0.0.1:0", "127.0.0.1:99999", "127.0.0.1:abc", "missing-port", ":80", "127.0.0.1:"} {
		if _, err := policy.DialContext(context.Background(), "tcp", address); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("invalid address %q error = %v, want ErrInvalidAddress", address, err)
		}
	}
}

func TestDialContextTrustedLocalConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- conn
		}
	}()

	conn, err := (Policy{AllowPrivateNetwork: true}).DialContext(context.Background(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("trusted local dial error = %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Errorf("close dialed connection: %v", err)
	}
	select {
	case serverConn := <-accepted:
		_ = serverConn.Close()
	case <-time.After(2 * time.Second):
		t.Fatalf("listener did not accept connection")
	}
}

func FuzzValidateURL(f *testing.F) {
	seeds := []string{
		"https://example.com/path?q=1#frag",
		"http://127.0.0.1:8080/",
		"ftp://example.com/file",
		"",
		"http://[::1]/",
		"http://example.com:99999/",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		parsed, err := ValidateURL(raw)
		if err != nil {
			return
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			t.Fatalf("ValidateURL returned unexpected scheme %q", parsed.Scheme)
		}
		if parsed.Hostname() == "" {
			t.Fatalf("ValidateURL returned empty host for %q", raw)
		}
	})
}
