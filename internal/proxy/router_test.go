package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouter(t *testing.T) {
	tests := []struct {
		name, method, target, want string
	}{
		{name: "healthz", method: http.MethodGet, target: "/healthz", want: "ok\n"},
		{name: "metrics", method: http.MethodGet, target: "/metrics", want: "metrics"},
		{name: "other path", method: http.MethodGet, target: "/users", want: "proxied"},
		{name: "subpath", method: http.MethodGet, target: "/metrics/x", want: "proxied"},
		{name: "other method", method: http.MethodPost, target: "/metrics", want: "proxied"},
		{name: "unclean path is not redirected", method: http.MethodGet, target: "/a/../b", want: "proxied"},
	}
	text := func(s string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := io.WriteString(w, s); err != nil {
				t.Errorf("write response: %v", err)
			}
		})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			NewRouter(text("metrics"), text("proxied")).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != tt.want {
				t.Errorf("got %d %q, want 200 %q", rec.Code, rec.Body, tt.want)
			}
		})
	}
}
