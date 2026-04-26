// Package reqtrace provides lightweight per-request APM tracing.
// Detects N+1 queries, slow requests, duplicate queries, and large payloads.
// Zero external dependencies — uses only the Go stdlib.
//
// Usage:
//
//	store := reqtrace.NewJSONFileStore(".logs/traces.jsonl")
//	r.Use(reqtrace.Middleware(store))
//
// Remove by deleting the middleware line. Self-contained, single-file.
package reqtrace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Thresholds (tune per project).
const (
	thresholdN1        = 3         // same pattern N times = N+1
	thresholdSlowUs    = 100_000   // 100 ms per query
	thresholdSlowReqMs = 500       // 500 ms per request
	thresholdLargeResp = 1_000_000 // 1 MB response
)

// ── Context key ──────────────────────────────────────────────────────────────

type ctxKey struct{}

// FromContext retrieves the Trace from a request context.
func FromContext(ctx context.Context) *Trace {
	t, _ := ctx.Value(ctxKey{}).(*Trace)
	return t
}

// ── Call / Trace ─────────────────────────────────────────────────────────────

// CallRecord is one DB/Redis/function call inside a request.
type CallRecord struct {
	Type    string `json:"type"`    // "db.query", "db.exec", "redis.get", "func"
	Pattern string `json:"pattern"` // normalised query / key
	DurUs   int64  `json:"dur_us"`
	Caller  string `json:"caller"`
}

// Trace collects all calls for a single HTTP request.
type Trace struct {
	mu           sync.Mutex
	RequestID    string       `json:"request_id"`
	Method       string       `json:"method"`
	Path         string       `json:"path"`
	StartedAt    time.Time    `json:"started_at"`
	DurationMs   int64        `json:"dur_ms"`
	Calls        []CallRecord `json:"calls"`
	ResponseSize int64        `json:"response_size,omitempty"`
}

// Record adds a call to the trace (call from handler/service code).
func (t *Trace) Record(callType, pattern string, dur time.Duration) {
	if t == nil {
		return
	}
	_, file, line, _ := runtime.Caller(1)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Calls = append(t.Calls, CallRecord{
		Type:    callType,
		Pattern: normalise(pattern),
		DurUs:   dur.Microseconds(),
		Caller:  fmt.Sprintf("%s:%d", filepath.Base(file), line),
	})
}

// ── Pattern detection ────────────────────────────────────────────────────────

