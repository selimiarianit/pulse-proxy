package proxy

import (
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name         string
		env          map[string]string
		wantAddr     string
		wantUpstream string
		// Zero means the default.
		wantRPS       float64
		wantBurst     int
		wantTrust     bool
		wantToken     string
		wantThreshold int
		wantRecovery  time.Duration
		wantErr       bool
	}{
		{
			name:         "all set",
			env:          map[string]string{"LISTEN_ADDR": "127.0.0.1:9000", "UPSTREAM_URL": "https://example.com/api"},
			wantAddr:     "127.0.0.1:9000",
			wantUpstream: "https://example.com/api",
		},
		{
			name:         "default listen address",
			env:          map[string]string{"UPSTREAM_URL": "http://localhost:3000"},
			wantAddr:     ":8080",
			wantUpstream: "http://localhost:3000",
		},
		{
			name: "breaker settings",
			env: map[string]string{
				"UPSTREAM_URL":              "http://localhost:3000",
				"BREAKER_FAILURE_THRESHOLD": "3",
				"BREAKER_RECOVERY_TIMEOUT":  "1m30s",
			},
			wantAddr:      ":8080",
			wantUpstream:  "http://localhost:3000",
			wantThreshold: 3,
			wantRecovery:  90 * time.Second,
		},
		{
			name: "rate limit settings",
			env: map[string]string{
				"UPSTREAM_URL":        "http://localhost:3000",
				"RATE_LIMIT_RPS":      "0.5",
				"RATE_LIMIT_BURST":    "3",
				"TRUST_PROXY_HEADERS": "true",
			},
			wantAddr:     ":8080",
			wantUpstream: "http://localhost:3000",
			wantRPS:      0.5,
			wantBurst:    3,
			wantTrust:    true,
		},
		{
			name:         "trust explicitly disabled",
			env:          map[string]string{"UPSTREAM_URL": "http://localhost:3000", "TRUST_PROXY_HEADERS": "false"},
			wantAddr:     ":8080",
			wantUpstream: "http://localhost:3000",
		},
		{
			name:         "metrics token",
			env:          map[string]string{"UPSTREAM_URL": "http://localhost:3000", "METRICS_TOKEN": "s3cret"},
			wantAddr:     ":8080",
			wantUpstream: "http://localhost:3000",
			wantToken:    "s3cret",
		},
		{name: "metrics token with newline", env: map[string]string{"UPSTREAM_URL": "http://localhost", "METRICS_TOKEN": "s3cret\n"}, wantErr: true},
		{name: "blank metrics token", env: map[string]string{"UPSTREAM_URL": "http://localhost", "METRICS_TOKEN": " "}, wantErr: true},
		{name: "RPS not a number", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_RPS": "x"}, wantErr: true},
		{name: "zero RPS", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_RPS": "0"}, wantErr: true},
		{name: "negative RPS", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_RPS": "-1"}, wantErr: true},
		{name: "NaN RPS", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_RPS": "NaN"}, wantErr: true},
		{name: "infinite RPS", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_RPS": "Inf"}, wantErr: true},
		{name: "burst not an integer", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_BURST": "1.5"}, wantErr: true},
		{name: "zero burst", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_BURST": "0"}, wantErr: true},
		{name: "negative burst", env: map[string]string{"UPSTREAM_URL": "http://localhost", "RATE_LIMIT_BURST": "-1"}, wantErr: true},
		{name: "trust not a boolean", env: map[string]string{"UPSTREAM_URL": "http://localhost", "TRUST_PROXY_HEADERS": "yes"}, wantErr: true},
		{name: "threshold not a number", env: map[string]string{"UPSTREAM_URL": "http://localhost", "BREAKER_FAILURE_THRESHOLD": "x"}, wantErr: true},
		{name: "zero threshold", env: map[string]string{"UPSTREAM_URL": "http://localhost", "BREAKER_FAILURE_THRESHOLD": "0"}, wantErr: true},
		{name: "recovery without unit", env: map[string]string{"UPSTREAM_URL": "http://localhost", "BREAKER_RECOVERY_TIMEOUT": "30"}, wantErr: true},
		{name: "negative recovery", env: map[string]string{"UPSTREAM_URL": "http://localhost", "BREAKER_RECOVERY_TIMEOUT": "-1s"}, wantErr: true},
		{name: "missing upstream", wantErr: true},
		{name: "malformed upstream", env: map[string]string{"UPSTREAM_URL": "http://[::1"}, wantErr: true},
		{name: "unsupported scheme", env: map[string]string{"UPSTREAM_URL": "ftp://example.com"}, wantErr: true},
		{name: "missing scheme", env: map[string]string{"UPSTREAM_URL": "localhost:3000"}, wantErr: true},
		{name: "missing host", env: map[string]string{"UPSTREAM_URL": "http://:3000"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadConfig(func(key string) string { return tt.env[key] })
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LoadConfig() = %+v, want error", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadConfig() error: %v", err)
			}
			if cfg.ListenAddr != tt.wantAddr {
				t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, tt.wantAddr)
			}
			if got := cfg.Upstream.String(); got != tt.wantUpstream {
				t.Errorf("Upstream = %q, want %q", got, tt.wantUpstream)
			}
			wantRPS, wantBurst := tt.wantRPS, tt.wantBurst
			if wantRPS == 0 {
				wantRPS = 10
			}
			if wantBurst == 0 {
				wantBurst = 20
			}
			if cfg.RateLimitRPS != wantRPS {
				t.Errorf("RateLimitRPS = %v, want %v", cfg.RateLimitRPS, wantRPS)
			}
			if cfg.RateLimitBurst != wantBurst {
				t.Errorf("RateLimitBurst = %d, want %d", cfg.RateLimitBurst, wantBurst)
			}
			if cfg.TrustProxyHeaders != tt.wantTrust {
				t.Errorf("TrustProxyHeaders = %v, want %v", cfg.TrustProxyHeaders, tt.wantTrust)
			}
			if cfg.MetricsToken != tt.wantToken {
				t.Errorf("MetricsToken = %q, want %q", cfg.MetricsToken, tt.wantToken)
			}
			wantThreshold, wantRecovery := tt.wantThreshold, tt.wantRecovery
			if wantThreshold == 0 {
				wantThreshold = defaultBreakerFailureThreshold
			}
			if wantRecovery == 0 {
				wantRecovery = defaultBreakerRecoveryTimeout
			}
			if cfg.BreakerFailureThreshold != wantThreshold {
				t.Errorf("BreakerFailureThreshold = %d, want %d", cfg.BreakerFailureThreshold, wantThreshold)
			}
			if cfg.BreakerRecoveryTimeout != wantRecovery {
				t.Errorf("BreakerRecoveryTimeout = %v, want %v", cfg.BreakerRecoveryTimeout, wantRecovery)
			}
		})
	}
}
