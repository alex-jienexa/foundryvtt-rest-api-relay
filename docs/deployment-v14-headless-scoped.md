# Production deployment: v14 headless with scoped API-key permissions

This deployment branch combines the scoped API-key and WebSocket permission work
from `fix/ws-scoped-key-permissions` with the Foundry v14 headless-auth source,
plus serialized shared-Chrome startup. The image is built from the unified
`go-relay/Dockerfile`.

## Image publishing

Workflow: `.github/workflows/publish-v14-headless-scoped.yml`.

A push to `deploy/v14-headless-scoped` runs Go tests, builds the unified image,
and publishes:

- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<full-source-sha>` — immutable deployment tag
- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:v14-headless-scoped` — convenience tag

The source includes the scoped API-key permission/UI changes and the shared
Chrome startup race fix. Use the full SHA tag from the successful workflow run.

## Production Compose

Keep the existing production Compose file, environment files, and persistent
data directory. Change only the `image:` line to the immutable SHA tag:

```yaml
image: ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<published-full-source-sha>
```

Preserve the current container name, port, SQLite path, data mount, watchdog
settings, secrets, and restart policy. Back up the Compose file and persistent
data before cutover. Stop the service cleanly before archiving SQLite data.

Never run `docker compose down -v`, remove the production `data/` directory,
replace `.env` or `data/.secrets.env`, or point the test deployment at production
data. Keep the old image and backups until the deployment is verified.

The production host needs only Docker/Compose, its Compose file, environment
files, and persistent data; it does not need an application source checkout.
