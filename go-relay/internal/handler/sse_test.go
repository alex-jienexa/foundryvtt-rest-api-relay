package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/handler/helpers"
)

func sseRequestWithScope(clientID, userID string, key *helpers.ScopedKeyInfo) *http.Request {
	req := httptest.NewRequest("GET", "/chat/subscribe?clientId="+clientID+"&userId="+userID, nil)
	if key == nil {
		return req
	}
	ctx := context.WithValue(req.Context(), helpers.RequestContextKey, &helpers.RequestContext{ScopedKey: key})
	return req.WithContext(ctx)
}

func TestResolveSSEUserIDEnforcesScopedClientAndUser(t *testing.T) {
	key := &helpers.ScopedKeyInfo{
		ScopedClientID: "world-1",
		ScopedUserID:   "player-1",
	}
	tests := []struct {
		name       string
		clientID   string
		requested  string
		wantUserID string
		wantOK     bool
	}{
		{name: "implicit scoped user", clientID: "world-1", wantUserID: "player-1", wantOK: true},
		{name: "matching explicit user", clientID: "world-1", requested: "player-1", wantUserID: "player-1", wantOK: true},
		{name: "reject user override", clientID: "world-1", requested: "gm-user", wantOK: false},
		{name: "reject another client", clientID: "world-2", wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := sseRequestWithScope(test.clientID, test.requested, key)
			got, ok := resolveSSEUserID(req, test.clientID)
			if got != test.wantUserID || ok != test.wantOK {
				t.Fatalf("resolveSSEUserID() = %q, %v; want %q, %v", got, ok, test.wantUserID, test.wantOK)
			}
		})
	}
}

func TestResolveSSEUserIDSupportsPerClientUserScope(t *testing.T) {
	key := &helpers.ScopedKeyInfo{
		ScopedClientIDs: []string{"world-1", "world-2"},
		ScopedUserIDs: map[string]string{
			"world-1": "player-1",
			"world-2": "player-2",
		},
	}
	req := sseRequestWithScope("world-2", "", key)
	got, ok := resolveSSEUserID(req, "world-2")
	if !ok || got != "player-2" {
		t.Fatalf("resolveSSEUserID() = %q, %v; want player-2, true", got, ok)
	}
}

func TestResolveSSEUserIDKeepsUnscopedQueryBehavior(t *testing.T) {
	req := sseRequestWithScope("world-1", "player-1", nil)
	got, ok := resolveSSEUserID(req, "world-1")
	if !ok || got != "player-1" {
		t.Fatalf("resolveSSEUserID() = %q, %v; want player-1, true", got, ok)
	}
}

func TestHasSSEChatScopesRequiresBothClientAndUserBinding(t *testing.T) {
	tests := []struct {
		name string
		key  *helpers.ScopedKeyInfo
		want bool
	}{
		{name: "both scopes", key: &helpers.ScopedKeyInfo{ScopedClientID: "world-1", ScopedUserID: "player-1"}, want: true},
		{name: "missing client scope", key: &helpers.ScopedKeyInfo{ScopedUserID: "player-1"}, want: false},
		{name: "missing user scope", key: &helpers.ScopedKeyInfo{ScopedClientID: "world-1"}, want: false},
		{name: "unscoped key", key: &helpers.ScopedKeyInfo{}, want: false},
		{name: "per-client scopes", key: &helpers.ScopedKeyInfo{
			ScopedClientIDs: []string{"world-1"},
			ScopedUserIDs:   map[string]string{"world-1": "player-1"},
		}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := hasSSEChatScopes(&helpers.RequestContext{ScopedKey: test.key}, "world-1", false)
			if got != test.want {
				t.Fatalf("hasSSEChatScopes() = %v, want %v", got, test.want)
			}
		})
	}
}


func TestHasSSEChatScopesAllowsPublicOnlyWithExactlyOneClientBinding(t *testing.T) {
	tests := []struct {
		name string
		key  *helpers.ScopedKeyInfo
		want bool
	}{
		{name: "single direct client binding", key: &helpers.ScopedKeyInfo{ScopedClientID: "world-1"}, want: true},
		{name: "single list client binding", key: &helpers.ScopedKeyInfo{ScopedClientIDs: []string{"world-1"}}, want: true},
		{name: "multi-client binding rejected", key: &helpers.ScopedKeyInfo{ScopedClientIDs: []string{"world-1", "world-2"}}, want: false},
		{name: "another client rejected", key: &helpers.ScopedKeyInfo{ScopedClientID: "world-2"}, want: false},
		{name: "unbound key rejected", key: &helpers.ScopedKeyInfo{}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := hasSSEChatScopes(&helpers.RequestContext{ScopedKey: test.key}, "world-1", true)
			if got != test.want {
				t.Fatalf("hasSSEChatScopes(publicOnly) = %v, want %v", got, test.want)
			}
		})
	}
}
