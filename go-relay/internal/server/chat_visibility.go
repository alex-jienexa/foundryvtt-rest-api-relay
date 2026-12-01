package server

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
