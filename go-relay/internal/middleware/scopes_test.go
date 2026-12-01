package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/handler/helpers"
)

func TestRequireAnyScope(t *testing.T) {
	tests := []struct {
		name       string
		requestCtx *helpers.RequestContext
		wantStatus int
		wantCalls  int
	}{
		{name: "chat send scope", requestCtx: &helpers.RequestContext{ScopedKey: &helpers.ScopedKeyInfo{Scopes: []string{"chat:send"}}}, wantStatus: http.StatusNoContent, wantCalls: 1},
		{name: "legacy chat write scope", requestCtx: &helpers.RequestContext{ScopedKey: &helpers.ScopedKeyInfo{Scopes: []string{"chat:write"}}}, wantStatus: http.StatusNoContent, wantCalls: 1},
		{name: "unrelated scope", requestCtx: &helpers.RequestContext{ScopedKey: &helpers.ScopedKeyInfo{Scopes: []string{"chat:read"}}}, wantStatus: http.StatusForbidden},
		{name: "master key", requestCtx: &helpers.RequestContext{}, wantStatus: http.StatusNoContent, wantCalls: 1},
		{name: "missing request context", wantStatus: http.StatusUnauthorized},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodPost, "/chat", nil)
			if test.requestCtx != nil {
				req = req.WithContext(context.WithValue(req.Context(), helpers.RequestContextKey, test.requestCtx))
			}
			rec := httptest.NewRecorder()
			RequireAnyScope("chat:send", "chat:write")(next).ServeHTTP(rec, req)
			if rec.Code != test.wantStatus || calls != test.wantCalls {
				t.Fatalf("status/calls = %d/%d, want %d/%d", rec.Code, calls, test.wantStatus, test.wantCalls)
			}
		})
	}
}
