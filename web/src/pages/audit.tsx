import { Fragment, useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import {
  ArrowDown01Icon,
  ArrowLeft01Icon,
  ArrowRight01Icon,
  Cancel01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { DateRangePicker } from "@/components/date-range-picker";
import { SearchableSelect } from "@/components/searchable-select";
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
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import type { AuditEvent, Page } from "@/lib/types";

const PAGE_SIZE = 20;

const ACTIONS = [
  "create",
  "update",
  "retire",
  "delete",
  "import",
  "revoke",
  "password_change",
  "password_reset",
] as const;

const ENTITY_TYPES = [
  "resource",
  "relationship",
  "user",
  "api_token",
  "resource_kind",
  "relationship_kind",
  "graph",
] as const;

const actionTone: Record<string, string> = {
  create: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400 border-emerald-500/30",
  update: "bg-sky-500/15 text-sky-700 dark:text-sky-400 border-sky-500/30",
  retire: "bg-zinc-500/15 text-zinc-600 dark:text-zinc-400 border-zinc-500/30",
  delete: "bg-red-500/15 text-red-700 dark:text-red-400 border-red-500/30",
  import: "bg-indigo-500/15 text-indigo-700 dark:text-indigo-400 border-indigo-500/30",
  revoke: "bg-orange-500/15 text-orange-700 dark:text-orange-400 border-orange-500/30",
  password_change: "bg-amber-500/15 text-amber-700 dark:text-amber-400 border-amber-500/30",
  password_reset: "bg-amber-500/15 text-amber-700 dark:text-amber-400 border-amber-500/30",
};

function fmtTime(iso: string) {
  return new Date(iso).toLocaleString(undefined, {
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
}

// YYYY-MM-DD → ISO bounds (local day edges → UTC) for the API.
const dayStart = (d: string) => new Date(`${d}T00:00:00`).toISOString();
const dayEnd = (d: string) => new Date(`${d}T23:59:59.999`).toISOString();

export function AuditPage() {
  const search = useSearch({ from: "/app/audit" });
  const navigate = useNavigate();
  const { data: me } = useMe();
  const isAdmin = me?.user?.role === "admin";

  const filters = {
    action: search.action ?? "",
    entity_type: search.entity_type ?? "",
    since: search.since ?? "",
    until: search.until ?? "",
  };
  const filtersKey = JSON.stringify(filters);
  const hasFilters = Object.values(filters).some(Boolean);
  const setFilter = (k: keyof typeof filters, v: string | undefined) =>
    navigate({
      to: "/audit",
      search: { ...search, [k]: v || undefined } as typeof search,
      replace: true,
    });

  // Cursor stack: stack[i-1] is the cursor that produced page i. Page 1 = [].
  // Not a filter — lives in component state, resets when filters change.
  const [stack, setStack] = useState<string[]>([]);
  useEffect(() => setStack([]), [filtersKey]);
  const cursor = stack[stack.length - 1] ?? "";
  const page = stack.length + 1;

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ["audit", filtersKey, cursor],
    queryFn: async () =>
      api.get<Page<AuditEvent>>(
        "/audit-events" +
          qs({
            action: filters.action || undefined,
            entity_type: filters.entity_type || undefined,
            since: filters.since ? dayStart(filters.since) : undefined,
            until: filters.until ? dayEnd(filters.until) : undefined,
            cursor: cursor || undefined,
            limit: PAGE_SIZE,
          }),
      ),
    placeholderData: keepPreviousData,
    enabled: isAdmin,
  });
  const rows = data?.data ?? [];

  if (me && !isAdmin) {
    return (
      <div className="mx-auto max-w-6xl px-6 py-7">
        <h1 className="text-xl font-semibold tracking-tight">Audit log</h1>
        <p className="mt-6 text-sm text-muted-foreground">
          Requires the admin role or an API token with the <code>audit</code> scope.
        </p>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-6 py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Audit log</h1>
        <p className="text-sm text-muted-foreground">Every mutation, attributed to its actor</p>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <SearchableSelect
          value={filters.action || "__all__"}
          onValueChange={(v) => setFilter("action", v === "__all__" ? "" : v)}
          options={[
            { value: "__all__", label: "All actions" },
            ...ACTIONS.map((a) => ({ value: a, label: a })),
          ]}
          placeholder="Action"
          searchPlaceholder="Search action…"
          className="w-44"
        />
        <SearchableSelect
          value={filters.entity_type || "__all__"}
          onValueChange={(v) => setFilter("entity_type", v === "__all__" ? "" : v)}
          options={[
            { value: "__all__", label: "All types" },
            ...ENTITY_TYPES.map((t) => ({ value: t, label: t })),
          ]}
          placeholder="Entity type"
          searchPlaceholder="Search type…"
          className="w-48"
        />
        <DateRangePicker
          from={filters.since || undefined}
          to={filters.until || undefined}
          onChange={(f, t) =>
            navigate({
              to: "/audit",
              search: {
                ...search,
                since: f || undefined,
                until: t || undefined,
              } as typeof search,
              replace: true,
            })
          }
        />
        {hasFilters && (
          <Button
            variant="ghost"
            size="sm"
            className="text-muted-foreground"
            onClick={() => navigate({ to: "/audit", search: {} as typeof search, replace: true })}
          >
            <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} className="size-3.5" /> Reset
          </Button>
        )}
      </div>

      <div className="overflow-hidden rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/40 hover:bg-muted/40">
              <TableHead className="h-auto w-8 px-4 py-2.5" />
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Time
              </TableHead>
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Actor
              </TableHead>
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Action
              </TableHead>
              <TableHead className="h-auto px-4 py-2.5 text-xs text-muted-foreground">
                Entity
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((e) => (
              <AuditRow key={e.id} event={e} />
            ))}
            {isLoading &&
              [...Array(6)].map((_, i) => (
                <TableRow key={i}>
                  <TableCell colSpan={5} className="px-4 py-3">
                    <Skeleton className="h-5 w-full" />
                  </TableCell>
                </TableRow>
              ))}
            {!isLoading && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="py-12 text-center text-sm text-muted-foreground">
                  No audit events match.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="flex items-center justify-between">
        <span className="font-mono text-xs text-muted-foreground">
          Page {page} · {rows.length} events
        </span>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setStack(stack.slice(0, -1))}
            disabled={stack.length === 0 || isFetching}
          >
            <HugeiconsIcon icon={ArrowLeft01Icon} strokeWidth={2} className="size-3.5" /> Prev
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => data?.next_cursor && setStack([...stack, data.next_cursor])}
            disabled={!data?.has_more || isFetching}
          >
            Next <HugeiconsIcon icon={ArrowRight01Icon} strokeWidth={2} className="size-3.5" />
          </Button>
        </div>
      </div>
    </div>
  );
}

