import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Plus, Search } from "lucide-react";
import { toast } from "sonner";
import { KindBadge, StatusBadge } from "@/components/badges";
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
import type { Kind, Resource } from "@/lib/types";

const STATUSES = ["planned", "active", "retired", "unknown"];
const ENVS = ["production", "staging", "development"];

export function InventoryPage() {
  const navigate = useNavigate();
  const search = useSearch({ strict: false }) as Record<string, string>;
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
      search: { ...search, [k]: v || undefined },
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

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Inventory</h1>
          <p className="text-sm text-muted-foreground">{data?.data?.length ?? 0} resources</p>
        </div>
        {canWrite && <CreateResourceDialog kinds={kinds ?? []} />}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-56 flex-1">
          <Search className="absolute left-2.5 top-2.5 size-4 text-muted-foreground" />
          <Input
            className="pl-8"
            placeholder="Search name, description, owner, tags…"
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
          className="w-44"
          placeholder="Owner"
          value={filters.owner}
          onChange={(e) => setFilter("owner", e.target.value)}
        />
      </div>

      <div className="rounded-md border border-border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead className="w-32">Kind</TableHead>
              <TableHead className="w-32">Environment</TableHead>
              <TableHead className="w-24">Status</TableHead>
              <TableHead className="w-36">Owner</TableHead>
              <TableHead>Tags</TableHead>
              <TableHead className="w-24 text-right">Source</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(data?.data ?? []).map((r) => (
              <TableRow
                key={r.id}
                className="cursor-pointer"
                onClick={() => navigate({ to: "/resources/$id", params: { id: r.id } })}
              >
                <TableCell className="font-medium">
                  <Link
                    to="/resources/$id"
                    params={{ id: r.id }}
                    className="hover:underline"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {r.name}
                  </Link>
                </TableCell>
                <TableCell>
                  <KindBadge kind={r.kind} />
                </TableCell>
                <TableCell className="text-muted-foreground">{r.environment || "—"}</TableCell>
                <TableCell>
                  <StatusBadge status={r.status} />
                </TableCell>
                <TableCell className="text-muted-foreground">{r.owner || "—"}</TableCell>
                <TableCell className="max-w-48 truncate text-xs text-muted-foreground">
                  {(r.tags ?? []).join(", ")}
                </TableCell>
                <TableCell className="text-right text-xs text-muted-foreground">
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
  options: string[];
  onChange: (v: string) => void;
}) {
  return (
    <Select value={value || "__all__"} onValueChange={(v) => onChange(v === "__all__" ? "" : v)}>
      <SelectTrigger className="w-40">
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
