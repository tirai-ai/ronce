import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { ArrowDown01Icon, ArrowRight01Icon, ZapIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { KindBadge, StatusBadge } from "@/components/badges";
import { SearchableSelect } from "@/components/searchable-select";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api, qs } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { AnalysisResult, NodeWithDepth, Page, Resource } from "@/lib/types";

const IMPACT_STYLE: Record<string, { badge: string; border: string; help: string }> = {
  unavailable: {
    badge: "bg-red-500/15 text-red-400",
    border: "border-red-500/50",
    help: "Cannot serve in this scenario. No healthy path or redundant member remains to take over.",
  },
  degraded: {
    badge: "bg-amber-500/15 text-amber-400",
    border: "border-amber-500/50",
    help: "Still available, but fewer redundant members remain, so capacity or resilience is reduced.",
  },
  failover_required: {
    badge: "bg-blue-500/15 text-blue-400",
    border: "border-blue-500/50",
    help: "The primary is down and its standby must be promoted. Service continues only if promotion succeeds.",
  },
  unknown: {
    badge: "bg-zinc-500/15 text-zinc-400",
    border: "border-zinc-500/50",
    help: "Impact cannot be determined from the documented relationships, for example a missing or invalid availability policy.",
  },
};

// Containers whose outage propagates to children via `contains`; checked by default.
const CONTAINER_KINDS = new Set(["provider", "site", "region"]);

type ImpactTreeNode = NodeWithDepth & { children: ImpactTreeNode[] };

// The API returns nodes with ancestors before descendants; a depth stack
// rebuilds the parent/child links for the foldable thread view.
function buildImpactTree(nodes: NodeWithDepth[]): {
  roots: ImpactTreeNode[];
  parents: ImpactTreeNode[];
} {
  const roots: ImpactTreeNode[] = [];
  const parents: ImpactTreeNode[] = [];
  const stack: ImpactTreeNode[] = [];
  for (const n of nodes) {
    const node: ImpactTreeNode = { ...n, children: [] };
    while (stack.length > 0 && stack[stack.length - 1].depth >= n.depth) stack.pop();
    if (stack.length > 0) stack[stack.length - 1].children.push(node);
    else roots.push(node);
    stack.push(node);
  }
  const collect = (ns: ImpactTreeNode[]) =>
    ns.forEach((n) => {
      if (n.children.length > 0) parents.push(n);
      collect(n.children);
    });
  collect(roots);
  return { roots, parents };
}

function descendantCount(n: ImpactTreeNode): number {
  return n.children.reduce((acc, c) => acc + 1 + descendantCount(c), 0);
}

