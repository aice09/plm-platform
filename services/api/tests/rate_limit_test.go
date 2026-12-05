package tests

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"testing"

	transport "github.com/aice09/plm-platform/services/api/internal/transport/http"
)

// limitedEnv serves the same application behind a rate limiter. The rate is far too low to refill during
// a test, so the burst decides every outcome.
func limitedEnv(t *testing.T, e *env, burst int) *env {
	t.Helper()
	lim := transport.NewRateLimiter(0.001, burst)
	cursors, _ := transport.NewCursorCodec("postgres://plm:test-only@localhost/plm")
	srv := httptest.NewServer(e.app.HTTPHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), e.auth, lim, cursors))
	t.Cleanup(srv.Close)
	limited := *e
	limited.srv = srv
	return &limited
}

// SEC-15: an authenticated request over its subject's limit answers 429 rate_limited with Retry-After.
func TestRateLimitAnswers429WithRetryAfterPerSubject(t *testing.T) {
	e := limitedEnv(t, setup(t), 2)
	alice := e.token("alice", nil)
	e.must(e.do(alice, "GET", "/v1/me", nil), 200)
	e.must(e.do(alice, "GET", "/v1/me", nil), 200)
	r := e.must(e.do(alice, "GET", "/v1/me", nil), 429)
	if errCode(r) != "rate_limited" {
		t.Fatalf("code: want rate_limited, got %q", errCode(r))
	}
	secs, err := strconv.Atoi(r.header.Get("Retry-After"))
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After: want whole seconds of at least 1, got %q", r.header.Get("Retry-After"))
	}
}

// SEC-15: the limit is per subject, so one busy user does not block another.
func TestRateLimitIsPerSubject(t *testing.T) {
	e := limitedEnv(t, setup(t), 1)
	alice := e.token("alice", nil)
	e.must(e.do(alice, "GET", "/v1/me", nil), 200)
	e.must(e.do(alice, "GET", "/v1/me", nil), 429)
	e.must(e.do(e.token("bob", nil), "GET", "/v1/me", nil), 200)
}

// SEC-15: a request without a valid token is charged to its client address, so guessing tokens is limited too.
func TestRateLimitAppliesToUnauthenticatedRequestsPerAddress(t *testing.T) {
	e := limitedEnv(t, setup(t), 2)
	e.must(e.do("", "GET", "/v1/me", nil), 401)
	e.must(e.do("", "GET", "/v1/me", nil), 401)
	e.must(e.do("", "GET", "/v1/me", nil), 429)
}