// Finding represents a detected anti-pattern.
type Finding struct {
	Type       string `json:"type"`
	Query      string `json:"query,omitempty"`
	Count      int    `json:"count,omitempty"`
	DurMs      int64  `json:"dur_ms,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	Caller     string `json:"caller,omitempty"`
	Suggestion string `json:"suggestion"`
}

// Summary is the per-request analysis written to the store.
type Summary struct {
	RequestID    string         `json:"request_id"`
	Method       string         `json:"method"`
	Path         string         `json:"path"`
	DurationMs   int64          `json:"dur_ms"`
	TotalCalls   int            `json:"total_calls"`
	DBCalls      int            `json:"db_calls"`
	RedisCalls   int            `json:"redis_calls"`
	ResponseSize int64          `json:"response_size,omitempty"`
	Findings     []Finding      `json:"findings,omitempty"`
	Timestamp    time.Time      `json:"timestamp"`
}

func (t *Trace) summarise() Summary {
	t.mu.Lock()
	calls := make([]CallRecord, len(t.Calls))
	copy(calls, t.Calls)
	respSize := t.ResponseSize
	t.mu.Unlock()

	s := Summary{
		RequestID:    t.RequestID,
		Method:       t.Method,
		Path:         t.Path,
		DurationMs:   t.DurationMs,
		TotalCalls:   len(calls),
		ResponseSize: respSize,
		Timestamp:    t.StartedAt,
	}

	freq := map[string]int{}
	callerOf := map[string]string{}
	for _, c := range calls {
		key := c.Type + "::" + c.Pattern
		freq[key]++
		callerOf[key] = c.Caller
		if strings.HasPrefix(c.Type, "db.") {
			s.DBCalls++
		} else if strings.HasPrefix(c.Type, "redis.") {
			s.RedisCalls++
		}
	}

	// N+1 detection
	for pat, n := range freq {
		if n >= thresholdN1 {
			parts := strings.SplitN(pat, "::", 2)
			q := pat
			if len(parts) == 2 {
				q = parts[1]
			}
			s.Findings = append(s.Findings, Finding{
				Type: "n_plus_1", Query: q, Count: n,
				Caller:     callerOf[pat],
				Suggestion: "Use JOIN or WHERE id IN (...) instead of per-item query",
			})
		}
	}

	// Slow queries
	for _, c := range calls {
		if strings.HasPrefix(c.Type, "db.") && c.DurUs > thresholdSlowUs {
			s.Findings = append(s.Findings, Finding{
				Type: "slow_query", Query: c.Pattern, DurMs: c.DurUs / 1000,
				Caller:     c.Caller,
				Suggestion: "Add index or optimise query (EXPLAIN ANALYZE)",
			})
		}
	}

	// Slow request
	if s.DurationMs > thresholdSlowReqMs {
		s.Findings = append(s.Findings, Finding{
			Type: "slow_request", DurMs: s.DurationMs,
			Suggestion: "Profile request — check DB calls, external APIs, serialisation",
		})
	}

	// Large response
	if respSize > thresholdLargeResp {
		s.Findings = append(s.Findings, Finding{
			Type: "large_response", SizeBytes: respSize,
			Suggestion: "Paginate results or use field filtering",
		})
	}

	return s
}

// ── Store ────────────────────────────────────────────────────────────────────

// Store persists trace summaries.
type Store interface {
	Save(ctx context.Context, s Summary) error
}

// JSONFileStore appends summaries as JSONL.
type JSONFileStore struct {
	mu   sync.Mutex
	path string
}

// NewJSONFileStore creates a JSONL store at the given path.
func NewJSONFileStore(path string) *JSONFileStore {
	os.MkdirAll(filepath.Dir(path), 0o750) //nolint:errcheck
	return &JSONFileStore{path: path}
}

func (s *JSONFileStore) Save(_ context.Context, sum Summary) error {
	data, err := json.Marshal(sum)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// ── Response-size tracking wrapper ───────────────────────────────────────────

type sizeWriter struct {
	http.ResponseWriter
	bytes int64
}

func (w *sizeWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// ── Middleware ────────────────────────────────────────────────────────────────

// Middleware injects a Trace into the request context and saves the summary.
func Middleware(store Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			trace := &Trace{
				RequestID: fmt.Sprintf("%x", time.Now().UnixNano())[:12],
				Method:    r.Method,
				Path:      r.URL.Path,
				StartedAt: time.Now().UTC(),
			}
			ctx := context.WithValue(r.Context(), ctxKey{}, trace)
			sw := &sizeWriter{ResponseWriter: w}

			next.ServeHTTP(sw, r.WithContext(ctx))

			trace.DurationMs = time.Since(trace.StartedAt).Milliseconds()
			trace.ResponseSize = sw.bytes
			summary := trace.summarise()

			for _, f := range summary.Findings {
				slog.Warn("reqtrace: "+f.Type,
					"path", summary.Path,
					"query", f.Query,
					"count", f.Count,
					"dur_ms", f.DurMs,
					"suggestion", f.Suggestion,
				)
			}

			if store != nil {
				go func() {
					if err := store.Save(context.Background(), summary); err != nil {
						slog.Error("reqtrace save failed", "error", err)
					}
				}()
			}
		})
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

func normalise(q string) string {
	if strings.Contains(q, "$1") || strings.Contains(q, "$2") {
		return truncate(q, 200)
	}
	if len(q) > 200 {
		h := sha256.Sum256([]byte(q))
		return truncate(q, 150) + fmt.Sprintf("...[%x]", h[:4])
	}
	return truncate(q, 200)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
