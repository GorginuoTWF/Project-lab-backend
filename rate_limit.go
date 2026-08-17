package main

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// authRateLimitAttempts/authRateLimitWindow are the Этап 6 security-
// review numbers: at most 5 attempts per (IP, email) pair in any 15-
// minute window, on both POST /api/login and POST /api/register — before
// this, both endpoints could be hit an unlimited number of times, making
// credential stuffing and password guessing free.
const (
	authRateLimitAttempts = 5
	authRateLimitWindow   = 15 * time.Minute
)

// rateLimitEntry tracks one key's attempt count within its current fixed
// window. Fixed-window, not sliding — a burst right at a window boundary
// could in principle allow close to 2x the limit in a short span, a
// known, accepted simplification for slowing down brute-force/credential-
// stuffing attempts (not a precise billing-grade quota system).
type rateLimitEntry struct {
	count       int
	windowStart time.Time
}

// rateLimiter is a plain in-memory limiter — map + mutex, standard
// library only, no external dependency. Stateless across process
// restarts (a redeploy resets everyone's counters), which is an accepted
// tradeoff for a single-instance prototype with no shared cache; a real
// multi-instance deployment would need this backed by something shared
// (e.g. Redis) instead.
type rateLimiter struct {
	mu       sync.Mutex
	attempts map[string]*rateLimitEntry
	limit    int
	window   time.Duration
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	rl := &rateLimiter{attempts: make(map[string]*rateLimitEntry), limit: limit, window: window}
	go rl.cleanupLoop()
	return rl
}

// allow reports whether the caller identified by key may proceed. Every
// call counts toward the limit — successful and failed attempts alike —
// so this can't be bypassed by an attacker who expects most guesses to
// fail anyway, and so it doubles as protection against email enumeration
// via response timing/behavior differences.
func (rl *rateLimiter) allow(key string) (ok bool, retryAfter time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	entry, exists := rl.attempts[key]
	if !exists || now.Sub(entry.windowStart) >= rl.window {
		rl.attempts[key] = &rateLimitEntry{count: 1, windowStart: now}
		return true, 0
	}
	entry.count++
	if entry.count > rl.limit {
		return false, rl.window - now.Sub(entry.windowStart)
	}
	return true, 0
}

// cleanupLoop periodically drops expired entries so a flood of distinct
// (IP, email) keys — e.g. an attacker cycling through many made-up
// emails — can't grow this map without bound. Runs for the lifetime of
// the process; there is exactly one rateLimiter (authRateLimiter) for
// the whole app, so this is not something that accumulates goroutines.
func (rl *rateLimiter) cleanupLoop() {
	ticker := time.NewTicker(rl.window)
	defer ticker.Stop()
	for range ticker.C {
		rl.mu.Lock()
		now := time.Now()
		for k, e := range rl.attempts {
			if now.Sub(e.windowStart) >= rl.window {
				delete(rl.attempts, k)
			}
		}
		rl.mu.Unlock()
	}
}

var authRateLimiter = newRateLimiter(authRateLimitAttempts, authRateLimitWindow)

// authRateLimitKey combines the caller's IP and the email they're
// attempting to authenticate/register as — per-IP alone would let one
// attacker with many IPs (or behind a shared NAT/VPN) spray many
// accounts unthrottled; per-email alone would let one IP be blocked by
// someone else deliberately hammering a third party's email. Combining
// both narrows the throttle to "this specific (attacker, target) pair",
// consistent with the task's own explicit key choice.
func authRateLimitKey(r *http.Request, email string) string {
	return clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(email))
}

// clientIP reads the connecting peer's address from r.RemoteAddr — NOT
// X-Forwarded-For or any other client-suppplied header, which would let
// a caller trivially claim to be a different IP and bypass this limiter
// entirely. This means the limiter is only accurate for direct
// connections; a real deployment behind a reverse proxy would need that
// proxy's trusted forwarded-for header parsed explicitly, which this
// prototype doesn't have (see docs/SECURITY_REVIEW.md).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// checkAuthRateLimit is the shared guard registerUser/loginUser both call
// first. Returns false (and has already written the 429 response) when
// the caller should be rejected; the handler must return immediately in
// that case.
func checkAuthRateLimit(w http.ResponseWriter, r *http.Request, email string) bool {
	ok, retryAfter := authRateLimiter.allow(authRateLimitKey(r, email))
	if ok {
		return true
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
	http.Error(w, "Too many attempts — please wait before trying again", http.StatusTooManyRequests)
	return false
}
