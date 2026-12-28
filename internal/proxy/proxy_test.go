package proxy

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProxy(t *testing.T) {
	tests := []struct {
		name         string
		basePath     string
		method       string
		target       string
		body         string
		upstreamDown bool
		wantStatus   int
		wantURI      string
	}{
		{name: "forwards path and query", method: http.MethodGet, target: "/users?id=7", wantStatus: http.StatusTeapot, wantURI: "/users?id=7"},
		{name: "joins upstream base path", basePath: "/api", method: http.MethodGet, target: "/users", wantStatus: http.StatusTeapot, wantURI: "/api/users"},
		{name: "forwards method and body", method: http.MethodPost, target: "/users", body: "hello", wantStatus: http.StatusTeapot, wantURI: "/users"},
		{name: "upstream down", method: http.MethodGet, target: "/", upstreamDown: true, wantStatus: http.StatusBadGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			var gotBody []byte
			var readErr error
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				gotBody, readErr = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusTeapot)
			}))
			defer srv.Close()
			if tt.upstreamDown {
				srv.Close()
			}

			upstream, err := url.Parse(srv.URL + tt.basePath)
			if err != nil {
				t.Fatalf("parse upstream URL: %v", err)
			}
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, strings.NewReader(tt.body))
			req.RemoteAddr = "192.0.2.1:1234"
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
			rec := httptest.NewRecorder()

			New(upstream, http.DefaultTransport, slog.New(slog.DiscardHandler)).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.upstreamDown {
				return
			}
			if readErr != nil {
				t.Fatalf("read upstream request body: %v", readErr)
			}
			if got.Method != tt.method {
				t.Errorf("method = %q, want %q", got.Method, tt.method)
			}
			if got.RequestURI != tt.wantURI {
				t.Errorf("URI = %q, want %q", got.RequestURI, tt.wantURI)
			}
			if string(gotBody) != tt.body {
				t.Errorf("body = %q, want %q", gotBody, tt.body)
			}
			if got.Host != upstream.Host {
				t.Errorf("Host = %q, want %q", got.Host, upstream.Host)
			}
			if xff := got.Header.Get("X-Forwarded-For"); xff != "192.0.2.1" {
				t.Errorf("X-Forwarded-For = %q, want the peer IP only", xff)
			}
		})
	}
}
