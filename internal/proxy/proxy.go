// Package proxy implements a reverse proxy with per-IP rate limiting.
package proxy

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// New returns a handler that forwards every request to upstream.
//
// The upstream receives its own host in the Host header. Forwarding headers
// sent by the client are discarded and set again from the actual connection,
// so the upstream can rely on them.
func New(upstream *url.URL, logger *slog.Logger) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.ErrorContext(r.Context(), "proxy request failed",
				"method", r.Method, "path", r.URL.Path, "error", err)
			http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		},
	}
}
