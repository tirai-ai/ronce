import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { KindBadge, StatusBadge } from "@/components/badges";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import { Textarea } from "@/components/ui/textarea";
import { api, ApiError, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import type { AuditEvent, Kind, NeighborResult, Page, Relationship, Resource } from "@/lib/types";

export function ResourceDetailPage() {
  const { id } = useParams({ strict: false }) as { id: string };
  const { data: me } = useMe();
  const canWrite = me?.user?.role === "admin" || me?.user?.role === "editor";

  const { data: resource } = useQuery({
    queryKey: ["resources", id],
    queryFn: async () => (await api.get<{ data: Resource }>(`/resources/${id}`)).data,
  });
  const { data: neighbors } = useQuery({
    queryKey: ["neighbors", id],
    queryFn: async () =>
      (await api.get<{ data: NeighborResult }>(`/resources/${id}/neighbors`)).data,
  });
  const { data: history } = useQuery({
    queryKey: ["history", id],
    queryFn: async () =>
      (
        await api.get<Page<AuditEvent>>(
          "/audit-events" + qs({ entity_type: "resource", entity_id: id, limit: 50 }),
        )
      ).data,
  });

  const names = new Map<string, Resource>();
  if (neighbors) {
    names.set(neighbors.resource.id, neighbors.resource);
    for (const n of neighbors.nodes ?? []) names.set(n.id, n);
  }

  if (!resource) return null;

  return (
    <div className="mx-auto max-w-6xl space-y-6 px-6 py-7">
      {/* Breadcrumb */}
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <Link to="/inventory" className="hover:text-foreground">
          Inventory
        </Link>
        <span>/</span>
        <span className="font-mono">{resource.id}</span>
      </div>

      {/* Hero header */}
      <div className="flex flex-col justify-between gap-4 rounded-2xl border border-border bg-card p-6 lg:flex-row lg:items-start">
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-2xl font-semibold tracking-tight">{resource.name}</h1>
            <KindBadge kind={resource.kind} />
            <StatusBadge status={resource.status} />
          </div>
          <p className="text-sm text-muted-foreground">
            {resource.description || "No description"}
          </p>
          <div className="flex flex-wrap gap-x-5 gap-y-2 pt-1 font-mono text-xs text-muted-foreground">
            <span>
              env: <strong className="text-foreground">{resource.environment || "—"}</strong>
            </span>
            <span>
              owner: <strong className="text-foreground">{resource.owner || "—"}</strong>
            </span>
            <span>
              criticality:{" "}
              <strong
                className={cn(
                  resource.criticality === "high" && "text-amber-500",
                  "text-foreground",
                )}
              >
                {resource.criticality || "—"}
              </strong>
            </span>
            <span>
              source: <strong className="text-foreground">{resource.source}</strong>
            </span>
            <span>
              version: <strong className="text-foreground">v{resource.version}</strong>
            </span>
            <span>
              verified:{" "}
              <strong className="text-foreground">
                {resource.verified_at
                  ? new Date(resource.verified_at).toLocaleDateString()
                  : "never"}
              </strong>
            </span>
          </div>
          {(resource.tags ?? []).length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-1">
              {resource.tags.map((t) => (
                <Badge
                  key={t}
                  variant="secondary"
                  className="rounded-md font-mono text-xs font-normal text-muted-foreground"
                >
                  {t}
                </Badge>
              ))}
            </div>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link to="/impact" search={{ resource: resource.id }}>
              Blast radius
            </Link>
          </Button>
          {canWrite && (
            <>
              <EditResourceDialog resource={resource} />
              <RetireResourceButton resource={resource} />
            </>
          )}
        </div>
      </div>

      {/* 2-column content */}
      <div className="grid gap-6 lg:grid-cols-5">
        <div className="space-y-6 lg:col-span-3">
          <Card>
            <CardHeader className="flex-row items-center justify-between border-b border-border pb-4">
              <div>
                <CardTitle className="text-sm">Relationships</CardTitle>
                <CardDescription className="text-xs">
                  Directed edges: source → kind → target
                </CardDescription>
              </div>
              {canWrite && <AddRelationshipDialog resourceId={resource.id} />}
            </CardHeader>
            <CardContent className="space-y-2 p-5">
              {(neighbors?.edges ?? []).map((e) => (
                <RelRow key={e.id} rel={e} selfId={resource.id} names={names} canWrite={canWrite} />
              ))}
              {(neighbors?.edges ?? []).length === 0 && (
                <p className="text-sm text-muted-foreground">No relationships yet.</p>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="border-b border-border pb-4">
              <CardTitle className="text-sm">Change history</CardTitle>
              <CardDescription className="text-xs">
                Immutable audit events for this resource
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4 p-5">
              {(history ?? []).map((h) => (
                <div key={h.id} className="flex items-center justify-between text-xs">
                  <div className="flex items-center gap-2.5">
                    <Badge variant="outline" className="font-mono">
                      {h.action}
                    </Badge>
                    <span className="text-muted-foreground">
                      by <strong className="text-foreground">{h.actor_name}</strong>
                    </span>
                  </div>
                  <span className="font-mono text-muted-foreground">
                    {new Date(h.created_at).toLocaleString()}
                  </span>
                </div>
              ))}
              {(history ?? []).length === 0 && (
                <p className="text-sm text-muted-foreground">No recorded changes.</p>
              )}
            </CardContent>
          </Card>
        </div>

        <div className="lg:col-span-2">
          <Card>
            <CardHeader className="border-b border-border pb-4">
              <CardTitle className="text-sm">Properties</CardTitle>
              <CardDescription className="text-xs">
                Generic facts only — secrets rejected server-side.
              </CardDescription>
            </CardHeader>
            <CardContent className="p-4">
              <pre className="max-h-96 overflow-auto rounded-lg border border-border bg-muted/60 p-4 font-mono text-xs leading-relaxed">
                {JSON.stringify(resource.properties ?? {}, null, 2)}
              </pre>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}

function RelRow({
  rel,
  selfId,
  names,
  canWrite,
}: {
  rel: Relationship;
  selfId: string;
  names: Map<string, Resource>;
  canWrite?: boolean;
}) {
  const qc = useQueryClient();
  const del = useMutation({
    mutationFn: () => api.del(`/relationships/${rel.id}`, rel.version),
    onSuccess: () => {
      toast.success("relationship deleted");
      qc.invalidateQueries({ queryKey: ["neighbors", selfId] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "delete failed"),
  });

  const outgoing = rel.source_id === selfId;
  const otherId = outgoing ? rel.target_id : rel.source_id;
  const other = names.get(otherId);

  return (
    <div className="flex items-center justify-between gap-2 text-sm">
      <div className="flex min-w-0 items-center gap-2.5">
        <span
          className={cn(
            "shrink-0 font-mono text-xs",
            outgoing ? "text-indigo-500" : "text-emerald-500",
          )}
        >
          {outgoing ? "→ OUT" : "← IN"}
        </span>
        <Badge variant="outline" className="shrink-0 font-mono text-xs font-normal">
          {rel.kind}
        </Badge>
        {other ? (
          <>
            <Link
              to="/resources/$id"
              params={{ id: other.id }}
              className="truncate font-medium hover:underline"
            >
              {other.name}
            </Link>
            <KindBadge kind={other.kind} />
            <StatusBadge status={other.status} />
          </>
        ) : (
          <code className="truncate text-xs text-muted-foreground">{otherId}</code>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <span className="font-mono text-xs text-muted-foreground">{rel.source}</span>
        {canWrite && (
          <Button
            variant="ghost"
            size="icon"
            className="size-6"
            onClick={() => del.mutate()}
            disabled={del.isPending}
          >
            <Trash2 className="size-3.5 text-muted-foreground" />
          </Button>
        )}
      </div>
    </div>
  );
}

function AddRelationshipDialog({ resourceId }: { resourceId: string }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [direction, setDirection] = useState<"out" | "in">("out");
  const [kind, setKind] = useState("depends_on");
  const [otherQuery, setOtherQuery] = useState("");
  const [other, setOther] = useState<Resource | null>(null);
  const [properties, setProperties] = useState("{}");

  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });

  const { data: candidates } = useQuery({
    queryKey: ["rel-candidates", otherQuery],
    queryFn: async () =>
      (await api.get<Page<Resource>>("/resources" + qs({ q: otherQuery, limit: 20 }))).data,
    enabled: open,
  });

  let props: Record<string, unknown> = {};
  let propsError = false;
  try {
    const p = JSON.parse(properties || "{}");
    if (typeof p === "object" && p !== null && !Array.isArray(p))
      props = p as Record<string, unknown>;
    else propsError = true;
  } catch {
    propsError = true;
  }

  const create = useMutation({
    mutationFn: () =>
      api.post("/relationships", {
        source_id: direction === "out" ? resourceId : other!.id,
        target_id: direction === "out" ? other!.id : resourceId,
        kind,
        ...(Object.keys(props).length > 0 ? { properties: props } : {}),
      }),
    onSuccess: () => {
      toast.success("relationship created");
      qc.invalidateQueries({ queryKey: ["neighbors", resourceId] });
      setOpen(false);
      setOther(null);
      setOtherQuery("");
      setProperties("{}");
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="outline" className="gap-1.5">
          <Plus className="size-3.5" /> Add
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add relationship</DialogTitle>
          <DialogDescription>
            contains edges are rejected if they would create a cycle; self-edges are not allowed for
            built-in kinds.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="flex gap-2">
            <Select value={direction} onValueChange={(v) => setDirection(v as "out" | "in")}>
              <SelectTrigger className="w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="out">this → other</SelectItem>
                <SelectItem value="in">other → this</SelectItem>
              </SelectContent>
            </Select>
            <Select value={kind} onValueChange={setKind}>
              <SelectTrigger className="w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(relKinds ?? []).map((k) => (
                  <SelectItem key={k.name} value={k.name}>
                    {k.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>Other resource</Label>
            {other ? (
              <div className="flex items-center gap-2">
                <KindBadge kind={other.kind} />
                <span className="text-sm font-medium">{other.name}</span>
                <Button variant="ghost" size="sm" onClick={() => setOther(null)}>
                  change
                </Button>
              </div>
            ) : (
              <>
                <Input
                  placeholder="Search by name…"
                  value={otherQuery}
                  onChange={(e) => setOtherQuery(e.target.value)}
                />
                <div className="max-h-40 overflow-auto rounded-md border border-border">
                  {(candidates ?? [])
                    .filter((c) => c.id !== resourceId)
                    .map((c) => (
                      <button
                        key={c.id}
                        className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-accent"
                        onClick={() => setOther(c)}
                      >
                        <KindBadge kind={c.kind} />
                        <span>{c.name}</span>
                      </button>
                    ))}
                </div>
              </>
            )}
          </div>
          <div className="space-y-1.5">
            <Label>Properties (JSON object, optional)</Label>
            <Textarea
              rows={3}
              className="font-mono text-xs"
              value={properties}
              onChange={(e) => setProperties(e.target.value)}
            />
            {propsError && <p className="text-xs text-destructive">must be a JSON object</p>}
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button
            disabled={!other || propsError || create.isPending}
            onClick={() => create.mutate()}
          >
            Create
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function EditResourceDialog({ resource }: { resource: Resource }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState({
    name: resource.name,
    environment: resource.environment,
    status: resource.status,
    owner: resource.owner,
    criticality: resource.criticality,
    description: resource.description,
    tags: (resource.tags ?? []).join(", "),
    properties: JSON.stringify(resource.properties ?? {}, null, 2),
  });

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.patch(`/resources/${resource.id}`, body, resource.version),
    onSuccess: () => {
      toast.success("resource updated");
      qc.invalidateQueries({ queryKey: ["resources", resource.id] });
      qc.invalidateQueries({ queryKey: ["resources"] });
      setOpen(false);
    },
    onError: (e) =>
      toast.error(
        e instanceof ApiError && e.status === 412
          ? `conflict: ${e.body.message} — reload and retry`
          : e instanceof ApiError
            ? e.body.message
            : "update failed",
      ),
  });

  const submit = () => {
    let parsed: Record<string, unknown>;
    try {
      const p = JSON.parse(form.properties || "{}");
      if (typeof p !== "object" || p === null || Array.isArray(p)) throw new Error();
      parsed = p as Record<string, unknown>;
    } catch {
      toast.error("properties must be a JSON object");
      return;
    }
    save.mutate({
      name: form.name,
      environment: form.environment || undefined,
      status: form.status,
      owner: form.owner || undefined,
      criticality: form.criticality || undefined,
      description: form.description || undefined,
      tags: form.tags
        ? form.tags
            .split(",")
            .map((t) => t.trim())
            .filter(Boolean)
        : [],
      properties: parsed,
    });
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="gap-1.5">
          <Pencil className="size-3.5" /> Edit
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Edit {resource.name}</DialogTitle>
          <DialogDescription>
            If-Match: v{resource.version} (optimistic concurrency)
          </DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-2 gap-3">
          <div className="space-y-1.5">
            <Label>Name</Label>
            <Input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          </div>
          <div className="space-y-1.5">
            <Label>Status</Label>
            <Select value={form.status} onValueChange={(v) => setForm({ ...form, status: v })}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {["planned", "active", "retired", "unknown"].map((s) => (
                  <SelectItem key={s} value={s}>
                    {s}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label>Environment</Label>
            <Input
              value={form.environment}
              onChange={(e) => setForm({ ...form, environment: e.target.value })}
            />
          </div>
          <div className="space-y-1.5">
            <Label>Owner</Label>
            <Input
              value={form.owner}
              onChange={(e) => setForm({ ...form, owner: e.target.value })}
            />
          </div>
          <div className="space-y-1.5">
            <Label>Criticality</Label>
            <Input
              value={form.criticality}
              onChange={(e) => setForm({ ...form, criticality: e.target.value })}
            />
          </div>
          <div className="space-y-1.5">
            <Label>Tags</Label>
            <Input value={form.tags} onChange={(e) => setForm({ ...form, tags: e.target.value })} />
          </div>
          <div className="col-span-2 space-y-1.5">
            <Label>Description</Label>
            <Input
              value={form.description}
              onChange={(e) => setForm({ ...form, description: e.target.value })}
            />
          </div>
          <div className="col-span-2 space-y-1.5">
            <Label>Properties (JSON)</Label>
            <Textarea
              rows={6}
              className="font-mono text-xs"
              value={form.properties}
              onChange={(e) => setForm({ ...form, properties: e.target.value })}
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={save.isPending}>
            {save.isPending ? "Saving…" : "Save"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RetireResourceButton({ resource }: { resource: Resource }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const retire = useMutation({
    mutationFn: () => api.del(`/resources/${resource.id}`, resource.version),
    onSuccess: () => {
      toast.success("resource retired");
      qc.invalidateQueries();
      navigate({ to: "/inventory" });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "retire failed"),
  });

  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button variant="destructive" size="sm" className="gap-1.5">
          <Trash2 className="size-3.5" /> Retire
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Retire {resource.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            Soft-delete: the resource is hidden from inventory and its incident edges are retired,
            but everything is preserved in the audit log.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => retire.mutate()}
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
          >
            Retire
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
