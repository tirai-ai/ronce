import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, Plus } from "lucide-react";
import { KindBadge, StatusBadge, kindTones } from "@/components/badges";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, qs } from "@/lib/api";
import { cn } from "@/lib/utils";
import type {
  Dashboard,
  DocumentationGap,
  Kind,
  Page,
  Resource,
  TopologyResult,
} from "@/lib/types";

function timeAgo(iso: string) {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 60) return `${Math.max(1, Math.floor(s))}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function DashboardPage() {
  const { data, isLoading } = useQuery({
    queryKey: ["dashboard"],
    queryFn: async () => (await api.get<{ data: Dashboard }>("/dashboard")).data,
  });
  const { data: gaps } = useQuery({
    queryKey: ["gaps"],
    queryFn: async () => (await api.get<{ data: DocumentationGap[] }>("/gaps")).data,
  });
  const { data: resources } = useQuery({
    queryKey: ["resources-status"],
    queryFn: async () => (await api.get<Page<Resource>>("/resources" + qs({ limit: 500 }))).data,
  });
  const { data: topo } = useQuery({
    queryKey: ["topology-summary"],
    queryFn: async () =>
      (await api.get<{ data: TopologyResult }>("/topology" + qs({ limit: 500 }))).data,
  });
  const { data: kinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  if (isLoading) {
    return (
      <div className="mx-auto max-w-6xl space-y-6 px-6 py-7">
        <Skeleton className="h-8 w-48" />
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          {[...Array(4)].map((_, i) => (
            <Skeleton key={i} className="h-28" />
          ))}
        </div>
        <Skeleton className="h-64" />
      </div>
    );
  }

  const kindCounts = Object.entries(data?.counts ?? {}).toSorted((a, b) => b[1] - a[1]);
  const maxKind = Math.max(1, ...kindCounts.map(([, n]) => n));

  const statusCounts: Record<string, number> = {};
  for (const r of resources ?? []) statusCounts[r.status] = (statusCounts[r.status] ?? 0) + 1;
  const total = data?.total ?? 0;
  const activePct = total ? Math.round(((statusCounts.active ?? 0) / total) * 100) : 0;

  const edgesByKind = new Map<string, number>();
  for (const e of topo?.edges ?? []) edgesByKind.set(e.kind, (edgesByKind.get(e.kind) ?? 0) + 1);
  const edgeSummary = [...edgesByKind.entries()]
    .toSorted((a, b) => b[1] - a[1])
    .slice(0, 3)
    .map(([k, n]) => `${k} (${n})`)
    .join(" · ");

  const builtIn = (kinds ?? []).filter((k) => k.built_in).length;
  const gapList = gaps ?? [];

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-6 py-7">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight">Dashboard</h1>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-600 ring-1 ring-emerald-500/20 dark:text-emerald-400">
              <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" />
              Graph synced
            </span>
          </div>
          <p className="mt-0.5 text-sm text-muted-foreground">
            Infrastructure inventory health, topology density &amp; documentation coverage
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link to="/topology">View topology</Link>
          </Button>
          <Button size="sm" asChild>
            <Link to="/inventory">
              <Plus className="size-3.5" /> New resource
            </Link>
          </Button>
        </div>
      </div>

      {/* KPI Grid */}
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <div className="rounded-xl border border-border bg-card p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>RESOURCES</span>
            <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] text-emerald-500">
              {activePct}% active
            </span>
          </div>
          <div className="mt-2 text-2xl font-semibold tracking-tight tabular-nums">{total}</div>
          <div className="mt-3 flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
            {[
              ["active", "bg-emerald-500"],
              ["planned", "bg-sky-500"],
              ["unknown", "bg-amber-500"],
              ["retired", "bg-zinc-500"],
            ].map(([s, c]) =>
              (statusCounts[s] ?? 0) > 0 ? (
                <div
                  key={s}
                  className={c}
                  style={{ width: `${((statusCounts[s] ?? 0) / Math.max(1, total)) * 100}%` }}
                />
              ) : null,
            )}
          </div>
        </div>

        <div className="rounded-xl border border-border bg-card p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>RELATIONSHIPS</span>
            <span className="font-mono text-[10px]">
              {total ? `${((data?.edges ?? 0) / total).toFixed(2)} / node` : "—"}
            </span>
          </div>
          <div className="mt-2 text-2xl font-semibold tracking-tight tabular-nums">
            {data?.edges ?? 0}
          </div>
          <p className="mt-2.5 truncate text-[11px] text-muted-foreground">{edgeSummary || "—"}</p>
        </div>

        <div className="rounded-xl border border-border bg-card p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>KINDS</span>
            <span className="font-mono text-[10px]">of {builtIn} built-in</span>
          </div>
          <div className="mt-2 text-2xl font-semibold tracking-tight tabular-nums">
            {kindCounts.length}
          </div>
          <p className="mt-2.5 truncate text-[11px] text-muted-foreground">
            {kindCounts
              .slice(0, 5)
              .map(([k]) => k)
              .join(", ")}
            {kindCounts.length > 5 ? "..." : ""}
          </p>
        </div>

        <div
          className={cn(
            "rounded-xl border p-4",
            (data?.documentation_gaps ?? 0) > 0
              ? "border-amber-500/30 bg-amber-500/[0.04] dark:bg-amber-500/[0.06]"
              : "border-border bg-card",
          )}
        >
          <div
            className={cn(
              "flex items-center justify-between text-xs font-medium",
              (data?.documentation_gaps ?? 0) > 0
                ? "text-amber-600 dark:text-amber-400"
                : "text-muted-foreground",
            )}
          >
            <span>DOC GAPS</span>
            <AlertTriangle className="size-4" />
          </div>
          <div
            className={cn(
              "mt-2 text-2xl font-semibold tracking-tight tabular-nums",
              (data?.documentation_gaps ?? 0) > 0 && "text-amber-600 dark:text-amber-400",
            )}
          >
            {data?.documentation_gaps ?? 0}
          </div>
          <p
            className={cn(
              "mt-2.5 text-[11px]",
              (data?.documentation_gaps ?? 0) > 0
                ? "text-amber-600/80 dark:text-amber-400/80"
                : "text-muted-foreground",
            )}
          >
            {gapList.length} flagged for review
          </p>
        </div>
      </div>

      {/* Middle Grid: By Kind + Recently Changed */}
      <div className="grid gap-6 lg:grid-cols-5">
        <div className="rounded-xl border border-border bg-card p-5 lg:col-span-2">
          <div className="mb-4 flex items-center justify-between">
            <h2 className="text-sm font-semibold">Inventory by kind</h2>
            <Link to="/inventory" className="text-xs text-indigo-500 hover:underline">
              View all
            </Link>
          </div>
          <div className="space-y-3">
            {kindCounts.map(([kind, n]) => {
              const tones = kindTones[kind] ?? { text: "text-zinc-500", bar: "bg-zinc-500/80" };
              return (
                <Link
                  key={kind}
                  to="/inventory"
                  search={{ kind }}
                  className="group block no-underline"
                >
                  <div className="mb-1 flex items-center justify-between text-xs">
                    <span className={cn("font-mono group-hover:underline", tones.text)}>
                      {kind}
                    </span>
                    <span className="font-mono font-semibold tabular-nums">{n}</span>
                  </div>
                  <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                    <div
                      className={cn("h-full rounded-full", tones.bar)}
                      style={{ width: `${(n / maxKind) * 100}%` }}
                    />
                  </div>
                </Link>
              );
            })}
            {kindCounts.length === 0 && (
              <p className="text-sm text-muted-foreground">No resources yet.</p>
            )}
          </div>
        </div>

        <div className="overflow-hidden rounded-xl border border-border bg-card lg:col-span-3">
          <div className="flex items-center justify-between border-b border-border px-5 py-4">
            <h2 className="text-sm font-semibold">Recently changed</h2>
            <span className="font-mono text-[11px] text-muted-foreground">Latest 5 mutations</span>
          </div>
          <div className="divide-y divide-border">
            {(data?.recently_changed ?? []).slice(0, 5).map((r) => (
              <Link
                key={r.id}
                to="/resources/$id"
                params={{ id: r.id }}
                className="flex items-center justify-between px-5 py-3 transition hover:bg-muted/40"
              >
                <div className="flex min-w-0 items-center gap-3">
                  <KindBadge kind={r.kind} />
                  <span className="truncate text-sm font-medium">{r.name}</span>
                </div>
                <div className="flex shrink-0 items-center gap-3">
                  <StatusBadge status={r.status} />
                  <span className="w-16 text-right font-mono text-xs text-muted-foreground">
                    {timeAgo(r.updated_at)}
                  </span>
                </div>
              </Link>
            ))}
            {(data?.recently_changed ?? []).length === 0 && (
              <p className="px-5 py-8 text-center text-sm text-muted-foreground">
                No recent changes.
              </p>
            )}
          </div>
        </div>
      </div>

      {/* Documentation Gaps */}
      <div className="overflow-hidden rounded-xl border border-border bg-card">
        <div className="flex flex-col justify-between gap-2 border-b border-border px-5 py-4 sm:flex-row sm:items-center">
          <div>
            <h2 className="text-sm font-semibold">Documentation gaps</h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Missing owner, backup docs, unknown status or stale verification. Missing docs are not
              proof of missing operational backup.
            </p>
          </div>
          <span className="shrink-0 rounded-full bg-amber-500/10 px-2.5 py-1 font-mono text-xs text-amber-600 ring-1 ring-amber-500/20 dark:text-amber-400">
            {gapList.length} resources
          </span>
        </div>
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/40 hover:bg-muted/40">
              <TableHead className="h-auto px-5 py-2.5 text-xs text-muted-foreground">
                Resource
              </TableHead>
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Kind
              </TableHead>
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Issues
              </TableHead>
              <TableHead className="h-auto px-5 py-2.5 text-right text-xs text-muted-foreground">
                Action
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {gapList.slice(0, 10).map((g) => (
              <TableRow key={g.resource.id}>
                <TableCell className="px-5 py-3 font-medium">
                  <Link
                    to="/resources/$id"
                    params={{ id: g.resource.id }}
                    className="hover:text-indigo-500 hover:underline"
                  >
                    {g.resource.name}
                  </Link>
                </TableCell>
                <TableCell className="px-4 py-3">
                  <KindBadge kind={g.resource.kind} />
                </TableCell>
                <TableCell className="space-x-1.5 px-4 py-3">
                  {g.issues.map((i) => (
                    <Badge
                      key={i}
                      variant="outline"
                      className="rounded-md border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400"
                    >
                      {i.replaceAll("_", " ")}
                    </Badge>
                  ))}
                </TableCell>
                <TableCell className="px-5 py-3 text-right">
                  <Link
                    to="/resources/$id"
                    params={{ id: g.resource.id }}
                    className="text-xs font-medium text-indigo-500 hover:underline"
                  >
                    Review →
                  </Link>
                </TableCell>
              </TableRow>
            ))}
            {gapList.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} className="py-8 text-center text-sm text-muted-foreground">
                  No documentation gaps found.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}
