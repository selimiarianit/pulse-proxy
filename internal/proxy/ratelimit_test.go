package proxy

import (
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestLimiter(t *testing.T, rate float64, burst int) (*RateLimiter, *time.Time) {
	t.Helper()
	l, err := NewRateLimiter(rate, burst)
	if err != nil {
		t.Fatalf("NewRateLimiter(%v, %d) error: %v", rate, burst, err)
	}
	now := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return now }
	l.lastSweep = now
	return l, &now
}

func TestNewRateLimiter(t *testing.T) {
	tests := []struct {
		name    string
		rate    float64
		burst   int
		wantErr bool
	}{
		{name: "valid", rate: 0.5, burst: 1},
		{name: "zero rate", rate: 0, burst: 1, wantErr: true},
		{name: "negative rate", rate: -1, burst: 1, wantErr: true},
		{name: "NaN rate", rate: math.NaN(), burst: 1, wantErr: true},
		{name: "infinite rate", rate: math.Inf(1), burst: 1, wantErr: true},
		{name: "zero burst", rate: 1, burst: 0, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRateLimiter(tt.rate, tt.burst)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewRateLimiter() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRateLimiterMiddleware(t *testing.T) {
	type step struct {
		advance        time.Duration
		remoteAddr     string
		forwardedFor   string
		wantStatus     int
		wantRetryAfter string
	}
	const (
		ok      = http.StatusOK
		limited = http.StatusTooManyRequests
	)
	tests := []struct {
		name  string
		rate  float64
		burst int
		steps []step
	}{
		{
			name: "rejects after burst", rate: 1, burst: 2,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:1", wantStatus: limited, wantRetryAfter: "1"},
			},
		},
		{
			name: "refills over time", rate: 0.5, burst: 1,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{advance: 500 * time.Millisecond, remoteAddr: "192.0.2.1:1", wantStatus: limited, wantRetryAfter: "2"},
				{advance: 1500 * time.Millisecond, remoteAddr: "192.0.2.1:1", wantStatus: ok},
			},
		},
		{
			name: "refill is capped at burst", rate: 1, burst: 1,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{advance: 30 * time.Second, remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:1", wantStatus: limited, wantRetryAfter: "1"},
			},
		},
		{
			name: "IPs are independent", rate: 1, burst: 1,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{remoteAddr: "192.0.2.2:1", wantStatus: ok},
				{remoteAddr: "[2001:db8::1]:1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:1", wantStatus: limited, wantRetryAfter: "1"},
			},
		},
		{
			name: "port and IPv4-mapped form share a bucket", rate: 1, burst: 1,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:2", wantStatus: limited, wantRetryAfter: "1"},
				{remoteAddr: "[::ffff:192.0.2.1]:3", wantStatus: limited, wantRetryAfter: "1"},
			},
		},
		{
			name: "X-Forwarded-For cannot evade the limit", rate: 1, burst: 1,
			steps: []step{
				{remoteAddr: "192.0.2.1:1", forwardedFor: "203.0.113.1", wantStatus: ok},
				{remoteAddr: "192.0.2.1:1", forwardedFor: "203.0.113.2", wantStatus: limited, wantRetryAfter: "1"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, now := newTestLimiter(t, tt.rate, tt.burst)
			calls, wantCalls := 0, 0
			h := l.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))

			for i, s := range tt.steps {
				*now = now.Add(s.advance)
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
				req.RemoteAddr = s.remoteAddr
				if s.forwardedFor != "" {
					req.Header.Set("X-Forwarded-For", s.forwardedFor)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if s.wantStatus == ok {
					wantCalls++
				}
				if rec.Code != s.wantStatus {
					t.Errorf("step %d: status = %d, want %d", i, rec.Code, s.wantStatus)
				}
				if got := rec.Header().Get("Retry-After"); got != s.wantRetryAfter {
					t.Errorf("step %d: Retry-After = %q, want %q", i, got, s.wantRetryAfter)
				}
			}
			if calls != wantCalls {
				t.Errorf("next handler called %d times, want %d", calls, wantCalls)
			}
		})
	}
}

func TestRateLimiterSweep(t *testing.T) {
	tests := []struct {
		name     string
		rate     float64
		advance  time.Duration
		wantKept bool
	}{
		{name: "drops refilled bucket", rate: 1, advance: sweepInterval, wantKept: false},
		{name: "keeps partially filled bucket", rate: 0.001, advance: sweepInterval, wantKept: true},
		{name: "waits for sweep interval", rate: 1, advance: sweepInterval - time.Second, wantKept: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, now := newTestLimiter(t, tt.rate, 1)
			l.allow("idle")
			*now = now.Add(tt.advance)
			l.allow("other")
			if _, kept := l.buckets["idle"]; kept != tt.wantKept {
				t.Errorf("idle bucket kept = %v, want %v", kept, tt.wantKept)
			}
		})
	}
}

func TestRateLimiterConcurrent(t *testing.T) {
	tests := []struct {
		name     string
		burst    int
		requests int
		want     int64
	}{
		{name: "more requests than burst", burst: 50, requests: 200, want: 50},
		{name: "fewer requests than burst", burst: 50, requests: 20, want: 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, _ := newTestLimiter(t, 1, tt.burst)
			var allowed atomic.Int64
			var wg sync.WaitGroup
			for range tt.requests {
				wg.Go(func() {
					if ok, _ := l.allow("ip"); ok {
						allowed.Add(1)
					}
				})
			}
			wg.Wait()
			if got := allowed.Load(); got != tt.want {
				t.Errorf("allowed = %d, want %d", got, tt.want)
			}
		})
	}
}
