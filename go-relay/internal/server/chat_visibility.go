package server

import "strings"

// chatEventVisibleToUser enforces the userId filter for chat SSE/WS subscribers.
// Public messages have an explicitly present empty whisper array. A private
// message is visible only to a listed recipient. Missing or malformed privacy
// metadata is rejected for scoped subscribers.
func chatEventVisibleToUser(data map[string]interface{}, userID string) bool {
	if userID == "" {
		return true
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
	if data == nil || data["eventType"] != "create" {
		return nil, false
	}

	rawWhisper, ok := data["whisper"]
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

	blind, ok := data["blind"].(bool)
	if !ok || blind {
		return nil, false
	}
	isRoll, ok := data["isRoll"].(bool)
	if !ok || isRoll {
		return nil, false
	}

	var messageType int
	switch value := data["type"].(type) {
	case float64:
		messageType = int(value)
		if float64(messageType) != value {
			return nil, false
		}
	case int:
		messageType = value
	default:
		return nil, false
	}
	// OOC, IC and emote messages are the only supported ordinary text types.
	if messageType < 0 || messageType > 2 {
		return nil, false
	}

	content, ok := data["content"].(string)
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
		"eventType": "create",
		"type":      messageType,
		"content":   content,
		"whisper":   []interface{}{},
		"blind":     false,
		"isRoll":    false,
	}
	if id, ok := data["id"].(string); ok && id != "" {
		payload["id"] = id
	}
	if speaker, ok := data["speaker"].(string); ok && speaker != "" {
		payload["speaker"] = speaker
	}
	if timestamp, ok := data["timestamp"].(float64); ok {
		payload["timestamp"] = timestamp
	}
	return payload, true
}
