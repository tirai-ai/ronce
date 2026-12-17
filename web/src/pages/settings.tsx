import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Copy, Download, Plus, Upload } from "lucide-react";
import { toast } from "sonner";
import { KindBadge } from "@/components/badges";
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
import { Checkbox } from "@/components/ui/checkbox";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api, ApiError, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";
import type {
  APIToken,
  AuditEvent,
  CreatedToken,
  GraphDocument,
  ImportReport,
  Kind,
  Page,
  User,
} from "@/lib/types";

export function SettingsPage() {
  const { data: me } = useMe();
  const isAdmin = me?.user?.role === "admin";

  return (
    <div className="mx-auto max-w-5xl space-y-6 px-6 py-7">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Settings</h1>
        <p className="mt-0.5 text-sm text-muted-foreground">
          {me?.user?.username ?? me?.actor.name} · role:{" "}
          <span className="font-mono">{me?.user?.role}</span>
        </p>
      </div>
      <Tabs defaultValue="account">
        <TabsList className="h-auto w-full flex-wrap justify-start gap-1 rounded-none border-b border-border bg-transparent p-0 pb-2">
          <TabsTrigger value="account" className={tabTrigger}>
            Account
          </TabsTrigger>
          {isAdmin && (
            <TabsTrigger value="users" className={tabTrigger}>
              Users
            </TabsTrigger>
          )}
          {isAdmin && (
            <TabsTrigger value="tokens" className={tabTrigger}>
              API tokens
            </TabsTrigger>
          )}
          <TabsTrigger value="kinds" className={tabTrigger}>
            Kinds
          </TabsTrigger>
          <TabsTrigger value="data" className={tabTrigger}>
            Import / export
          </TabsTrigger>
          <TabsTrigger value="audit" className={tabTrigger}>
            Audit log
          </TabsTrigger>
        </TabsList>
        <TabsContent value="account" className="pt-4">
          <AccountTab />
        </TabsContent>
        {isAdmin && (
          <TabsContent value="users" className="pt-4">
            <UsersTab />
          </TabsContent>
        )}
        {isAdmin && (
          <TabsContent value="tokens" className="pt-4">
            <TokensTab />
          </TabsContent>
        )}
        <TabsContent value="kinds" className="pt-4">
          <KindsTab isAdmin={isAdmin} />
        </TabsContent>
        <TabsContent value="data" className="pt-4">
          <DataTab canWrite={isAdmin || me?.user?.role === "editor"} />
        </TabsContent>
        <TabsContent value="audit" className="pt-4">
          <AuditTab />
        </TabsContent>
      </Tabs>
    </div>
  );
}

const tabTrigger = cn(
  "h-auto flex-none rounded-lg px-3 py-1.5 text-xs font-medium text-muted-foreground",
  "hover:text-foreground data-[state=active]:bg-accent data-[state=active]:text-foreground data-[state=active]:shadow-none",
);

function AccountTab() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [form, setForm] = useState({ current: "", next: "", confirm: "" });
  const change = useMutation({
    mutationFn: () =>
      api.post("/auth/password", {
        current_password: form.current,
        new_password: form.next,
      }),
    onSuccess: () => {
      toast.success("password updated — sign in again");
      qc.clear();
      navigate({ to: "/login" });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "update failed"),
  });
  return (
    <Card className="max-w-md">
      <CardHeader>
        <CardTitle className="text-base">Change password</CardTitle>
        <CardDescription>
          Minimum 12 characters. Your session ends on change — sign back in.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (form.next !== form.confirm) {
              toast.error("passwords do not match");
              return;
            }
            change.mutate();
          }}
        >
          <div className="space-y-1.5">
            <Label>Current password</Label>
            <Input
              type="password"
              autoComplete="current-password"
              value={form.current}
              onChange={(e) => setForm({ ...form, current: e.target.value })}
              required
            />
          </div>
          <div className="space-y-1.5">
            <Label>New password</Label>
            <Input
              type="password"
              autoComplete="new-password"
              minLength={12}
              value={form.next}
              onChange={(e) => setForm({ ...form, next: e.target.value })}
              required
            />
          </div>
          <div className="space-y-1.5">
            <Label>Confirm new password</Label>
            <Input
              type="password"
              autoComplete="new-password"
              value={form.confirm}
              onChange={(e) => setForm({ ...form, confirm: e.target.value })}
              required
            />
          </div>
          <Button type="submit" disabled={change.isPending}>
            Update password
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}

