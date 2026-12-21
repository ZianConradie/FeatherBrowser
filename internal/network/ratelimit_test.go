package network

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDomainLimiterAdaptiveCooldownAndReset(t *testing.T) {
	limiter := newDomainLimiter()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	if delay := limiter.delay("example.com", now); delay != 0 {
		t.Fatalf("initial delay = %v, want 0", delay)
	}

	limiter.observe("example.com", http.StatusTooManyRequests, 0, now)
	if delay := limiter.delay("example.com", now); delay != domainPenaltyBase {
		t.Fatalf("first penalty delay = %v, want %v", delay, domainPenaltyBase)
	}
	if delay := limiter.delay("other.example", now); delay != 0 {
		t.Fatalf("unrelated host delay = %v, want 0", delay)
	}

	later := now.Add(domainPenaltyBase / 2)
	if delay := limiter.delay("example.com", later); delay != domainPenaltyBase/2 {
		t.Fatalf("partial cooldown delay = %v, want %v", delay, domainPenaltyBase/2)
	}

	// A second signal doubles the penalty, and a server Retry-After longer than
	// the penalty takes precedence.
	limiter.observe("example.com", http.StatusTooManyRequests, 0, later)
	wantSecond := 2 * domainPenaltyBase
	if delay := limiter.delay("example.com", later); delay != wantSecond {
		t.Fatalf("second penalty delay = %v, want %v", delay, wantSecond)
	}
	limiter.observe("example.com", http.StatusServiceUnavailable, 3*time.Second, later)
	if delay := limiter.delay("example.com", later); delay != 3*time.Second {
		t.Fatalf("Retry-After delay = %v, want 3s", delay)
	}

	// Success clears the cooldown.
	limiter.observe("example.com", http.StatusOK, 0, later.Add(3*time.Second))
	if delay := limiter.delay("example.com", later.Add(3*time.Second)); delay != 0 {
		t.Fatalf("post-success delay = %v, want 0", delay)
	}

	// A non-429 failure without Retry-After does not create a cooldown.
	limiter.observe("example.com", http.StatusBadGateway, 0, now)
	if delay := limiter.delay("example.com", now); delay != 0 {
		t.Fatalf("plain 502 delay = %v, want 0", delay)
	}
}

func TestDomainLimiterBoundsStateAndDecays(t *testing.T) {
	limiter := newDomainLimiter()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for i := 0; i < maxDomainStates+10; i++ {
		limiter.observe("host"+time.Duration(i).String(), http.StatusTooManyRequests, 0, now)
	}
	if len(limiter.states) > maxDomainStates {
		t.Fatalf("limiter states = %d, want <= %d", len(limiter.states), maxDomainStates)
	}
	// After every cooldown expires, new observations and reads stay bounded.
	expired := now.Add(domainPenaltyMax + time.Second)
	limiter.observe("fresh.example", http.StatusTooManyRequests, 0, expired)
	if len(limiter.states) > maxDomainStates {
		t.Fatalf("limiter states after expiry = %d, want <= %d", len(limiter.states), maxDomainStates)
	}
}

func TestDomainCooldownFailsFastWithoutContactingServer(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	client := newTestClient(t, testConfig())
	response, err := client.Get(context.Background(), server.URL)
	if err != nil || response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("first request = (%+v, %v), want 429", response, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("first request count = %d, want 1", requests.Load())
	}
	if _, err := client.Get(context.Background(), server.URL); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("cooldown request error = %v, want ErrRateLimited", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("cooldown request reached server: count = %d, want 1", requests.Load())
	}

	// A canceled context waiting on a cooldown returns the context error.
	limiterClient := newTestClient(t, testConfig())
	limiterClient.domains.observe("cooldown.example", http.StatusTooManyRequests, time.Second, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := limiterClient.Get(ctx, "http://cooldown.example/"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cooldown wait error = %v, want context.Canceled", err)
	}
}
