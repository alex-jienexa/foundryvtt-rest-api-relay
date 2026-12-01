package server

import (
	"testing"
)

func TestRedactChatDiagnosticValuePreservesStructureAndMasksValues(t *testing.T) {
	input := map[string]interface{}{
		"type": "chat-event",
		"data": map[string]interface{}{
			"eventType": "create",
			"data": map[string]interface{}{
				"type":      "base",
				"style":     float64(1),
				"blind":     false,
				"content":   "private game text",
				"whisper":   []interface{}{"user-secret"},
				"author":    map[string]interface{}{"id": "user-secret", "name": "Player"},
				"timestamp": float64(1796121661496),
			},
		},
	}

	got, ok := redactChatDiagnosticValue("", input).(map[string]interface{})
	if !ok {
		t.Fatalf("redacted root has type %T, want map", got)
	}
	envelope := got["data"].(map[string]interface{})
	if envelope["eventType"] != "create" {
		t.Fatalf("eventType was not preserved: %#v", envelope["eventType"])
	}
	message := envelope["data"].(map[string]interface{})
	if message["type"] != "base" || message["style"] != float64(1) || message["blind"] != false {
		t.Fatalf("schema discriminator values were not preserved: %#v", message)
	}
	if message["content"] == "private game text" {
		t.Fatal("message content leaked into diagnostic structure")
	}
	recipients := message["whisper"].([]interface{})
	if len(recipients) != 1 || recipients[0] == "user-secret" {
		t.Fatalf("whisper recipient was not masked: %#v", recipients)
	}
	author := message["author"].(map[string]interface{})
	if author["id"] == "user-secret" || author["name"] == "Player" {
		t.Fatalf("author identity leaked: %#v", author)
	}
	if message["timestamp"] != "<redacted:number>" {
		t.Fatalf("timestamp should retain only its scalar type: %#v", message["timestamp"])
	}
}

func TestRedactChatDiagnosticValuePreservesNullAndArrayLength(t *testing.T) {
	input := map[string]interface{}{
		"whisper": []interface{}{"one", "two"},
		"blind":   true,
		"rolls":   []interface{}{},
		"extra":   nil,
	}
	got := redactChatDiagnosticValue("", input).(map[string]interface{})
	if got["blind"] != true {
		t.Fatalf("blind flag was not preserved: %#v", got["blind"])
	}
	if len(got["whisper"].([]interface{})) != 2 {
		t.Fatalf("whisper array length was not preserved: %#v", got["whisper"])
	}
	if got["extra"] != nil {
		t.Fatalf("null field was not preserved: %#v", got["extra"])
	}
}
