# Ronce — Product & Technical Specification

**Version:** 0.1
**License:** Apache-2.0 (proposed)  
**Tagline:** Everything is connected.

## 1. Product vision

Ronce is a lightweight, self-hosted, open-source infrastructure inventory and topology mapping platform built for humans and AI agents. It provides a shared, structured source of truth for servers, networks, workloads, services, and their dependencies across multiple cloud providers and environments.

The initial use case is an engineering team managing many servers across providers, with incomplete documentation and difficulty identifying ownership, dependencies, and recovery coverage.

**MVP principle:** manually maintained, agent-editable infrastructure graph. No automatic discovery.

## 2. Goals and non-goals

### Goals
- Record infrastructure assets, ownership, environment, lifecycle and relationships.
- Render navigable topology from structured graph data, not manually drawn diagrams.
- Provide a complete Web UI for human administration and authenticated REST/MCP interfaces for automation; keep CLI a thin optional remote client.
- Support multiple providers, sites and environments without artificial limits.
- Enable dependency and impact analysis, with explicit uncertainty.
- Ship as Docker-first deployment with separately inspectable API and web containers, a remote CLI, and SQLite persistence.
- Preserve an audit trail of human and agent mutations.

### Out of scope for MVP
Automatic discovery, collectors, network scanning, cloud synchronization, SSH execution, monitoring, metrics, alerting, AI chat, provisioning, Kubernetes operators, multi-node HA, billing and SaaS multi-tenancy. Ronce documents infrastructure; it does not control infrastructure.

## 3. Users and workflows

| Actor | Workflow |
|---|---|
| Engineer | Register a server, attach IP addresses, assign owner, link hosted workloads. |
| CTO / SRE | Filter production resources by provider, review dependencies and backup coverage. |
| AI agent | Search existing resources, propose or apply authorized changes, query impact. |
| Auditor | Inspect historical changes and identify incomplete documentation. |

Example: an agent registers a Tencent VM, associates it with a VPC and production environment, links a GitLab service hosted on it, and records its backup target. The UI reflects the same graph immediately after commit.

## 4. Architecture

```mermaid
flowchart TD
    UI[Web container: React SPA and reverse proxy] --> REST[REST API]
    CLI[Ronce CLI] --> REST
    REST --> API
    MCP[MCP Streamable HTTP via web proxy] --> API
    API --> AUTH[Authorization and validation]
    AUTH --> DB[(SQLite WAL)]
    DB --> GRAPH[Recursive CTE graph queries]
```

All interfaces share the same domain services, authorization, transaction boundaries and validation. REST and MCP are transport adapters, not independent implementations. SQLite is the sole authoritative store. Do not introduce an in-memory graph projection until measured requirements justify it.

### Stack
| Layer | Choice |
|---|---|
| Backend | Go, net/http |
| Database | SQLite, modernc.org/sqlite, WAL |
| SQL | sqlc; versioned SQL migrations |
| Frontend | React, TypeScript, Vite, TanStack Router and Query, Tailwind CSS, ndekoui |
| Graph UI | React Flow + ELK.js |
| API | REST JSON, OpenAPI 3.1 |
| MCP | Official Go SDK, Streamable HTTP |
| CLI | Cobra; remote API client |
| Packaging | Separate API and web OCI images; Docker Compose; independent CLI image |
| Backup | SQLite online backup; optional external Litestream replication |

Vite SPA is preferred over SSR because the authenticated UI does not need SEO. Build static assets in a Node build stage and serve them from the web container; no Node runtime is required in production. The web container proxies `/api/v1`, `/mcp` and health routes to the API over a private Docker network. Do not embed frontend assets into Go.

## 5. Domain model

### Resource kinds
Provider, region, site, network/VPC, subnet, server, VM, cluster, container, application, service, database, load balancer, DNS record, storage, backup, firewall, and custom kinds. Treat IP addresses as structured resource attributes initially; do not implement a full IPAM system.

