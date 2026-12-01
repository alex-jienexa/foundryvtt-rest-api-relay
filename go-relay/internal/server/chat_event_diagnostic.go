package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/rs/zerolog/log"
)

const maxChatEventDiagnosticBytes = 16 * 1024

// logIncomingChatEventStructure is deliberately opt-in. It records the complete
// key/type shape before any visibility or public-only filtering, while masking
// message text, identities, whisper recipients, and arbitrary scalar values.
func logIncomingChatEventStructure(clientID string, data map[string]interface{}) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("CHAT_EVENT_DUMP")), "true") {
		return
	}

	safe := redactChatDiagnosticValue("", data)
	encoded, err := json.Marshal(safe)
	if err != nil {
		log.Warn().Err(err).Str("clientId", clientID).Msg("Could not encode incoming chat event structure")
		return
	}
	originalBytes := len(encoded)
	truncated := false
	if len(encoded) > maxChatEventDiagnosticBytes {
		encoded = encoded[:maxChatEventDiagnosticBytes]
		truncated = true
	}

	log.Warn().
		Str("clientId", clientID).
		Str("structure", string(encoded)).
		Bool("truncated", truncated).
		Int("originalBytes", originalBytes).
		Msg("Incoming chat event structure (diagnostic; values redacted)")
}

func redactChatDiagnosticValue(key string, value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(typed))
		for childKey, childValue := range typed {
			out[childKey] = redactChatDiagnosticValue(childKey, childValue)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(typed))
		for i, childValue := range typed {
			out[i] = redactChatDiagnosticValue(key, childValue)
		}
		return out
	case []string:
		out := make([]interface{}, len(typed))
		for i, childValue := range typed {
			out[i] = redactChatDiagnosticValue(key, childValue)
		}
		return out
	case string:
		switch key {
		case "eventType", "type", "style":
			return typed
		default:
			return fmt.Sprintf("<redacted:string,len=%d>", len(typed))
		}
	case bool:
		switch key {
		case "blind", "isRoll":
			return typed
		default:
			return "<redacted:boolean>"
		}
	case nil:
		return nil
	default:
		// Keep schema discriminator numbers because they determine message shape.
		if key == "type" || key == "style" {
			return typed
		}
		// Keep the JSON scalar type, but not the value (IDs, timestamps, totals,
		// recipient IDs, and arbitrary module data can all be sensitive).
		switch typed.(type) {
		case float64, float32, int, int64, uint64, json.Number:
			return "<redacted:number>"
		default:
			return fmt.Sprintf("<redacted:%T>", value)
		}
	}
}
