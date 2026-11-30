package main

import (
	"reflect"
	"testing"
)

func TestParseHandlerScopesSupportsSingleAndAlternativeScopes(t *testing.T) {
	scopeConstants := map[string]string{
		"ScopeEntityRead":      "entity:read",
		"ScopeChatSend":        "chat:send",
		"ScopeChatWrite":       "chat:write",
		"ScopeChatSubscribe":   "chat:subscribe",
		"ScopeEventsSubscribe": "events:subscribe",
	}

	routes := `r.Group(func(r chi.Router) {
		r.Use(scope(model.ScopeEntityRead))
		r.Get("/entity", h(mgr, pending, entityGet))
		r.Group(func(r chi.Router) {
			r.Get("/entity/nested", h(mgr, pending, nestedEntityGet))
		})
	})

	r.Group(func(r chi.Router) {
		r.Use(appmw.RequireAnyScope(model.ScopeChatSend, model.ScopeChatWrite))
		r.Post("/chat", h(mgr, pending, chatSend))
	})

	r.Group(func(r chi.Router) {
		r.Use(appmw.RequireAnyScope(model.ScopeChatSubscribe, model.ScopeEventsSubscribe))
		r.Get("/chat/subscribe", sseChatSubscribe(mgr, sseMgr))
	})`

	got := parseHandlerScopes(routes, scopeConstants)
	want := map[string][]string{
		"entityGet":        {"entity:read"},
		"nestedEntityGet":  {"entity:read"},
		"chatSend":         {"chat:send", "chat:write"},
		"sseChatSubscribe": {"chat:subscribe", "events:subscribe"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseHandlerScopes() = %#v, want %#v", got, want)
	}
}

func TestResolveScopeReferencesPreservesOrderAndRemovesDuplicates(t *testing.T) {
	got := resolveScopeReferences(
		"model.ScopeChatSend, model.ScopeChatWrite, model.ScopeChatSend, model.ScopeUnknown",
		map[string]string{
			"ScopeChatSend":  "chat:send",
			"ScopeChatWrite": "chat:write",
		},
	)
	want := []string{"chat:send", "chat:write"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolveScopeReferences() = %#v, want %#v", got, want)
	}
}

func TestFormatRequiredScopes(t *testing.T) {
	tests := []struct {
		name   string
		scopes []string
		want   string
	}{
		{name: "none", want: ""},
		{name: "single", scopes: []string{"chat:read"}, want: "`chat:read`"},
		{name: "alternatives", scopes: []string{"chat:send", "chat:write"}, want: "`chat:send` OR `chat:write`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatRequiredScopes(tt.scopes); got != tt.want {
				t.Fatalf("formatRequiredScopes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildOpenAPIPathsDocumentsAlternativeScopesAsExtension(t *testing.T) {
	paths := buildOpenAPIPaths([]routeInfo{{
		Method:         "POST",
		Path:           "/chat",
		Summary:        "Send a chat message",
		RequiredScopes: []string{"chat:send", "chat:write"},
	}})

	pathItem, ok := paths["/chat"].(map[string]interface{})
	if !ok {
		t.Fatalf("path item has unexpected type: %T", paths["/chat"])
	}
	operation, ok := pathItem["post"].(map[string]interface{})
	if !ok {
		t.Fatalf("operation has unexpected type: %T", pathItem["post"])
	}

	if got, want := operation["x-required-scopes"], []string{"chat:send", "chat:write"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("x-required-scopes = %#v, want %#v", got, want)
	}
	if got := operation["x-required-scopes-mode"]; got != "any" {
		t.Fatalf("x-required-scopes-mode = %#v, want %q", got, "any")
	}
	if _, exists := operation["security"]; exists {
		t.Fatal("API-key scope alternatives must not be encoded as OAuth security requirements")
	}
}

func TestBuildAPIDocsIncludesScopeAlternatives(t *testing.T) {
	docs := buildAPIDocs([]routeInfo{{
		Method:         "POST",
		Path:           "/chat",
		Summary:        "Send a chat message",
		RequiredScopes: []string{"chat:send", "chat:write"},
	}})

	endpoints, ok := docs["endpoints"].([]map[string]interface{})
	if !ok || len(endpoints) != 1 {
		t.Fatalf("endpoints = %#v, want one endpoint", docs["endpoints"])
	}
	if got, want := endpoints[0]["requiredScopes"], []string{"chat:send", "chat:write"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("requiredScopes = %#v, want %#v", got, want)
	}
	if got := endpoints[0]["requiredScopeMode"]; got != "any" {
		t.Fatalf("requiredScopeMode = %#v, want %q", got, "any")
	}
}
