import { useQuery } from "@tanstack/react-query";
import {
  AnalyticsUpIcon,
  Audit01Icon,
  HierarchyIcon,
  HistoryIcon,
  Route01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon, type IconSvgElement } from "@hugeicons/react";
import { KindBadge, StatusBadge } from "@/components/badges";
import { Badge } from "@/components/ui/badge";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  layerTone,
  OSI_LAYERS,
  STATUSES,
  type EdgeRules,
  type Kind,
  type OSILayer,
} from "@/lib/types";

// Relationship direction determines its meaning.
const REL_DIRECTION: Record<string, string> = {
  contains: "parent → child",
  hosts: "host → workload",
  depends_on: "consumer → dependency",
  connects_to: "initiator → peer",
  backs_up_to: "protected → backup",
  replicates_to: "primary → replica",
  routes_to: "source → destination",
};

const REL_NOTES: Record<string, string> = {
  contains: "acyclic",
  depends_on: "unconstrained · cycles allowed",
  connects_to: "documentation only — never propagates",
  backs_up_to: "docs ≠ operational backup",
  replicates_to: "no impact propagation",
  routes_to: "ungrouped routing → unknown impact",
};

const DOC_GAP_ISSUES = [
  "missing_owner",
  "unknown_status",
  "missing_backup_documentation",
  "stale_verification",
];

const IMPACT_LEVELS: [string, string][] = [
  ["unavailable", "text-red-500 border-red-500/30 bg-red-500/10"],
  ["degraded", "text-amber-500 border-amber-500/30 bg-amber-500/10"],
  ["failover_required", "text-cyan-500 border-cyan-500/30 bg-cyan-500/10"],
  ["unknown", "text-zinc-400 border-zinc-500/30 bg-zinc-500/10"],
];

type Accent = "indigo" | "cyan" | "emerald" | "amber" | "rose";

// Restrained: accent colors only the section icon and term headwords —
// the page stays in the app's hairline/mono idiom.
const ACCENTS: Record<Accent, { icon: string; term: string }> = {
  indigo: { icon: "text-indigo-500/80", term: "text-indigo-700 dark:text-indigo-300" },
  cyan: { icon: "text-cyan-500/80", term: "text-cyan-700 dark:text-cyan-300" },
  emerald: { icon: "text-emerald-500/80", term: "text-emerald-700 dark:text-emerald-300" },
  amber: { icon: "text-amber-500/80", term: "text-amber-700 dark:text-amber-300" },
  rose: { icon: "text-rose-500/80", term: "text-rose-700 dark:text-rose-300" },
};

function Code({ children }: { children: React.ReactNode }) {
  return (
    <code className="rounded bg-muted/70 px-1 py-0.5 font-mono text-[11px] text-foreground/80">
      {children}
    </code>
  );
}

function Section({
  icon,
  accent,
  title,
  meta,
  children,
}: {
  icon: IconSvgElement;
  accent: Accent;
  title: string;
  meta?: string;
  children: React.ReactNode;
}) {
  return (
    <section>
      <div className="mb-1 flex items-baseline justify-between">
        <h2 className="flex items-center gap-2 font-mono text-[11px] tracking-widest text-muted-foreground uppercase">
          <HugeiconsIcon icon={icon} size={13} className={ACCENTS[accent].icon} />
          {title}
        </h2>
        {meta && <span className="font-mono text-[11px] text-muted-foreground">{meta}</span>}
      </div>
      <div className="border-t border-border">{children}</div>
    </section>
  );
}

function Term({
  name,
  accent,
  children,
}: {
  name: React.ReactNode;
  accent: Accent;
  children: React.ReactNode;
}) {
  return (
    <div className="grid grid-cols-[minmax(150px,210px)_1fr] gap-x-6 border-b border-border py-3">
      <span className={cn("pt-px font-mono text-xs font-medium", ACCENTS[accent].term)}>
        {name}
      </span>
      <div className="text-xs leading-relaxed text-muted-foreground">{children}</div>
    </div>
  );
}