function AuditRow({ event: e }: { event: AuditEvent }) {
  const [open, setOpen] = useState(false);
  const hasDiff = e.before != null || e.after != null;
  const entity =
    e.entity_id === "-" ? (
      <code className="text-xs text-muted-foreground">-</code>
    ) : e.entity_type === "resource" ? (
      <Link
        to="/resources/$id"
        params={{ id: e.entity_id }}
        className="font-mono text-xs text-indigo-500 hover:underline"
        onClick={(ev) => ev.stopPropagation()}
      >
        {e.entity_id.slice(0, 8)}
      </Link>
    ) : (
      <code className="text-xs text-muted-foreground">{e.entity_id.slice(0, 8)}</code>
    );

  return (
    <Fragment>
      <TableRow
        className={cn(hasDiff && "cursor-pointer")}
        onClick={() => hasDiff && setOpen(!open)}
      >
        <TableCell className="px-4 py-3">
          {hasDiff &&
            (open ? (
              <HugeiconsIcon
                icon={ArrowDown01Icon}
                strokeWidth={2}
                className="size-3.5 text-muted-foreground"
              />
            ) : (
              <HugeiconsIcon
                icon={ArrowRight01Icon}
                strokeWidth={2}
                className="size-3.5 text-muted-foreground"
              />
            ))}
        </TableCell>
        <TableCell className="px-4 py-3 font-mono text-xs whitespace-nowrap text-muted-foreground">
          {fmtTime(e.created_at)}
        </TableCell>
        <TableCell className="px-4 py-3">
          <span className="text-sm font-medium">{e.actor_name}</span>
          <Badge variant="secondary" className="ml-2 font-mono text-[10px] font-normal">
            {e.actor_type}
          </Badge>
        </TableCell>
        <TableCell className="px-4 py-3">
          <Badge variant="outline" className={cn("font-mono text-xs", actionTone[e.action])}>
            {e.action}
          </Badge>
        </TableCell>
        <TableCell className="px-4 py-3">
          <span className="text-xs text-muted-foreground">{e.entity_type}</span>
          <span className="mx-1.5 text-muted-foreground/50">·</span>
          {entity}
        </TableCell>
      </TableRow>
      {open && hasDiff && (
        <TableRow className="hover:bg-transparent">
          <TableCell colSpan={5} className="bg-muted/30 px-4 py-3">
            <div className="grid gap-3 lg:grid-cols-2">
              <DiffBlock title="before" value={e.before} />
              <DiffBlock title="after" value={e.after} />
            </div>
            <p className="mt-2 font-mono text-[10px] text-muted-foreground">
              request {e.request_id}
            </p>
          </TableCell>
        </TableRow>
      )}
    </Fragment>
  );
}

function DiffBlock({ title, value }: { title: string; value: unknown }) {
  if (value == null)
    return (
      <div>
        <p className="mb-1 font-mono text-[10px] tracking-wide text-muted-foreground uppercase">
          {title}
        </p>
        <p className="font-mono text-xs text-muted-foreground">—</p>
      </div>
    );
  return (
    <div className="min-w-0">
      <p className="mb-1 font-mono text-[10px] tracking-wide text-muted-foreground uppercase">
        {title}
      </p>
      <pre className="max-h-56 overflow-auto rounded-md border border-border bg-background p-3 font-mono text-[11px] leading-relaxed">
        {JSON.stringify(value, null, 2)}
      </pre>
    </div>
  );
}
