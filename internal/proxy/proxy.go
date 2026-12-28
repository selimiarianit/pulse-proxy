// Package proxy implements a reverse proxy with per-IP rate limiting, a circuit
// breaker and metrics.
package proxy

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
)

// statusClientClosedRequest is nginx's non-standard code for a client that
// disconnected before the response. The client never sees it; it keeps
// disconnects from being counted as proxy errors.
const statusClientClosedRequest = 499

// New returns a handler that forwards every request to upstream via transport.
//
// The upstream receives its own host in the Host header. Forwarding headers
// sent by the client are discarded and set again from the actual connection,
// so the upstream can rely on them.
func New(upstream *url.URL, transport http.RoundTripper, logger *slog.Logger) http.Handler {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				w.WriteHeader(statusClientClosedRequest)
				return
			}
			// Not logged per request: the breaker logs when it opens.
			if open, ok := errors.AsType[*CircuitOpenError](err); ok {
				seconds := max(1, int(math.Ceil(open.RetryAfter.Seconds())))
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
				http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
				return
			}
			logger.ErrorContext(r.Context(), "proxy request failed",
				"method", r.Method, "path", r.URL.Path, "error", err)
			http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		},
	}
}
