// Command proxy runs the reverse proxy.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/internal/proxy"
)

const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	shutdownTimeout   = 10 * time.Second

	// Without this limit a hanging upstream would never count as a failure, and
	// the circuit breaker would not open.
	upstreamHeaderTimeout = 30 * time.Second
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, logger)
	stop()
	if err != nil {
		logger.Error("proxy stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := proxy.LoadConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	limiter, err := proxy.NewRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst, cfg.TrustProxyHeaders)
	if err != nil {
		return fmt.Errorf("create rate limiter: %w", err)
	}

	defaultTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return fmt.Errorf("unexpected default transport type %T", http.DefaultTransport)
	}
	transport := defaultTransport.Clone()
	transport.ResponseHeaderTimeout = upstreamHeaderTimeout
	breaker, err := proxy.NewBreaker(transport, cfg.BreakerFailureThreshold, cfg.BreakerRecoveryTimeout, logger)
	if err != nil {
		return fmt.Errorf("create circuit breaker: %w", err)
	}

	metrics := proxy.NewMetrics()
	proxied := metrics.Middleware(limiter.Middleware(proxy.New(cfg.Upstream, breaker, logger)))

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           proxy.NewRouter(proxy.RequireBearerToken(cfg.MetricsToken, metrics), proxied),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	logger.Info("proxy starting", "addr", cfg.ListenAddr, "upstream", cfg.Upstream.Redacted())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// ctx is already cancelled, so the grace period needs a detached context.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
