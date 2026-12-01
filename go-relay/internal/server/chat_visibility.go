package server

import (
	"html"
	"regexp"
	"strings"
)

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
// public text-message creation events. Private messages are rejected by their
// non-empty whisper list; malformed visibility/content metadata fails closed.
var foundryChatSafeTags = regexp.MustCompile(`(?i)</?(?:p|br|strong|em|b|i|u|span)\s*/?>`)

func foundryChatPlainText(content string) (string, bool) {
	content = foundryChatSafeTags.ReplaceAllString(content, " ")
	// Rich cards, links, images, and arbitrary markup are deliberately not
	// forwarded. Only simple formatting wrappers are stripped.
	if strings.ContainsAny(content, "<>") {
		return "", false
	}
	content = html.UnescapeString(content)
	content = strings.Join(strings.Fields(content), " ")
	return content, strings.TrimSpace(content) != ""
}

func publicChatEventPayload(data map[string]interface{}) (map[string]interface{}, bool) {
	payload, ok, _ := publicChatEventPayloadWithReason(data)
	return payload, ok
}

// publicChatEventPayloadWithReason applies the public-chat allowlist and returns
// a stable diagnostic reason when an event is rejected. Reasons deliberately
// describe schema/validation failures only; message contents and private data
// are never included in logs.
func publicChatEventPayloadWithReason(data map[string]interface{}) (map[string]interface{}, bool, string) {
	reject := func(reason string) (map[string]interface{}, bool, string) {
		return nil, false, reason
	}
	if chatEventType(data) != "create" {
		return reject("event_type_not_create")
	}
	message := chatEventMessage(data)
	if message == nil {
		return reject("message_payload_missing")
	}

	rawWhisper, ok := message["whisper"]
	if !ok {
		return reject("whisper_missing")
	}
	if rawWhisper == nil {
		return reject("whisper_null")
	}
	switch recipients := rawWhisper.(type) {
	case []interface{}:
		if len(recipients) != 0 {
			return reject("message_is_whisper")
		}
	case []string:
		if len(recipients) != 0 {
			return reject("message_is_whisper")
		}
	default:
		return reject("whisper_invalid_type")
	}

	rawBlind, hasBlind := message["blind"]
	if hasBlind {
		blind, ok := rawBlind.(bool)
		if !ok {
			return reject("blind_invalid_type")
		}
		if blind {
			return reject("message_is_blind")
		}
	}

	// Foundry V14 module events serialize ChatMessage.type as "base", but
	// omit both the default blind=false flag and the presentation style.
	// An explicitly empty whisper list is therefore the public visibility
	// signal for this event shape. Non-empty whisper lists were rejected above.
	// Legacy numeric message types retain the stricter explicit blind check.
	messageType, hasMessageType := message["type"]
	if !hasMessageType {
		return reject("message_type_missing")
	}
	isV14 := false
	if legacyType, ok := messageType.(float64); ok {
		if legacyType != 0 {
			return reject("legacy_message_type_not_ooc")
		}
	} else if legacyType, ok := messageType.(int); ok {
		if legacyType != 0 {
			return reject("legacy_message_type_not_ooc")
		}
	} else if documentType, ok := messageType.(string); ok {
		isV14 = true
		if documentType != "base" {
			return reject("v14_document_type_not_base")
		}
		// Style is presentation metadata, not a privacy boundary. The
		// observed V14 module payload omits it, and character speech must be
		// forwarded too. If present, still require a numeric style value.
		if style, exists := message["style"]; exists {
			switch style.(type) {
			case float64, int:
			default:
				return reject("v14_style_invalid_type")
			}
		}
	} else {
		return reject("message_type_invalid_type")
	}
	if !hasBlind && !isV14 {
		return reject("blind_missing")
	}

	// V14 ChatMessage documents no longer expose the legacy isRoll boolean.
	// For V14 base/OOC messages, require an explicitly empty rolls collection
	// when isRoll is absent. Legacy messages must explicitly say isRoll=false.
	if rawIsRoll, exists := message["isRoll"]; exists {
		isRoll, ok := rawIsRoll.(bool)
		if !ok {
			return reject("is_roll_invalid_type")
		}
		if isRoll {
			return reject("message_is_roll")
		}
	} else if isV14 {
		rawRolls, exists := message["rolls"]
		if !exists {
			return reject("rolls_missing")
		}
		switch rolls := rawRolls.(type) {
		case []interface{}:
			if len(rolls) != 0 {
				return reject("message_has_rolls")
			}
		case []string:
			if len(rolls) != 0 {
				return reject("message_has_rolls")
			}
		default:
			return reject("rolls_invalid_type")
		}
	} else {
		return reject("is_roll_missing")
	}

	rawContent, ok := message["content"].(string)
	if !ok {
		return reject("content_missing_or_not_string")
	}
	content, ok := foundryChatPlainText(rawContent)
	if !ok {
		return reject("content_not_plain_text_or_empty")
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
	id, _ := message["id"].(string)
	if id == "" {
		id, _ = message["_id"].(string)
	}
	if id == "" {
		return reject("message_id_missing")
	}
	payload["id"] = id
	speakerAlias := ""
	if speaker, ok := message["speaker"].(string); ok && speaker != "" {
		payload["speaker"] = speaker
	} else if speaker, ok := message["speaker"].(map[string]interface{}); ok {
		// Foundry serializes speaker as an object; retain only its public alias.
		if alias, ok := speaker["alias"].(string); ok && strings.TrimSpace(alias) != "" {
			speakerAlias = strings.TrimSpace(alias)
			payload["speaker"] = map[string]interface{}{"alias": speakerAlias}
		}
	}
	if author, ok := message["author"].(map[string]interface{}); ok {
		safeAuthor := map[string]interface{}{}
		if id, ok := author["id"].(string); ok && id != "" {
			safeAuthor["id"] = id
		}
		if name, ok := author["name"].(string); ok && name != "" {
			if speakerAlias != "" {
				name = "[" + speakerAlias + " (" + name + ")]"
			}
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
	return payload, true, ""
}