### Resources
- `id`: UUID, immutable.
- `kind`, `name`, `description`.
- `environment`: production, staging, development, or custom.
- `status`: planned, active, retired, unknown.
- `owner`, `criticality`, `tags`.
- `properties`: validated JSON object for kind-specific attributes (IP, CPU, RAM, disk, region, external ID, etc.).
- `source`: manual, agent, import; derived from authenticated caller or import operation.
- `verified_at`: nullable timestamp of last explicit verification, not a liveness signal.
- `version`: optimistic concurrency counter.
- `created_at`, `updated_at`, `deleted_at`.

### Relationships
Directed, typed edges. Every edge has an ID, source ID, target ID, kind, optional properties, provenance, version and timestamps.

| Kind | Direction | Meaning |
|---|---|---|
| contains | parent → child | Logical or physical containment |
| hosts | host → workload | Workload runs on host |
| depends_on | consumer → dependency | Consumer requires dependency |
| connects_to | initiator → peer | Documented connectivity |
| backs_up_to | protected resource → backup target | Backup destination |
| replicates_to | primary → replica | Replication target |
| routes_to | source → destination | Routing relationship |

Allow custom edge types. Only explicitly supported edge types participate in built-in impact analysis. Containment must be acyclic; dependency cycles are allowed and traversal must terminate. Reject self-edges for built-in types. Enforce uniqueness of active `(source_id, target_id, kind)`.

### Persistence
Tables: `resources`, `relationships`, `resource_kinds`, `relationship_kinds`, `users`, `sessions`, `api_tokens`, `audit_events`, `idempotency_keys`, `schema_migrations`. Optional FTS5 virtual table for resource search, maintained transactionally. Use foreign keys, JSON validity checks, indexes on resource kind/environment/status and both directions of relationship lookup. Use a partial unique index for active edges. Soft-delete resources and incident edges atomically; exclude deleted rows from default reads. No hard-delete API in MVP.

## 6. Functional requirements

### Inventory
Create, read, update, retire, search and filter resources. Provide list/detail views, tags, owner, custom properties and related resources. Duplicate names are allowed; use immutable IDs and optional provider-scoped external identifiers. Import/export a versioned JSON graph; support dry-run validation and atomic import with explicit conflict policy. Never silently merge by name or IP address.

### Topology
Render directed nodes and labeled edges, with zoom, pan, fit, search, expand neighbors and resource detail drawer. Support filtering by environment, kind, provider, owner and tags. Provide focused neighborhood views (default depth 2) and grouped views by provider/site/environment. Use deterministic automatic layout. Persist user layout preferences separately from semantic graph data if needed. Cap graph responses and indicate truncation; do not imply an incomplete graph is complete.

### Analysis
- Upstream dependencies and downstream dependents.
- Blast radius simulates failure through reverse `depends_on`, reverse `routes_to` and forward `hosts`; optional forward `contains` models site/provider failure.
- Evaluate availability to a fixed point (including cycles); depth and result size constrain the displayed impact. Expose impact reasons and assumptions.
- Connectivity, replication and backup edges do not automatically imply outage propagation.
- Report missing owner, missing backup documentation, unknown status and stale verification. Missing documentation is not proof of missing operational backup.
- Relationship properties support `availability: {"group":"backend","min_available":1}` on every edge of a redundancy group. Groups are scoped by consumer and relationship kind. For hosts, the hosted resource is the consumer; for depends_on and routes_to, the source is the consumer. Set min_available to N for quorum, or add role primary/standby with min_available 1 for conditional failover (exactly one primary). Ungrouped dependencies and hosting are required; ungrouped routing impact is unknown.
- Simulated statuses are unavailable, degraded (enough members remain), failover_required (standby promotion needed), and unknown (conditional availability or incomplete policy). Operational resources are omitted. The selected root starts failed and other resources start available. Live capacity, health, network paths, replication lag and recovery times are outside the simulator.

### Audit
Record actor ID/type, action, entity ID, request ID, timestamp, and redacted before/after values in the same transaction as mutation. Audit records are append-only through application interfaces, not tamper-proof against host administrators.

## 7. REST API contract

Base `/api/v1`. JSON responses, cursor pagination, consistent error envelope `{code,message,details,request_id}`. Use HTTP status codes 400/401/403/404/409/412/422/429 as applicable. Require `If-Match` version for updates/deletes; return 412 for stale versions. Support idempotency keys on creates and imports.

