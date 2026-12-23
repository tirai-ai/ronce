export interface Resource {
  id: string;
  kind: string;
  name: string;
  description: string;
  environment: string;
  status: string;
  owner: string;
  criticality: string;
  tags: string[];
  properties: Record<string, unknown>;
  source: string;
  verified_at: string | null;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface Relationship {
  id: string;
  source_id: string;
  target_id: string;
  kind: string;
  properties: Record<string, unknown> | null;
  source: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export type OSILayer = "infra" | "L3" | "L4" | "L7";

export const OSI_LAYERS: OSILayer[] = ["infra", "L3", "L4", "L7"];

export const layerTone: Record<
  OSILayer,
  { card: string; text: string; dot: string; stripe: string }
> = {
  L7: {
    card: "border-indigo-500/50 bg-indigo-500/[0.07]",
    text: "text-indigo-400",
    dot: "bg-indigo-500",
    stripe: "border-l-indigo-500",
  },
  L4: {
    card: "border-cyan-500/50 bg-cyan-500/[0.07]",
    text: "text-cyan-400",
    dot: "bg-cyan-500",
    stripe: "border-l-cyan-500",
  },
  L3: {
    card: "border-emerald-500/50 bg-emerald-500/[0.07]",
    text: "text-emerald-400",
    dot: "bg-emerald-500",
    stripe: "border-l-emerald-500",
  },
  infra: {
    card: "border-amber-500/50 bg-amber-500/[0.07]",
    text: "text-amber-400",
    dot: "bg-amber-500",
    stripe: "border-l-amber-500",
  },
};

export const STATUSES = ["planned", "active", "retired", "unknown"] as const;
export const ENVS = [
  "production",
  "pre-production",
  "staging",
  "uat",
  "qa",
  "testing",
  "development",
  "sandbox",
  "disaster-recovery",
] as const;

export interface Kind {
  id: string;
  name: string;
  description: string;
  built_in: boolean;
  osi_layer?: OSILayer;
  created_at: string;
}

// Edge-constraint matrix from GET /edge-rules: relationship kind →
// source kind → allowed target kinds. Absent kinds are unconstrained.
export type EdgeRules = Record<string, Record<string, string[]>>;

export interface User {
  id: string;
  username: string;
  email?: string;
  role: "admin" | "editor" | "viewer";
  active: boolean;
  must_reset_password: boolean;
  created_at: string;
  updated_at: string;
}

export interface Actor {
  type: string;
  id: string;
  name: string;
  role: string;
  scopes: string[];
}

export type Permission =
  | "graph:read"
  | "graph:write"
  | "graph:retire"
  | "audit:read"
  | "users:manage"
  | "tokens:manage"
  | "scratchpad:read"
  | "scratchpad:write";

export interface Me {
  actor: Actor;
  permissions: Permission[];
  user?: User;
  has_password?: boolean;
  oauth_providers?: string[];
}

export interface AuthProvider {
  id: string;
  name: string;
}

export interface APIToken {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  created_by: string;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
}

export interface CreatedToken {
  token: APIToken;
  secret: string;
}

export interface AuditEvent {
  id: string;
  actor_id: string;
  actor_type: string;
  actor_name: string;
  action: string;
  entity_type: string;
  entity_id: string;
  request_id: string;
  before?: unknown;
  after?: unknown;
  created_at: string;
}

export interface Page<T> {
  data: T[];
  next_cursor: string;
  has_more: boolean;
}

export interface NodeWithDepth {
  resource: Resource;
  depth: number;
  via: string;
  impact?: "unavailable" | "degraded" | "failover_required" | "unknown";
  reason?: string;
}

export interface AnalysisResult {
  root: string;
  nodes: NodeWithDepth[];
  truncated: boolean;
  depth: number;
  kinds: string[];
  assumptions: string[];
}

export interface NeighborResult {
  resource: Resource;
  edges: Relationship[];
  nodes: Resource[];
  truncated: boolean;
}

export interface TopologyResult {
  nodes: Resource[];
  edges: Relationship[];
  truncated: boolean;
  depth: number;
}

export interface Dashboard {
  counts: Record<string, number>;
  total: number;
  edges: number;
  recently_changed: Resource[];
  documentation_gaps: number;
  gap_summary: { active: number; ignored: number; resolved: number };
}

export interface GapIgnore {
  resource_id: string;
  issue: string;
  reason: string;
  expires_at: string | null;
  check_passed?: boolean;
  actor_id: string;
  actor_type: string;
  actor_name: string;
  created_at: string;
}

export interface DocumentationGap {
  resource: Resource;
  issues: string[];
  ignored?: GapIgnore[];
}

export interface GraphDocument {
  version: number;
  exported_at: string;
  resource_kinds?: Kind[];
  relationship_kinds?: Kind[];
  resources: Resource[];
  relationships: Relationship[];
}

export interface ImportReport {
  valid: boolean;
  resources_total: number;
  edges_total: number;
  resources_created: number;
  edges_created: number;
  skipped: number;
  conflicts: string[];
  errors: string[];
}

export interface APIError {
  code: string;
  message: string;
  details?: unknown;
  request_id: string;
}
