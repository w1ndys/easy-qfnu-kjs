package api

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"
)

func TestPublicRateLimitBurstAndRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	limiter := newPublicRateLimiter(PublicRateLimitConfig{PerMinute: 60, Burst: 2}, func() time.Time { return now })
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := func(remote string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/context", nil)
		r.RemoteAddr = remote
		handler.ServeHTTP(w, r)
		return w
	}
	for range 2 {
		if w := request("203.0.113.5:12345"); w.Code != http.StatusNoContent {
			t.Fatalf("burst request status = %d", w.Code)
		}
	}
	w := request("203.0.113.5:12345")
	body, _ := readResponse(t, w, http.StatusTooManyRequests)
	problem, _ := body["error"].(map[string]any)
	retryAfter, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 || problem["code"] != string(RateLimited) {
		t.Fatalf("rate limited response = %v, Retry-After = %q", body, w.Header().Get("Retry-After"))
	}
	if w := request("203.0.113.6:12345"); w.Code != http.StatusNoContent {
		t.Fatalf("another client was limited: %d", w.Code)
	}
	now = now.Add(time.Second)
	if w := request("203.0.113.5:12345"); w.Code != http.StatusNoContent {
		t.Fatalf("client was not allowed after retry interval: %d", w.Code)
	}
}

func TestPublicRateLimitTrustedProxy(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	limiter := newPublicRateLimiter(PublicRateLimitConfig{
		PerMinute:      60,
		Burst:          1,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("10.0.0.0/8")},
	}, func() time.Time { return now })
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := func(remote, forwarded, realIP string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/context", nil)
		r.RemoteAddr = remote
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		if realIP != "" {
			r.Header.Set("X-Real-IP", realIP)
		}
		handler.ServeHTTP(w, r)
		return w.Code
	}

	// An untrusted peer cannot rotate its bucket with forwarded headers.
	if code := request("203.0.113.10:1234", "198.51.100.1", ""); code != http.StatusNoContent {
		t.Fatalf("first untrusted request = %d", code)
	}
	if code := request("203.0.113.10:1234", "198.51.100.2", "198.51.100.3"); code != http.StatusTooManyRequests {
		t.Fatalf("spoofed forwarded header bypassed limit: %d", code)
	}

	// A trusted proxy can supply distinct client addresses.
	if code := request("127.0.0.1:1234", "198.51.100.1", ""); code != http.StatusNoContent {
		t.Fatalf("trusted proxy first client = %d", code)
	}
	if code := request("127.0.0.1:1234", "198.51.100.1", ""); code != http.StatusTooManyRequests {
		t.Fatalf("trusted proxy client was not limited: %d", code)
	}
	if code := request("127.0.0.1:1234", "198.51.100.2", ""); code != http.StatusNoContent {
		t.Fatalf("trusted proxy second client = %d", code)
	}

	// Walk the forwarded chain right to left, skipping additional trusted proxies.
	if code := request("127.0.0.1:1234", "203.0.113.7, 10.0.0.5", ""); code != http.StatusNoContent {
		t.Fatalf("forwarded chain first request = %d", code)
	}
	if code := request("127.0.0.1:1234", "1.2.3.4, 203.0.113.7", ""); code != http.StatusTooManyRequests {
		t.Fatalf("forwarded chain used a spoofed client address: %d", code)
	}
	if code := request("127.0.0.1:1234", "", "198.51.100.9"); code != http.StatusNoContent {
		t.Fatalf("X-Real-IP client = %d", code)
	}
	if code := request("127.0.0.1:1234", "", "198.51.100.9"); code != http.StatusTooManyRequests {
		t.Fatalf("X-Real-IP client was not limited: %d", code)
	}
}

func TestPublicRateLimitSkipsHealthAndCapsClients(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	limiter := newPublicRateLimiter(PublicRateLimitConfig{
		PerMinute: 60, Burst: 5, MaxClients: 2, IdleTTL: time.Minute,
	}, func() time.Time { return now })
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	serve := func(path, remote string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = remote
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for range 10 {
		if code := serve("/healthz", "203.0.113.20:1234"); code != http.StatusNoContent {
			t.Fatalf("health endpoint was limited: %d", code)
		}
	}
	if code := serve("/api/v1/context", "198.51.100.1:1"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	now = now.Add(30 * time.Second)
	if code := serve("/api/v1/context", "198.51.100.2:1"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	now = now.Add(45 * time.Second)
	if code := serve("/api/v1/context", "198.51.100.3:1"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	limiter.mu.Lock()
	_, firstExists := limiter.clients["198.51.100.1"]
	_, secondExists := limiter.clients["198.51.100.2"]
	_, thirdExists := limiter.clients["198.51.100.3"]
	count := len(limiter.clients)
	limiter.mu.Unlock()
	if firstExists || !secondExists || !thirdExists || count != 2 {
		t.Fatalf("idle cleanup failed: first=%v second=%v third=%v count=%d", firstExists, secondExists, thirdExists, count)
	}
	now = now.Add(10 * time.Second)
	if code := serve("/api/v1/context", "198.51.100.4:1"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	limiter.mu.Lock()
	count = len(limiter.clients)
	_, oldestExists := limiter.clients["198.51.100.2"]
	limiter.mu.Unlock()
	if count != 2 || oldestExists {
		t.Fatalf("capacity eviction failed: count=%d oldest=%v", count, oldestExists)
	}
}
