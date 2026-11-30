# Production deployment from GHCR (v14 headless)

This deployment publishes the existing unified image built by `go-relay/Dockerfile`.
It does not copy application source code to the production host.

## Image publishing

Workflow: `.github/workflows/publish-v14-headless-image.yml`.

- A push to `fix/foundry-v14-headless-auth` that changes build inputs publishes an image.
- A manual run accepts `source_ref` (branch, tag, or exact commit SHA).
- The workflow runs `go test ./...`, builds the unified image, and pushes:
  - `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<full-source-sha>` (immutable deployment tag)
  - `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:v14-headless` (convenience tag)

For the server checkout currently reported as
`5f717638001035ea26888562cc40ba2867df4b38`, manually run the workflow with that exact
value as `source_ref`. The resulting immutable tag is
`sha-5f717638001035ea26888562cc40ba2867df4b38`.

The package may be private. If so, authenticate on the server with a GitHub PAT that
has `read:packages`; do not put the PAT in Compose, this repository, or chat.

## Production Compose

Keep the existing Compose file in `/root/foundry-relay-production-v14/compose.yaml`
and change only the image reference after the workflow has successfully published it:

```yaml
services:
  relay:
    image: ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-5f717638001035ea26888562cc40ba2867df4b38
    container_name: foundry-relay-production-v14
    restart: unless-stopped
    init: true
    stop_grace_period: 30s
    env_file:
      - .env
    environment:
      APP_ENV: production
      PORT: "3011"
      DB_TYPE: sqlite
      SQLITE_PATH: /app/data/relay-production-v14.db
      DATA_DIR: /app/data
      ALLOW_HEADLESS: "true"
      HEADLESS_SESSION_TIMEOUT: "0"
      DISABLE_REGISTRATION: "true"
      MONTHLY_REQUEST_LIMIT: "0"
      CAPTURE_BROWSER_CONSOLE: warn
      LOG_LEVEL: info
      HEADLESS_WATCHDOG_ENABLED: "true"
      HEADLESS_WATCHDOG_CLIENT_ID: "${HEADLESS_WATCHDOG_CLIENT_ID}"
      HEADLESS_WATCHDOG_INTERVAL_SECONDS: "30"
    ports:
      - "127.0.0.1:3011:3011"
    volumes:
      - ./data:/app/data
    shm_size: "1gb"
```

The watchdog client ID is shown above as a Compose variable intentionally: define
`HEADLESS_WATCHDOG_CLIENT_ID` in the existing production `.env` file (or retain
the current literal value locally if it is not considered secret). Do not commit
that value. Compose interpolation reads the project `.env`; `env_file` passes
the same file into the container.

All other production settings, including the SQLite filename, bind mount, container
name, port binding, watchdog settings, and existing secrets, must remain unchanged.
The test deployment's `data-v14-headless-test` directory is unrelated.

## Safe cutover

1. Confirm the image workflow completed successfully and copy the full SHA image tag.
2. On the server, authenticate to GHCR if the package is private:
   `docker login ghcr.io -u <github-user>` (enter the PAT interactively).
3. From `/root/foundry-relay-production-v14`, back up the current Compose file and
   production data before changing the deployment. Ensure the SQLite database is
   backed up consistently (stop the service cleanly first, or use SQLite's backup
   mechanism); do not overwrite existing backups.
4. Edit only the `image:` line in `compose.yaml` to the immutable SHA tag.
5. Validate and pull:
   `docker compose -f compose.yaml config --quiet`
   `docker compose -f compose.yaml pull relay`
6. Recreate the service:
   `docker compose -f compose.yaml up -d --no-deps relay`
7. Verify container state, startup logs, and the health/API endpoint through the
   existing reverse proxy or locally at port 3011. Confirm that existing users,
   credentials, and headless Foundry connectivity still work.
8. Keep the old image and backups until the new deployment has been verified.

Never run `docker compose down -v`, remove the production `data/` directory, replace
`.env` or `data/.secrets.env`, or run a test Compose file against production data.
Do not delete the source checkout until the new image is confirmed working; this
deployment does not require the checkout to remain on the host.

## Rollback

Change the `image:` line back to the previous local image reference
`foundry-relay:v14-headless-test` (provided that image is still present) or to a
previous known-good GHCR SHA tag, then run `docker compose up -d --no-deps relay`.
Keep the same `./data:/app/data` mount and all environment settings.
