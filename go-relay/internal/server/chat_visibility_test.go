package server

import (
	"fmt"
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

func publicTextChatEvent() map[string]interface{} {
	return map[string]interface{}{
		"eventType": "create",
		"id":        "message-1",
		"type":      float64(0),
		"content":   "Hello, Westmarch!",
		"speaker":   "Test Speaker",
		"whisper":   []interface{}{},
		"blind":     false,
		"isRoll":    false,
		"flags":     map[string]interface{}{"module": map[string]interface{}{"secret": "must-not-leak"}},
		"roll":      map[string]interface{}{"total": 42},
	}
}

func TestPublicChatEventPayloadFailsClosed(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]interface{})
	}{
		{name: "missing event type", mutate: func(d map[string]interface{}) { delete(d, "eventType") }},
		{name: "update event", mutate: func(d map[string]interface{}) { d["eventType"] = "update" }},
		{name: "delete event", mutate: func(d map[string]interface{}) { d["eventType"] = "delete" }},
		{name: "missing whisper", mutate: func(d map[string]interface{}) { delete(d, "whisper") }},
		{name: "null whisper", mutate: func(d map[string]interface{}) { d["whisper"] = nil }},
		{name: "malformed whisper", mutate: func(d map[string]interface{}) { d["whisper"] = "public" }},
		{name: "whisper recipient", mutate: func(d map[string]interface{}) { d["whisper"] = []interface{}{"gm"} }},
		{name: "missing blind", mutate: func(d map[string]interface{}) { delete(d, "blind") }},
		{name: "blind message", mutate: func(d map[string]interface{}) { d["blind"] = true }},
		{name: "malformed blind", mutate: func(d map[string]interface{}) { d["blind"] = "false" }},
		{name: "missing isRoll", mutate: func(d map[string]interface{}) { delete(d, "isRoll") }},
		{name: "roll message", mutate: func(d map[string]interface{}) { d["isRoll"] = true }},
		{name: "missing type", mutate: func(d map[string]interface{}) { delete(d, "type") }},
		{name: "whisper type", mutate: func(d map[string]interface{}) { d["type"] = float64(3) }},
		{name: "roll type", mutate: func(d map[string]interface{}) { d["type"] = float64(4) }},
		{name: "IC type not supported", mutate: func(d map[string]interface{}) { d["type"] = float64(1) }},
		{name: "emote type not supported", mutate: func(d map[string]interface{}) { d["type"] = float64(2) }},
		{name: "unknown type", mutate: func(d map[string]interface{}) { d["type"] = float64(99) }},
		{name: "missing message id", mutate: func(d map[string]interface{}) { delete(d, "id") }},
		{name: "missing content", mutate: func(d map[string]interface{}) { delete(d, "content") }},
		{name: "non-text content", mutate: func(d map[string]interface{}) { d["content"] = map[string]interface{}{"text": "hello"} }},
		{name: "empty content", mutate: func(d map[string]interface{}) { d["content"] = "  " }},
		{name: "unsupported html content", mutate: func(d map[string]interface{}) { d["content"] = "<a href=\"https://example.com\">Hello</a>" }},
		{name: "item card content", mutate: func(d map[string]interface{}) { d["content"] = "<div class='item-card'>Sword</div>" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := publicTextChatEvent()
			test.mutate(data)
			if payload, ok := publicChatEventPayload(data); ok {
				t.Fatalf("publicChatEventPayload unexpectedly accepted event: %#v", payload)
			}
		})
	}
}

func TestPublicChatEventPayloadAllowlist(t *testing.T) {
	payload, ok := publicChatEventPayload(publicTextChatEvent())
	if !ok {
		t.Fatal("expected ordinary public text event to pass")
	}
	if payload["content"] != "Hello, Westmarch!" || payload["type"] != "base" || payload["id"] != "message-1" {
		t.Fatalf("unexpected sanitized message: %#v", payload)
	}
	if _, exists := payload["flags"]; exists {
		t.Fatal("arbitrary flags must not be forwarded")
	}
	if _, exists := payload["roll"]; exists {
		t.Fatal("roll/document data must not be forwarded")
	}
	if payload["isRoll"] != false || payload["blind"] != false {
		t.Fatalf("privacy markers missing from sanitized payload: %#v", payload)
	}
	if whisper, ok := payload["whisper"].([]string); !ok || len(whisper) != 0 {
		t.Fatalf("public whisper metadata not preserved: %#v", payload["whisper"])
	}
}

