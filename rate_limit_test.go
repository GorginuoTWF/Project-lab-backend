package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRateLimiter_AllowsUpToLimitThenRejects is the "срабатывание"
// (triggering) half of the Этап 6 requirement: the (authRateLimitAttempts
// + 1)th attempt in a window must be rejected, with a positive
// retryAfter the caller can act on.
func TestRateLimiter_AllowsUpToLimitThenRejects(t *testing.T) {
	rl := newRateLimiter(3, time.Hour) // window long enough it can't elapse mid-test
	key := "203.0.113.7|someone@example.com"

	for i := 1; i <= 3; i++ {
		ok, _ := rl.allow(key)
		if !ok {
			t.Fatalf("attempt %d/3: expected allowed, got rejected", i)
		}
	}

	ok, retryAfter := rl.allow(key)
	if ok {
		t.Error("4th attempt within the window should have been rejected")
	}
	if retryAfter <= 0 {
		t.Errorf("retryAfter = %v, want a positive duration", retryAfter)
	}
}

// TestRateLimiter_WindowResetsAfterItElapses is the "сброс окна" (window
// reset) half: once the window has genuinely elapsed, the same key must
// be allowed again — this is what stops the limiter from being a
// permanent lockout.
func TestRateLimiter_WindowResetsAfterItElapses(t *testing.T) {
	rl := newRateLimiter(1, 40*time.Millisecond)
	key := "203.0.113.7|someone@example.com"

	if ok, _ := rl.allow(key); !ok {
		t.Fatal("first attempt should be allowed")
	}
	if ok, _ := rl.allow(key); ok {
		t.Fatal("second attempt within the same window should be rejected")
	}

	time.Sleep(60 * time.Millisecond)

	if ok, _ := rl.allow(key); !ok {
		t.Error("attempt after the window elapsed should be allowed again — the window did not reset")
	}
}

// Two different (IP, email) pairs must not share a budget — otherwise a
// single popular target email would lock out everyone regardless of IP,
// or a single busy IP would lock out every email it ever tried.
func TestRateLimiter_DifferentKeysAreIndependent(t *testing.T) {
	rl := newRateLimiter(1, time.Hour)
	if ok, _ := rl.allow("keyA"); !ok {
		t.Fatal("keyA's first attempt should be allowed")
	}
	if ok, _ := rl.allow("keyA"); ok {
		t.Fatal("keyA's second attempt should be rejected")
	}
	if ok, _ := rl.allow("keyB"); !ok {
		t.Error("keyB should be unaffected by keyA reaching its limit")
	}
}

func TestAuthRateLimitKey_CaseAndWhitespaceInsensitiveOnEmail(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "198.51.100.5:54321"

	a := authRateLimitKey(req, "Person@Example.com")
	b := authRateLimitKey(req, "  person@example.com  ")
	if a != b {
		t.Errorf("keys should be case/whitespace-insensitive on email: %q != %q", a, b)
	}
}

// TestCheckAuthRateLimit_Sends429WithRetryAfter proves the HTTP-facing
// wrapper actually produces what the task asked for: a 429 with a
// Retry-After header, not just an internal bool.
func TestCheckAuthRateLimit_Sends429WithRetryAfter(t *testing.T) {
	// A fresh, distinctive key so this doesn't collide with anything else
	// that might touch the shared global authRateLimiter in the same test
	// binary run.
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "192.0.2.99:12345"
	email := "rate-limit-http-test@example.com"

	for i := 1; i <= authRateLimitAttempts; i++ {
		rec := httptest.NewRecorder()
		if !checkAuthRateLimit(rec, req, email) {
			t.Fatalf("attempt %d/%d: expected to be allowed", i, authRateLimitAttempts)
		}
	}

	rec := httptest.NewRecorder()
	allowed := checkAuthRateLimit(rec, req, email)
	if allowed {
		t.Fatal("attempt beyond the limit should have been rejected")
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header must be set on a 429 response")
	}
}

// TestLoginUser_RateLimitedAfterTooManyAttempts is the end-to-end proof:
// hammering the real POST /api/login handler with a bad password for a
// nonexistent account eventually gets 429, not just 401 forever — the
// wiring in loginUser itself, not only the underlying limiter type.
// Needs a real DB connection (loginUser queries it directly) — skips
// gracefully via testDB when Postgres isn't reachable, same as the other
// DB-integration tests in this package.
func TestLoginUser_RateLimitedAfterTooManyAttempts(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	makeReq := func() *http.Request {
		body := `{"email":"rate-limit-e2e-test@example.com","password":"wrong"}`
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
		req.RemoteAddr = "192.0.2.100:9999"
		req.Header.Set("Content-Type", "application/json")
		return req
	}

	var got429 bool
	for i := 1; i <= authRateLimitAttempts+2; i++ {
		rec := httptest.NewRecorder()
		loginUser(rec, makeReq())
		if rec.Code == http.StatusTooManyRequests {
			got429 = true
			var body map[string]any
			_ = json.NewDecoder(rec.Body).Decode(&body) // best-effort; plain-text error body is fine too
			if rec.Header().Get("Retry-After") == "" {
				t.Error("429 from loginUser must carry a Retry-After header")
			}
			break
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401 (bad credentials) or eventually 429", i, rec.Code)
		}
	}
	if !got429 {
		t.Errorf("expected a 429 within %d attempts, never got one", authRateLimitAttempts+2)
	}
}
