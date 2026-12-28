package proxy

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

const (
	defaultListenAddr              = ":8080"
	defaultBreakerFailureThreshold = 5
	defaultBreakerRecoveryTimeout  = 30 * time.Second
)

// Config holds the proxy's runtime settings.
type Config struct {
	ListenAddr string
	Upstream   *url.URL

	// BreakerFailureThreshold is the number of consecutive upstream failures
	// that opens the circuit.
	BreakerFailureThreshold int
	// BreakerRecoveryTimeout is how long the circuit stays open before the
	// upstream is probed again.
	BreakerRecoveryTimeout time.Duration
}

// LoadConfig reads LISTEN_ADDR, UPSTREAM_URL, BREAKER_FAILURE_THRESHOLD and
// BREAKER_RECOVERY_TIMEOUT through getenv, which is normally os.Getenv.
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
		BreakerFailureThreshold: threshold,
		BreakerRecoveryTimeout:  recovery,
	}, nil
}