export function ImpactPage() {
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/impact" });
  const depth = search.depth ?? 5;
  const selectedId = search.resource ?? "";

  const update = (patch: Partial<typeof search>) => {
    navigate({ to: "/impact", search: { ...search, ...patch }, replace: true });
  };

  const { data: all } = useQuery({
    queryKey: ["resources-all"],
    queryFn: async () => (await api.get<Page<Resource>>("/resources" + qs({ limit: 500 }))).data,
  });

  // Deep-link: /impact?resource=<id> resolves the target even before the list loads.
  const { data: preselect } = useQuery({
    queryKey: ["resources", selectedId],
    queryFn: async () => (await api.get<{ data: Resource }>(`/resources/${selectedId}`)).data,
    enabled: !!selectedId,
  });

  const selected =
    (all ?? []).find((r) => r.id === selectedId) ??
    (preselect?.id === selectedId ? preselect : null);
  const includeContains = search.contains ?? CONTAINER_KINDS.has(selected?.kind ?? "");

  const {
    data: impact,
    isFetching,
    isError,
  } = useQuery({
    queryKey: ["blast-radius", selected?.id, depth, includeContains],
    queryFn: async () =>
      (
        await api.get<{ data: AnalysisResult }>(
          `/resources/${selected!.id}/blast-radius` +
            qs({ depth, include_contains: includeContains }),
        )
      ).data,
    enabled: !!selected,
  });

  const kindCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const n of impact?.nodes ?? []) m.set(n.resource.kind, (m.get(n.resource.kind) ?? 0) + 1);
    return [...m.entries()].toSorted((a, b) => b[1] - a[1]);
  }, [impact]);

  return (
    <div className="mx-auto max-w-5xl space-y-6 px-6 py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Impact analysis</h1>
        <p className="mt-0.5 text-sm text-muted-foreground">
          Simulate a resource failure using documented dependencies, availability groups and
          failover policies.
        </p>
      </div>

      {/* Simulator controls */}
      <div className="flex flex-wrap items-end gap-4 rounded-xl border border-border bg-card p-4">
        <div className="min-w-60 flex-1">
          <label className="mb-1 block font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
            Target resource
          </label>
          <SearchableSelect
            value={selectedId}
            onValueChange={(v) => update({ resource: v || undefined })}
            options={(all ?? []).map((r) => ({ value: r.id, label: `${r.name} (${r.kind})` }))}
            placeholder="Pick a resource…"
            searchPlaceholder="Search resources…"
            className="h-9 w-full"
          />
        </div>
        <div>
          <label className="mb-1 block font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
            Max depth
          </label>
          <Select value={String(depth)} onValueChange={(v) => update({ depth: Number(v) })}>
            <SelectTrigger className="w-32 font-mono">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {[1, 2, 3, 4, 5, 6, 8, 10].map((d) => (
                <SelectItem key={d} value={String(d)}>
                  depth {d}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex items-center gap-2 pb-2">
          <Checkbox
            id="contains"
            checked={includeContains}
            onCheckedChange={(v) => update({ contains: v === true })}
          />
          <Label htmlFor="contains" className="text-xs font-normal text-muted-foreground">
            Include <code className="font-mono">contains</code> (site/provider outage)
          </Label>
        </div>
      </div>

      {selected && isFetching && (
        <p className="text-sm text-muted-foreground">Computing blast radius…</p>
      )}

      {selected && isError && (
        <p role="alert" className="text-sm text-red-400">
          Failed to simulate impact. Try again after refreshing the graph.
        </p>
      )}

      {selected && impact && (
        <>
          {/* Blast radius summary banner */}
          <div className="rounded-2xl border border-amber-500/30 bg-gradient-to-br from-amber-500/[0.08] via-transparent to-transparent p-5">
            <div className="flex items-center gap-4">
              <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-amber-500/15 text-amber-500 ring-1 ring-amber-500/30">
                <HugeiconsIcon icon={ZapIcon} strokeWidth={2} className="size-5" />
              </div>
              <div className="min-w-0">
                <div className="text-sm text-muted-foreground">
                  Blast radius of{" "}
                  <Link
                    to="/resources/$id"
                    params={{ id: selected.id }}
                    className="font-semibold text-foreground hover:underline"
                  >
                    {selected.name}
                  </Link>
                </div>
                <div className="mt-0.5 flex flex-wrap items-baseline gap-x-2">
                  <span className="text-2xl font-semibold tracking-tight tabular-nums">
                    {(impact.nodes ?? []).length}
                  </span>
                  <span className="text-sm text-muted-foreground">
                    resource{(impact.nodes ?? []).length === 1 ? "" : "s"} potentially affected
                    {impact.truncated ? " (truncated)" : ""}
                  </span>
                </div>
              </div>
            </div>
            {kindCounts.length > 0 && (
              <div className="mt-4 flex flex-wrap items-center gap-1.5 border-t border-amber-500/20 pt-4">
                {kindCounts.map(([k, n]) => (
                  <span key={k} className="flex items-center gap-1">
                    <KindBadge kind={k} />
                    <span className="font-mono text-xs text-muted-foreground">×{n}</span>
                  </span>
                ))}
              </div>
            )}
          </div>

          {/* Tiered depth tree — foldable per level */}
          <ImpactTree key={selected.id} nodes={impact.nodes ?? []} targetName={selected.name} />

          {/* Assumptions */}
          <div className="rounded-xl border border-border bg-muted/50 p-4 text-xs text-muted-foreground">
            <div className="mb-1.5 font-mono text-[11px] font-semibold uppercase tracking-wider">
              Model assumptions
            </div>
            <ul className="list-disc space-y-1 pl-4">
              {(impact.assumptions ?? []).map((a) => (
                <li key={a}>{a}</li>
              ))}
            </ul>
          </div>
        </>
      )}

      {!selected && (
        <p className="py-6 text-center text-sm text-muted-foreground">
          Pick a target resource to compute its blast radius.
        </p>
      )}
    </div>
  );
}

function ImpactTree({ nodes, targetName }: { nodes: NodeWithDepth[]; targetName: string }) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const { roots, parents } = useMemo(() => buildImpactTree(nodes), [nodes]);
  const allCollapsed = parents.length > 0 && parents.every((n) => collapsed.has(n.resource.id));

  const toggle = (id: string) =>
    setCollapsed((s) => {
      const next = new Set(s);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2 font-mono text-xs uppercase tracking-wider text-muted-foreground">
        <span>Simulated impact</span>
        <span className="h-px flex-1 bg-border" />
        {parents.length > 0 && (
          <button
            type="button"
            className="font-mono text-[11px] normal-case tracking-normal text-muted-foreground transition hover:text-foreground"
            onClick={() =>
              setCollapsed(allCollapsed ? new Set() : new Set(parents.map((n) => n.resource.id)))
            }
          >
            {allCollapsed ? "expand all" : "collapse all"}
          </button>
        )}
      </div>
      {roots.map((n) => (
        <ImpactTreeItem key={n.resource.id} node={n} collapsed={collapsed} onToggle={toggle} />
      ))}
      {nodes.length === 0 && (
        <p className="py-6 text-center text-sm text-muted-foreground">
          No modeled impact was found for {targetName} in this scenario.
        </p>
      )}
    </div>
  );
}

function ImpactTreeItem({
  node,
  collapsed,
  onToggle,
}: {
  node: ImpactTreeNode;
  collapsed: Set<string>;
  onToggle: (id: string) => void;
}) {
  const kids = node.children;
  const isCollapsed = collapsed.has(node.resource.id);
  return (
    <>
      <div
        className={cn(
          "flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-card p-4",
          node.impact ? IMPACT_STYLE[node.impact]?.border : "border-border",
        )}
        style={{ marginLeft: `${Math.min(Math.max(node.depth - 1, 0), 5) * 24}px` }}
      >
        <div className="flex min-w-0 items-center gap-3">
          {kids.length > 0 ? (
            <button
              type="button"
              aria-expanded={!isCollapsed}
              aria-label={isCollapsed ? "Expand affected subtree" : "Collapse affected subtree"}
              onClick={() => onToggle(node.resource.id)}
              className="-ml-2 flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground transition hover:bg-accent hover:text-foreground"
            >
              <HugeiconsIcon
                icon={isCollapsed ? ArrowRight01Icon : ArrowDown01Icon}
                strokeWidth={2}
                className="size-3.5"
              />
            </button>
          ) : (
            <span className="-ml-2 size-5 shrink-0" />
          )}
          <span
            className={cn(
              "rounded-md px-2 py-1 font-mono text-xs font-semibold ring-1",
              node.depth === 1
                ? "bg-amber-500/15 text-amber-500 ring-amber-500/30"
                : "bg-zinc-500/15 text-zinc-400 ring-zinc-500/30",
            )}
          >
            d{node.depth}
          </span>
          <KindBadge kind={node.resource.kind} />
          <Link
            to="/resources/$id"
            params={{ id: node.resource.id }}
            className="truncate text-sm font-semibold hover:underline"
          >
            {node.resource.name}
          </Link>
          <StatusBadge status={node.resource.status} />
          {isCollapsed && (
            <span className="font-mono text-[10px] text-muted-foreground">
              +{descendantCount(node)} hidden
            </span>
          )}
        </div>
        {node.impact && (
          <Tooltip>
            <TooltipTrigger asChild>
              <span
                tabIndex={0}
                className={cn(
                  "rounded-md px-2 py-1 text-xs font-medium",
                  IMPACT_STYLE[node.impact]?.badge,
                )}
              >
                {node.impact.replaceAll("_", " ")}
              </span>
            </TooltipTrigger>
            <TooltipContent>{IMPACT_STYLE[node.impact]?.help}</TooltipContent>
          </Tooltip>
        )}
        {node.via && (
          <span className="shrink-0 font-mono text-xs text-muted-foreground">
            via <span className="text-indigo-400">{node.via}</span>
          </span>
        )}
        {node.reason && <p className="basis-full text-xs text-muted-foreground">{node.reason}</p>}
      </div>
      {!isCollapsed &&
        kids.map((k) => (
          <ImpactTreeItem key={k.resource.id} node={k} collapsed={collapsed} onToggle={onToggle} />
        ))}
    </>
  );
}