| Method | Endpoint |
|---|---|
| GET, POST | `/resources` |
| GET, PATCH, DELETE | `/resources/{id}` |
| GET, POST | `/relationships` |
| GET, PATCH, DELETE | `/relationships/{id}` |
| GET | `/resources/{id}/neighbors` |
| GET | `/resources/{id}/dependencies` |
| GET | `/resources/{id}/dependents` |
| GET | `/resources/{id}/blast-radius` |
| GET | `/topology` |
| GET | `/audit-events` |
| GET | `/export` |
| POST | `/import/validate` |
| POST | `/import` |
| GET | `/resource-kinds`, `/relationship-kinds` |

Example create request:
```json
{
  "kind": "server",
  "name": "gitlab-01",
  "environment": "production",
  "status": "active",
  "owner": "platform-team",
  "properties": {"private_ips": ["10.0.1.10"], "vcpu": 4, "memory_mib": 8192}
}
```
Example edge: `{"source_id":"<host-id>","target_id":"<service-id>","kind":"hosts"}`.

### Authentication endpoints
Browser session only: `POST /auth/setup`, `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`, `POST /auth/password`; admin session only: `GET, POST /users`, `PATCH /users/{id}`, `POST /users/{id}/reset-password`, `GET, POST /api-tokens`, `DELETE /api-tokens/{id}` (revocation). Setup is the sole pre-authenticated bootstrap exception besides login; all paths are relative to `/api/v1`. Add CSRF validation to session-authenticated mutations and appropriate bootstrap/login origin checks.

## 8. MCP interface

Expose authenticated `/mcp` using Streamable HTTP. Publish typed JSON Schema inputs, structured outputs, stable IDs and actionable errors. No raw SQL, arbitrary command execution or unrestricted filesystem access.

| Tool | Purpose |
|---|---|
| search_resources | Search/filter with pagination |
| get_resource | Resource and version |
| list_relationships | Filter edges by resource and kind |
| get_topology | Bounded subgraph |
| get_dependencies | Upstream traversal |
| get_dependents | Downstream traversal |
| get_blast_radius | Potential impact with assumptions |
| create_resource | Authorized resource creation |
| update_resource | Patch with expected version |
| link_resources | Create typed edge |
| update_relationship | Patch edge metadata |
| unlink_resources | Remove edge, privileged scope |
| retire_resource | Mark resource retired, privileged scope |
| get_audit_log | Authorized audit query |

MCP read tools default to read-only scopes. Write tools require explicit token permissions. Mark destructive tools appropriately; annotations are hints, not security controls. Agents must search before creating, use stable IDs, and surface conflicts rather than overwrite blindly. No agent hard-delete tool. Do not treat stored resource descriptions as trusted instructions.

Example client configuration (client-specific syntax may differ):
```json
{"mcpServers":{"ronce":{"url":"https://ronce.example.com/mcp","headers":{"Authorization":"Bearer <token>"}}}}
```

## 9. CLI

```sh
export RONCE_URL=https://ronce.example.com
# Inject RONCE_TOKEN from a protected secret store before running commands.
ronce resource list --environment production --output json
ronce resource get <id>
ronce resource create --file server.json
ronce resource update <id> --file patch.json --version 2
ronce relationship create --from <id> --to <id> --kind hosts
ronce topology --root <id> --depth 2 --output json
ronce impact <id> --depth 5
ronce export --file inventory.json
ronce import inventory.json --dry-run
ronce mcp
docker compose exec api ronced backup --output /data/backups/ronce-backup.db
```
The `ronce` CLI is an independent remote client, distributed as an optional CLI container and lightweight native client executable for agent hosts. It must not include SQLite, server code or web assets. Use `RONCE_URL` and `RONCE_TOKEN` or protected local configuration; no interactive login or user/token administration commands. Support non-interactive mode, JSON stdin/file input, machine-readable stdout, stderr diagnostics and consistent exit codes. Support MCP stdio via the remote API, preserving caller permissions. Check API compatibility against `/api/v1` and a version endpoint. Backup/restore are server administration commands (`ronced`), not remote CLI operations. Backup uses SQLite online backup; restore requires an offline server and an integrity check before startup.

## 10. Security and deployment

