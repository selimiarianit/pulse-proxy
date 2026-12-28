package proxy

import (
	"io"
	"net/http"
)

// NewRouter serves GET /healthz and GET /metrics locally and sends everything
// else to proxied.
//
// It does not use http.ServeMux, which redirects paths such as "//a" or
// "/a/../b" instead of passing them on unchanged.
func NewRouter(metrics, proxied http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			switch r.URL.Path {
			case "/healthz":
				healthz(w, r)
				return
			case "/metrics":
				metrics.ServeHTTP(w, r)
				return
			}
		}
		proxied.ServeHTTP(w, r)
	})
}

// healthz reports that the proxy itself is running. It does not depend on the
// upstream, since restarting the proxy would not fix a failing upstream.
func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// A write error means the client disconnected; there is no one to tell.
	_, _ = io.WriteString(w, "ok\n")
}
