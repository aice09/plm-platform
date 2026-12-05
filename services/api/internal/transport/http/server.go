// Package http is the inbound REST adapter. Handlers decode DTOs, call
// application services and encode results; they hold no business rules.
package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// Authenticator is the inbound port for bearer token authentication.
type Authenticator interface {
	Authenticate(ctx context.Context, rawToken string) (identity.Subject, error)
}

var (
	reqTotal = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "plm_http_requests_total",
		Help: "HTTP requests by route, method and status code."}, []string{"route", "method", "code"})
	reqDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "plm_http_request_duration_seconds",
		Help: "HTTP request latency.", Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5}}, []string{"route", "method"})
)

func init() { prometheus.MustRegister(reqTotal, reqDuration) }

var statusOf = map[kernel.Code]int{
	kernel.CodeValidation: 422, kernel.CodeNotFound: 404, kernel.CodeConflict: 409, kernel.CodeVersionMismatch: 412,
	kernel.CodePreconditionRequired: 428,
	kernel.CodeForbidden:            403, kernel.CodeUnauthenticated: 401, kernel.CodeInvalidTransition: 409,
	kernel.CodeApprovalRequired: 409, kernel.CodeGovernanceFrozen: 423, kernel.CodeDependency: 503,
	kernel.CodeRateLimited: 429, kernel.CodeRetryLater: 503,
}

type errorBody struct {
	Error struct {
		Code          string `json:"code"`
		Message       string `json:"message"`
		CorrelationID string `json:"correlation_id"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	// A deadlock that reached the handler unmapped (a read outside a repository) is still a retryable 503 (LIN-11).
	err = database.MapContention(err, "request")
	code := kernel.CodeOf(err)
	if code == kernel.CodeRetryLater {
		w.Header().Set("Retry-After", "1")
	}
	status, ok := statusOf[code]
	var b errorBody
	b.Error.CorrelationID = kernel.CorrelationID(r.Context())
	if !ok {
		status, code = 500, "internal"
		s.Log.ErrorContext(r.Context(), "request failed", "err", err, "path", r.URL.Path)
		b.Error.Message = "internal error; quote the correlation id when reporting it"
	} else {
		b.Error.Message = err.Error()
		var ke *kernel.Error
		if errors.As(err, &ke) {
			b.Error.Message = ke.Message
		}
	}
	b.Error.Code = string(code)
	writeJSON(w, status, b)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return kernel.Errf(kernel.CodeValidation, "invalid request body: %v", err)
	}
	return nil
}

type Server struct {
	Log   *slog.Logger
	Auth  Authenticator
	DB    *database.DB // idempotency store
	API   *Handlers
	Limit *RateLimiter // nil: no rate limit
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int) { w.status = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(b)
}

// recorder holds a handler's response until its unit of work has committed (SEC-38), so the client
// never sees a success that rolled back.
type recorder struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newRecorder() *recorder { return &recorder{header: http.Header{}} }

func (rc *recorder) Header() http.Header { return rc.header }
func (rc *recorder) WriteHeader(c int) {
	if rc.status == 0 {
		rc.status = c
	}
}
func (rc *recorder) Write(b []byte) (int, error) {
	rc.WriteHeader(http.StatusOK)
	return rc.buf.Write(b)
}

// code is the status the handler answered with; a handler that wrote nothing answered 200.
func (rc *recorder) code() int {
	if rc.status == 0 {
		return http.StatusOK
	}
	return rc.status
}

func (rc *recorder) reset() { *rc = recorder{header: http.Header{}} }

// flush sends the recorded response to the client.
func (rc *recorder) flush(w http.ResponseWriter) {
	for k, v := range rc.header {
		w.Header()[k] = v
	}
	w.WriteHeader(rc.code())
	_, _ = w.Write(rc.buf.Bytes())
}

// Handler builds the routed, instrumented handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.API.routes(mux, s.authed)
	return s.observe(mux)
}

// observe adds correlation ids, security headers, logging and metrics.
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		cid := r.Header.Get("X-Correlation-ID")
		if cid == "" || len(cid) > 64 {
			cid = uuid.NewString()
		}
		ctx := kernel.WithCorrelationID(r.Context(), cid)
		w.Header().Set("X-Correlation-ID", cid)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		sw := &statusWriter{ResponseWriter: w}
		r = r.WithContext(ctx)
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		defer func() {
			if rec := recover(); rec != nil {
				s.Log.ErrorContext(ctx, "panic", "panic", rec)
				if sw.status == 0 {
					s.fail(sw, r, errors.New("panic"))
				}
			}
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			reqTotal.WithLabelValues(route, r.Method, strconv.Itoa(sw.status)).Inc()
			reqDuration.WithLabelValues(route, r.Method).Observe(time.Since(start).Seconds())
			s.Log.InfoContext(ctx, "http", "method", r.Method, "route", route, "status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(), "correlation_id", cid)
		}()
		next.ServeHTTP(sw, r)
	})
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, sub identity.Subject) error

// authed authenticates the bearer token, applies the rate limit (SEC-15) and idempotency to POSTs.
// A request without a valid token is charged to its client address; an authenticated one to its subject.
// The limit is checked before the idempotency key is reserved, so a refused request holds no key.
func (s *Server) authed(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientAddr(r)
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			if !s.limited(w, r, "ip:"+ip) {
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="plm"`)
			s.fail(w, r, kernel.Errf(kernel.CodeUnauthenticated, "a bearer token is required"))
			return
		}
		sub, err := s.Auth.Authenticate(r.Context(), raw)
		if err != nil {
			if !s.limited(w, r, "ip:"+ip) {
				return
			}
			s.fail(w, r, err)
			return
		}
		if !s.limited(w, r, "sub:"+string(sub.UserID)) {
			return
		}
		ctx := identity.WithSubject(r.Context(), sub)
		r = r.WithContext(ctx)
		if key := r.Header.Get("Idempotency-Key"); key != "" && r.Method == http.MethodPost {
			s.idempotent(w, r, sub, key, h)
			return
		}
		if err := h(w, r, sub); err != nil {
			s.fail(w, r, err)
		}
	}
}

