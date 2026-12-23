import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import {
  Archive01Icon,
  ArrowLeft01Icon,
  ArrowRight01Icon,
  Flowchart01Icon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, qs } from "@/lib/api";
import type { Page } from "@/lib/types";
import type { ScratchpadSummary } from "@/lib/scratchpad-types";

const PAGE_SIZE = 50;

function updatedAt(iso: string) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function ScratchpadsPage() {
  const navigate = useNavigate();
  const [qDraft, setQDraft] = useState("");
  const [q, setQ] = useState("");
  const [includeArchived, setIncludeArchived] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => setQ(qDraft), 250);
    return () => clearTimeout(t);
  }, [qDraft]);

  const [stack, setStack] = useState<string[]>([]);
  useEffect(() => setStack([]), [q, includeArchived]);
  const cursor = stack[stack.length - 1] ?? "";
  const page = stack.length + 1;

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ["scratchpads", q, includeArchived, cursor],
    queryFn: async () =>
      await api.get<Page<ScratchpadSummary>>(
        "/scratchpads" +
          qs({
            q,
            include_archived: includeArchived || undefined,
            cursor: cursor || undefined,
            limit: PAGE_SIZE,
          }),
      ),
    placeholderData: keepPreviousData,
  });
  const rows = data?.data ?? [];

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-6 py-7">
      <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Scratchpads</h1>
          <p className="text-sm text-muted-foreground">
            Agent-authored visual architecture drafts — never inventory state
          </p>
        </div>
        <Badge variant="outline" className="h-7 gap-1.5 font-mono text-[10px] uppercase">
          <HugeiconsIcon icon={Flowchart01Icon} strokeWidth={2} className="size-3.5" />
          agent/API authoring
        </Badge>
      </div>

      <div className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-2.5">
        <div className="relative min-w-56 flex-1">
          <HugeiconsIcon
            icon={Search01Icon}
            strokeWidth={2}
            className="absolute left-3 top-2 size-4 text-muted-foreground"
          />
          <Input
            className="h-8 border-transparent bg-muted/60 pl-9 text-xs focus-visible:border-ring"
            placeholder="Search scratchpad title..."
            value={qDraft}
            onChange={(e) => setQDraft(e.target.value)}
          />
        </div>
        <Button
          variant={includeArchived ? "secondary" : "ghost"}
          size="sm"
          className="h-8 gap-1.5 text-xs"
          onClick={() => setIncludeArchived((v) => !v)}
        >
          <HugeiconsIcon icon={Archive01Icon} strokeWidth={2} className="size-3.5" />
          {includeArchived ? "including archived" : "hide archived"}
        </Button>
      </div>

      <div className="overflow-hidden rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/40 hover:bg-muted/40">
              <TableHead className="h-auto px-4 py-3 text-xs text-muted-foreground">
                Title
              </TableHead>
              <TableHead className="h-auto w-28 px-4 py-3 text-xs text-muted-foreground">
                Source
              </TableHead>
              <TableHead className="h-auto w-32 px-4 py-3 text-xs text-muted-foreground">
                State
              </TableHead>
              <TableHead className="h-auto w-44 px-4 py-3 text-right text-xs text-muted-foreground">
                Updated
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((sp) => (
              <TableRow
                key={sp.id}
                className="cursor-pointer"
                onClick={() => navigate({ to: "/scratchpads/$id", params: { id: sp.id } })}
              >
                <TableCell className="px-4 py-3">
                  <Link
                    to="/scratchpads/$id"
                    params={{ id: sp.id }}
                    className="font-medium hover:underline"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {sp.title}
                  </Link>
                  <div className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">
                    {sp.id}
                  </div>
                </TableCell>
                <TableCell className="px-4 py-3">
                  <Badge variant="outline" className="font-mono text-[10px]">
                    {sp.source}
                  </Badge>
                </TableCell>
                <TableCell className="px-4 py-3">
                  {sp.archived_at ? (
                    <Badge
                      variant="outline"
                      className="border-zinc-500/30 bg-zinc-500/10 font-mono text-[10px] text-zinc-500"
                    >
                      archived
                    </Badge>
                  ) : (
                    <Badge
                      variant="outline"
                      className="border-emerald-500/30 bg-emerald-500/10 font-mono text-[10px] text-emerald-600 dark:text-emerald-400"
                    >
                      active
                    </Badge>
                  )}
                </TableCell>
                <TableCell className="px-4 py-3 text-right text-xs text-muted-foreground">
                  {updatedAt(sp.updated_at)}
                </TableCell>
              </TableRow>
            ))}
            {!isLoading && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} className="px-4 py-12 text-center">
                  <div className="mx-auto max-w-md space-y-2">
                    <HugeiconsIcon
                      icon={Flowchart01Icon}
                      strokeWidth={1.5}
                      className="mx-auto size-8 text-muted-foreground"
                    />
                    <p className="text-sm font-medium">No scratchpads yet</p>
                    <p className="text-xs leading-5 text-muted-foreground">
                      Agents create scratchpads through MCP tools or the CLI:
                      <code className="mx-1 rounded bg-muted px-1">
                        ronce scratchpad create --file scratchpad.json
                      </code>
                    </p>
                  </div>
                </TableCell>
              </TableRow>
            )}
            {isLoading && rows.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={4}
                  className="px-4 py-10 text-center text-sm text-muted-foreground"
                >
                  Loading scratchpads…
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="flex items-center justify-between">
        <span className="font-mono text-xs text-muted-foreground">
          Page {page} · {rows.length} scratchpads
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
