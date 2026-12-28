package proxy

import (
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const sweepInterval = time.Minute

type bucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter is a token bucket limiter with one bucket per client IP.
// It is safe for concurrent use.
type RateLimiter struct {
	rate  float64 // tokens added per second
	burst float64 // bucket capacity
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[string]bucket
	lastSweep time.Time
}

// NewRateLimiter allows each IP a sustained rate of requests per second, with
// bursts of up to burst requests.
func NewRateLimiter(rate float64, burst int) (*RateLimiter, error) {
	if !(rate > 0) || math.IsInf(rate, 0) {
		return nil, fmt.Errorf("rate must be positive and finite, got %v", rate)
	}
	if burst < 1 {
		return nil, fmt.Errorf("burst must be at least 1, got %d", burst)
	}
	return &RateLimiter{
		rate:      rate,
		burst:     float64(burst),
		now:       time.Now,
		buckets:   make(map[string]bucket),
		lastSweep: time.Now(),
	}, nil
}

// Middleware rejects requests over the limit with 429 and a Retry-After header.
func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, wait := l.allow(clientIP(r))
		if !ok {
			w.Header().Set("Retry-After", strconv.FormatFloat(math.Ceil(wait), 'f', 0, 64))
			http.Error(w, http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allow takes a token from key's bucket. If none is available, it returns the
// number of seconds until the next one.
func (l *RateLimiter) allow(key string) (ok bool, wait float64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)

	b, found := l.buckets[key]
	if !found {
		b = bucket{tokens: l.burst, last: now}
	}
	b.tokens = l.refilled(b, now)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		ok = true
	} else {
		wait = (1 - b.tokens) / l.rate
	}
	l.buckets[key] = b
	return ok, wait
}

func (l *RateLimiter) refilled(b bucket, now time.Time) float64 {
	elapsed := max(0, now.Sub(b.last).Seconds())
	return min(l.burst, b.tokens+elapsed*l.rate)
}

// sweep periodically drops full buckets so the map does not grow forever. A
// full bucket is equivalent to a missing one, so this never affects limits.
// The caller must hold l.mu.
func (l *RateLimiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < sweepInterval {
		return
	}
	l.lastSweep = now
	for key, b := range l.buckets {
		if l.refilled(b, now) >= l.burst {
			delete(l.buckets, key)
		}
	}
}

// clientIP returns the IP of the direct peer. X-Forwarded-For is deliberately
// ignored: clients can forge it to evade the limit.
func clientIP(r *http.Request) string {
	addrPort, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		// net/http always sets IP:port; anything else gets its own bucket.
		return r.RemoteAddr
	}
	return addrPort.Addr().Unmap().String()
}