Single organization per deployment. Local username/password authentication plus optional OAuth providers (Google) configured via environment; no public registration or email delivery in MVP. Authorization uses a static permission matrix: roles (admin, editor, viewer) and token scopes resolve to a fixed permission set enforced at one point (`actor.Can(perm)`); only the users/tokens management permissions administer credentials.

### Browser authentication
- First-run Web UI setup creates the initial admin using a one-time bootstrap secret supplied through a Docker secret or protected environment configuration. Setup is disabled permanently once an admin exists; no default password.
- Store passwords with Argon2id and unique salts. Rate-limit login attempts, return generic login errors, and allow password changes and admin-initiated resets in the Web UI. Prevent removal or disabling of the last active admin.
- Use cryptographically random opaque session IDs, store only their hashes server-side, and set HttpOnly, Secure (production HTTPS), SameSite=Lax cookies. Rotate sessions at login, expire idle/absolute sessions, invalidate on logout and password reset, and protect browser mutations against CSRF. Local HTTP development may explicitly disable Secure cookies.
- Web UI is the only human administration interface. User and token management endpoints require the `users:manage`/`tokens:manage` permissions (admin browser session); service tokens cannot manage credentials.
- OAuth sign-in (optional) links or provisions accounts by verified provider identity: first-time logins become viewers, domain allowlists may restrict accepted emails, and disabled accounts are rejected. The flow uses a state cookie plus PKCE; OAuth-only accounts carry no password.

### Static API tokens
- Admins create named tokens in Settings > API Tokens. Generate at least 256 bits of randomness; display the secret once, store only a cryptographic hash and a non-secret identifying prefix. Show name, scopes, created time, last-used time, optional expiry and revoked status.
- Tokens are long-lived by default (no mandatory expiry), with optional expiry, immediate revocation and manual rotation by issuing a replacement then revoking the old token. No refresh-token flow. Use one token per agent/integration; default to read-only, explicitly grant write/retire/audit scopes as needed.
- REST and MCP use `Authorization: Bearer <token>` over HTTPS. Authenticate and authorize every request/tool invocation, including existing MCP sessions after revocation. CLI reads `RONCE_URL` and `RONCE_TOKEN`; never require a username/password or interactive login. Do not put secrets in URLs, logs, command arguments, or browser localStorage.
- MCP uses Streamable HTTP with manually configured bearer headers; clients that require OAuth discovery are not supported directly in MVP. CLI stdio adapter may bridge to REST with the same token.
- Audit each mutation with the user or token identity. Token creation/revocation and user administration are audited without recording secrets.

Use TLS via reverse proxy, restrictive CORS, MCP Origin validation, request size/rate limits and secure headers. Do not store SSH keys, cloud credentials, database passwords, patient data or secrets in graph properties; redact sensitive fields in logs and reject known secret fields where feasible.

Deploy outside the primary production failure domain. Run as non-root, bind the API to the private container network, publish only the web proxy (loopback by default for local Compose), mount a persistent local data directory, restrict file permissions, and back up off-site. Provide health/readiness endpoints. One active application instance per database. Do not use shared NFS for SQLite WAL. No public unauthenticated graph access.

### Docker-first deployment and inspectability

- `api`: Go application (`ronced`), REST, MCP HTTP, domain services and SQLite. Exactly one replica owns the database. Mount `/data` on a local persistent volume; no Docker socket, privileged mode or host networking.
- `web`: Vite static assets served by unprivileged Nginx (or equivalent lightweight reverse proxy). Publish one HTTP entry point; route API and MCP to `api` with same-origin browser access. Preserve streaming responses, disable proxy buffering for MCP SSE, and configure appropriate timeouts. TLS terminates at a trusted external reverse proxy.
- `cli`: optional one-shot container, not a continuously running service. Also publish a native client for agent hosts that do not have Docker. Never mount the database into CLI or web containers.
- Use separate multi-stage Dockerfiles, pinned base image versions/digests, non-root users, CA certificates and a minimal shell-enabled runtime (for example Alpine or Debian slim) for operational inspection. Do not use scratch or distroless as the default runtime. Provide a shell and basic inspection tools; do not install compilers or unnecessary network utilities in production images.
- Use read-only root filesystems where feasible, writable `/data` for API and tmpfs for required temporary paths, dropped capabilities, no-new-privileges, resource limits, and explicit health checks. Ensure mounted data ownership is compatible with the non-root UID.
- Emit structured logs to stdout/stderr, with request IDs, actor IDs and redacted sensitive values. Never log tokens or secrets. Expose liveness and readiness separately; readiness checks migration completion and database accessibility. Handle SIGTERM gracefully and checkpoint WAL when safe.
- Provide Docker Compose as the primary installation path and a documented Docker Swarm example with one API replica, local-volume node placement constraints and stop-first updates. No shared SQLite volume across nodes. Swarm failover requires explicit recovery of the database; do not advertise HA.
- Publish versioned multi-architecture OCI images (linux/amd64, linux/arm64), checksums/SBOM and matching API/web release tags. Standalone server binaries are not a supported MVP distribution target. Native CLI remains optional.
- Document upgrades: back up before migration, pin matching image versions, and restore a compatible backup when rolling back an incompatible schema change.

