package proxy

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMetrics(t *testing.T) {
	type request struct {
		latency time.Duration
		handler http.HandlerFunc
	}
	status := func(codes ...int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			for _, code := range codes {
				w.WriteHeader(code)
			}
		}
	}
	tests := []struct {
		name     string
		requests []request
		want     []string
	}{
		{
			name: "no requests",
			want: []string{
				"proxy_requests_total 0",
				"proxy_errors_total 0",
				`proxy_request_duration_seconds_bucket{le="+Inf"} 0`,
				"proxy_request_duration_seconds_sum 0",
			},
		},
		{
			name: "only 5xx are errors",
			requests: []request{
				{handler: status(200)}, {handler: status(404)}, {handler: status(429)},
				{handler: status(500)}, {handler: status(503)},
			},
			want: []string{"proxy_requests_total 5", "proxy_errors_total 2"},
		},
		{
			name:     "implicit 200",
			requests: []request{{handler: func(http.ResponseWriter, *http.Request) {}}},
			want:     []string{"proxy_requests_total 1", "proxy_errors_total 0"},
		},
		{
			name:     "informational status is not final",
			requests: []request{{handler: status(103, 502)}},
			want:     []string{"proxy_errors_total 1"},
		},
		{
			name:     "aborted response",
			requests: []request{{handler: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }}},
			want:     []string{"proxy_requests_total 1", "proxy_errors_total 1"},
		},
		{
			name: "latency histogram is cumulative",
			requests: []request{
				{latency: 5 * time.Millisecond, handler: status(200)},
				{latency: 250 * time.Millisecond, handler: status(200)},
				{latency: time.Minute, handler: status(200)},
			},
			want: []string{
				`proxy_request_duration_seconds_bucket{le="0.005"} 1`,
				`proxy_request_duration_seconds_bucket{le="0.1"} 1`,
				`proxy_request_duration_seconds_bucket{le="0.25"} 2`,
				`proxy_request_duration_seconds_bucket{le="30"} 2`,
				`proxy_request_duration_seconds_bucket{le="+Inf"} 3`,
				"proxy_request_duration_seconds_sum 60.255",
				"proxy_request_duration_seconds_count 3",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMetrics()
			now := time.Unix(1_000_000, 0)
			m.now = func() time.Time { return now }

			for _, r := range tt.requests {
				h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					now = now.Add(r.latency)
					r.handler(w, req)
				}))
				func() {
					defer func() {
						if v := recover(); v != nil && v != http.ErrAbortHandler {
							panic(v)
						}
					}()
					h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
				}()
			}

			rec := httptest.NewRecorder()
			m.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
			lines := strings.Split(rec.Body.String(), "\n")
			for _, want := range tt.want {
				if !slices.Contains(lines, want) {
					t.Errorf("missing line %q in:\n%s", want, rec.Body)
				}
			}
		})
	}
}

func TestMetricsMiddlewareKeepsResponseController(t *testing.T) {
	tests := []struct {
		name string
		call func(*http.ResponseController) error
	}{
		{name: "flush", call: (*http.ResponseController).Flush},
		{name: "write deadline", call: func(c *http.ResponseController) error { return c.SetWriteDeadline(time.Time{}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := make(chan error, 1)
			srv := httptest.NewServer(NewMetrics().Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				errs <- tt.call(http.NewResponseController(w))
			})))
			defer srv.Close()
			resp, err := srv.Client().Get(srv.URL)
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			if err := resp.Body.Close(); err != nil {
				t.Errorf("close body: %v", err)
			}
			if err := <-errs; err != nil {
				t.Errorf("ResponseController call: %v", err)
			}
		})
	}
}