func TestFanoutChatEventPublicOnlySuppressesPrivateAndRichEvents(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]interface{})
	}{
		{name: "whisper", mutate: func(d map[string]interface{}) { d["whisper"] = []interface{}{"player-2"} }},
		{name: "blind", mutate: func(d map[string]interface{}) { d["blind"] = true }},
		{name: "roll", mutate: func(d map[string]interface{}) { d["isRoll"] = true }},
		{name: "update", mutate: func(d map[string]interface{}) { d["eventType"] = "update" }},
		{name: "rich content", mutate: func(d map[string]interface{}) { d["content"] = "<div class=\"item-card\">secret</div>" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager := helpers.NewSSEManager()
			recorder := httptest.NewRecorder()
			done := make(chan struct{})
			defer close(done)
			manager.AddChatSSE(&helpers.SSEConnection{
				W: recorder, Flusher: recorder, ClientID: "world-1",
				Filters: helpers.SSEFilters{PublicOnly: true}, Done: done,
			})
			server := &Server{SSEManager: manager}
			data := publicTextChatEvent()
			test.mutate(data)
			server.fanoutChatEvent("world-1", data)
			if recorder.Body.Len() != 0 {
				t.Fatalf("non-public event was forwarded: %s", recorder.Body.String())
			}
		})
	}
}

func TestPublicChatEventPayloadAcceptsFoundryV14BaseOOCMessage(t *testing.T) {
	data := publicTextChatEvent()
	data["type"] = "base"
	data["style"] = float64(1)

	payload, ok := publicChatEventPayload(data)
	if !ok {
		t.Fatal("expected Foundry V14 base/style=1 public text event to pass")
	}
	if payload["type"] != "base" || payload["content"] != "Hello, Westmarch!" {
		t.Fatalf("unexpected sanitized V14 message: %#v", payload)
	}
}

func TestPublicChatEventPayloadAcceptsV14PresentationStyles(t *testing.T) {
	for _, style := range []float64{0, 1, 2, 3, 4} {
		t.Run(fmt.Sprintf("style-%v", style), func(t *testing.T) {
			data := publicTextChatEvent()
			data["type"] = "base"
			data["style"] = style
			if payload, ok := publicChatEventPayload(data); !ok {
				t.Fatalf("public V14 base message with presentation style %v was rejected: %#v", style, payload)
			}
		})
	}
}

func TestPublicChatEventPayloadAcceptsObservedV14PublicAndCharacterMessages(t *testing.T) {
	for _, test := range []struct {
		name       string
		speaker    map[string]interface{}
		wantAuthor string
	}{
		{name: "public message", speaker: map[string]interface{}{}, wantAuthor: "Player One"},
		{name: "character message", speaker: map[string]interface{}{"actor": "Actor.secret", "alias": "Вихорь", "scene": "Scene.secret", "token": "Token.secret"}, wantAuthor: "[Вихорь (Player One)]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wrapped := map[string]interface{}{
				"type": "chat-event",
				"data": map[string]interface{}{
					"eventType": "create",
					"data": map[string]interface{}{
						"id": "message-v14", "type": "base",
						"content": "<p>Привет!</p>", "whisper": []interface{}{},
						"isRoll": false, "rolls": []interface{}{},
						"speaker": test.speaker,
						"author":  map[string]interface{}{"id": "player-1", "name": "Player One"},
					},
				},
			}
			payload, ok := publicChatEventPayload(wrapped)
			if !ok {
				t.Fatal("observed V14 message without blind/style fields should be accepted")
			}
			author, ok := payload["author"].(map[string]interface{})
			if !ok || author["name"] != test.wantAuthor {
				t.Fatalf("author name = %#v, want %q", payload["author"], test.wantAuthor)
			}
			if speaker, ok := payload["speaker"].(map[string]interface{}); ok {
				if _, leaked := speaker["actor"]; leaked {
					t.Fatal("speaker actor identifier must not be forwarded")
				}
			}
		})
	}
}

