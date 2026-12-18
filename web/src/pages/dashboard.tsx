import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Add01Icon, ArrowUpRight01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import emptyIllustration from "@/assets/dashboard-empty.svg";
import { KindBadge, StatusBadge, kindTones } from "@/components/badges";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { api, qs } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { Dashboard, DocumentationGap, Page, Resource, TopologyResult } from "@/lib/types";

function timeAgo(iso: string) {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 60) return `${Math.max(1, Math.floor(s))}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

export function DashboardPage() {
  const { data, isLoading } = useQuery({
    queryKey: ["dashboard"],
    queryFn: async () => (await api.get<{ data: Dashboard }>("/dashboard")).data,
    refetchInterval: 30_000,
  });
  const { data: gaps } = useQuery({
    queryKey: ["gaps", "including-ignored"],
    queryFn: async () =>
      (await api.get<{ data: DocumentationGap[] }>("/gaps?include_ignored=true")).data,
    refetchInterval: 30_000,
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

  if (isLoading) {
    return (
      <div className="mx-auto max-w-6xl space-y-6 px-6 py-6">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-24" />
        <Skeleton className="h-64" />
      </div>
    );
  }

  const total = data?.total ?? 0;
  const edges = data?.edges ?? 0;
  const gapCount = data?.documentation_gaps ?? 0;
  const kindCounts = Object.entries(data?.counts ?? {}).toSorted((a, b) => b[1] - a[1]);
  const maxKind = Math.max(1, ...kindCounts.map(([, n]) => n));
  const statusCounts: Record<string, number> = {};
  for (const r of resources ?? []) statusCounts[r.status] = (statusCounts[r.status] ?? 0) + 1;
  const activePct = total ? Math.round(((statusCounts.active ?? 0) / total) * 100) : 0;

  const edgesByKind = new Map<string, number>();
  for (const e of topo?.edges ?? []) edgesByKind.set(e.kind, (edgesByKind.get(e.kind) ?? 0) + 1);
  const edgeSummary = [...edgesByKind.entries()]
    .toSorted((a, b) => b[1] - a[1])
    .slice(0, 3)
    .map(([k, n]) => `${k} (${n})`)
    .join(" · ");

  const gapList = (gaps ?? []).filter((g) => g.issues.length > 0);
  const ignoredList = (gaps ?? [])
    .map((g) => ({
      resource: g.resource,
      ignored: g.ignored?.filter((ignore) => !ignore.check_passed),
    }))
    .filter((g) => g.ignored?.length);
  const recent = data?.recently_changed ?? [];

  const stats: [string, number, string][] = [
    ["resources", total, `${activePct}% active`],
    ["relationships", edges, edgeSummary || "—"],
    [
      "kinds",
      kindCounts.length,
      kindCounts
        .slice(0, 3)
        .map(([k]) => k)
        .join(", "),
    ],
    ["doc gaps", gapCount, `${data?.gap_summary?.ignored ?? 0} ignored checks`],
  ];

  return (
    <div className="mx-auto max-w-6xl px-6 py-6">
      <div className="flex items-baseline justify-between border-b border-border pb-4">
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-semibold tracking-tight">Dashboard</h1>
          <span className="font-mono text-[11px] text-emerald-500">● synced</span>
        </div>
        <div className="flex gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link to="/topology">Topology</Link>
          </Button>
          <Button size="sm" asChild>
            <Link to="/inventory">
              <HugeiconsIcon icon={Add01Icon} strokeWidth={2} className="size-3.5" /> New resource
            </Link>
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-2 divide-x divide-border border-b border-border lg:grid-cols-4">
        {stats.map(([label, n, sub], i) => {
          const className = cn(
            "px-5 py-4",
            i === 0 && "pl-0",
            label === "doc gaps" && gapCount > 0 && "[&_*]:!text-amber-500",
          );
          const body = (
            <>
              <p className="font-mono text-[10px] tracking-widest text-muted-foreground uppercase">
                {label}
              </p>
              <p className="mt-1 font-mono text-3xl font-semibold tracking-tight tabular-nums">
                {n}
              </p>
              <p className="mt-1 truncate font-mono text-[10px] text-muted-foreground">{sub}</p>
            </>
          );
          return label === "doc gaps" ? (
            <Link
              key={label}
              to="/inventory"
              search={{ attention: true }}
              className={cn(className, "transition hover:bg-muted/40")}
            >
              {body}
            </Link>
          ) : (
            <div key={label} className={className}>
              {body}
            </div>
          );
        })}
      </div>

      <div className="grid gap-8 pt-6 lg:grid-cols-3">
        <div className="flex flex-col lg:col-span-2">
          <div className="mb-3 flex items-baseline justify-between">
            <h2 className="font-mono text-[11px] tracking-widest text-muted-foreground uppercase">
              Attention required
            </h2>
            <span className="font-mono text-[11px] text-amber-500">{gapList.length}</span>
          </div>
          <div className="mb-3 flex flex-wrap gap-4 text-xs text-muted-foreground">
            <span>
              <strong className="text-amber-500">{data?.gap_summary?.active ?? 0}</strong> active
            </span>
            <span>
              <strong className="text-foreground">{data?.gap_summary?.ignored ?? 0}</strong> ignored
            </span>
            <span>
              <strong className="text-emerald-500">{data?.gap_summary?.resolved ?? 0}</strong>{" "}
              passing checks
            </span>
          </div>
          <div className="flex flex-1 flex-col border-t border-border">
            {gapList.slice(0, 10).map((g) => (
              <Link
                key={g.resource.id}
                to="/resources/$id"
                params={{ id: g.resource.id }}
                className="group flex items-center gap-4 border-b border-border py-2.5 transition hover:bg-muted/40"
              >
                <span className="w-40 truncate text-sm font-medium group-hover:text-indigo-400">
                  {g.resource.name}
                </span>
                <KindBadge kind={g.resource.kind} />
                <span className="hidden min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground sm:block">
                  {g.issues.map((i) => i.replaceAll("_", " ")).join("  ·  ")}
                </span>
                <HugeiconsIcon
                  icon={ArrowUpRight01Icon}
                  strokeWidth={2}
                  className="ml-auto size-3.5 text-muted-foreground group-hover:text-indigo-400"
                />
              </Link>
            ))}
            {gapList.length === 0 && (
              <div className="flex min-h-56 flex-1 flex-col items-center justify-center gap-4 py-10 text-center">
                <img
                  src={emptyIllustration}
                  alt=""
                  width={112}
                  height={86}
                  className="h-auto w-32"
                />
                <p className="text-sm text-muted-foreground">No documentation gaps.</p>
              </div>
            )}
          </div>
          {ignoredList.length > 0 && (
            <div className="mt-6">
              <h2 className="mb-3 font-mono text-[11px] tracking-widest text-muted-foreground uppercase">
                Ignored gaps
              </h2>
              {ignoredList.map((g) => (
                <Link
                  key={g.resource.id}
                  to="/resources/$id"
                  params={{ id: g.resource.id }}
                  className="flex items-center gap-3 border-t border-border py-2.5 text-sm hover:bg-muted/40"
                >
                  <span className="w-40 truncate font-medium">{g.resource.name}</span>
                  <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
                    {g.ignored?.map((ignore) => ignore.issue.replaceAll("_", " ")).join(" · ")}
                  </span>
                  <HugeiconsIcon
                    icon={ArrowUpRight01Icon}
                    strokeWidth={2}
                    className="size-3.5 text-muted-foreground"
                  />
                </Link>
              ))}
            </div>
          )}
        </div>

        <div>
          <div className="mb-3 flex items-baseline justify-between">
            <h2 className="font-mono text-[11px] tracking-widest text-muted-foreground uppercase">
              Activity
            </h2>
            <Link to="/audit" className="font-mono text-[11px] text-indigo-500 hover:underline">
              audit →
            </Link>
          </div>
          <div className="border-t border-border">
            {recent.slice(0, 8).map((r) => (
              <Link
                key={r.id}
                to="/resources/$id"
                params={{ id: r.id }}
                className="group flex items-center gap-3 border-b border-border py-2 transition hover:bg-muted/40"
              >
                <span className="w-10 shrink-0 font-mono text-[10px] text-muted-foreground">
                  {timeAgo(r.updated_at)}
                </span>
                <span className="min-w-0 flex-1 truncate text-sm group-hover:text-indigo-400">
                  {r.name}
                </span>
                <StatusBadge status={r.status} />
              </Link>
            ))}
            {recent.length === 0 && (
              <p className="py-8 text-sm text-muted-foreground">No recent changes.</p>
            )}
          </div>
          <div className="mt-6 border-t border-border pt-3">
            <div className="mb-3 flex items-baseline justify-between">
              <h2 className="font-mono text-[11px] tracking-widest text-muted-foreground uppercase">
                Inventory
              </h2>
              <Link
                to="/inventory"
                className="font-mono text-[11px] text-indigo-500 hover:underline"
              >
                all →
              </Link>
            </div>
            {kindCounts.slice(0, 8).map(([kind, n]) => {
              const tones = kindTones[kind] ?? { text: "text-zinc-500", bar: "bg-zinc-500/80" };
              return (
                <Link
                  key={kind}
                  to="/inventory"
                  search={{ kind }}
                  className="group flex items-center gap-3 py-0.5"
                >
                  <span className={cn("w-28 truncate font-mono text-[11px]", tones.text)}>
                    {kind}
                  </span>
                  <div className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
                    <div
                      className={cn("h-full rounded-full", tones.bar)}
                      style={{ width: `${(n / maxKind) * 100}%` }}
                    />
                  </div>
                  <span className="w-8 text-right font-mono text-[11px] tabular-nums">{n}</span>
                </Link>
              );
            })}
            {kindCounts.length === 0 && (
              <p className="py-2 text-sm text-muted-foreground">No resources yet.</p>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
