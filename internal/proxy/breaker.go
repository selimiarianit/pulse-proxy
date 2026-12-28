package proxy

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type breakerState int

const (
	stateClosed breakerState = iota
	stateOpen
	stateHalfOpen
)

type outcome int

const (
	outcomeIgnored outcome = iota // says nothing about the upstream's health
	outcomeSuccess
	outcomeFailure
)

// CircuitOpenError is returned instead of contacting the upstream while the
// circuit is open.
type CircuitOpenError struct {
	// RetryAfter is how long until the upstream may be tried again. It is zero
	// when a recovery probe is already in flight.
	RetryAfter time.Duration
}

func (e *CircuitOpenError) Error() string { return "circuit breaker is open" }

// Breaker is an http.RoundTripper that stops sending requests to a failing
// upstream. It is safe for concurrent use.
//
// The circuit opens after a number of consecutive failures (transport errors
// or 5xx responses). Once the recovery timeout has passed it becomes half-open
// and lets one probe through: success closes the circuit, failure reopens it.
type Breaker struct {
	next      http.RoundTripper
	threshold int
	recovery  time.Duration
	logger    *slog.Logger
	now       func() time.Time

	mu       sync.Mutex
	state    breakerState
	failures int // consecutive, while closed
	openedAt time.Time
	probing  bool // a half-open probe is in flight
	// generation changes with every state transition, so that results of
	// requests started in an earlier state can be discarded.
	generation uint64
}

// NewBreaker wraps next with a circuit breaker.
func NewBreaker(next http.RoundTripper, threshold int, recovery time.Duration, logger *slog.Logger) (*Breaker, error) {
	if next == nil {
		return nil, errors.New("next round tripper is required")
	}
	if threshold < 1 {
		return nil, fmt.Errorf("failure threshold must be at least 1, got %d", threshold)
	}
	if recovery <= 0 {
		return nil, fmt.Errorf("recovery timeout must be positive, got %v", recovery)
	}
	return &Breaker{
		next:      next,
		threshold: threshold,
		recovery:  recovery,
		logger:    logger,
		now:       time.Now,
	}, nil
}

// RoundTrip implements http.RoundTripper.
func (b *Breaker) RoundTrip(req *http.Request) (*http.Response, error) {
	generation, err := b.acquire()
	if err != nil {
		if req.Body != nil {
			// RoundTrip must close the body; the request is being rejected, so
			// a close error changes nothing.
			_ = req.Body.Close()
		}
		return nil, err
	}

	result := outcomeIgnored
	defer func() { b.release(generation, result) }()

	var body *trackedBody
	if req.Body != nil && req.Body != http.NoBody {
		body = &trackedBody{ReadCloser: req.Body}
		// RoundTrip must not modify the caller's request.
		req = req.WithContext(req.Context())
		req.Body = body
	}

	resp, err := b.next.RoundTrip(req)
	switch {
	case err != nil && (req.Context().Err() != nil || body != nil && body.failed.Load()):
		// The client went away or sent a broken body. Counting this would let
		// clients open the circuit for everyone.
	case err != nil || resp.StatusCode >= http.StatusInternalServerError:
		result = outcomeFailure
	default:
		result = outcomeSuccess
	}
	return resp, err
}

// acquire asks for permission to send a request. The returned generation must
// be passed to release.
func (b *Breaker) acquire() (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == stateOpen {
		if remaining := b.recovery - b.now().Sub(b.openedAt); remaining > 0 {
			return 0, &CircuitOpenError{RetryAfter: remaining}
		}
		b.transition(stateHalfOpen)
	}
	if b.state == stateHalfOpen {
		if b.probing {
			return 0, &CircuitOpenError{}
		}
		b.probing = true
	}
	return b.generation, nil
}

func (b *Breaker) release(generation uint64, result outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if generation != b.generation {
		return
	}
	b.probing = false

	switch result {
	case outcomeSuccess:
		b.failures = 0
		if b.state == stateHalfOpen {
			b.transition(stateClosed)
			b.logger.Info("circuit breaker closed")
		}
	case outcomeFailure:
		b.failures++
		if b.state == stateHalfOpen || b.failures >= b.threshold {
			b.transition(stateOpen)
			b.openedAt = b.now()
			b.logger.Warn("circuit breaker opened", "recovery_timeout", b.recovery)
		}
	}
}

// transition resets per-state data. The caller must hold b.mu.
func (b *Breaker) transition(to breakerState) {
	b.state = to
	b.failures = 0
	b.probing = false
	b.generation++
}

// trackedBody records whether reading the client's request body failed.
type trackedBody struct {
	io.ReadCloser
	failed atomic.Bool
}

func (t *trackedBody) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		t.failed.Store(true)
	}
	return n, err
}