export function GlossaryPage() {
  const { data: resourceKinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });
  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });
  const { data: rules } = useQuery({
    queryKey: ["edge-rules"],
    queryFn: async () => (await api.get<{ data: EdgeRules }>("/edge-rules")).data,
  });

  const kindsByLayer = new Map<OSILayer, Kind[]>();
  for (const k of resourceKinds ?? []) {
    const layer = k.osi_layer ?? "infra";
    kindsByLayer.set(layer, [...(kindsByLayer.get(layer) ?? []), k]);
  }

  return (
    <div className="mx-auto max-w-6xl space-y-8 px-6 py-7">
      <div className="flex items-baseline justify-between border-b border-border pb-4">
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-semibold tracking-tight">Glossary</h1>
          <span className="text-sm text-muted-foreground">
            the language of resources, relationships and analysis
          </span>
        </div>
      </div>

      <Section icon={HierarchyIcon} accent="indigo" title="Graph model" meta="built-in & frozen">
        <Term name="resource" accent="indigo">
          A tracked infrastructure asset — immutable <Code>id</Code>, plus <Code>kind</Code>,{" "}
          <Code>name</Code>, <Code>environment</Code>, <Code>status</Code>, <Code>owner</Code>,{" "}
          <Code>tags</Code> and free-form <Code>properties</Code>.
        </Term>
        <Term name="kind · OSI layer" accent="indigo">
          A frozen built-in type; each kind is tagged <Code>infra · L3 · L4 · L7</Code> — the layer
          drives the stratified topology view and the inventory layer filter.
        </Term>
        <div className="border-b border-border py-3">
          <div className="grid grid-cols-[minmax(150px,210px)_1fr] gap-x-6">
            <span className="font-mono text-[10px] tracking-widest text-muted-foreground uppercase">
              kinds by layer
            </span>
            <div className="space-y-1.5">
              {OSI_LAYERS.map((layer) => (
                <div key={layer} className="flex items-start gap-3">
                  <span
                    className={cn(
                      "mt-0.5 w-9 shrink-0 font-mono text-[10px] uppercase",
                      layerTone[layer].text,
                    )}
                  >
                    {layer}
                  </span>
                  <div className="flex flex-wrap gap-1">
                    {(kindsByLayer.get(layer) ?? []).map((k) => (
                      <KindBadge key={k.id} kind={k.name} />
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
        <Term name="relationship · edge rules" accent="indigo">
          A directed, typed edge — unique per <Code>(source, target, kind)</Code>. The edge-rules
          matrix constrains which source→target kind pairs each relationship may connect.
        </Term>
      </Section>

      <Section
        icon={Route01Icon}
        accent="cyan"
        title="Relationship semantics"
        meta="direction decides meaning"
      >
        {(relKinds ?? []).map((k) => (
          <div
            key={k.id}
            className="grid grid-cols-[minmax(150px,210px)_1fr] gap-x-6 border-b border-border py-2.5"
          >
            <div>
              <Badge variant="outline" className="font-mono text-[11px] font-normal">
                {k.name}
              </Badge>
              <div className="mt-1 font-mono text-[10px] text-muted-foreground">
                {REL_DIRECTION[k.name] ?? "—"}
              </div>
            </div>
            <div>
              <p className="text-xs text-muted-foreground">{k.description}</p>
              {REL_NOTES[k.name] && (
                <p className="mt-0.5 font-mono text-[10px] text-amber-600/80 dark:text-amber-500/70">
                  {REL_NOTES[k.name]}
                  {rules?.[k.name]
                    ? ` · ${Object.keys(rules[k.name]).length} constrained sources`
                    : ""}
                </p>
              )}
            </div>
          </div>
        ))}
      </Section>

      <Section
        icon={HistoryIcon}
        accent="emerald"
        title="Lifecycle & provenance"
        meta="state · truthfulness · origin"
      >
        <Term
          name={
            <span className="inline-flex flex-wrap items-center gap-1">
              {STATUSES.map((s) => (
                <StatusBadge key={s} status={s} />
              ))}
            </span>
          }
          accent="emerald"
        >
          Lifecycle status. <Code>retired</Code> is a soft delete — excluded from default reads;{" "}
          <Code>unknown</Code> feeds doc gaps.
        </Term>
        <Term name="verified_at" accent="emerald">
          Timestamp of last <em className="text-foreground/80 not-italic">explicit</em> verification
          — not a liveness signal. Staleness (&gt;90d) flags <Code>stale_verification</Code>.
        </Term>
        <Term
          name={
            <span className="inline-flex flex-wrap items-center gap-1">
              {["manual", "agent", "import"].map((s) => (
                <Badge key={s} variant="secondary" className="font-mono text-[10px] font-normal">
                  {s}
                </Badge>
              ))}
            </span>
          }
          accent="emerald"
        >
          Provenance (<Code>source</Code>) — derived from the authenticated caller or the import
          operation.
        </Term>
        <Term name="version · If-Match" accent="emerald">
          Optimistic-concurrency counter sent as <Code>If-Match</Code> on writes —{" "}
          <Code>412 version_conflict</Code> means re-read and retry.
        </Term>
      </Section>

      <Section
        icon={AnalyticsUpIcon}
        accent="amber"
        title="Analysis vocabulary"
        meta="reading the dashboards"
      >
        <Term name="doc gap" accent="amber">
          A resource flagged for incomplete documentation:
          <span className="mt-1.5 flex flex-wrap gap-1">
            {DOC_GAP_ISSUES.map((i) => (
              <Badge
                key={i}
                variant="outline"
                className="border-amber-500/30 bg-amber-500/10 font-mono text-[10px] font-normal text-amber-600 dark:text-amber-400"
              >
                {i}
              </Badge>
            ))}
          </span>
          <span className="mt-1.5 block">
            A gap is a bookkeeping flag — not proof the operational control is missing.
          </span>
        </Term>
        <Term name="blast radius" accent="amber">
          Simulated failure via reverse <Code>depends_on</Code>, reverse <Code>routes_to</Code> and
          forward <Code>hosts</Code>. Reports{" "}
          <em className="text-foreground/80 not-italic">potential</em> impact — not a predicted
          outage.
        </Term>
        <Term
          name={
            <span className="inline-flex flex-wrap items-center gap-1">
              {IMPACT_LEVELS.map(([lvl, cls]) => (
                <Badge key={lvl} variant="outline" className={cn("font-mono text-[10px]", cls)}>
                  {lvl}
                </Badge>
              ))}
            </span>
          }
          accent="amber"
        >
          Simulated impact levels; operational resources are omitted from results.
        </Term>
        <Term name="availability group" accent="amber">
          Edge property <Code>{'{"group","min_available"}'}</Code> modelling redundancy — N for
          quorum, or <Code>primary/standby</Code> with 1 for failover. Ungrouped dependencies are
          required.
        </Term>
      </Section>

      <Section icon={Audit01Icon} accent="rose" title="API & automation" meta="agents & tokens">
        <Term
          name={
            <span className="inline-flex flex-wrap items-center gap-1">
              {["read", "write", "retire", "audit", "scratchpad_read", "scratchpad_write"].map(
                (s) => (
                  <Badge key={s} variant="outline" className="font-mono text-[10px] font-normal">
                    {s}
                  </Badge>
                ),
              )}
            </span>
          }
          accent="rose"
        >
          Token scopes — least privilege; inventory and scratchpad permissions are independent, and
          write scopes do not imply read.
        </Term>
        <Term name="idempotency key" accent="rose">
          Header on creates/imports making retries safe — a replayed key returns the original result
          instead of duplicating.
        </Term>
        <Term name="error envelope" accent="rose">
          <Code>{"{code, message, details, request_id}"}</Code> — e.g. <Code>version_conflict</Code>
          , <Code>invalid_edge</Code>, <Code>forbidden</Code>, <Code>not_found</Code>.
        </Term>
        <Term name="cursor pagination" accent="rose">
          List endpoints return <Code>next_cursor</Code> + <Code>has_more</Code>; pass the cursor
          back for the next page.
        </Term>
      </Section>
    </div>
  );
}