Expected operator workflow (commands are implementation targets, not existing artifacts):

```sh
docker compose up -d
docker compose ps
docker compose logs -f api web
docker inspect "$(docker compose ps -q api)"
docker compose exec api sh
docker compose exec web sh
docker compose exec api ronced backup --output /data/backups/ronce-backup.db
```

The runtime shell is for authorized operators, not an agent-facing feature. Do not grant agents Docker daemon access for inventory management. Docker inspection does not replace application audit logs or database-aware backups. Copy backups off-host and verify restoration.

### SQLite operational policy
Enable WAL, foreign keys and busy timeout on appropriate connections. Serialize writes through a bounded writer path; keep transactions short and use separate read capacity. Run migrations before accepting traffic. Use online backup or SQLite-aware replication, not copying only the live `.db` file. Test restoration regularly. Keep audit retention configurable through a future administrative policy; no automatic destructive pruning in MVP.

## 11. UI screens

0. First-run setup and login: local username/password, logout and password change.

1. Dashboard: counts, recently changed assets, documentation gaps.
2. Inventory: searchable table, filters, create/edit resource.
3. Resource detail: properties, relationships, verification, history.
4. Topology: interactive graph, filters, focused subgraph, relationship editor.
5. Impact analysis: selected resource, traversal scope, affected resources and limitations.
6. Settings: users, tokens, custom kinds, import/export, audit.

