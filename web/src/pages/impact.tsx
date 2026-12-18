import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Zap } from "lucide-react";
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
import { api, qs } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { AnalysisResult, Page, Resource } from "@/lib/types";

export function ImpactPage() {
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/impact" });
  const depth = search.depth ?? 5;
  const includeContains = search.contains ?? false;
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
            onCheckedChange={(v) => update({ contains: v === true || undefined })}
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
            <div className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
              <div className="flex items-start gap-3">
                <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-amber-500/15 text-amber-500 ring-1 ring-amber-500/30">
                  <Zap className="size-5" />
                </div>
                <div>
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
                  <div className="mt-0.5 text-2xl font-semibold tracking-tight">
                    {(impact.nodes ?? []).length} resource
                    {(impact.nodes ?? []).length === 1 ? "" : "s"} potentially affected
                    {impact.truncated ? " (truncated)" : ""}
                  </div>
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {kindCounts.map(([k, n]) => (
                  <span key={k} className="flex items-center gap-1">
                    <KindBadge kind={k} />
                    <span className="font-mono text-xs text-muted-foreground">({n})</span>
                  </span>
                ))}
              </div>
            </div>
          </div>

          {/* Tiered depth tree */}
          <div className="space-y-3">
            <div className="flex items-center gap-2 font-mono text-xs uppercase tracking-wider text-muted-foreground">
              <span>Simulated impact</span>
              <span className="h-px flex-1 bg-border" />
            </div>
            {(impact.nodes ?? []).map((n) => (
              <div
                key={n.resource.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-card p-4"
                style={{ marginLeft: `${Math.min(Math.max(n.depth - 1, 0), 5) * 24}px` }}
              >
                <div className="flex min-w-0 items-center gap-3">
                  <span
                    className={cn(
                      "rounded-md px-2 py-1 font-mono text-xs font-semibold ring-1",
                      n.depth === 1
                        ? "bg-amber-500/15 text-amber-500 ring-amber-500/30"
                        : "bg-zinc-500/15 text-zinc-400 ring-zinc-500/30",
                    )}
                  >
                    d{n.depth}
                  </span>
                  <KindBadge kind={n.resource.kind} />
                  <Link
                    to="/resources/$id"
                    params={{ id: n.resource.id }}
                    className="truncate text-sm font-semibold hover:underline"
                  >
                    {n.resource.name}
                  </Link>
                  <StatusBadge status={n.resource.status} />
                </div>
                {n.impact && (
                  <span
                    className={cn(
                      "rounded-md px-2 py-1 text-xs font-medium",
                      {
                        unavailable: "bg-red-500/15 text-red-400",
                        degraded: "bg-amber-500/15 text-amber-400",
                        failover_required: "bg-blue-500/15 text-blue-400",
                        unknown: "bg-zinc-500/15 text-zinc-400",
                      }[n.impact],
                    )}
                  >
                    {n.impact.replaceAll("_", " ")}
                  </span>
                )}
                {n.via && (
                  <span className="shrink-0 font-mono text-xs text-muted-foreground">
                    via <span className="text-indigo-400">{n.via}</span>
                  </span>
                )}
                {n.reason && <p className="basis-full text-xs text-muted-foreground">{n.reason}</p>}
              </div>
            ))}
            {(impact.nodes ?? []).length === 0 && (
              <p className="py-6 text-center text-sm text-muted-foreground">
                No modeled impact was found for {selected.name} in this scenario.
              </p>
            )}
          </div>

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
