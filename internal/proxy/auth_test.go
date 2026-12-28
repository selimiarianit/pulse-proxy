package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireBearerToken(t *testing.T) {
	const token = "s3cret"
	tests := []struct {
		name          string
		token         string
		authorization string
		wantStatus    int
	}{
		{name: "empty token allows everyone", wantStatus: http.StatusOK},
		{name: "empty token ignores the header", authorization: "Bearer anything", wantStatus: http.StatusOK},
		{name: "correct token", token: token, authorization: "Bearer s3cret", wantStatus: http.StatusOK},
		{name: "scheme is case-insensitive", token: token, authorization: "bearer s3cret", wantStatus: http.StatusOK},
		{name: "missing header", token: token, wantStatus: http.StatusUnauthorized},
		{name: "wrong token of equal length", token: token, authorization: "Bearer s3creT", wantStatus: http.StatusUnauthorized},
		{name: "token prefix", token: token, authorization: "Bearer s3c", wantStatus: http.StatusUnauthorized},
		{name: "token with suffix", token: token, authorization: "Bearer s3cret1", wantStatus: http.StatusUnauthorized},
		{name: "malformed: scheme only", token: token, authorization: "Bearer", wantStatus: http.StatusUnauthorized},
		{name: "malformed: empty credentials", token: token, authorization: "Bearer ", wantStatus: http.StatusUnauthorized},
		{name: "malformed: token without scheme", token: token, authorization: "s3cret", wantStatus: http.StatusUnauthorized},
		{name: "malformed: no separator", token: token, authorization: "Bearers3cret", wantStatus: http.StatusUnauthorized},
		{name: "malformed: extra field", token: token, authorization: "Bearer s3cret extra", wantStatus: http.StatusUnauthorized},
		{name: "other scheme", token: token, authorization: "Basic s3cret", wantStatus: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			h := RequireBearerToken(tt.token, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
			if tt.authorization != "" {
				req.Header.Set("Authorization", tt.authorization)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if wantCalled := tt.wantStatus == http.StatusOK; called != wantCalled {
				t.Errorf("next handler called = %v, want %v", called, wantCalled)
			}
			wantChallenge := ""
			if tt.wantStatus == http.StatusUnauthorized {
				wantChallenge = "Bearer"
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != wantChallenge {
				t.Errorf("WWW-Authenticate = %q, want %q", got, wantChallenge)
			}
		})
	}
}
