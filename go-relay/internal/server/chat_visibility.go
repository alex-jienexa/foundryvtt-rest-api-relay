package server

import "strings"

// chatEventVisibleToUser enforces the userId filter for chat SSE/WS subscribers.
// Public messages have an explicitly present empty whisper array. A private
// message is visible only to a listed recipient. Missing or malformed privacy
// metadata is rejected for scoped subscribers.
func chatEventMessage(data map[string]interface{}) map[string]interface{} {
	if data == nil {
		return nil
	}
	// The Foundry module sends {type:"chat-event", data:{eventType, data:message}}.
	// Retain support for the older flattened event shape used by older modules
	// and direct callers.
	envelope := data
	if nested, ok := data["data"].(map[string]interface{}); ok {
		if _, hasEventType := nested["eventType"]; hasEventType {
			envelope = nested
		}
	}
	if message, ok := envelope["data"].(map[string]interface{}); ok {
		return message
	}
	return envelope
}

// chatEventType extracts the hook event name from either the current wrapped
// module event or the legacy flattened event shape.
func chatEventType(data map[string]interface{}) string {
	if data == nil {
		return ""
	}
	envelope := data
	if nested, ok := data["data"].(map[string]interface{}); ok {
		if _, hasEventType := nested["eventType"]; hasEventType {
			envelope = nested
		}
	}
	eventType, _ := envelope["eventType"].(string)
	return eventType
}

func chatEventVisibleToUser(data map[string]interface{}, userID string) bool {
	if userID == "" {
		return true
	}
	data = chatEventMessage(data)
	if data == nil {
		return false
	}
	if rawBlind, exists := data["blind"]; exists {
		blind, ok := rawBlind.(bool)
		if !ok || blind {
			return false
		}
	}
	rawWhisper, exists := data["whisper"]
	if !exists || rawWhisper == nil {
		return false
	}
	switch recipients := rawWhisper.(type) {
	case []string:
		if len(recipients) == 0 {
			return true
		}
		for _, recipient := range recipients {
			if recipient == userID {
				return true
			}
		}
		return false
	case []interface{}:
		if len(recipients) == 0 {
			return true
		}
		for _, rawRecipient := range recipients {
			recipient, ok := rawRecipient.(string)
			if !ok {
				return false
			}
			if recipient == userID {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// publicChatEventPayload returns a minimal, allowlisted payload only for
// ordinary public text-message creation events. Every privacy or content
// attribute must be explicit; unknown/missing metadata fails closed.
func publicChatEventPayload(data map[string]interface{}) (map[string]interface{}, bool) {
	if chatEventType(data) != "create" {
		return nil, false
	}
	message := chatEventMessage(data)
	if message == nil {
		return nil, false
	}

	rawWhisper, ok := message["whisper"]
	if !ok || rawWhisper == nil {
		return nil, false
	}
	switch recipients := rawWhisper.(type) {
	case []interface{}:
		if len(recipients) != 0 {
			return nil, false
		}
	case []string:
		if len(recipients) != 0 {
			return nil, false
		}
	default:
		return nil, false
	}

	blind, ok := message["blind"].(bool)
	if !ok || blind {
		return nil, false
	}
	isRoll, ok := message["isRoll"].(bool)
	if !ok || isRoll {
		return nil, false
	}

	// Foundry V14 separates the ChatMessage document type ("base") from
	// its presentation style (style). The legacy numeric "type" values are
	// not present in V14 ChatMessage documents; ordinary OOC messages are
	// represented as type="base", style=1. Keep accepting the legacy shape
	// for compatibility with older module versions.
	messageType, hasMessageType := message["type"]
	if !hasMessageType {
		return nil, false
	}
	if legacyType, ok := messageType.(float64); ok {
		if legacyType != 0 {
			return nil, false
		}
	} else if legacyType, ok := messageType.(int); ok {
		if legacyType != 0 {
			return nil, false
		}
	} else if documentType, ok := messageType.(string); ok {
		if documentType != "base" {
			return nil, false
		}
		style, ok := message["style"]
		if !ok {
			return nil, false
		}
		switch value := style.(type) {
		case float64:
			if value != 1 {
				return nil, false
			}
		case int:
			if value != 1 {
				return nil, false
			}
		default:
			return nil, false
		}
	} else {
		return nil, false
	}

	content, ok := message["content"].(string)
	if !ok || strings.TrimSpace(content) == "" {
		return nil, false
	}
	// Foundry rich content (HTML, Item cards, roll markup, etc.) is not part
	// of this bridge. Reject markup rather than attempting to sanitize it.
	if strings.ContainsAny(content, "<>") {
		return nil, false
	}

	// Do not forward arbitrary fields from the GM-visible event. In particular,
	// never pass unknown nested data, flags, roll data, or document payloads.
	payload := map[string]interface{}{
		"id":      "",
		"type":    "base",
		"content": content,
		"whisper": []string{},
		"blind":   false,
		"isRoll":  false,
	}
	if id, ok := message["id"].(string); ok && id != "" {
		payload["id"] = id
	} else {
		return nil, false
	}
	if speaker, ok := message["speaker"].(string); ok && speaker != "" {
		payload["speaker"] = speaker
	} else if speaker, ok := message["speaker"].(map[string]interface{}); ok {
		// Foundry serializes speaker as an object; retain only its public alias.
		if alias, ok := speaker["alias"].(string); ok && alias != "" {
			payload["speaker"] = map[string]interface{}{"alias": alias}
		}
	}
	if author, ok := message["author"].(map[string]interface{}); ok {
		safeAuthor := map[string]interface{}{}
		if id, ok := author["id"].(string); ok && id != "" {
			safeAuthor["id"] = id
		}
		if name, ok := author["name"].(string); ok && name != "" {
			safeAuthor["name"] = name
		}
		if len(safeAuthor) > 0 {
			payload["author"] = safeAuthor
		}
	}
	if timestamp, ok := message["timestamp"].(float64); ok {
		payload["timestamp"] = timestamp
	}
	// The SSE consumer expects the flattened ChatMessage shape (not the
	// module's outer WebSocket event envelope).
	return payload, true
}
