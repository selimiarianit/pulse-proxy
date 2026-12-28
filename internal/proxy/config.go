package proxy

import (
	"errors"
	"fmt"
	"net/url"
)

const defaultListenAddr = ":8080"

// Config holds the proxy's runtime settings.
type Config struct {
	ListenAddr string
	Upstream   *url.URL
}

// LoadConfig reads LISTEN_ADDR and UPSTREAM_URL through getenv, which is
// normally os.Getenv.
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

	return Config{ListenAddr: addr, Upstream: upstream}, nil
}