### Design system (required)
Use [ndekoui](https://ui.ndekocode.dev/) as the primary design system. It provides React/Tailwind components and source installation via the shadcn CLI; its component discovery MCP endpoint is `https://ui.ndekocode.dev/mcp` (development tooling only, not a Ronce runtime dependency).
- Use ndekoui primitives, components and dashboard blocks for navigation, tables, forms, dialogs, drawers, tabs, badges, menus, feedback and settings wherever suitable. Inspect the actual catalog and installation instructions before choosing components; do not invent registry identifiers.
- Keep installed component source in the repository; pin dependencies and verify component licenses and notices before release. Do not load the external registry at runtime.
- Use consistent theme tokens, compact desktop-first layouts, accessible contrast, keyboard navigation, reduced-motion support and light/dark themes. Avoid excessive decorative animation. Provide loading, empty, error and permission-denied states.
- React Flow + ELK.js remain the dedicated graph canvas and layout engine; style nodes, edges, controls and surrounding panels with the same design tokens. Provide a textual alternative to graph-only information.
- Settings includes Users, API Tokens, custom kinds, import/export and audit. Token creation must show a one-time copyable secret and example REST/MCP configuration; token listing never exposes the secret again.
- No terminal UI or separate desktop app. CLI is an optional automation client, not a human administration surface.

## 12. Repository structure

```text
ronce/
  cmd/ronced/
  cmd/ronce/
  pkg/client/
  internal/domain/
  internal/service/
  internal/store/sqlite/
  internal/graph/
  internal/auth/
  internal/httpapi/
  internal/mcp/
  internal/cli/
  migrations/
  web/
  api/openapi.yaml
  docs/
  testdata/
  Dockerfile.api
  Dockerfile.web
  Dockerfile.cli
  deploy/swarm.yaml
  .goreleaser.yaml
  compose.yaml
  LICENSE
  README.md
```

Use domain services rather than transport-specific business logic. Keep graph algorithms independently testable. Avoid microservices, message brokers, graph databases and generic plugin frameworks until required.

## 13. Implementation milestones

| Milestone | Deliverables |
|---|---|
| M1 Foundation | Go skeleton, migrations, SQLite, local password/session auth, bootstrap UI, domain services, CRUD, audit |
| M2 Inventory | REST/OpenAPI, ndekoui UI inventory, relationships, custom kinds |
| M3 Graph | Topology UI, bounded traversal, dependency and impact analysis |
| M4 Agent | MCP tools, static token management UI, thin CLI, concurrency/idempotency tests, agent examples |
| M5 Release | Import/export, backup/restore, separate API/web/CLI OCI images, Compose and Swarm examples, native CLI, docs, security review |

No discovery milestone is included. Future collectors should submit observations through a separately designed ingestion/reconciliation interface, without overwriting human-authored data.

## 14. Acceptance criteria

- Fresh installation starts with `docker compose up -d` and a persistent local volume, without an external database or Node runtime.
- API and web containers are separately inspectable with `docker inspect`, `docker compose logs` and non-root `docker compose exec ... sh`.
- Only the API mounts the database; the web and CLI access application operations through authenticated APIs. MCP HTTP streaming works through the web proxy.
- Restarting or recreating containers preserves inventory; a clean restore is verified. Images run non-root and expose only the intended entry point.
- CLI works independently from the server image, including JSON output, static bearer authentication and MCP stdio. CI tests matching API/web versions and CLI compatibility.
- Human and MCP client can create a server and link a hosted service; both see the same committed graph.
- Unauthorized mutations are rejected consistently across REST and MCP.
- First-run setup is protected and cannot be repeated; username/password login, logout, password change and session invalidation work from the Web UI. No default credentials or public signup.
- An admin can create a static token in the Web UI, use it from CLI and MCP without interactive login, and revoke it immediately. Read-only tokens cannot mutate graph data or administer credentials. Tokens and passwords are never logged or stored in plaintext.
- UI uses installed ndekoui components and consistent theme tokens, with keyboard navigation and reduced-motion support; no external design registry dependency at runtime.
- Stale updates fail without losing concurrent edits; repeated idempotent creates do not duplicate resources.
- Dependency cycles terminate safely; blast radius follows documented edge semantics and reports truncation.
- Soft deletion hides incident edges and preserves audit history.
- Invalid imports make no partial changes; export/import round-trip preserves graph identity.
- Backup restores into a clean deployment and passes integrity and graph checks.
- No automatic discovery, scanning or infrastructure mutation is performed.
- Proposed benchmark fixture: 10,000 resources, 50,000 edges, 10 concurrent readers and one writer. Target p95 under 500 ms for indexed inventory queries and bounded depth-2 neighborhood queries on a documented 2-vCPU/4-GB reference machine. These are targets, not measured results.

## 15. Decisions and open questions

**Proposed decisions:** Ronce name; Apache-2.0; Docker-first separate API and web containers; optional independent automation CLI; local username/password and static tokens; ndekoui Vite SPA; SQLite adjacency list with recursive CTE; single organization and single active instance; manual and agent-authored graph; no embedded graph database or Gonum in MVP.

**Open questions:** actual asset count and relationship density; whether separate teams need resource-level access restrictions; audit retention and backup RPO/RTO; custom kind schema validation depth; project name and trademark availability. Confirm these before production rollout. The proposed architecture has not been benchmarked against actual Trustmedis infrastructure.

**Future extensions:** cloud/host collectors, observation reconciliation, infrastructure-as-code imports, OIDC, advanced graph algorithms, capacity-aware and time-based impact analysis. These are not MVP commitments.

## 16. Revision history

- v0.3: Web-first administration, local username/password sessions, revocable static bearer tokens for REST/MCP/CLI, and mandatory ndekoui design system. Docker-first architecture and no-discovery scope retained.
- v0.2: Docker-first server distribution; separate inspectable API and web containers; independent remote CLI; explicit container security, operational inspection, backup, upgrade and deployment acceptance criteria. No automatic discovery added.
- v0.1: Initial product and technical specification.
