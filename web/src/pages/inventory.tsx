import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Plus, Search } from "lucide-react";
import { toast } from "sonner";
import { KindBadge, StatusBadge } from "@/components/badges";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { api, ApiError, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import type { Kind, Resource } from "@/lib/types";

export const STATUSES = ["planned", "active", "retired", "unknown"] as const;
export const ENVS = ["production", "staging", "development"] as const;

export function InventoryPage() {
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/inventory" });
  const { data: me } = useMe();
  const canWrite = me?.user?.role === "admin" || me?.user?.role === "editor";

  const [q, setQ] = useState(search.q ?? "");
  const filters = {
    kind: search.kind ?? "",
    environment: search.environment ?? "",
    status: search.status ?? "",
    owner: search.owner ?? "",
    q,
  };

  const setFilter = (k: string, v: string) => {
    navigate({
      to: "/inventory",
      search: { ...search, [k]: v || undefined } as typeof search,
      replace: true,
    });
  };

  const { data: kinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ["resources", filters],
    queryFn: async () =>
      await api.get<{ data: Resource[]; next_cursor: string; has_more: boolean }>(
        "/resources" + qs({ ...filters, limit: 200 }),
      ),
    placeholderData: keepPreviousData,
  });

  const envCount = new Set((data?.data ?? []).map((r) => r.environment).filter(Boolean)).size;

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-6 py-7">
      <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Inventory</h1>
          <p className="text-sm text-muted-foreground">
            {data?.data?.length ?? 0} resources across {envCount || "—"} environments
          </p>
        </div>
        {canWrite && <CreateResourceDialog kinds={kinds ?? []} />}
      </div>

      <div className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card p-2.5">
        <div className="relative min-w-56 flex-1">
          <Search className="absolute left-3 top-2.5 size-4 text-muted-foreground" />
          <Input
            className="border-transparent bg-muted/60 pl-9 focus-visible:border-ring"
            placeholder="Search name, owner, tags..."
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        <SelectFilter
          label="Kind"
          value={filters.kind}
          options={(kinds ?? []).map((k) => k.name)}
          onChange={(v) => setFilter("kind", v)}
        />
        <SelectFilter
          label="Environment"
          value={filters.environment}
          options={ENVS}
          onChange={(v) => setFilter("environment", v)}
        />
        <SelectFilter
          label="Status"
          value={filters.status}
          options={STATUSES}
          onChange={(v) => setFilter("status", v)}
        />
        <Input
          className="h-8 w-40 text-xs"
          placeholder="Owner"
          value={filters.owner}
          onChange={(e) => setFilter("owner", e.target.value)}
        />
      </div>

      <div className="overflow-hidden rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/40 hover:bg-muted/40">
              <TableHead className="h-auto px-4 py-3 text-xs text-muted-foreground">Name</TableHead>
              <TableHead className="h-auto w-32 px-4 py-3 text-xs text-muted-foreground">
                Kind
              </TableHead>
              <TableHead className="h-auto w-32 px-4 py-3 text-xs text-muted-foreground">
                Environment
              </TableHead>
              <TableHead className="h-auto w-24 px-4 py-3 text-xs text-muted-foreground">
                Status
              </TableHead>
              <TableHead className="h-auto w-36 px-4 py-3 text-xs text-muted-foreground">
                Owner
              </TableHead>
              <TableHead className="h-auto px-4 py-3 text-xs text-muted-foreground">Tags</TableHead>
              <TableHead className="h-auto w-24 px-4 py-3 text-right text-xs text-muted-foreground">
                Source
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(data?.data ?? []).map((r) => (
              <TableRow
                key={r.id}
                className="cursor-pointer"
                onClick={() => navigate({ to: "/resources/$id", params: { id: r.id } })}
              >
                <TableCell
                  className={cn(
                    "px-4 py-3 font-medium",
                    r.status === "retired" && "text-muted-foreground line-through",
                  )}
                >
                  <Link
                    to="/resources/$id"
                    params={{ id: r.id }}
                    className="hover:underline"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {r.name}
                  </Link>
                </TableCell>
                <TableCell className="px-4 py-3">
                  <KindBadge kind={r.kind} />
                </TableCell>
                <TableCell className="px-4 py-3 font-mono text-xs text-muted-foreground">
                  {r.environment || "—"}
                </TableCell>
                <TableCell className="px-4 py-3">
                  <StatusBadge status={r.status} />
                </TableCell>
                <TableCell className="px-4 py-3 text-xs text-muted-foreground">
                  {r.owner || "—"}
                </TableCell>
                <TableCell className="max-w-48 space-x-1 px-4 py-3">
                  {(r.tags ?? []).map((t) => (
                    <Badge
                      key={t}
                      variant="secondary"
                      className="rounded font-mono text-[11px] font-normal text-muted-foreground"
                    >
                      {t}
                    </Badge>
                  ))}
                </TableCell>
                <TableCell className="px-4 py-3 text-right font-mono text-xs text-muted-foreground">
                  {r.source}
                </TableCell>
              </TableRow>
            ))}
            {!isLoading && (data?.data ?? []).length === 0 && (
              <TableRow>
                <TableCell colSpan={7} className="py-12 text-center text-sm text-muted-foreground">
                  No resources match. {canWrite ? "Create one to get started." : ""}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      {isFetching && <p className="text-xs text-muted-foreground">Refreshing…</p>}
    </div>
  );
}

