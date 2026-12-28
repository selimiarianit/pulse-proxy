package proxy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody}, nil
}

func newTestBreaker(t *testing.T, next http.RoundTripper, threshold int, recovery time.Duration) (*Breaker, *time.Time) {
	t.Helper()
	b, err := NewBreaker(next, threshold, recovery, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewBreaker() error: %v", err)
	}
	now := time.Unix(1_000_000, 0)
	b.now = func() time.Time { return now }
	return b, &now
}

func TestNewBreaker(t *testing.T) {
	tests := []struct {
		name      string
		next      http.RoundTripper
		threshold int
		recovery  time.Duration
		wantErr   bool
	}{
		{name: "valid", next: http.DefaultTransport, threshold: 1, recovery: time.Second},
		{name: "nil transport", threshold: 1, recovery: time.Second, wantErr: true},
		{name: "zero threshold", next: http.DefaultTransport, recovery: time.Second, wantErr: true},
		{name: "zero recovery", next: http.DefaultTransport, threshold: 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewBreaker(tt.next, tt.threshold, tt.recovery, slog.New(slog.DiscardHandler))
			if (err != nil) != tt.wantErr {
				t.Errorf("NewBreaker() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestBreakerTransitions(t *testing.T) {
	const recovery = 10 * time.Second
	type step struct {
		advance   time.Duration
		status    int // upstream response; 0 is a transport error
		cancelled bool
		badBody   bool
		rejected  bool
		wantState breakerState
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{name: "opens on consecutive failures", steps: []step{
			{status: 500, wantState: stateClosed},
			{status: 0, wantState: stateOpen},
			{rejected: true, wantState: stateOpen},
		}},
		{name: "success resets the count", steps: []step{
			{status: 500, wantState: stateClosed},
			{status: 200, wantState: stateClosed},
			{status: 500, wantState: stateClosed},
		}},
		{name: "4xx is not a failure", steps: []step{
			{status: 404, wantState: stateClosed},
			{status: 429, wantState: stateClosed},
		}},
		{name: "client faults are not failures", steps: []step{
			{cancelled: true, wantState: stateClosed},
			{cancelled: true, wantState: stateClosed},
			{badBody: true, wantState: stateClosed},
			{badBody: true, wantState: stateClosed},
		}},
		{name: "stays open until the timeout", steps: []step{
			{wantState: stateClosed},
			{wantState: stateOpen},
			{advance: recovery - 1, rejected: true, wantState: stateOpen},
			{advance: 1, status: 200, wantState: stateClosed},
		}},
		{name: "failed probe restarts the timeout", steps: []step{
			{wantState: stateClosed},
			{wantState: stateOpen},
			{advance: recovery, status: 503, wantState: stateOpen},
			{advance: recovery - 1, rejected: true, wantState: stateOpen},
			{advance: 1, status: 200, wantState: stateClosed},
			{status: 500, wantState: stateClosed},
		}},
		{name: "cancelled probe allows another", steps: []step{
			{wantState: stateClosed},
			{wantState: stateOpen},
			{advance: recovery, cancelled: true, wantState: stateHalfOpen},
			{status: 200, wantState: stateClosed},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var current step
			calls := 0
			next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Body != nil {
					if _, err := io.ReadAll(r.Body); err != nil {
						return nil, err
					}
				}
				if current.status == 0 {
					return nil, errors.New("connection refused")
				}
				return respond(current.status)
			})
			b, now := newTestBreaker(t, next, 2, recovery)

			for i, s := range tt.steps {
				current = s
				*now = now.Add(s.advance)
				ctx, cancel := context.WithCancel(t.Context())
				if s.cancelled {
					cancel()
				}
				var body io.Reader
				if s.badBody {
					body = iotest.ErrReader(errors.New("malformed chunk"))
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://upstream", body)
				if err != nil {
					t.Fatalf("step %d: create request: %v", i, err)
				}
				before := calls
				resp, err := b.RoundTrip(req)
				cancel()
				if err == nil {
					if closeErr := resp.Body.Close(); closeErr != nil {
						t.Errorf("step %d: close body: %v", i, closeErr)
					}
				}

				_, isOpen := errors.AsType[*CircuitOpenError](err)
				if isOpen != s.rejected {
					t.Errorf("step %d: error = %v, want rejected %v", i, err, s.rejected)
				}
				if reached := calls > before; reached == s.rejected {
					t.Errorf("step %d: upstream reached = %v, want %v", i, reached, !s.rejected)
				}
				if b.state != s.wantState {
					t.Errorf("step %d: state = %d, want %d", i, b.state, s.wantState)
				}
			}
		})
	}
}

func TestBreakerOverlappingRequests(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, b *Breaker, now *time.Time)
		want breakerState
	}{
		{
			name: "half-open admits a single probe",
			run: func(t *testing.T, b *Breaker, now *time.Time) {
				probe := mustAcquire(t, b)
				b.release(probe, outcomeFailure)
				*now = now.Add(time.Second)
				mustAcquire(t, b)
				if _, err := b.acquire(); err == nil {
					t.Error("second probe was admitted")
				}
			},
			want: stateHalfOpen,
		},
		{
			name: "late success does not close an open circuit",
			run: func(t *testing.T, b *Breaker, _ *time.Time) {
				slow, failing := mustAcquire(t, b), mustAcquire(t, b)
				b.release(failing, outcomeFailure)
				b.release(slow, outcomeSuccess)
			},
			want: stateOpen,
		},
		{
			name: "late failure does not decide the probe",
			run: func(t *testing.T, b *Breaker, now *time.Time) {
				slow, failing := mustAcquire(t, b), mustAcquire(t, b)
				b.release(failing, outcomeFailure)
				*now = now.Add(time.Second)
				mustAcquire(t, b)
				b.release(slow, outcomeFailure)
			},
			want: stateHalfOpen,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, now := newTestBreaker(t, http.DefaultTransport, 1, time.Second)
			tt.run(t, b, now)
			if b.state != tt.want {
				t.Errorf("state = %d, want %d", b.state, tt.want)
			}
		})
	}
}

func mustAcquire(t *testing.T, b *Breaker) uint64 {
	t.Helper()
	generation, err := b.acquire()
	if err != nil {
		t.Fatalf("acquire() error: %v", err)
	}
	return generation
}

func TestProxyErrorResponses(t *testing.T) {
	tests := []struct {
		name           string
		err            error
		cancelled      bool
		wantStatus     int
		wantRetryAfter string
	}{
		{name: "circuit open", err: &CircuitOpenError{RetryAfter: 1500 * time.Millisecond}, wantStatus: 503, wantRetryAfter: "2"},
		{name: "probe in flight", err: &CircuitOpenError{}, wantStatus: 503, wantRetryAfter: "1"},
		{name: "transport error", err: errors.New("refused"), wantStatus: 502},
		{name: "client gone", err: context.Canceled, cancelled: true, wantStatus: statusClientClosedRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.cancelled {
				cancel()
			}
			transport := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, tt.err })
			upstream := &url.URL{Scheme: "http", Host: "upstream"}
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader("x"))
			New(upstream, transport, slog.New(slog.DiscardHandler)).ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Retry-After"); got != tt.wantRetryAfter {
				t.Errorf("Retry-After = %q, want %q", got, tt.wantRetryAfter)
			}
		})
	}
}
