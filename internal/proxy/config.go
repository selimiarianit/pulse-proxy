package proxy

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultListenAddr              = ":8080"
	defaultRateLimitRPS            = 10
	defaultRateLimitBurst          = 20
	defaultBreakerFailureThreshold = 5
	defaultBreakerRecoveryTimeout  = 30 * time.Second
)

// Config holds the proxy's runtime settings.
type Config struct {
	ListenAddr string
	Upstream   *url.URL

	// RateLimitRPS is the sustained number of requests per second allowed for
	// each client IP.
	RateLimitRPS float64
	// RateLimitBurst is the number of requests a client IP may send at once.
	RateLimitBurst int
	// TrustProxyHeaders identifies clients by X-Forwarded-For. It is only safe
	// behind a load balancer that overwrites the header.
	TrustProxyHeaders bool

	// MetricsToken is the bearer token required by /metrics. Empty means that
	// the endpoint is open.
	MetricsToken string

	// BreakerFailureThreshold is the number of consecutive upstream failures
	// that opens the circuit.
	BreakerFailureThreshold int
	// BreakerRecoveryTimeout is how long the circuit stays open before the
	// upstream is probed again.
	BreakerRecoveryTimeout time.Duration
}

// LoadConfig reads and validates the environment variables listed in README.md
// through getenv, which is normally os.Getenv.
func LoadConfig(getenv func(string) string) (Config, error) {
	addr := getenv("LISTEN_ADDR")
	if addr == "" {
		addr = defaultListenAddr
	}

	raw := getenv("UPSTREAM_URL")
	if raw == "" {
		return Config{}, errors.New("UPSTREAM_URL is required")
	}
	upstream, err := url.Parse(raw)
	if err != nil {
		return Config{}, fmt.Errorf("parse UPSTREAM_URL: %w", err)
	}
	if upstream.Scheme != "http" && upstream.Scheme != "https" {
		return Config{}, fmt.Errorf("UPSTREAM_URL must use http or https, got scheme %q", upstream.Scheme)
	}
	if upstream.Hostname() == "" {
		return Config{}, errors.New("UPSTREAM_URL must include a host")
	}

	var rps float64 = defaultRateLimitRPS
	if raw := getenv("RATE_LIMIT_RPS"); raw != "" {
		rps, err = strconv.ParseFloat(raw, 64)
		if err != nil {
			return Config{}, fmt.Errorf("parse RATE_LIMIT_RPS: %w", err)
		}
		// Negated so that NaN is rejected too.
		if !(rps > 0) || math.IsInf(rps, 0) {
			return Config{}, fmt.Errorf("RATE_LIMIT_RPS must be positive and finite, got %v", rps)
		}
	}

	burst := defaultRateLimitBurst
	if raw := getenv("RATE_LIMIT_BURST"); raw != "" {
		burst, err = strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse RATE_LIMIT_BURST: %w", err)
		}
		if burst < 1 {
			return Config{}, fmt.Errorf("RATE_LIMIT_BURST must be at least 1, got %d", burst)
		}
	}

	trustProxyHeaders := false
	if raw := getenv("TRUST_PROXY_HEADERS"); raw != "" {
		trustProxyHeaders, err = strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse TRUST_PROXY_HEADERS: %w", err)
		}
	}

	metricsToken := getenv("METRICS_TOKEN")
	// Such a token could never match a header. A trailing newline from a secret
	// file is the usual cause. The value is left out of the error on purpose.
	if strings.ContainsFunc(metricsToken, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return Config{}, errors.New("METRICS_TOKEN must contain only printable ASCII characters without spaces")
	}

	threshold := defaultBreakerFailureThreshold
	if raw := getenv("BREAKER_FAILURE_THRESHOLD"); raw != "" {
		threshold, err = strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse BREAKER_FAILURE_THRESHOLD: %w", err)
		}
		if threshold < 1 {
			return Config{}, fmt.Errorf("BREAKER_FAILURE_THRESHOLD must be at least 1, got %d", threshold)
		}
	}

	recovery := defaultBreakerRecoveryTimeout
	if raw := getenv("BREAKER_RECOVERY_TIMEOUT"); raw != "" {
		recovery, err = time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse BREAKER_RECOVERY_TIMEOUT: %w", err)
		}
		if recovery <= 0 {
			return Config{}, fmt.Errorf("BREAKER_RECOVERY_TIMEOUT must be positive, got %v", recovery)
		}
	}

	return Config{
		ListenAddr:              addr,
		Upstream:                upstream,
		RateLimitRPS:            rps,
		RateLimitBurst:          burst,
		TrustProxyHeaders:       trustProxyHeaders,
		MetricsToken:            metricsToken,
		BreakerFailureThreshold: threshold,
		BreakerRecoveryTimeout:  recovery,
	}, nil
}
