package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/handler/helpers"
)

func TestChatSendBuildPayloadMapsLegacyTypesToBaseDocument(t *testing.T) {
	build := chatSend().BuildPayload
	for _, legacyType := range []float64{0, 1, 2, 3} {
		t.Run(string(rune('0'+int(legacyType))), func(t *testing.T) {
			params := helpers.Params{
				"content":  "Hello from Discord",
				"chatType": legacyType,
				"whisper":  []interface{}{},
				"speaker":  "actor-id",
				"clientId": "world-id",
			}

			got := build(params, httptest.NewRequest("POST", "/chat", nil))
			if got["chatType"] != "base" {
				t.Fatalf("chatType = %#v, want %q", got["chatType"], "base")
			}
			if got["content"] != params["content"] || got["speaker"] != params["speaker"] {
				t.Fatalf("unrelated payload fields changed: %#v", got)
			}
			if _, exists := got["clientId"]; exists {
				t.Fatalf("clientId must not be forwarded in WS payload: %#v", got)
			}
		})
	}
}

func TestChatSendBuildPayloadLeavesMissingAndUnsupportedTypeAlone(t *testing.T) {
	build := chatSend().BuildPayload
	for name, params := range map[string]helpers.Params{
		"missing":     {"content": "hello"},
		"unsupported": {"content": "hello", "chatType": float64(4)},
	} {
		t.Run(name, func(t *testing.T) {
			got := build(params, httptest.NewRequest("POST", "/chat", nil))
			if name == "missing" {
				if _, exists := got["chatType"]; exists {
					t.Fatalf("chatType unexpectedly added: %#v", got)
				}
			} else if got["chatType"] != float64(4) {
				t.Fatalf("unsupported chatType changed: %#v", got["chatType"])
			}
		})
	}
}
