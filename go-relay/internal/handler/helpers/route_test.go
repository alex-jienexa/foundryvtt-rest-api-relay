package helpers

import "testing"

func TestScopedKeyCanAccessClientHonorsSingleAndMultiClientBindings(t *testing.T) {
	tests := []struct {
		name string
		key  ScopedKeyInfo
		id   string
		want bool
	}{
		{name: "unscoped key", key: ScopedKeyInfo{}, id: "world-1", want: true},
		{name: "single scope match", key: ScopedKeyInfo{ScopedClientID: "world-1"}, id: "world-1", want: true},
		{name: "single scope mismatch", key: ScopedKeyInfo{ScopedClientID: "world-1"}, id: "world-2", want: false},
		{name: "multi scope match", key: ScopedKeyInfo{ScopedClientIDs: []string{"world-1", "world-2"}}, id: "world-2", want: true},
		{name: "multi scope mismatch", key: ScopedKeyInfo{ScopedClientIDs: []string{"world-1", "world-2"}}, id: "world-3", want: false},
		{name: "both scopes must match", key: ScopedKeyInfo{ScopedClientID: "world-1", ScopedClientIDs: []string{"world-2"}}, id: "world-1", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.key.CanAccessClient(test.id); got != test.want {
				t.Fatalf("CanAccessClient(%q) = %v, want %v", test.id, got, test.want)
			}
		})
	}
}
