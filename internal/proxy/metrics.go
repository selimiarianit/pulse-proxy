package proxy

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// latencyBuckets are the histogram's upper bounds, in seconds.
var latencyBuckets = [...]float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}

// Metrics counts requests, errors and latency, and exposes them in the
// Prometheus text format. It is safe for concurrent use.
type Metrics struct {
	now func() time.Time

	mu         sync.Mutex
	requests   uint64
	errors     uint64
	latencySum float64
	// buckets[i] counts requests in (latencyBuckets[i-1], latencyBuckets[i]].
	// Slower requests only appear in the total.
	buckets [len(latencyBuckets)]uint64
}

// NewMetrics returns an empty set of metrics.
func NewMetrics() *Metrics {
	return &Metrics{now: time.Now}
}

// Middleware records every request served by next. A request is an error if it
// ends in a 5xx status or its response is cut short by the upstream.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := m.now()
		rec := &statusRecorder{ResponseWriter: w}
		completed := false
		// ReverseProxy panics with http.ErrAbortHandler when a response breaks
		// off midway, so recording has to be deferred.
		defer func() {
			aborted := !completed && r.Context().Err() == nil
			m.record(m.now().Sub(start), aborted || rec.status >= http.StatusInternalServerError)
		}()
		next.ServeHTTP(rec, r)
		completed = true
	})
}

func (m *Metrics) record(latency time.Duration, isError bool) {
	seconds := latency.Seconds()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests++
	if isError {
		m.errors++
	}
	m.latencySum += seconds
	for i, bound := range latencyBuckets {
		if seconds <= bound {
			m.buckets[i]++
			break
		}
	}
}

// ServeHTTP writes the current values.
func (m *Metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	requests, errs, sum, buckets := m.requests, m.errors, m.latencySum, m.buckets
	m.mu.Unlock()

	var out bytes.Buffer
	fmt.Fprintf(&out, "# HELP proxy_requests_total Requests received.\n# TYPE proxy_requests_total counter\nproxy_requests_total %d\n", requests)
	fmt.Fprintf(&out, "# HELP proxy_errors_total Requests that ended in a 5xx status or an aborted response.\n# TYPE proxy_errors_total counter\nproxy_errors_total %d\n", errs)
	fmt.Fprint(&out, "# HELP proxy_request_duration_seconds Time to serve a request.\n# TYPE proxy_request_duration_seconds histogram\n")
	var cumulative uint64
	for i, bound := range latencyBuckets {
		cumulative += buckets[i]
		fmt.Fprintf(&out, "proxy_request_duration_seconds_bucket{le=\"%s\"} %d\n", formatFloat(bound), cumulative)
	}
	fmt.Fprintf(&out, "proxy_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", requests)
	fmt.Fprintf(&out, "proxy_request_duration_seconds_sum %s\n", formatFloat(sum))
	fmt.Fprintf(&out, "proxy_request_duration_seconds_count %d\n", requests)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	// A write error means the scraper disconnected; there is no one to tell.
	_, _ = w.Write(out.Bytes())
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// statusRecorder remembers the final status code of a response.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	// 1xx responses are informational and precede the final status.
	if s.status == 0 && code >= http.StatusOK {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach Flush and Hijack, which streaming
// responses and protocol upgrades need.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