// limited spends a token for key. When the key is over its limit it answers 429 with Retry-After
// and returns false.
func (s *Server) limited(w http.ResponseWriter, r *http.Request, key string) bool {
	ok, wait := s.Limit.Allow(key)
	if ok {
		return true
	}
	secs := max(int(math.Ceil(wait.Seconds())), 1)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	s.fail(w, r, kernel.Errf(kernel.CodeRateLimited, "too many requests; retry after %d seconds", secs))
	return false
}

// clientAddr is the peer address. Forwarded headers are not trusted: anyone can set them.
func clientAddr(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// idempotent replays the stored response of a repeated request (acceptance 21).
func (s *Server) idempotent(w http.ResponseWriter, r *http.Request, sub identity.Subject, key string, h handlerFunc) {
	if len(key) > 128 {
		s.fail(w, r, kernel.Errf(kernel.CodeValidation, "Idempotency-Key is too long"))
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, r, kernel.Errf(kernel.CodeValidation, "request body too large"))
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	sum := sha256.Sum256(append([]byte(r.Method+" "+r.URL.Path+"\n"), body...))
	ctx := r.Context()
	tag, err := s.DB.Pool.Exec(ctx, `INSERT INTO idempotency_keys (subject, key, method, path, request_hash)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, sub.UserID, key, r.Method, r.URL.Path, sum[:])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		var hash, resp []byte
		var status *int
		err := s.DB.Pool.QueryRow(ctx, `SELECT request_hash, status_code, response FROM idempotency_keys WHERE subject=$1 AND key=$2`,
			sub.UserID, key).Scan(&hash, &status, &resp)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			s.fail(w, r, kernel.Errf(kernel.CodeConflict, "retry the request"))
		case err != nil:
			s.fail(w, r, err)
		case !bytes.Equal(hash, sum[:]):
			s.fail(w, r, kernel.Errf(kernel.CodeValidation, "Idempotency-Key was already used for a different request"))
		case status == nil:
			s.fail(w, r, kernel.Errf(kernel.CodeConflict, "the original request is still in progress"))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(*status)
			_, _ = w.Write(resp)
		}
		return
	}
	// The handler runs in one unit of work with the completion record (SEC-38): a panic or a 5xx rolls back its
	// writes and the record, so a retry runs it again; anything else commits both, and the response goes out after.
	rec := newRecorder()
	var refused error // a refusal the unit of work committed (kernel.CommitErr): its response is replayed
	done := false
	finished := false
	bg := context.WithoutCancel(ctx)
	defer func() {
		if !finished { // the handler panicked: free the key so a retry is not stuck in progress
			_, _ = s.DB.Pool.Exec(bg, `DELETE FROM idempotency_keys WHERE subject=$1 AND key=$2`, sub.UserID, key)
		}
	}()
	err = s.DB.Do(ctx, func(ctx context.Context) error {
		done = false
		herr := h(rec, r.WithContext(ctx), sub)
		if herr != nil {
			rec.reset()
			s.fail(rec, r, herr)
		}
		inner, committed := kernel.Committed(herr)
		if (herr != nil && !committed) || rec.code() >= 500 {
			return errRollBack
		}
		if _, err := s.DB.Q(ctx).Exec(ctx, `UPDATE idempotency_keys SET status_code=$3, response=$4 WHERE subject=$1 AND key=$2`,
			sub.UserID, key, rec.code(), rec.buf.Bytes()); err != nil {
			return err
		}
		done = true
		if committed {
			refused = inner
			return herr
		}
		return nil
	})
	finished = true
	switch {
	case done && (err == nil || err == refused):
		rec.flush(w)
	case done: // the commit failed: nothing was written, so the key is freed for the retry
		_, _ = s.DB.Pool.Exec(bg, `DELETE FROM idempotency_keys WHERE subject=$1 AND key=$2`, sub.UserID, key)
		s.fail(w, r, err)
	case errors.Is(err, errRollBack) && rec.code() < 500: // a client error: its writes rolled back, its answer is kept
		_, _ = s.DB.Pool.Exec(bg, `UPDATE idempotency_keys SET status_code=$3, response=$4 WHERE subject=$1 AND key=$2`,
			sub.UserID, key, rec.code(), rec.buf.Bytes())
		rec.flush(w)
	case errors.Is(err, errRollBack): // let the client retry a server failure with the same key
		_, _ = s.DB.Pool.Exec(bg, `DELETE FROM idempotency_keys WHERE subject=$1 AND key=$2`, sub.UserID, key)
		rec.flush(w)
	default:
		_, _ = s.DB.Pool.Exec(bg, `DELETE FROM idempotency_keys WHERE subject=$1 AND key=$2`, sub.UserID, key)
		s.fail(w, r, err)
	}
}

// errRollBack ends the unit of work of a request whose writes must not persist; its response is still recorded.
var errRollBack = errors.New("the request failed; its writes are rolled back")
