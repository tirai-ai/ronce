<p align="center">
  <img src="web/public/logo.png#gh-light-mode-only" alt="Ronce" width="112" />
  <img src="web/public/logo-dark.png#gh-dark-mode-only" alt="Ronce" width="112" />
</p>

# Ronce

Self-hosted infrastructure inventory and topology platform. A single
SQLite database owns a typed graph of resources (servers, applications,
networks, sites…) and relationships (`hosts`, `depends_on`,
`contains`…). Humans use the Web UI; agents use REST, MCP or the CLI.
The inventory is maintained by humans and agents. Ronce records infrastructure
and simulates dependencies without automatic discovery, monitoring or provisioning.

- **API** — `ronced`: Go REST + MCP (Streamable HTTP) on SQLite
- **Web** — React SPA (Vite, TanStack, Tailwind, React Flow + ELK)
- **CLI** — `ronce`: thin authenticated client for automation
- **Docs** — [API contract](api/openapi.yaml), [agent integration](docs/agents.md),
  [deployment](docs/deployment.md) and [state invariants](docs/INVARIANTS.md)

### OSI layers

Every resource kind carries an `osi_layer` band: `infra`
(provider/region/site), `L3` (network, subnet, ip_address, server,
VM, cluster, container, storage, backup),
`L4` (load_balancer, firewall, port_listener) or `L7` (application,
service, database, dns_record, certificate, api_endpoint). L5/L6
concepts collapse into L7. The Topology page's **OSI layers** view
stratifies the graph into those bands. The kind set is built-in and
fixed; `GET /api/v1/edge-rules` describes which kinds each
relationship kind may connect.

### Topology and impact

**Flow** lays out directed relationships and groups connected resources within
each OSI layer. Otherwise isolated resources can share a group when they have a
direct parent, host or dependency in common. A connected cluster and its members
retain their own group even if a member shares a provider with other resources.
Single resources use their layer color without a surrounding group card. The
cards are visual groupings derived from the displayed graph. Actual containment,
hosting and dependency relationships are represented by the labeled edges.

**Impact analysis** simulates failure through reverse `depends_on`, reverse
`routes_to` and forward `hosts`. Forward `contains` is enabled by default in
the Web UI and can be disabled to scope the simulation. API, MCP and CLI callers
explicitly opt into containment propagation. Documented availability groups,
quorum requirements and failover policies determine the simulated impact.
Results describe potential impact, including uncertainty and truncation.

### Scratchpads

Scratchpads are agent-authored visual architecture drafts. Agents write a
strictly validated JSON document through REST, MCP or the CLI; the Web UI
renders it as an interactive themed canvas with zones, annotations, legend
and narrative panels, plus JSON and poster-PNG export. They are visual
workspace only — scratchpads never create or mutate inventory resources.
Humans can drag nodes to pin presentation layout (autosaved), while agent
full-document updates preserve pins whose node IDs still exist. Lifecycle
is archive-only; there is no hard delete.

## Quick start (Docker Compose)

```sh
# One-time setup secret used to bootstrap the first admin.
mkdir -p secrets && openssl rand -hex 32 > secrets/bootstrap_secret.txt

docker compose up -d
docker compose ps
```

Open http://localhost:8080 — the first-run setup page creates the
initial admin (it asks for the bootstrap secret). The web proxy is
published on loopback only; terminate TLS at your own reverse proxy
before exposing it.

```sh
docker compose logs -f api web
docker compose exec api sh        # shell-enabled runtime for inspection
docker compose exec api ronced backup --output /data/backups/backup.db
```

## Development

Requires Go ≥ 1.26 and Node ≥ 20 with pnpm (12.x). `air` provides API
live-reload (e.g. `mise use -g air`).

```sh
pnpm install
pnpm dev          # api on :8080 (air), web on :5173 with /api + /mcp proxy
```

Dev defaults are baked into `dev:api` (insecure cookies on localhost,
`data/dev.db`). The web dev server waits for `/healthz` before starting.
`ronced` also reads a root `.env` file at startup (gitignored; real env
vars take precedence) — handy for OAuth credentials in dev:

```sh
# .env — enables "Continue with Google" on the login page
RONCE_GOOGLE_CLIENT_ID=….
RONCE_GOOGLE_CLIENT_SECRET=….
RONCE_PUBLIC_URL=http://localhost:5173   # callback rides the vite /api proxy
# RONCE_GOOGLE_DOMAINS=corp.example      # optional email-domain allowlist
```

