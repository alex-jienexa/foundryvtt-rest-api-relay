# Production deployment from GHCR (v14 headless)

The image is built from the unified application Dockerfile, `go-relay/Dockerfile`.
The production host needs only Docker/Compose, its Compose file, environment files,
and the persistent data directory; it does not need the application source checkout.

## Image publishing

Workflow: `.github/workflows/publish-v14-headless-image.yml`.

A push to this deployment branch runs Go tests, builds the unified image, and
publishes two tags:

- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<full-source-sha>` — immutable deployment tag
- `ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:v14-headless` — convenience tag

The deployment branch was created directly from the server-reported application
commit `5f717638001035ea26888562cc40ba2867df4b38`. Its additional commits only add
this workflow and deployment documentation; application source files remain at
that exact server-reported revision. The published image tag SHA identifies the
deployment-branch commit used for the build. Use the full SHA tag printed by the
successful workflow run, not the mutable `v14-headless` tag.

The GHCR package may be private. If so, authenticate on the server with a GitHub
PAT that has `read:packages`; enter it interactively and do not put it in Compose,
the repository, or chat.

## Production Compose

Keep `/root/foundry-relay-production-v14/compose.yaml` in its existing directory.
After the workflow succeeds, change only its `image:` line to the published SHA tag:

```yaml
image: ghcr.io/alex-jienexa/foundryvtt-rest-api-relay:sha-<published-full-source-sha>
```

Everything else in the existing Compose file must remain as-is, in particular:

- `container_name: foundry-relay-production-v14`
- `PORT: "3011"` and `127.0.0.1:3011:3011`
- `DB_TYPE: sqlite`
- `SQLITE_PATH: /app/data/relay-production-v14.db`
- `DATA_DIR: /app/data`
- `./data:/app/data`
- Existing `.env` and all watchdog settings, including the current client ID
- `shm_size: "1gb"`, restart policy and stop grace period

Do not replace the current watchdog client ID with a Compose interpolation unless
you first add that variable to the host-side Compose `.env`. The current literal
value can simply remain unchanged in the server's private Compose file.

The production data directory contains the live SQLite database and generated
secrets. The test deployment's `data-v14-headless-test` directory is unrelated.

## Safe cutover

1. Confirm the image workflow completed successfully and copy its full SHA image tag.
2. On the server, authenticate to GHCR if the package is private:
   `docker login ghcr.io -u <github-user>` (enter the PAT interactively).
3. From `/root/foundry-relay-production-v14`, back up the Compose file and production
   data without overwriting existing backups. Make the SQLite backup consistent:
   stop the service cleanly first, or use SQLite's backup mechanism.
4. Edit only the `image:` line in `compose.yaml` to the immutable SHA tag.
5. Validate and pull:
   `docker compose -f compose.yaml config --quiet`
   `docker compose -f compose.yaml pull relay`
6. Recreate only the service:
   `docker compose -f compose.yaml up -d --no-deps relay`
7. Verify container state and startup logs. Check the API through the existing
   reverse proxy or locally on port 3011, then verify existing users, stored
   credentials, and headless Foundry connectivity.
8. Keep the old image and backups until the new deployment is confirmed working.

Never run `docker compose down -v`, remove the production `data/` directory,
replace `.env` or `data/.secrets.env`, or run a test Compose file against production
data. Do not remove the source checkout until the new container has been verified;
the new deployment itself does not require source code on the host.

## Rollback

Change the `image:` line back to the previous local image reference
`foundry-relay:v14-headless-test` (if that image is still present) or to a
previous known-good GHCR SHA tag, then run
`docker compose -f compose.yaml up -d --no-deps relay`.
Keep the same data mount and environment settings.
