package ws

import (
	"testing"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/model"
)

func TestClientWSHasAnyScope(t *testing.T) {
	tests := []struct {
		name     string
		state    *clientWSState
		required []string
		want     bool
	}{
		{
			name:     "master key remains unrestricted",
			state:    &clientWSState{},
			required: []string{model.ScopeChatSend},
			want:     true,
		},
		{
			name:     "scoped key with matching scope",
			state:    &clientWSState{scoped: true, scopes: []string{model.ScopeChatSend}},
			required: []string{model.ScopeChatSend, model.ScopeChatWrite},
			want:     true,
		},
		{
			name:     "legacy chat write scope remains accepted for sending",
			state:    &clientWSState{scoped: true, scopes: []string{model.ScopeChatWrite}},
			required: []string{model.ScopeChatSend, model.ScopeChatWrite},
			want:     true,
		},
		{
			name:     "scoped key without matching scope",
			state:    &clientWSState{scoped: true, scopes: []string{model.ScopeSearch}},
			required: []string{model.ScopeChatSend, model.ScopeChatWrite},
			want:     false,
		},
		{
			name:     "empty scoped key grants nothing",
			state:    &clientWSState{scoped: true},
			required: []string{model.ScopeSearch},
			want:     false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clientWSHasAnyScope(tt.state, tt.required...); got != tt.want {
				t.Fatalf("clientWSHasAnyScope() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClientWSRequiredScope(t *testing.T) {
	tests := []struct {
		action string
		want   []string
		ok     bool
	}{
		{action: "chat-send", want: []string{model.ScopeChatSend, model.ScopeChatWrite}, ok: true},
		{action: "chat-delete", want: []string{model.ScopeChatWrite}, ok: true},
		{action: "search", want: []string{model.ScopeSearch}, ok: true},
		{action: "create", want: []string{model.ScopeEntityWrite}, ok: true},
		{action: "not-a-real-action", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			got, ok := clientWSRequiredScope(tt.action)
			if ok != tt.ok {
				t.Fatalf("clientWSRequiredScope() ok = %v, want %v", ok, tt.ok)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("clientWSRequiredScope() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("clientWSRequiredScope() = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestEveryPendingRequestHasScopeMapping(t *testing.T) {
	for action := range PendingRequestTypes {
		if _, ok := clientWSRequiredScope(action); !ok {
			t.Errorf("PendingRequestTypes action %q has no scope mapping", action)
		}
	}
}

func TestClientWSEventSubscriptionAllowed(t *testing.T) {
	tests := []struct {
		name    string
		state   *clientWSState
		channel string
		want    bool
	}{
		{name: "master can subscribe to chat", state: &clientWSState{}, channel: "chat-events", want: true},
		{name: "scoped key cannot use unfiltered chat websocket", state: &clientWSState{scoped: true, scopes: []string{model.ScopeChatSubscribe}}, channel: "chat-events", want: false},
		{name: "scoped key with events scope can subscribe to hooks", state: &clientWSState{scoped: true, scopes: []string{model.ScopeEventsSubscribe}}, channel: "hooks", want: true},
		{name: "scoped key without events scope cannot subscribe to hooks", state: &clientWSState{scoped: true, scopes: []string{model.ScopeSearch}}, channel: "hooks", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clientWSEventSubscriptionAllowed(tt.state, tt.channel); got != tt.want {
				t.Fatalf("clientWSEventSubscriptionAllowed() = %v, want %v", got, tt.want)
			}
		})
	}
}
