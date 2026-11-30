package server

import (
	"net/http/httptest"
	"testing"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/handler/helpers"
)

func TestChatEventVisibleToScopedUser(t *testing.T) {
	tests := []struct {
		name string
		data map[string]interface{}
		want bool
	}{
		{name: "public with explicit empty whisper list", data: map[string]interface{}{"whisper": []interface{}{}}, want: true},
		{name: "private to scoped user", data: map[string]interface{}{"whisper": []interface{}{"player-1"}}, want: true},
		{name: "private to another user", data: map[string]interface{}{"whisper": []interface{}{"player-2"}}, want: false},
		{name: "missing whisper metadata", data: map[string]interface{}{}, want: false},
		{name: "null whisper metadata", data: map[string]interface{}{"whisper": nil}, want: false},
		{name: "malformed whisper recipient", data: map[string]interface{}{"whisper": []interface{}{42}}, want: false},
		{name: "blind message", data: map[string]interface{}{"whisper": []interface{}{}, "blind": true}, want: false},
		{name: "malformed blind flag", data: map[string]interface{}{"whisper": []interface{}{}, "blind": "true"}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := chatEventVisibleToUser(test.data, "player-1"); got != test.want {
				t.Fatalf("chatEventVisibleToUser() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestChatEventVisibilityWithoutUserScopePreservesLegacyFanout(t *testing.T) {
	if !chatEventVisibleToUser(map[string]interface{}{}, "") {
		t.Fatal("unscoped legacy subscriber should retain existing fanout behavior")
	}
}

func TestFanoutChatEventDoesNotSendOtherUsersWhispersToScopedSubscriber(t *testing.T) {
	tests := []struct {
		name string
		data map[string]interface{}
	}{
		{name: "whisper to another user", data: map[string]interface{}{"id": "m1", "whisper": []interface{}{"player-2"}}},
		{name: "missing whisper metadata", data: map[string]interface{}{"id": "m2"}},
		{name: "blind event", data: map[string]interface{}{"id": "m3", "whisper": []interface{}{}, "blind": true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := helpers.NewSSEManager()
			recorder := httptest.NewRecorder()
			done := make(chan struct{})
			defer close(done)
			manager.AddChatSSE(&helpers.SSEConnection{
				W: recorder, Flusher: recorder, ClientID: "world-1",
				Filters: helpers.SSEFilters{UserID: "player-1"}, Done: done,
			})
			server := &Server{SSEManager: manager}
			server.fanoutChatEvent("world-1", test.data)
			if recorder.Body.Len() != 0 {
				t.Fatalf("private/unknown chat event was forwarded: %s", recorder.Body.String())
			}
		})
	}
}
