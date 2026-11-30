package model

import "testing"

func TestChatSendScopeIsNarrowAndNotDefault(t *testing.T) {
	if !IsValidScope(ScopeChatSend) {
		t.Fatal("chat:send must be a valid API-key scope")
	}
	if !IsValidScope(ScopeChatSubscribe) {
		t.Fatal("chat:subscribe must be a valid API-key scope")
	}
	if HasScope(DefaultScopes, ScopeChatSend) {
		t.Fatal("chat:send must not be granted to default API keys")
	}
	if HasScope(DefaultScopes, ScopeChatSubscribe) {
		t.Fatal("chat:subscribe must not be granted to default API keys")
	}
	if got, ok := ScopeForAction("chat-send"); !ok || got != ScopeChatWrite {
		t.Fatalf("ScopeForAction(chat-send) = %q, %v; want %q, true", got, ok, ScopeChatWrite)
	}
	if !HasScope(AllScopes, ScopeChatSend) {
		t.Fatal("chat:send must be available for explicit scoped-key creation")
	}
	if !HasScope(AllScopes, ScopeChatSubscribe) {
		t.Fatal("chat:subscribe must be available for explicit scoped-key creation")
	}
	if !IsValidScope(ScopeChatWrite) {
		t.Fatal("chat:write must remain valid for existing chat history management keys")
	}
}
