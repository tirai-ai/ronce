import { useEffect, useState, type ReactNode } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import {
  Add01Icon,
  ArrowLeft01Icon,
  ArrowRight01Icon,
  Layers01Icon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { toast } from "sonner";
import { KindBadge, KindIcon, StatusBadge } from "@/components/badges";
import { pairsToProps, type PropPair } from "@/components/properties-editor";
import { ResourcePropertiesEditor } from "@/components/resource-properties-editor";
import { TagsEditor } from "@/components/tags-editor";
import { SearchableSelect } from "@/components/searchable-select";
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
import { api, ApiError, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import {
  ENVS,
  layerTone,
  OSI_LAYERS,
  STATUSES,
  type DocumentationGap,
  type Kind,
  type Page,
  type Resource,
} from "@/lib/types";

const PAGE_SIZE = 10;

export function InventoryPage() {
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/inventory" });
  const { data: me } = useMe();
  const canWrite = me?.user?.role === "admin" || me?.user?.role === "editor";

  const q = search.q ?? "";
  const [qDraft, setQDraft] = useState(q);
  const layer = search.layer ?? "";
  const attention = search.attention === true;
  const filters = {
    kind: search.kind ?? "",
    environment: search.environment ?? "",
    status: search.status ?? "",
    layer,
    q,
    attention: attention ? "true" : "",
  };
  const filtersKey = JSON.stringify(filters);

  const setSearch = (patch: Partial<typeof search>) => {
    navigate({
      to: "/inventory",
      search: { ...search, ...patch },
      replace: true,
    });
  };
  const setFilter = (k: string, v: string) =>
    setSearch({ [k]: v || undefined } as Partial<typeof search>);

  // q lives in the URL but typing shouldn't navigate per keystroke.
  useEffect(() => setQDraft(q), [q]);
  useEffect(() => {
    if (qDraft === q) return;
    const t = setTimeout(() => setFilter("q", qDraft), 300);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [qDraft, q]);

  // Cursor stack: stack[i-1] is the cursor that produced page i. Page 1 = [].
  // Not a filter — lives in component state, resets when filters change.
  const [stack, setStack] = useState<string[]>([]);
  useEffect(() => setStack([]), [filtersKey]);
  const cursor = stack[stack.length - 1] ?? "";
  const page = stack.length + 1;

  const { data: kinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  const { data: gaps } = useQuery({
    queryKey: ["gaps"],
    queryFn: async () => (await api.get<{ data: DocumentationGap[] }>("/gaps")).data,
    refetchInterval: 30_000,
  });

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ["resources", filters, cursor, PAGE_SIZE],
    queryFn: async () =>
      await api.get<Page<Resource>>(
        "/resources" + qs({ ...filters, cursor: cursor || undefined, limit: PAGE_SIZE }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: filters.attention ? 30_000 : false,
  });

  const rows = data?.data ?? [];
  const kindLayers = new Map((kinds ?? []).map((kind) => [kind.name, kind.osi_layer ?? "infra"]));
  const gapById = new Map((gaps ?? []).map((g) => [g.resource.id, g]));

  const envCount = new Set(rows.map((r) => r.environment).filter(Boolean)).size;

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-6 py-7">
      <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Inventory</h1>
          <p className="text-sm text-muted-foreground">
            Showing {rows.length} resources across {envCount || "—"} environments
          </p>
        </div>
        {canWrite && <CreateResourceDialog kinds={kinds ?? []} />}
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
            placeholder="Search name, owner, tags..."
            value={qDraft}
            onChange={(e) => setQDraft(e.target.value)}
          />
        </div>
        <SelectFilter
          label="Kind"
          value={filters.kind}
          options={(kinds ?? []).map((k) => k.name)}
          renderIcon={(k) =>
            k === "__all__" ? (
              <HugeiconsIcon
                icon={Layers01Icon}
                strokeWidth={2}
                className="size-3.5 text-muted-foreground"
              />
            ) : (
              <KindIcon kind={k} />
            )
          }
          onChange={(v) => setFilter("kind", v)}
        />
        <SelectFilter
          label="Layer"
          value={layer}
          options={OSI_LAYERS.toReversed()}
          onChange={(v) => setFilter("layer", v)}
        />
        <SelectFilter
          label="Environment"
          value={filters.environment}
          options={ENVS}
          onChange={(v) => setFilter("environment", v)}
        />
        <SelectFilter
          label="Status"
          value={attention ? "attention" : filters.status}
          options={[...STATUSES, "attention"]}
          labels={{ attention: "needs attention" }}
          onChange={(v) =>
            setSearch(
              v === "attention"
                ? { status: undefined, attention: true }
                : { status: (v || undefined) as typeof search.status, attention: undefined },
            )
          }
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
              <TableHead className="h-auto w-24 px-4 py-3 text-xs text-muted-foreground">
                Layer
              </TableHead>
              <TableHead className="h-auto w-32 px-4 py-3 text-xs text-muted-foreground">
                Environment
              </TableHead>
              <TableHead className="h-auto w-24 px-4 py-3 text-xs text-muted-foreground">
                Status
              </TableHead>
              <TableHead className="h-auto px-4 py-3 text-xs text-muted-foreground">Tags</TableHead>
              <TableHead className="h-auto w-24 px-4 py-3 text-right text-xs text-muted-foreground">
                Source
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((r) => {
              const resourceLayer = kindLayers.get(r.kind);
              const gap = gapById.get(r.id);
              return (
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
                    {gap && (
                      <span
                        aria-label="needs attention"
                        title={`Needs attention: ${gap.issues.join(", ")}`}
                        className="ml-1 font-mono text-amber-400"
                      >
                        *
                      </span>
                    )}
                  </TableCell>
                  <TableCell className="px-4 py-3">
                    <KindBadge kind={r.kind} />
                  </TableCell>
                  <TableCell className="px-4 py-3">
                    {resourceLayer ? (
                      <Badge
                        variant="outline"
                        className={cn(
                          "font-mono text-[10px] uppercase",
                          layerTone[resourceLayer].card,
                          layerTone[resourceLayer].text,
                        )}
                      >
                        {resourceLayer}
                      </Badge>
                    ) : (
                      "—"
                    )}
                  </TableCell>
                  <TableCell className="px-4 py-3 font-mono text-xs text-muted-foreground">
                    {r.environment || "—"}
                  </TableCell>
                  <TableCell className="px-4 py-3">
                    <StatusBadge status={r.status} />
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
              );
            })}
            {!isLoading && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={7} className="py-12 text-center text-sm text-muted-foreground">
                  No resources match. {canWrite ? "Create one to get started." : ""}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="flex items-center justify-between">
        <span className="font-mono text-xs text-muted-foreground">
          Page {page} · {rows.length} resources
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

function SelectFilter({
  label,
  value,
  options,
  labels,
  renderIcon,
  onChange,
}: {
  label: string;
  value: string;
  options: readonly string[];
  labels?: Record<string, string>;
  renderIcon?: (option: string) => ReactNode;
  onChange: (v: string) => void;
}) {
  return (
    <SearchableSelect
      value={value || "__all__"}
      onValueChange={(v) => onChange(v === "__all__" ? "" : v)}
      options={[
        { value: "__all__", label: `All ${label.toLowerCase()}`, icon: renderIcon?.("__all__") },
        ...options.map((o) => ({ value: o, label: labels?.[o] ?? o, icon: renderIcon?.(o) })),
      ]}
      placeholder={label}
      searchPlaceholder={`Search ${label.toLowerCase()}…`}
      className="w-40"
    />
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
    tags: [] as string[],
    properties: [] as PropPair[],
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
    create.mutate({
      kind: form.kind,
      name: form.name,
      environment: form.environment || undefined,
      status: form.status,
      owner: form.owner || undefined,
      description: form.description || undefined,
      tags: form.tags.length > 0 ? form.tags : undefined,
      properties: pairsToProps(form.properties),
    });
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" className="gap-1.5">
          <HugeiconsIcon icon={Add01Icon} strokeWidth={2} className="size-4" /> New resource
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
                    <KindIcon kind={k.name} /> {k.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>{form.kind === "ip_address" ? "IP address / CIDR" : "Name"}</Label>
            <Input
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder={form.kind === "ip_address" ? "203.0.113.10" : "gitlab-01"}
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
            <Label>Tags</Label>
            <TagsEditor
              tags={form.tags}
              onChange={(tags) => setForm({ ...form, tags })}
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
          <ResourcePropertiesEditor
            kind={form.kind}
            pairs={form.properties}
            onChange={(properties) => setForm({ ...form, properties })}
            label="Properties (no secrets)"
          />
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