function SelectFilter({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: readonly string[];
  onChange: (v: string) => void;
}) {
  return (
    <Select value={value || "__all__"} onValueChange={(v) => onChange(v === "__all__" ? "" : v)}>
      <SelectTrigger size="sm" className="w-40 text-xs">
        <SelectValue placeholder={label} />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="__all__">All {label.toLowerCase()}</SelectItem>
        {options.map((o) => (
          <SelectItem key={o} value={o}>
            {o}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function CreateResourceDialog({ kinds }: { kinds: Kind[] }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState({
    kind: "server",
    name: "",
    environment: "",
    status: "active",
    owner: "",
    description: "",
    tags: "",
    properties: "{}",
  });

  const create = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.post<{ data: Resource }>("/resources", body),
    onSuccess: (resp) => {
      toast.success("resource created");
      qc.invalidateQueries({ queryKey: ["resources"] });
      setOpen(false);
      navigate({ to: "/resources/$id", params: { id: resp.data.id } });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  const submit = () => {
    let properties: Record<string, unknown>;
    try {
      const p = JSON.parse(form.properties || "{}");
      if (typeof p !== "object" || p === null || Array.isArray(p)) throw new Error();
      properties = p as Record<string, unknown>;
    } catch {
      toast.error("properties must be a JSON object");
      return;
    }
    create.mutate({
      kind: form.kind,
      name: form.name,
      environment: form.environment || undefined,
      status: form.status,
      owner: form.owner || undefined,
      description: form.description || undefined,
      tags: form.tags
        ? form.tags
            .split(",")
            .map((t) => t.trim())
            .filter(Boolean)
        : undefined,
      properties,
    });
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" className="gap-1.5">
          <Plus className="size-4" /> New resource
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Create resource</DialogTitle>
          <DialogDescription>Register an infrastructure asset.</DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-2 gap-3">
          <div className="space-y-1.5">
            <Label>Kind</Label>
            <Select value={form.kind} onValueChange={(v) => setForm({ ...form, kind: v })}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {kinds.map((k) => (
                  <SelectItem key={k.name} value={k.name}>
                    {k.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>Name</Label>
            <Input
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="gitlab-01"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Environment</Label>
            <Select
              value={form.environment || "__none__"}
              onValueChange={(v) => setForm({ ...form, environment: v === "__none__" ? "" : v })}
            >
              <SelectTrigger>
                <SelectValue placeholder="—" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__none__">—</SelectItem>
                {ENVS.map((e) => (
                  <SelectItem key={e} value={e}>
                    {e}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>Status</Label>
            <Select value={form.status} onValueChange={(v) => setForm({ ...form, status: v })}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {STATUSES.map((s) => (
                  <SelectItem key={s} value={s}>
                    {s}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>Owner</Label>
            <Input
              value={form.owner}
              onChange={(e) => setForm({ ...form, owner: e.target.value })}
              placeholder="platform-team"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Tags (comma-separated)</Label>
            <Input
              value={form.tags}
              onChange={(e) => setForm({ ...form, tags: e.target.value })}
              placeholder="git, critical"
            />
          </div>
          <div className="col-span-2 space-y-1.5">
            <Label>Description</Label>
            <Input
              value={form.description}
              onChange={(e) => setForm({ ...form, description: e.target.value })}
            />
          </div>
          <div className="col-span-2 space-y-1.5">
            <Label>Properties (JSON object — no secrets)</Label>
            <Textarea
              className="font-mono text-xs"
              rows={4}
              value={form.properties}
              onChange={(e) => setForm({ ...form, properties: e.target.value })}
              placeholder='{"private_ips": ["10.0.1.10"], "vcpu": 4}'
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={create.isPending || !form.name}>
            {create.isPending ? "Creating…" : "Create"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