Register `<RONCE_PUBLIC_URL>/api/v1/auth/oauth/google/callback` as an
authorized redirect URI in the Google Cloud console. First-time Google
logins auto-provision a `viewer` account; link-by-verified-email and
disabled-account rejection apply.

On first run, open http://localhost:5173/setup and enter the bootstrap
secret `dev-bootstrap-secret` to create the initial admin — the random
`secrets/bootstrap_secret.txt` from the Compose quick start is **not**
used in dev. To use a custom secret in dev, export
`RONCE_BOOTSTRAP_SECRET_FILE=secrets/bootstrap_secret.txt` before
`pnpm dev` (the file takes precedence over the inline env var; a
`RONCE_BOOTSTRAP_SECRET` exported in your shell is overridden by the
`dev:api` script).

First-run setup also imports a bundled demo topology (provider → site →
VPC → subnets → hosts → LB/firewall → app/db) so the graph isn't empty;
IDs are prefixed `seed-` and source `import`. Opt out on the setup
page, or disable the option entirely with `RONCE_SEED_DEMO=false`.

```sh
pnpm build        # go build ./... + vite build
pnpm test         # go test ./...
pnpm --filter @ronce/web test   # vitest
```

Schema changes ship as forward-only SQL migrations in `migrations/`
named `<version>_<name>.sql` — next unique positive integer, no gaps
reused (the runner rejects malformed names and duplicate versions).
Each file runs in one transaction, applied in version order on
`sqlite.Open` — so `ronced serve` and `ronced migrate` both migrate.
SQLite cannot alter `CHECK` constraints; changing one needs a
table-rebuild migration.

CI (`.github/workflows/ci.yml`) gates every PR and release: gofmt +
golangci-lint + `go vet` + `go test -race`, and web oxlint + oxfmt +
typecheck + vitest + build. `docker.yml` and `release.yml` call it
before building images or cutting a release.

## CLI

```sh
export RONCE_URL=http://localhost:8080
export RONCE_TOKEN=rnc_...        # create in Settings → API Tokens

ronce resource list --kind server
echo '{"kind":"server","name":"web-01"}' | ronce resource create
ronce resource get <id>
ronce impact <id>                  # blast radius
ronce export > backup.json
ronce scratchpad validate --file scratchpad.json
ronce scratchpad create --file scratchpad.json
ronce mcp                          # stdio MCP bridge for agent hosts
```

## Backups

Online backups use `VACUUM INTO` — consistent while the server is live:

```sh
docker compose exec api ronced backup --output /data/backups/ronce-$(date +%F).db
```

Copy the file off-host. To restore, stop the stack, replace
`ronce.db` in the data volume with the backup, and start again.

Upgrades: back up, pull matching `api`/`web` tags, `docker compose
up -d` — migrations apply before the server accepts traffic
(`/readyz` reports the schema version; `docker compose run --rm
--no-deps api migrate` applies them as a separate step).
See `docs/deployment.md`.

## Security notes

- Passwords: Argon2id; sessions: opaque tokens, hashed at rest,
  HttpOnly + Secure + SameSite=Lax cookies, CSRF-checked mutations.
- Optional OAuth sign-in (Google) with state cookie + PKCE, verified-email
  linking, domain allowlist and viewer auto-provisioning.
- Authorization is a static permission matrix (`internal/domain`):
  roles and token scopes resolve to a fixed permission set enforced via
  `actor.Can(perm)` at the service layer.
- API tokens: shown once, hashed at rest with a non-secret prefix,
  scoped (`read`/`write`/`retire`/`audit`/`scratchpad_read`/`scratchpad_write`),
  revocable instantly.
- Login is rate-limited; setup is one-shot and protected by the
  bootstrap secret; the last admin cannot be demoted or disabled.
- Graph properties reject credential-shaped keys (`password`,
  `client_secret`, …). Scratchpad free text is best-effort screened for
  obvious credential material. Never store secrets in inventory or drafts.
- One API replica owns the database; SQLite WAL on local storage only.

## Layout

```
cmd/ronced · cmd/ronce    server · CLI
internal/{domain,service,store/sqlite,graph,auth,oauth,httpapi,mcp,cli}
migrations/                embedded SQL migrations
web/                       React SPA
api/openapi.yaml           REST contract
deploy/                    nginx.conf, swarm.yaml
compose.yaml               primary install path
docs/                      deployment, agent examples
testdata/                  sample import document
```

## License

Apache-2.0 — see `LICENSE`.