function UsersTab() {
  const qc = useQueryClient();
  const { data: users } = useQuery({
    queryKey: ["users"],
    queryFn: async () => (await api.get<{ data: User[] }>("/users")).data,
  });
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState({ username: "", password: "", role: "editor" });

  const create = useMutation({
    mutationFn: () =>
      api.post("/users", { username: form.username, password: form.password, role: form.role }),
    onSuccess: () => {
      toast.success("user created");
      qc.invalidateQueries({ queryKey: ["users"] });
      setOpen(false);
      setForm({ username: "", password: "", role: "editor" });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  const setActive = useMutation({
    mutationFn: ({ id, active }: { id: string; active: boolean }) =>
      api.patch(`/users/${id}`, { active }),
    onSuccess: (_, v) => {
      toast.success(v.active ? "user reactivated" : "user deactivated");
      qc.invalidateQueries({ queryKey: ["users"] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "update failed"),
  });

  const resetPassword = useMutation({
    mutationFn: ({ id, password }: { id: string; password: string }) =>
      api.post(`/users/${id}/reset-password`, { password }),
    onSuccess: () => toast.success("password reset — user must sign in again"),
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "reset failed"),
  });

  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between">
        <div>
          <CardTitle className="text-base">Users</CardTitle>
          <CardDescription>Local accounts. Argon2id-hashed passwords.</CardDescription>
        </div>
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogTrigger asChild>
            <Button size="sm" className="gap-1.5">
              <Plus className="size-4" /> New user
            </Button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Create user</DialogTitle>
            </DialogHeader>
            <div className="space-y-3">
              <div className="space-y-1.5">
                <Label>Username</Label>
                <Input
                  value={form.username}
                  onChange={(e) => setForm({ ...form, username: e.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label>Password (min 12)</Label>
                <Input
                  type="password"
                  minLength={12}
                  value={form.password}
                  onChange={(e) => setForm({ ...form, password: e.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label>Role</Label>
                <Select value={form.role} onValueChange={(v) => setForm({ ...form, role: v })}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["admin", "editor", "viewer"].map((r) => (
                      <SelectItem key={r} value={r}>
                        {r}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setOpen(false)}>
                Cancel
              </Button>
              <Button onClick={() => create.mutate()} disabled={create.isPending}>
                Create
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </CardHeader>
      <CardContent className="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Username</TableHead>
              <TableHead>Role</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Created</TableHead>
              <TableHead className="w-44 text-right" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {(users ?? []).map((u) => (
              <TableRow key={u.id}>
                <TableCell className="font-medium">{u.username}</TableCell>
                <TableCell>
                  <Badge variant="secondary">{u.role}</Badge>
                </TableCell>
                <TableCell>
                  {u.active ? (
                    <Badge variant="outline" className="text-emerald-600">
                      active
                    </Badge>
                  ) : (
                    <Badge variant="outline" className="text-muted-foreground">
                      disabled
                    </Badge>
                  )}
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">
                  {u.created_at ? new Date(u.created_at).toLocaleDateString() : "—"}
                </TableCell>
                <TableCell className="text-right">
                  <ResetPasswordButton
                    user={u}
                    onSubmit={(pw) => resetPassword.mutate({ id: u.id, password: pw })}
                  />
                  <ConfirmAction
                    title={u.active ? `Deactivate ${u.username}?` : `Reactivate ${u.username}?`}
                    actionLabel={u.active ? "Deactivate" : "Reactivate"}
                    onConfirm={() => setActive.mutate({ id: u.id, active: !u.active })}
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

function ResetPasswordButton({
  user,
  onSubmit,
}: {
  user: User;
  onSubmit: (password: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [pw, setPw] = useState("");
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="ghost" size="sm">
          Reset
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Reset password for {user.username}</DialogTitle>
          <DialogDescription>Sets must_reset_password on their account.</DialogDescription>
        </DialogHeader>
        <div className="space-y-1.5">
          <Label>New password (min 12)</Label>
          <Input
            type="password"
            minLength={12}
            value={pw}
            onChange={(e) => setPw(e.target.value)}
          />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button
            disabled={pw.length < 12}
            onClick={() => {
              onSubmit(pw);
              setOpen(false);
              setPw("");
            }}
          >
            Reset
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const TOKEN_SCOPES = ["read", "write", "retire", "audit"];

function TokensTab() {
  const qc = useQueryClient();
  const { data: tokens } = useQuery({
    queryKey: ["api-tokens"],
    queryFn: async () => (await api.get<{ data: APIToken[] }>("/api-tokens")).data,
  });
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState({ name: "", scopes: ["read"] as string[], expiryDays: "90" });
  const [created, setCreated] = useState("");

  const create = useMutation({
    mutationFn: () => {
      const expires_at =
        form.expiryDays !== "never"
          ? new Date(Date.now() + Number(form.expiryDays) * 86400_000).toISOString()
          : null;
      return api.post<{ data: CreatedToken }>("/api-tokens", {
        name: form.name,
        scopes: form.scopes,
        expires_at,
      });
    },
    onSuccess: (r) => {
      setCreated(r.data.secret);
      qc.invalidateQueries({ queryKey: ["api-tokens"] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  const revoke = useMutation({
    mutationFn: (id: string) => api.del(`/api-tokens/${id}`),
    onSuccess: () => {
      toast.success("token revoked");
      qc.invalidateQueries({ queryKey: ["api-tokens"] });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "revoke failed"),
  });

  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between">
        <div>
          <CardTitle className="text-base">API tokens</CardTitle>
          <CardDescription>
            Bearer tokens for the REST API and MCP endpoint. Shown once on creation.
          </CardDescription>
        </div>
        <Dialog
          open={open}
          onOpenChange={(v) => {
            setOpen(v);
            if (!v) setCreated("");
          }}
        >
          <DialogTrigger asChild>
            <Button size="sm" className="gap-1.5">
              <Plus className="size-4" /> New token
            </Button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Create API token</DialogTitle>
              <DialogDescription>
                Scope-limited credential for agents. write enables mutations; retire enables
                deletes; audit enables the audit log.
              </DialogDescription>
            </DialogHeader>
            {created ? (
              <div className="space-y-2">
                <Label>Token — copy now, it will not be shown again</Label>
                <div className="flex items-center gap-2">
                  <code className="flex-1 overflow-auto rounded-md bg-muted p-2 font-mono text-xs">
                    {created}
                  </code>
                  <Button
                    size="icon"
                    variant="outline"
                    onClick={() => {
                      navigator.clipboard.writeText(created);
                      toast.success("copied");
                    }}
                  >
                    <Copy className="size-4" />
                  </Button>
                </div>
              </div>
            ) : (
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <Label>Name</Label>
                  <Input
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    placeholder="backup-agent"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label>Scopes</Label>
                  <div className="flex gap-4">
                    {TOKEN_SCOPES.map((s) => (
                      <div key={s} className="flex items-center gap-2">
                        <Checkbox
                          id={`scope-${s}`}
                          checked={form.scopes.includes(s)}
                          onCheckedChange={(v) =>
                            setForm({
                              ...form,
                              scopes:
                                v === true
                                  ? [...form.scopes, s]
                                  : form.scopes.filter((x) => x !== s),
                            })
                          }
                        />
                        <Label htmlFor={`scope-${s}`} className="font-normal">
                          {s}
                        </Label>
                      </div>
                    ))}
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label>Expires in</Label>
                  <Select
                    value={form.expiryDays}
                    onValueChange={(v) => setForm({ ...form, expiryDays: v })}
                  >
                    <SelectTrigger className="w-40">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="30">30 days</SelectItem>
                      <SelectItem value="90">90 days</SelectItem>
                      <SelectItem value="365">1 year</SelectItem>
                      <SelectItem value="never">never</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
            )}
            <DialogFooter>
              {created ? (
                <Button onClick={() => setOpen(false)}>Done</Button>
              ) : (
                <>
                  <Button variant="outline" onClick={() => setOpen(false)}>
                    Cancel
                  </Button>
                  <Button
                    onClick={() => create.mutate()}
                    disabled={create.isPending || !form.name || form.scopes.length === 0}
                  >
                    Create
                  </Button>
                </>
              )}
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </CardHeader>
      <CardContent className="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Prefix</TableHead>
              <TableHead>Scopes</TableHead>
              <TableHead>Expires</TableHead>
              <TableHead>Last used</TableHead>
              <TableHead className="w-20 text-right" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {(tokens ?? []).map((t) => (
              <TableRow key={t.id}>
                <TableCell className="font-medium">{t.name}</TableCell>
                <TableCell className="font-mono text-xs text-muted-foreground">
                  {t.prefix}…
                </TableCell>
                <TableCell className="space-x-1">
                  {t.scopes.map((s) => (
                    <Badge key={s} variant="outline" className="font-mono text-xs">
                      {s}
                    </Badge>
                  ))}
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">
                  {t.expires_at ? new Date(t.expires_at).toLocaleDateString() : "never"}
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">
                  {t.last_used_at ? new Date(t.last_used_at).toLocaleString() : "never"}
                </TableCell>
                <TableCell className="text-right">
                  {t.revoked_at ? (
                    <Badge variant="outline" className="text-muted-foreground">
                      revoked
                    </Badge>
                  ) : (
                    <ConfirmAction
                      title={`Revoke ${t.name}?`}
                      actionLabel="Revoke"
                      onConfirm={() => revoke.mutate(t.id)}
                    />
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

function KindsTab({ isAdmin }: { isAdmin: boolean }) {
  const qc = useQueryClient();
  const { data: resourceKinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });
  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });
  const [form, setForm] = useState({
    name: "",
    description: "",
    which: "resource",
    layer: "infra",
  });
  const [open, setOpen] = useState(false);

  const create = useMutation({
    mutationFn: () =>
      api.post(form.which === "resource" ? "/resource-kinds" : "/relationship-kinds", {
        name: form.name,
        description: form.description || undefined,
        ...(form.which === "resource" ? { osi_layer: form.layer } : {}),
      }),
    onSuccess: () => {
      toast.success("kind registered");
      qc.invalidateQueries({ queryKey: ["resource-kinds"] });
      qc.invalidateQueries({ queryKey: ["relationship-kinds"] });
      setOpen(false);
      setForm({ name: "", description: "", which: "resource", layer: "infra" });
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between">
        <div>
          <CardTitle className="text-base">Kinds</CardTitle>
          <CardDescription>
            Custom kinds extend the built-in taxonomy. Names must match{" "}
            <code className="font-mono text-xs">^[a-z][a-z0-9_]{"{0,63}"}$</code>.
          </CardDescription>
        </div>
        {isAdmin && (
          <Dialog open={open} onOpenChange={setOpen}>
            <DialogTrigger asChild>
              <Button size="sm" className="gap-1.5">
                <Plus className="size-4" /> New kind
              </Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Register kind</DialogTitle>
              </DialogHeader>
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <Label>Type</Label>
                  <Select value={form.which} onValueChange={(v) => setForm({ ...form, which: v })}>
                    <SelectTrigger className="w-48">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="resource">resource kind</SelectItem>
                      <SelectItem value="relationship">relationship kind</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label>Name</Label>
                  <Input
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    placeholder="certificate"
                  />
                </div>
                {form.which === "resource" && (
                  <div className="space-y-1.5">
                    <Label>OSI layer</Label>
                    <Select
                      value={form.layer}
                      onValueChange={(v) => setForm({ ...form, layer: v })}
                    >
                      <SelectTrigger className="w-48">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="infra">infra (physical/org)</SelectItem>
                        <SelectItem value="L3">L3 — network</SelectItem>
                        <SelectItem value="L4">L4 — transport</SelectItem>
                        <SelectItem value="L7">L7 — application</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                )}
                <div className="space-y-1.5">
                  <Label>Description</Label>
                  <Input
                    value={form.description}
                    onChange={(e) => setForm({ ...form, description: e.target.value })}
                  />
                </div>
              </div>
              <DialogFooter>
                <Button variant="outline" onClick={() => setOpen(false)}>
                  Cancel
                </Button>
                <Button onClick={() => create.mutate()} disabled={create.isPending || !form.name}>
                  Register
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <div>
          <div className="mb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground">
            Resource kinds
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {(resourceKinds ?? []).map((k) => (
              <span key={k.id} className="flex items-center gap-1.5" title={k.description}>
                <KindBadge kind={k.name} />
                <Badge variant="secondary" className="font-mono text-[10px]">
                  {k.osi_layer ?? "infra"}
                </Badge>
                {k.built_in ? (
                  <span className="text-xs text-muted-foreground">built-in</span>
                ) : (
                  <span className="text-xs text-muted-foreground">custom</span>
                )}
              </span>
            ))}
          </div>
        </div>
        <div>
          <div className="mb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground">
            Relationship kinds
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {(relKinds ?? []).map((k) => (
              <span key={k.id} className="flex items-center gap-1.5" title={k.description}>
                <Badge variant="outline" className="font-mono text-xs">
                  {k.name}
                </Badge>
                {k.built_in ? (
                  <span className="text-xs text-muted-foreground">built-in</span>
                ) : (
                  <span className="text-xs text-muted-foreground">custom</span>
                )}
              </span>
            ))}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

async function doExport() {
  const docData = await api.get<GraphDocument>("/export");
  const blob = new Blob([JSON.stringify(docData, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `ronce-export-${new Date().toISOString().slice(0, 10)}.json`;
  a.click();
  URL.revokeObjectURL(url);
}

function DataTab({ canWrite }: { canWrite?: boolean }) {
  const qc = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);
  const [skipConflicts, setSkipConflicts] = useState(true);
  const [doc, setDoc] = useState<GraphDocument | null>(null);
  const [report, setReport] = useState<ImportReport | null>(null);

  const validate = useMutation({
    mutationFn: () => api.post<{ data: ImportReport }>("/import/validate", doc),
    onSuccess: (r) => {
      setReport(r.data);
      if (r.data.valid) toast.success("document is valid");
      else toast.error(`validation failed: ${r.data.errors.length} errors`);
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "validation failed"),
  });

  const doImport = useMutation({
    mutationFn: () =>
      api.post<{ data: ImportReport }>(`/import?conflict=${skipConflicts ? "skip" : ""}`, doc),
    onSuccess: (r) => {
      setReport(r.data);
      toast.success(
        `imported ${r.data.resources_created} resources, ${r.data.edges_created} edges` +
          (r.data.skipped ? `, skipped ${r.data.skipped}` : ""),
      );
      qc.invalidateQueries();
    },
    onError: (e) => {
      if (e instanceof ApiError && e.body.details) {
        toast.error(`${e.body.message}: ${JSON.stringify(e.body.details)}`);
      } else {
        toast.error(e instanceof ApiError ? e.body.message : "import failed");
      }
    },
  });

  return (
    <div className="grid max-w-3xl gap-4 md:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Export</CardTitle>
          <CardDescription>
            Versioned JSON document of the full graph: kinds, resources, relationships.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Button onClick={doExport} className="gap-2" variant="outline">
            <Download className="size-4" /> Download export
          </Button>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Import</CardTitle>
          <CardDescription>
            Atomic all-or-nothing restore. On conflict: skip existing IDs, or fail the whole import.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <input
            ref={fileRef}
            type="file"
            accept="application/json"
            className="hidden"
            onChange={(e) => {
              const f = e.target.files?.[0];
              e.target.value = "";
              if (!f) return;
              f.text()
                .then((t) => {
                  setDoc(JSON.parse(t) as GraphDocument);
                  setReport(null);
                })
                .catch(() => toast.error("invalid JSON file"));
            }}
          />
          <Button onClick={() => fileRef.current?.click()} variant="outline" className="gap-2">
            <Upload className="size-4" />
            {doc ? `${doc.resources?.length ?? 0} resources loaded` : "Choose file"}
          </Button>
          {doc && (
            <>
              <div className="flex items-center gap-2">
                <Checkbox
                  id="skip"
                  checked={skipConflicts}
                  onCheckedChange={(v) => setSkipConflicts(v === true)}
                />
                <Label htmlFor="skip" className="text-sm font-normal">
                  skip existing IDs (off = fail on conflict)
                </Label>
              </div>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  onClick={() => validate.mutate()}
                  disabled={!canWrite || validate.isPending}
                >
                  Validate (dry-run)
                </Button>
                <Button
                  onClick={() => doImport.mutate()}
                  disabled={!canWrite || doImport.isPending}
                >
                  {doImport.isPending ? "Importing…" : "Import"}
                </Button>
              </div>
            </>
          )}
          {report && (
            <pre className="max-h-56 overflow-auto rounded-md bg-muted p-3 font-mono text-xs">
              {JSON.stringify(report, null, 2)}
            </pre>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function AuditTab() {
  const [action, setAction] = useState("");
  const [entityType, setEntityType] = useState("");
  const [entityId, setEntityId] = useState("");

  const { data: events } = useQuery({
    queryKey: ["audit", action, entityType, entityId],
    queryFn: async () =>
      (
        await api.get<Page<AuditEvent>>(
          "/audit-events" +
            qs({ action, entity_type: entityType, entity_id: entityId, limit: 200 }),
        )
      ).data,
  });

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Audit log</CardTitle>
        <CardDescription>
          Append-only record of every mutation. Viewer role cannot read this (403) unless the actor
          holds the audit scope.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4 p-0">
        <div className="flex gap-2 px-6">
          <Input
            className="w-44"
            placeholder="Action (e.g. create)"
            value={action}
            onChange={(e) => setAction(e.target.value)}
          />
          <Select
            value={entityType || "__all__"}
            onValueChange={(v) => setEntityType(v === "__all__" ? "" : v)}
          >
            <SelectTrigger className="w-44">
              <SelectValue placeholder="Entity type" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">All types</SelectItem>
              {["resource", "relationship", "user", "api_token", "resource_kind", "graph"].map(
                (t) => (
                  <SelectItem key={t} value={t}>
                    {t}
                  </SelectItem>
                ),
              )}
            </SelectContent>
          </Select>
          <Input
            className="w-64"
            placeholder="Entity ID"
            value={entityId}
            onChange={(e) => setEntityId(e.target.value)}
          />
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-40">Time</TableHead>
              <TableHead className="w-36">Actor</TableHead>
              <TableHead className="w-24">Action</TableHead>
              <TableHead>Entity</TableHead>
              <TableHead>Change</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(events ?? []).map((e) => (
              <TableRow key={e.id}>
                <TableCell className="text-xs text-muted-foreground">
                  {new Date(e.created_at).toLocaleString()}
                </TableCell>
                <TableCell className="text-sm">
                  {e.actor_name}
                  <span className="ml-1 text-xs text-muted-foreground">({e.actor_type})</span>
                </TableCell>
                <TableCell>
                  <Badge variant="outline" className="font-mono text-xs">
                    {e.action}
                  </Badge>
                </TableCell>
                <TableCell className="text-sm">
                  {e.entity_type}
                  {" · "}
                  {e.entity_type === "resource" && e.entity_id !== "-" ? (
                    <Link
                      to="/resources/$id"
                      params={{ id: e.entity_id }}
                      className="font-mono text-xs hover:underline"
                    >
                      {e.entity_id.slice(0, 8)}…
                    </Link>
                  ) : (
                    <span className="font-mono text-xs">
                      {e.entity_id === "-" ? "-" : e.entity_id.slice(0, 8) + "…"}
                    </span>
                  )}
                </TableCell>
                <TableCell className="max-w-96 truncate font-mono text-xs text-muted-foreground">
                  {e.after ? JSON.stringify(e.after).slice(0, 120) : ""}
                </TableCell>
              </TableRow>
            ))}
            {(events ?? []).length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="py-8 text-center text-sm text-muted-foreground">
                  No events.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

function ConfirmAction({
  title,
  actionLabel,
  onConfirm,
}: {
  title: string;
  actionLabel: string;
  onConfirm: () => void;
}) {
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button variant="ghost" size="sm" className="text-destructive">
          {actionLabel}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>This action is recorded in the audit log.</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={onConfirm}
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
          >
            {actionLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
