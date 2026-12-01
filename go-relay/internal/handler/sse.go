package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/handler/helpers"
	"github.com/ThreeHats/foundryvtt-rest-api-relay/go-relay/internal/ws"
	"github.com/rs/zerolog/log"
)

// sseSubscribeHandler handles SSE subscribe for both roll and chat events.
func sseSubscribeHandler(w http.ResponseWriter, r *http.Request, mgr *ws.ClientManager, sseMgr *helpers.SSEManager, eventType string) {
	clientID := r.URL.Query().Get("clientId")
	if clientID == "" {
		helpers.WriteError(w, http.StatusBadRequest, "'clientId' is required")
		return
	}

	client := mgr.GetClient(clientID)
	if client == nil {
		// World offline — attempt a headless auto-start, the same hook the
		// generic REST helper uses. Scoped-key gated; AutoStartForKnownClient
		// enforces ownership + the per-world auto-start toggle downstream.
		reqCtx := helpers.GetRequestContext(r)
		if helpers.AutoStartFunc != nil && reqCtx != nil && reqCtx.ScopedKey != nil {
			if autoID := helpers.AutoStartFunc(reqCtx, clientID); autoID != "" {
				clientID = autoID
				client = mgr.GetClient(clientID)
			}
		}
	}
	if client == nil {
		helpers.WriteError(w, http.StatusNotFound, "Invalid client ID")
		return
	}

	// Wrap the request context with a cancellable context so CloseForClientID
	// can terminate all SSE connections for this client when the Foundry module
	// disconnects (important for multi-instance: ensures SSE clients reconnect
	// to whichever instance the module lands on after a reconnect).
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	unregister := sseMgr.RegisterSSECancel(clientID, cancel)
	defer unregister()
	r = r.WithContext(ctx)

	// Ownership and scoped-key checks apply before creating any event subscription.
	reqCtx := helpers.GetRequestContext(r)
	publicOnly := false
	if eventType == "chat" {
		rawPublicOnly := r.URL.Query().Get("publicOnly")
		if rawPublicOnly != "" && rawPublicOnly != "true" {
			helpers.WriteError(w, http.StatusBadRequest, "publicOnly must be true when specified")
			return
		}
		publicOnly = rawPublicOnly == "true"
		if publicOnly && r.URL.Query().Get("userId") != "" {
			helpers.WriteError(w, http.StatusBadRequest, "userId must be omitted for public-only subscriptions")
			return
		}
	}
	if reqCtx != nil && reqCtx.MasterAPIKey != "" && client.APIKey() != reqCtx.MasterAPIKey {
		helpers.WriteError(w, http.StatusForbidden, "Access denied")
		return
	}
	userID, scopeAllowed := resolveSSEUserID(r, clientID)
	if !scopeAllowed {
		helpers.WriteError(w, http.StatusForbidden, "Requested client or user is outside the scoped API key")
		return
	}
	if eventType == "chat" && reqCtx != nil && reqCtx.ScopedKey != nil && !hasSSEChatScopes(reqCtx, clientID, publicOnly) {
		if publicOnly {
			helpers.WriteError(w, http.StatusForbidden, "Public-only chat subscriptions require a key bound to exactly one client")
		} else {
			helpers.WriteError(w, http.StatusForbidden, "Chat subscriptions require an API key scoped to one client and one user, or publicOnly=true with a single client binding")
		}
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		helpers.WriteError(w, http.StatusInternalServerError, "Streaming not supported")
		return
	}

	// SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	switch eventType {
	case "hooks":
		hookFilters := []string{}
		if hf := r.URL.Query().Get("hooks"); hf != "" {
			for _, h := range strings.Split(hf, ",") {
				h = strings.TrimSpace(h)
				if h != "" {
					hookFilters = append(hookFilters, h)
				}
			}
		}

		conn := &helpers.GenericSSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, HookFilters: hookFilters, Done: r.Context().Done(),
		}

		if !sseMgr.AddGenericSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Int("filters", len(hookFilters)).Msg("Hooks SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveGenericSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Hooks SSE connection closed")
				return
			}
		}

	case "combat":
		encounterId := r.URL.Query().Get("encounterId")
		conn := &helpers.CombatSSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, EncounterID: encounterId, Done: r.Context().Done(),
		}

		if !sseMgr.AddCombatSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Msg("Combat SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveCombatSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Combat SSE connection closed")
				return
			}
		}

	case "actor":
		actorUuid := r.URL.Query().Get("actorUuid")
		// actorUuid is optional — empty string subscribes to all actor events for this client
		conn := &helpers.ActorSSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, ActorUUID: actorUuid, Done: r.Context().Done(),
		}

		if !sseMgr.AddActorSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Str("actorUuid", actorUuid).Msg("Actor SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID, "actorUuid": actorUuid}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveActorSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Actor SSE connection closed")
				return
			}
		}

	case "scene":
		sceneId := r.URL.Query().Get("sceneId")
		conn := &helpers.SceneSSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, SceneID: sceneId, Done: r.Context().Done(),
		}

		if !sseMgr.AddSceneSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Msg("Scene SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveSceneSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Scene SSE connection closed")
				return
			}
		}

	case "roll":
		filters := helpers.RollSSEFilters{UserID: userID}

		conn := &helpers.RollSSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, Filters: filters, Done: r.Context().Done(),
		}

		if !sseMgr.AddRollSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Msg("Roll SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveRollSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Roll SSE connection closed")
				return
			}
		}

	case "chat":
		filters := helpers.SSEFilters{UserID: userID, PublicOnly: publicOnly}
		if publicOnly {
			// Public-only mode applies a stricter server-side allowlist and does
			// not use a caller-supplied or GM user identity for visibility.
			filters.UserID = ""
		}
		if s := r.URL.Query().Get("speaker"); s != "" {
			filters.Speaker = s
		}
		if t := r.URL.Query().Get("type"); t != "" {
			if v, err := strconv.Atoi(t); err == nil {
				filters.Type = &v
			}
		}
		if r.URL.Query().Get("whisperOnly") == "true" {
			filters.WhisperOnly = true
		}
		conn := &helpers.SSEConnection{
			W: w, Flusher: flusher, ClientID: clientID, Filters: filters, Done: r.Context().Done(),
		}

		if !sseMgr.AddChatSSE(conn) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": "Too many SSE connections"}))
			flusher.Flush()
			return
		}

		log.Info().Str("clientId", clientID).Msg("Chat SSE connection opened")
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", mustJSON(map[string]string{"clientId": clientID}))
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fmt.Fprintf(w, ": keepalive\n\n")
				flusher.Flush()
			case <-r.Context().Done():
				sseMgr.RemoveChatSSE(conn)
				log.Info().Str("clientId", clientID).Msg("Chat SSE connection closed")
				return
			}
		}
	}
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func resolveSSEUserID(r *http.Request, clientID string) (string, bool) {
	requestedUserID := r.URL.Query().Get("userId")
	reqCtx := helpers.GetRequestContext(r)
	if reqCtx == nil || reqCtx.ScopedKey == nil {
		return requestedUserID, true
	}

	scopedKey := reqCtx.ScopedKey
	if scopedKey.ScopedClientID != "" && scopedKey.ScopedClientID != clientID {
		return "", false
	}
	if !scopedKey.CanAccessClient(clientID) {
		return "", false
	}

	scopedUserID := scopedKey.ScopedUserID
	if len(scopedKey.ScopedUserIDs) > 0 {
		var exists bool
		scopedUserID, exists = scopedKey.ScopedUserIDs[clientID]
		if !exists || scopedUserID == "" {
			return "", false
		}
	}
	if scopedUserID == "" {
		return requestedUserID, true
	}
	if requestedUserID != "" && requestedUserID != scopedUserID {
		return "", false
	}
	return scopedUserID, true
}

func hasSSEChatScopes(reqCtx *helpers.RequestContext, clientID string, publicOnly bool) bool {
	if reqCtx == nil || reqCtx.ScopedKey == nil {
		return false
	}
	key := reqCtx.ScopedKey
	hasClientScope := key.ScopedClientID == clientID
	if !hasClientScope {
		for _, scopedClientID := range key.ScopedClientIDs {
			if scopedClientID == clientID {
				hasClientScope = true
				break
			}
		}
	}
	if !hasClientScope {
		return false
	}

	if publicOnly {
		// Public-only mode deliberately removes the user binding requirement,
		// but the key must be restricted to exactly this one Foundry client.
		if key.ScopedClientID != "" {
			return len(key.ScopedClientIDs) == 0 ||
				(len(key.ScopedClientIDs) == 1 && key.ScopedClientIDs[0] == clientID)
		}
		return len(key.ScopedClientIDs) == 1 && key.ScopedClientIDs[0] == clientID
	}

	hasUserScope := key.ScopedUserID != ""
	if len(key.ScopedUserIDs) > 0 {
		hasUserScope = key.ScopedUserIDs[clientID] != ""
	}
	return hasUserScope
}
