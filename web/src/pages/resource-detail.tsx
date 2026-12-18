import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import {
  Alert02Icon,
  Delete02Icon,
  NetworkIcon,
  PencilEdit01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { toast } from "sonner";
import { GapIgnoreDialog } from "@/components/gap-ignore-dialog";
import { AddRelationshipDialog } from "@/components/add-relationship-dialog";
import { RelationshipPropertiesEditor } from "@/components/relationship-properties-editor";
import { KindBadge, StatusBadge } from "@/components/badges";
import { TagsEditor } from "@/components/tags-editor";
import { pairsToProps, propsToPairs } from "@/components/properties-editor";
import { ResourcePropertiesEditor } from "@/components/resource-properties-editor";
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
import { api, ApiError, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import { ENVS, layerTone, STATUSES } from "@/lib/types";
import type {
  AuditEvent,
  DocumentationGap,
  Kind,
  NeighborResult,
  Page,
  Relationship,
  Resource,
} from "@/lib/types";

const gapHints: Record<string, string> = {
  missing_owner: "No owner recorded for this resource.",
  unknown_status: "Status is unknown — set the real state.",
  missing_backup_documentation: "No backs_up_to edge — document the backup target.",
  stale_verification: "Verification is missing or older than 90 days.",
};

export function ResourceDetailPage() {
  const { id } = useParams({ strict: false }) as { id: string };
  const { data: me } = useMe();
  const qc = useQueryClient();
  const canWrite = me?.user?.role === "admin" || me?.user?.role === "editor";
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/resources/$id" });

  // Dialog state is URL-driven (?dialog=edit|rel&preset=<kind>) for shareable links.
  const dialog = search.dialog ?? null;
  const relPreset = search.preset ?? "depends_on";
  const setDialog = (d: "edit" | "rel" | null, preset?: string) =>
    navigate({
      to: "/resources/$id",
      params: { id },
      search: { ...search, dialog: d ?? undefined, preset },
      replace: true,
    });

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

  const { data: kinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  const { data: gaps } = useQuery({
    queryKey: ["gaps", "including-ignored"],
    queryFn: async () =>
      (await api.get<{ data: DocumentationGap[] }>("/gaps?include_ignored=true")).data,
    refetchInterval: 30_000,
  });
  const gap = (gaps ?? []).find((g) => g.resource.id === id);
  const layer = kinds?.find((k) => k.name === resource?.kind)?.osi_layer ?? "infra";

  const verify = useMutation({
    mutationFn: () =>
      api.patch(
        `/resources/${id}`,
        { verified_at: new Date().toISOString() },
        resource?.version ?? 0,
      ),
    onSuccess: () => {
      toast.success("marked verified");
      for (const k of ["resources", "gaps", "dashboard"]) qc.invalidateQueries({ queryKey: [k] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "verify failed"),
  });

  const restoreGap = useMutation({
    mutationFn: (issue: string) => api.del(`/resources/${id}/gaps/${issue}/ignore`),
    onSuccess: async () => {
      await Promise.all(
        ["gaps", "dashboard", "resources", "history", "audit"].map((key) =>
          qc.invalidateQueries({ queryKey: [key] }),
        ),
      );
      toast.success("Gap restored");
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "Could not restore gap"),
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
              layer:{" "}
              <strong className={layerTone[layer].text}>
                <span
                  className={cn("mr-1.5 inline-block size-1.5 rounded-full", layerTone[layer].dot)}
                />
                {layer}
              </strong>
            </span>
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
            <Link to="/topology" search={{ root: resource.id, sel: resource.id }}>
              <HugeiconsIcon icon={NetworkIcon} strokeWidth={2} className="size-3.5" />
              Topology
            </Link>
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link to="/impact" search={{ resource: resource.id }}>
              Blast radius
            </Link>
          </Button>
          {canWrite && (
            <>
              <EditResourceDialog
                resource={resource}
                open={dialog === "edit"}
                onOpenChange={(o) => setDialog(o ? "edit" : null)}
              />
              <RetireResourceButton resource={resource} />
            </>
          )}
        </div>
      </div>

      {/* Documentation gaps */}
      {Boolean(gap?.issues.length) && gap && (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/[0.06] px-5 py-4">
          <div className="flex items-center gap-2">
            <HugeiconsIcon icon={Alert02Icon} strokeWidth={2} className="size-4 text-amber-500" />
            <h2 className="text-sm font-semibold text-amber-600 dark:text-amber-400">
              Documentation gaps
            </h2>
          </div>
          <div className="mt-3 space-y-2">
            {gap.issues.map((issue) => {
              const action =
                issue === "stale_verification"
                  ? { label: "Mark verified", onClick: () => verify.mutate() }
                  : issue === "missing_backup_documentation"
                    ? {
                        label: "Add backup edge",
                        onClick: () => setDialog("rel", "backs_up_to"),
                      }
                    : { label: "Edit resource", onClick: () => setDialog("edit") };
              return (
                <div key={issue} className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex min-w-0 flex-wrap items-center gap-2.5">
                    <Badge
                      variant="outline"
                      className="shrink-0 rounded-md border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400"
                    >
                      {issue.replaceAll("_", " ")}
                    </Badge>
                    <span className="truncate text-xs text-muted-foreground">
                      {gapHints[issue]}
                    </span>
                  </div>
                  {canWrite && (
                    <div className="ml-auto flex shrink-0 gap-2">
                      <GapIgnoreDialog resourceId={resource.id} issue={issue} />
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={action.onClick}
                        disabled={verify.isPending}
                      >
                        {action.label}
                      </Button>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}

      {Boolean(gap?.ignored?.length) && (
        <div className="rounded-xl border border-border bg-card px-5 py-4">
          <h2 className="text-sm font-semibold">Ignored documentation gaps</h2>
          <div className="mt-3 space-y-3">
            {gap?.ignored?.map((ignore) => (
              <div key={ignore.issue} className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant="outline">{ignore.issue.replaceAll("_", " ")}</Badge>
                    {ignore.check_passed && (
                      <Badge variant="outline" className="text-emerald-500">
                        Check passed
                      </Badge>
                    )}
                    <span className="text-xs text-muted-foreground">
                      {ignore.expires_at
                        ? `Until ${new Date(ignore.expires_at).toLocaleString()}`
                        : "Permanent"}
                    </span>
                  </div>
                  {ignore.reason && <p className="break-words text-xs">{ignore.reason}</p>}
                  <p className="text-xs text-muted-foreground">
                    {ignore.actor_name || ignore.actor_id} ·{" "}
                    {new Date(ignore.created_at).toLocaleString()}
                  </p>
                </div>
                {canWrite && (
                  <Button
                    size="sm"
                    variant="outline"
                    className="ml-auto"
                    disabled={restoreGap.isPending}
                    onClick={() => restoreGap.mutate(ignore.issue)}
                  >
                    Restore gap
                  </Button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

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
              {canWrite && (
                <AddRelationshipDialog
                  resource={resource}
                  open={dialog === "rel"}
                  onOpenChange={(o) => setDialog(o ? "rel" : null, o ? search.preset : undefined)}
                  presetKind={relPreset}
                />
              )}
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
      qc.invalidateQueries({ queryKey: ["blast-radius"] });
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
        {canWrite && <EditRelationshipDialog rel={rel} />}
        {canWrite && (
          <Button
            variant="ghost"
            size="icon"
            className="size-6"
            onClick={() => del.mutate()}
            disabled={del.isPending}
          >
            <HugeiconsIcon
              icon={Delete02Icon}
              strokeWidth={2}
              className="size-3.5 text-muted-foreground"
            />
          </Button>
        )}
      </div>
    </div>
  );
}

function EditRelationshipDialog({ rel }: { rel: Relationship }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [properties, setProperties] = useState(() => propsToPairs(rel.properties ?? undefined));
  const save = useMutation({
    mutationFn: () =>
      api.patch(`/relationships/${rel.id}`, { properties: pairsToProps(properties) }, rel.version),
    onSuccess: () => {
      toast.success("relationship updated");
      qc.invalidateQueries({ queryKey: ["neighbors"] });
      qc.invalidateQueries({ queryKey: ["blast-radius"] });
      qc.invalidateQueries({ queryKey: ["topology"] });
      setOpen(false);
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "update failed"),
  });
  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (value) setProperties(propsToPairs(rel.properties ?? undefined));
        setOpen(value);
      }}
    >
      <DialogTrigger asChild>
        <Button variant="ghost" size="icon" className="size-6" aria-label="Edit relationship">
          <HugeiconsIcon
            icon={PencilEdit01Icon}
            strokeWidth={2}
            className="size-3.5 text-muted-foreground"
          />
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Edit {rel.kind} relationship</DialogTitle>
          <DialogDescription>
            Configure documented availability and other relationship properties.
          </DialogDescription>
        </DialogHeader>
        <RelationshipPropertiesEditor kind={rel.kind} pairs={properties} onChange={setProperties} />
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate()} disabled={save.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function EditResourceDialog({
  resource,
  open,
  onOpenChange,
}: {
  resource: Resource;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const qc = useQueryClient();
  const [form, setForm] = useState({
    name: resource.name,
    environment: resource.environment,
    status: resource.status,
    owner: resource.owner,
    criticality: resource.criticality,
    description: resource.description,
    tags: resource.tags ?? ([] as string[]),
    properties: propsToPairs(resource.properties),
  });

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) =>
      api.patch(`/resources/${resource.id}`, body, resource.version),
    onSuccess: () => {
      toast.success("resource updated");
      qc.invalidateQueries({ queryKey: ["resources", resource.id] });
      qc.invalidateQueries({ queryKey: ["resources"] });
      qc.invalidateQueries({ queryKey: ["gaps"] });
      qc.invalidateQueries({ queryKey: ["dashboard"] });
      onOpenChange(false);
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
    save.mutate({
      name: form.name,
      environment: form.environment || undefined,
      status: form.status,
      owner: form.owner || undefined,
      criticality: form.criticality || undefined,
      description: form.description || undefined,
      tags: form.tags,
      properties: pairsToProps(form.properties),
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="gap-1.5">
          <HugeiconsIcon icon={PencilEdit01Icon} strokeWidth={2} className="size-3.5" /> Edit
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
            <Label>{resource.kind === "ip_address" ? "IP address / CIDR" : "Name"}</Label>
            <Input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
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
                {form.environment && !(ENVS as readonly string[]).includes(form.environment) && (
                  <SelectItem value={form.environment}>{form.environment}</SelectItem>
                )}
              </SelectContent>
            </Select>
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
            <Select
              value={form.criticality || "__none__"}
              onValueChange={(v) => setForm({ ...form, criticality: v === "__none__" ? "" : v })}
            >
              <SelectTrigger>
                <SelectValue placeholder="—" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__none__">—</SelectItem>
                {(
                  [
                    ["low", "bg-emerald-500"],
                    ["medium", "bg-amber-400"],
                    ["high", "bg-orange-500"],
                    ["critical", "bg-red-500"],
                  ] as const
                ).map(([c, dot]) => (
                  <SelectItem key={c} value={c}>
                    <span className="flex items-center gap-2">
                      <span className={cn("size-2 rounded-full", dot)} />
                      {c}
                    </span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
            kind={resource.kind}
            pairs={form.properties}
            onChange={(properties) => setForm({ ...form, properties })}
            label="Properties"
          />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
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
          <HugeiconsIcon icon={Delete02Icon} strokeWidth={2} className="size-3.5" /> Retire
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