func TestPublicChatEventPayloadStillRejectsObservedPrivateV14MessageWithoutBlindFlag(t *testing.T) {
	message := map[string]interface{}{
		"id": "private-v14", "type": "base", "content": "secret",
		"whisper": []interface{}{"gm-user", "other-user"},
		"isRoll":  false, "rolls": []interface{}{},
	}
	wrapped := map[string]interface{}{
		"type": "chat-event",
		"data": map[string]interface{}{"eventType": "create", "data": message},
	}
	if payload, ok := publicChatEventPayload(wrapped); ok {
		t.Fatalf("private V14 message without blind field was accepted: %#v", payload)
	}
}

func TestPublicChatEventPayloadRejectsNonBaseFoundryV14DocumentTypes(t *testing.T) {
	for _, documentType := range []string{"other", "roll", "whisper"} {
		t.Run(documentType, func(t *testing.T) {
			data := publicTextChatEvent()
			data["type"] = documentType
			data["style"] = float64(1)
			if payload, ok := publicChatEventPayload(data); ok {
				t.Fatalf("non-base V14 document type was accepted: %#v", payload)
			}
		})
	}
}

func TestPublicChatEventPayloadUnwrapsActualFoundryModuleEnvelope(t *testing.T) {
	wrapped := map[string]interface{}{
		"type": "chat-event",
		"data": map[string]interface{}{
			"eventType": "create",
			"data":      publicTextChatEvent(),
		},
	}
	payload, ok := publicChatEventPayload(wrapped)
	if !ok {
		t.Fatal("expected actual Foundry module chat-event envelope to pass")
	}
	if payload["content"] != "Hello, Westmarch!" || payload["type"] != "base" {
		t.Fatalf("unexpected flattened message: %#v", payload)
	}
	if _, exists := payload["flags"]; exists {
		t.Fatal("Foundry flags must not be included in the forwarded payload")
	}
}

func TestPublicOnlyFanoutRejectsWhisperInActualFoundryEnvelope(t *testing.T) {
	manager := helpers.NewSSEManager()
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	defer close(done)
	manager.AddChatSSE(&helpers.SSEConnection{
		W: recorder, Flusher: recorder, ClientID: "world-1",
		Filters: helpers.SSEFilters{PublicOnly: true}, Done: done,
	})
	message := publicTextChatEvent()
	message["whisper"] = []interface{}{"gm-user"}
	wrapped := map[string]interface{}{
		"type": "chat-event",
		"data": map[string]interface{}{"eventType": "create", "data": message},
	}
	server := &Server{SSEManager: manager}
	server.fanoutChatEvent("world-1", wrapped)
	if recorder.Body.Len() != 0 {
		t.Fatalf("Foundry whisper envelope was forwarded: %s", recorder.Body.String())
	}
}

func TestPublicChatPayloadPreservesOnlySafeAuthorAndSpeakerFields(t *testing.T) {
	data := publicTextChatEvent()
	data["author"] = map[string]interface{}{
		"id": "player-1", "name": "Player One", "role": 4,
	}
	data["speaker"] = map[string]interface{}{
		"alias": "The Wanderer", "actor": "Actor.secret", "scene": "Scene.secret",
	}
	data["timestamp"] = float64(1730000000)

	payload, ok := publicChatEventPayload(data)
	if !ok {
		t.Fatal("expected ordinary public message to pass")
	}
	author, ok := payload["author"].(map[string]interface{})
	if !ok || author["id"] != "player-1" || author["name"] != "[The Wanderer (Player One)]" {
		t.Fatalf("safe author fields missing or character attribution not formatted: %#v", payload["author"])
	}
	if _, exists := author["role"]; exists {
		t.Fatal("author role must not be forwarded")
	}
	speaker, ok := payload["speaker"].(map[string]interface{})
	if !ok || speaker["alias"] != "The Wanderer" {
		t.Fatalf("safe speaker alias missing: %#v", payload["speaker"])
	}
	if _, exists := speaker["actor"]; exists {
		t.Fatal("speaker actor metadata must not be forwarded")
	}
	if _, exists := speaker["scene"]; exists {
		t.Fatal("speaker scene metadata must not be forwarded")
	}
	if payload["timestamp"] != float64(1730000000) {
		t.Fatalf("safe timestamp missing: %#v", payload["timestamp"])
	}
}

