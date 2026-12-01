# Discord chat bridge

This guide describes a least-privilege integration between a Foundry world, the Relay and a Discord bot. The Relay exposes two separate operations:

- receive Foundry chat events with Server-Sent Events (SSE): `GET /chat/subscribe`;
- send a Discord message into Foundry: `POST /chat`.

The Relay does not connect to Discord itself. The bot or a small bridge service owns the Discord connection and translates between Discord and Relay.

## 1. Create a dedicated scoped API key

Create a key in the Relay dashboard and grant only:

| Scope | Purpose |
| --- | --- |
| `chat:subscribe` | Receive live chat events from one or more explicitly bound Foundry clients/users |
| `chat:send` | Send a message through `POST /chat` without granting chat-history deletion |

Do not grant `chat:write` unless the integration genuinely needs to delete chat messages or flush chat history. `chat:write` remains accepted for sending for backward compatibility, but it also authorizes `DELETE /chat/{messageId}` and `DELETE /chat`.

For ordinary user-scoped subscriptions, bind the key to both the Foundry client and the user whose view should be streamed. For a public Discord channel where a dedicated non-GM Foundry user is unavailable, use the Relay's explicit public-only mode instead: bind the key to exactly one client, and add `publicOnly=true` to the SSE URL. This mode does not impersonate a GM or trust the `userId` query parameter. It applies a server-side allowlist and forwards only explicitly public, non-roll, plain-text create events.

Keep the key only in the bridge's server-side secret store. Never put it in a browser bundle, Discord embed, public repository, bot command output, or client-side configuration.

## 2. Receive Foundry chat events

Open a long-lived SSE request:

```bash
export RELAY_URL="https://relay.example.com"
export RELAY_API_KEY="replace-with-a-dedicated-scoped-key"
export FOUNDRY_CLIENT_ID="your-client-id"

curl --fail-with-body --no-buffer \
  -H "x-api-key: ${RELAY_API_KEY}" \
  -H "Accept: text/event-stream" \
  "${RELAY_URL}/chat/subscribe?clientId=${FOUNDRY_CLIENT_ID}&publicOnly=true"
```

The endpoint accepts optional filters:

- `speaker` — speaker name or actor ID;
- `type` — Foundry message type (0=OOC, 1=IC, 2=Emote, 3=Whisper, 4=Roll);
- `whisperOnly=true` — only whisper messages;
- `userId` — requested Foundry user ID for normal user-scoped subscriptions. In `publicOnly=true` mode it is ignored for filtering (it may remain in older client URLs for compatibility).

The stream starts with an SSE `connected` event containing the client ID. Keepalive comments are sent periodically (15 seconds). Parse the stream as SSE, not as newline-delimited JSON: an event consists of `event:` and one or more `data:` lines, terminated by a blank line. The `data` value contains the event payload.

Example of the initial frame:

```text
event: connected
data: {"clientId":"your-client-id"}

: keepalive

```

A small Node.js consumer can parse the SSE framing with the built-in Fetch API. Keep the destination policy in a separate function so public-channel forwarding can reject whispers and other non-public message types:

```js
async function consumeFoundryChat({ relayUrl, apiKey, clientId, shouldForward, publish }) {
  const url = new URL("/chat/subscribe", relayUrl);
  url.searchParams.set("clientId", clientId);

  const response = await fetch(url, {
    headers: {
      "x-api-key": apiKey,
      "accept": "text/event-stream",
    },
  });
  if (!response.ok || !response.body) {
    throw new Error(`Chat SSE failed: HTTP ${response.status}`);
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  while (true) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    let boundary;
    while ((boundary = buffer.search(/\r?\n\r?\n/)) >= 0) {
      const frame = buffer.slice(0, boundary);
      const separator = buffer.slice(boundary).match(/^\r?\n\r?\n/)[0];
      buffer = buffer.slice(boundary + separator.length);

      let event = "message";
      const data = [];
      for (const line of frame.split(/\r?\n/)) {
        if (line.startsWith("event:")) event = line.slice(6).trim();
        if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
      }
      if (event === "connected" || data.length === 0) continue;

      const raw = data.join("\n");
      let payload = raw;
      try { payload = JSON.parse(raw); } catch { /* retain raw SSE data */ }

      if (await shouldForward({ event, payload })) {
        await publish({ event, payload });
      }
    }
  }
}
```

The `shouldForward` callback must implement your campaign's disclosure policy; default it to false for whispers/private messages. The `publish` callback should send to a preconfigured Discord channel, not a channel ID supplied by an untrusted Discord command.

