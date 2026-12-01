# Production image update: scoped v14 Relay

The production Relay can run from the immutable GHCR image built from
`deploy/v14-headless-scoped`. The host does not need a source checkout to run
the image.

## Build and publish

After the code PR is merged into `deploy/v14-headless-scoped`, the workflow
`.github/workflows/publish-v14-headless-image.yml` runs Go tests, builds the
unified image from `go-relay/Dockerfile`, and publishes:

- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<full-commit-sha>` — immutable tag
- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:v14-headless` — mutable convenience tag

Use only the full `sha-...` tag from the successful workflow run. Do not use
the mutable convenience tag for production.

## Production cutover

Keep the existing production Compose file, environment, container name, ports,
volumes, SQLite database path, and watchdog settings unchanged. The only Compose
edit required for this code release is the `image:` value:

```yaml
image: ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<published-full-commit-sha>
```

If the GHCR package is private, authenticate interactively before pulling:

```bash
docker login ghcr.io -u <github-user>
```

Then, from the directory containing the existing production Compose file:

```bash
docker compose config --quiet
docker compose pull relay
docker compose up -d --no-deps relay
docker compose ps
docker compose logs --tail=100 relay
```

Take a consistent backup of the existing Compose file and persistent data before
the cutover. Keep the existing data mount and environment files. Never run
`docker compose down -v`, delete the data directory, or replace generated
secrets as part of this update.

## Public-only chat subscription

The Relay's new SSE mode is opt-in per request:

```text
GET /chat/subscribe?clientId=<one-client-id>&publicOnly=true
```

The API key must have `chat:subscribe` (or legacy `events:subscribe`) and be
bound to exactly one Foundry client. A Foundry user binding is not required.
An optional legacy `userId` query parameter is ignored by the public-only
filter; it cannot grant access to whispers or otherwise widen visibility.

Only explicit public plain-text create events are sent. The Relay rejects
missing/malformed whisper, blind, roll, type, or content metadata; private
messages; blind messages; dice rolls; updates/deletes; and rich/HTML content.
The SSE payload is rebuilt from an allowlist and excludes arbitrary flags,
Item documents, and roll data.

The consumer must request `publicOnly=true`. The image update alone does not
change existing subscription URLs or enable public-only mode implicitly.

## Rollback

Restore the previous known-good immutable GHCR SHA in the same `image:` line
and run:

```bash
docker compose up -d --no-deps relay
```

Do not roll back by changing or deleting the persistent data directory.