func TestPublicChatEventPayloadRejectsNonCreateFoundryEnvelopes(t *testing.T) {
	for _, eventType := range []string{"update", "delete", "unknown"} {
		t.Run(eventType, func(t *testing.T) {
			wrapped := map[string]interface{}{
				"type": "chat-event",
				"data": map[string]interface{}{
					"eventType": eventType,
					"data":      publicTextChatEvent(),
				},
			}
			if payload, ok := publicChatEventPayload(wrapped); ok {
				t.Fatalf("non-create Foundry event was accepted: %#v", payload)
			}
		})
	}
}

func TestPublicChatEventPayloadAcceptsNativeFoundryV14Document(t *testing.T) {
	data := map[string]interface{}{
		"eventType": "create",
		"data": map[string]interface{}{
			"_id":       "Bymz9enCqDRMgKXR",
			"type":      "base",
			"style":     float64(1),
			"content":   "<p>Ну привет</p>",
			"whisper":   []interface{}{},
			"blind":     false,
			"rolls":     []interface{}{},
			"speaker":   map[string]interface{}{"alias": "Test Speaker", "actor": "Actor.secret"},
			"timestamp": float64(1796121661496),
			"author":    "1QIbSagkQ4oEC0Q1",
			"flags":     map[string]interface{}{"secret": true},
		},
	}
	payload, ok := publicChatEventPayload(data)
	if !ok {
		t.Fatal("expected native Foundry V14 public OOC document to pass")
	}
	if payload["id"] != "Bymz9enCqDRMgKXR" || payload["content"] != "Ну привет" {
		t.Fatalf("native V14 document was not normalized: %#v", payload)
	}
	if payload["isRoll"] != false || payload["type"] != "base" {
		t.Fatalf("unexpected normalized V14 metadata: %#v", payload)
	}
}

func TestPublicChatEventPayloadReportsRejectionReason(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]interface{})
		want   string
	}{
		{name: "event type", mutate: func(d map[string]interface{}) { d["eventType"] = "update" }, want: "event_type_not_create"},
		{name: "missing whisper", mutate: func(d map[string]interface{}) { delete(d, "whisper") }, want: "whisper_missing"},
		{name: "private whisper", mutate: func(d map[string]interface{}) { d["whisper"] = []interface{}{"gm"} }, want: "message_is_whisper"},
		{name: "blind", mutate: func(d map[string]interface{}) { d["blind"] = true }, want: "message_is_blind"},
		{name: "legacy non-OOC type", mutate: func(d map[string]interface{}) { d["type"] = float64(1) }, want: "legacy_message_type_not_ooc"},
		{name: "empty content", mutate: func(d map[string]interface{}) { d["content"] = "  " }, want: "content_not_plain_text_or_empty"},
		{name: "rich content", mutate: func(d map[string]interface{}) { d["content"] = "<a href=\"https://example.com\">hello</a>" }, want: "content_not_plain_text_or_empty"},
		{name: "missing id", mutate: func(d map[string]interface{}) { delete(d, "id") }, want: "message_id_missing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := publicTextChatEvent()
			test.mutate(data)
			_, ok, reason := publicChatEventPayloadWithReason(data)
			if ok {
				t.Fatal("expected event to be rejected")
			}
			if reason != test.want {
				t.Fatalf("rejection reason = %q, want %q", reason, test.want)
			}
		})
	}
}

func TestPublicChatEventPayloadAcceptsV14AndReportsNoReason(t *testing.T) {
	data := publicTextChatEvent()
	data["type"] = "base"
	data["style"] = float64(1)
	_, ok, reason := publicChatEventPayloadWithReason(data)
	if !ok || reason != "" {
		t.Fatalf("expected V14 public OOC message to pass without a reason; ok=%v reason=%q", ok, reason)
	}
}
