# Deploying Ronce

Ronce deploys as two containers (spec §10):

| Service | Image | Role |
|---|---|---|
| `api` | `Dockerfile.api` | `ronced`: REST, MCP HTTP, domain services, SQLite — the only DB owner |
| `web` | `Dockerfile.web` | Unprivileged nginx: SPA assets + `/api` + `/mcp` reverse proxy |

The CLI is optional (`Dockerfile.cli`, or native binaries via
GoReleaser) and never mounts the database.

## Compose (primary path)

```sh
mkdir -p secrets
openssl rand -hex 32 > secrets/bootstrap_secret.txt
# Non-swarm compose bind-mounts the file as-is: it must be readable by
# the api container's ronce user (UID 10001). For tighter permissions,
# `sudo chown 10001:10001` and keep mode 600.
chmod 644 secrets/bootstrap_secret.txt

docker compose up -d
docker compose ps          # api healthy, web healthy
```

Browse http://localhost:8080, enter the contents of
`secrets/bootstrap_secret.txt`, and create the initial admin.
Setup is one-shot — the endpoint disables itself permanently.

Useful commands:

```sh
docker compose logs -f api web
docker inspect "$(docker compose ps -q api)"
docker compose exec api sh
docker compose exec web sh
docker compose exec api ronced backup --output /data/backups/backup.db
```

### Environment variables (api)

| Variable | Default | Purpose |
|---|---|---|
| `RONCE_ADDR` | `:8080` | listen address |
| `RONCE_DB` | `data/ronce.db` | SQLite path (`/data/ronce.db` in the image) |
| `RONCE_SECURE_COOKIES` | `true` | `Secure` cookie flag; set `false` only for local HTTP dev |
| `RONCE_BOOTSTRAP_SECRET` | — | first-run secret (prefer `_FILE` below) |
| `RONCE_BOOTSTRAP_SECRET_FILE` | — | path to file containing the secret (Docker secrets) |
| `RONCE_SEED_DEMO` | `true` | offer the demo-topology import at first-run setup (setup page checkbox); `false` removes the option entirely |
| `RONCE_ALLOWED_ORIGINS` | — | comma-separated `Origin` values permitted on `/mcp` |
| `RONCE_PUBLIC_URL` | — | external base URL (`https://ronce.example.com`); required when OAuth is enabled |
| `RONCE_GOOGLE_CLIENT_ID` | — | Google OAuth client ID — enables "Continue with Google" when set |
| `RONCE_GOOGLE_CLIENT_SECRET` / `_FILE` | — | Google OAuth client secret (required with the client ID) |
| `RONCE_GOOGLE_DOMAINS` | — | comma-separated email domains allowed to sign in; empty = any verified Google account |

### Google OAuth sign-in

Set `RONCE_GOOGLE_CLIENT_ID` + `RONCE_GOOGLE_CLIENT_SECRET` (or `_FILE`)
and `RONCE_PUBLIC_URL` to enable Google login on the login page.
Register this redirect URI in the Google Cloud console:

```
<RONCE_PUBLIC_URL>/api/v1/auth/oauth/google/callback
```

First-time Google users are provisioned as **viewer** automatically —
promote them under Settings → Users. Returning users are matched by
their Google subject, or linked to an existing account by verified
email. `RONCE_GOOGLE_DOMAINS=corp.example,subsidiary.example`
restricts sign-in to those email domains (the Google `hd` claim is
also enforced). Disabled accounts are rejected.

### Publish policy

`web` publishes `127.0.0.1:8080:8080` — loopback only. Put TLS in
front (external reverse proxy) before exposing the port further.
`api` has no published ports and sits on the internal bridge network.

### Swarm

See `deploy/swarm.yaml`. Key differences:

- `api` binds to a **bind-mounted local directory** on the node labelled
  `ronce.data=true` (SQLite WAL cannot live on shared/NFS volumes).
- `update_config: order: stop-first` guarantees one writer.
- No automatic failover: recovery is restore-backup-on-new-node, then
  move the label. Do not scale `api` above 1.

```sh
docker secret create ronce_bootstrap_secret secrets/bootstrap_secret.txt
mkdir -p /var/lib/ronce && chown 10001:10001 /var/lib/ronce
docker node update --label-add ronce.data=true "$NODE"
docker stack deploy -c deploy/swarm.yaml ronce
```

## Backup and restore

Backups are online and consistent (`VACUUM INTO`) — never copy the live
`.db` file while the server runs.

```sh
docker compose exec api ronced backup --output /data/backups/ronce-backup.db
docker compose cp api:/data/backups/ronce-backup.db ./ronce-backup.db
```

Restore into a clean deployment:

```sh
docker compose down
docker compose run --rm --no-deps -v ./ronce-backup.db:/data/ronce.db api true
docker compose up -d
```

Verify: log in, check Inventory and the audit log. `integrity_check`
runs are covered by `go test ./internal/service` (`TestBackupRestore`).

## Upgrades

1. `docker compose exec api ronced backup` — always back up first.
2. Pull matching `api`/`web` image tags (they release together).
3. `docker compose up -d` — migrations run automatically before the
   server accepts traffic (`/readyz` reports the schema version).
   To apply them as a separate step first, run
   `docker compose run --rm --no-deps api migrate`; it prints the
   resulting schema version and exits.
4. Rollback of an incompatible schema change requires restoring the
   pre-upgrade backup with the matching old image tag.

## Images

- Published on version tags by `.github/workflows/docker.yml` to GHCR:
  `ghcr.io/tirai-ai/ronce-api`, `-web` and `-cli`. `docker compose pull`
  fetches them; `docker compose build` still works for local builds.
- Multi-stage builds, digest-pinned bases, non-root (UID 10001 api /
  nginx uid web), read-only rootfs + tmpfs, `cap_drop: ALL`,
  `no-new-privileges`, resource limits, health checks.
- Runtime images are Alpine — a shell and `wget` are present for
  operator inspection; no compilers or extra network tools.
- Published for linux/amd64 + linux/arm64 with matching `api`/`web`
  tags, provenance and SBOM attestations.

## Releasing

Releases are tag-driven. Push a semver tag and CI does the rest:

```sh
git tag v0.2.0 && git push origin v0.2.0
```

- `docker.yml` publishes `ghcr.io/tirai-ai/ronce-{api,web,cli}` tagged
  `0.2.0`, `0.2`, `0` and `latest` (multi-arch, with attestations).
- `release.yml` runs GoReleaser — a GitHub release with CLI binaries,
  checksums and SBOMs.

Pin matching `api`/`web` image tags when deploying (see Upgrades).
