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
