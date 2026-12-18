# Ronce graph model

## Resource

```json
{
  "id": "res-srv-web01",
  "kind": "server",
  "name": "web-01",
  "description": "",
  "environment": "prod",
  "status": "active",
  "owner": "platform",
  "criticality": "high",
  "tags": ["edge"],
  "properties": {"cores": 8, "ram_gb": 32},
  "source": "agent",
  "verified_at": null,
  "version": 3,
  "created_at": "…",
  "updated_at": "…"
}
```

- `status`: `planned | active | retired | unknown`
- `source`: `manual` (web UI) | `agent` | `import` — set server-side
- `properties`: free-form JSON object; credential-shaped keys
  (`password`, `client_secret`, …) are rejected with `secret_field`
- `version`: increments on every write; required as `--version`/`If-Match`
  on mutations

Create payloads need only `kind` + `name`; everything else optional.

## Relationship

```json
{"id": "rel-web01-gitlab", "source_id": "res-srv-web01",
 "target_id": "res-app-gitlab", "kind": "hosts",
 "properties": {}, "source": "agent", "version": 1}
```

`--from` = `source_id`, `--to` = `target_id`. Self-edges are rejected
(`self_edge`).

## Resource kinds × OSI layer

Kinds are built-in and frozen — there is no way to register custom
kinds. Each kind sits in one `osi_layer` band used by stratified
topology views (L5/L6 collapse into L7):

| Layer | Kinds |
|---|---|
| `infra` | provider, region, site |
| `L3` | network, subnet, ip_address, server, vm, cluster, container, storage, backup |
| `L4` | load_balancer, firewall, port_listener |
| `L7` | application, service, database, dns_record, certificate, api_endpoint |

Live list: `curl -H "Authorization: Bearer $RONCE_TOKEN" $RONCE_URL/api/v1/resource-kinds`

## Relationship kinds

`contains` · `hosts` · `depends_on` · `connects_to` · `backs_up_to` ·
`replicates_to` · `routes_to`

- `contains` must stay **acyclic** (violations → `cycle`, 422).
- `depends_on` is deliberately **unconstrained**: any → any.

## Edge rules

Allowed `(edge kind, source kind → target kinds)` pairs. A missing
source kind means that edge kind cannot originate from it. Live matrix:
`GET /api/v1/edge-rules` (same shape).

**contains** (also acyclic):

| Source | Targets |
|---|---|
| provider | region, site, network |
| region | site, network |
| site | network, server, storage, firewall, cluster |
| network | subnet, firewall |
| subnet | server, vm, load_balancer, storage, ip_address |
| cluster | server, vm, container, cluster |
| server | vm, container, server, ip_address, port_listener |
| vm | container, ip_address |
| application | api_endpoint |
| service | api_endpoint |

**hosts** (direction: infra → workload):

| Source | Targets |
|---|---|
| provider | region, site |
| region | site, server, cluster, network, storage |
| site | server, cluster, network, storage, firewall |
| network | subnet, load_balancer, firewall |
| subnet | server, vm, load_balancer, database |
| cluster | container, application, service, database |
| server | vm, container, application, service, database |
| vm | container, application, service, database |
| load_balancer | ip_address, port_listener, certificate |

**connects_to**: any → any within {network, subnet, server, vm, cluster,
container, application, service, database, load_balancer, dns_record,
storage, firewall, ip_address, port_listener, api_endpoint} (i.e. all
non-`infra` kinds).

**backs_up_to**:

| Source | Targets |
|---|---|
| server, vm | backup, storage, database, server |
| container | backup, storage |
| application, service | backup, storage, database |
| database | backup, storage, database, server |
| storage | backup, storage |
| cluster | backup, storage, database |

**replicates_to**:

| Source | Targets |
|---|---|
| database | database, storage |
| storage | storage, database |
| application | application, service |
| service | service, application |
| cluster | cluster, database, storage |

**routes_to**:

| Source | Targets |
|---|---|
| load_balancer | port_listener, service, application, server, cluster, container |
| port_listener | application, service, server, container |
| dns_record | ip_address, load_balancer, service, application, server, cluster |
| firewall | service, application, server, cluster, network, subnet |

**depends_on**: unconstrained.

## Import/export document

`ronce export` / `ronce import` use a versioned whole-graph document:

```json
{
  "version": 1,
  "resources":     [ {"id": "…", "kind": "…", "name": "…", …} ],
  "relationships": [ {"id": "…", "source_id": "…", "target_id": "…", "kind": "…"} ]
}
```

Resources may carry explicit `id`s — that's how
`--skip-conflicts` detects existing rows. Validate first with
`--dry-run`.