A disconnected stream is not a durable queue and does not replay events missed while the bot was offline. Reconnect with exponential backoff and jitter, and use the Relay's chat history endpoint separately if the application needs a catch-up/reconciliation step. The current per-client SSE connection limit is 10.

### Scoped-key privacy

Use the scoped SSE endpoint for Discord forwarding. The consumer WebSocket `chat-events` channel currently has no per-user filter; the Relay therefore rejects that channel for scoped API keys. Do not work around this by using a master key or by subscribing to the unfiltered channel and attempting to redact messages in Discord after receipt.

In `publicOnly=true` mode, the Relay forwards only `eventType=create` events with an explicitly empty `whisper` array, `blind=false`, `isRoll=false`, a supported ordinary chat type (OOC, IC, or emote), and plain-text `content`. Missing or malformed metadata, whispers, blind messages, rolls, updates/deletes, HTML/rich content, and unknown fields are rejected or omitted. The outgoing payload is rebuilt from an allowlist; arbitrary flags, Item data, and roll data are not forwarded. A user ID in the URL does not widen visibility and is ignored by this mode.

The public-only key must be bound to exactly one Foundry client. It may also retain a user binding, but the public-only filter does not use that identity. If the key has no user binding, this is the only supported way to subscribe to chat events.

## 3. Send Discord messages into Foundry

Use the Relay's normal chat-send endpoint:

```http
POST /chat
x-api-key: <dedicated-scoped-key>
Content-Type: application/json
```

The key must have `chat:send` or the legacy `chat:write` scope. The JSON body must follow the request schema documented for `POST /chat` in the Relay API reference; the bridge should pass only the supported chat fields and must not accept arbitrary Foundry command payloads from Discord users.

A minimal server-side request pattern (replace `chatPayload` with an object matching the published `POST /chat` schema):

```js
const response = await fetch(new URL("/chat", relayBaseUrl), {
  method: "POST",
  headers: {
    "x-api-key": relayApiKey,
    "content-type": "application/json",
  },
  body: JSON.stringify(chatPayload),
});

if (!response.ok) {
  const detail = await response.text();
  throw new Error(`Relay chat send failed (${response.status}): ${detail}`);
}
```

Do not expose a generic proxy that lets Discord users choose arbitrary Relay URLs, endpoints, client IDs, or payload types. Validate Discord command permissions and content length in the bot before forwarding.

## 4. Avoid loops and accidental disclosure

If the bridge both receives Foundry chat and sends Discord chat into Foundry:

1. Mark messages created by the bridge with a stable bot identity or supported origin metadata if the `POST /chat` schema provides it.
2. Ignore messages authored by that bridge identity when forwarding Foundry events back to Discord.
3. Do not infer that a message is public merely because the Relay delivered it to the subscribed user.
4. Never log the API key or full private message bodies.
5. Keep separate Discord destinations for public messages and private/whisper traffic; default to not forwarding whispers.
6. Apply rate limits and deduplication on the bridge side. SSE reconnects and Discord retries must not create duplicate posts.

## 5. Production checklist

- [ ] Use HTTPS for the Relay URL and keep the API key in server-side secret storage.
- [ ] Use a dedicated scoped key with `chat:send` and `chat:subscribe`, bound to exactly one client for `publicOnly=true` (or to one client and one user for ordinary user-scoped subscriptions).
- [ ] Do not grant `chat:write`, `execute-js`, or unrelated scopes unless required.
- [ ] Confirm the selected Foundry user and the Discord destination's audience.
- [ ] Verify that whisper/private messages are not forwarded to public channels.
- [ ] Reconnect SSE after network loss and handle non-2xx responses.
- [ ] Add bridge-side rate limiting, deduplication, and message-length validation.
- [ ] Test sending and receiving with a non-production Foundry world before enabling the bot in a live campaign.

## Related Relay behavior

- `GET /chat` requires `chat:read`.
- `POST /chat` accepts `chat:send` or `chat:write`.
- `GET /chat/subscribe` accepts `chat:subscribe` or legacy `events:subscribe`; ordinary scoped subscriptions require client/user bindings, while `publicOnly=true` requires exactly one client binding and enforces the strict public-text allowlist.
- `DELETE /chat/{messageId}` and `DELETE /chat` require `chat:write`.
- Scoped API-key requests sent to `/ws/api` are checked per message type. Unknown WebSocket actions are denied for scoped keys until an explicit scope mapping is added. Master and connection-token authentication retain their existing unrestricted behavior.
