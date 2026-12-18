import { useEffect, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api, ApiError } from "@/lib/api";
import { useSetupRequired } from "@/lib/auth";
import type { User } from "@/lib/types";
import { CenteredShell } from "./login";
import { useMutation, useQueryClient } from "@tanstack/react-query";

export function SetupPage() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data: setupState, isLoading } = useSetupRequired();
  const [secret, setSecret] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [seedDemo, setSeedDemo] = useState(true);

  useEffect(() => {
    if (setupState?.required === false) navigate({ to: "/login" });
  }, [setupState, navigate]);

  const setup = useMutation({
    mutationFn: () =>
      api.post<{ data: { user: User } }>("/auth/setup", {
        secret,
        username,
        password,
        seed_demo: seedDemo,
      }),
    onSuccess: () => {
      qc.clear();
      navigate({ to: "/" });
    },
    onError: (err) => {
      toast.error(err instanceof ApiError ? err.body.message : "setup failed");
    },
  });

  if (isLoading)
    return (
      <CenteredShell mode="setup">
        <p className="text-center text-sm text-muted-foreground">Loading…</p>
      </CenteredShell>
    );
  if (setupState?.required === false)
    return (
      <CenteredShell mode="setup">
        <p className="text-center text-sm text-muted-foreground">Redirecting…</p>
      </CenteredShell>
    );

  return (
    <CenteredShell mode="setup">
      <Card className="w-full rounded-2xl shadow-xl">
        <CardHeader>
          <CardTitle className="text-lg tracking-tight">First-run setup</CardTitle>
          <CardDescription className="text-xs">
            Create the initial admin account. Requires the one-time bootstrap secret configured on
            the server.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              setup.mutate();
            }}
          >
            <div className="space-y-1.5">
              <Label htmlFor="secret">Bootstrap secret</Label>
              <Input
                id="secret"
                type="password"
                autoFocus
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="username">Admin username</Label>
              <Input
                id="username"
                autoComplete="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password">Password (min 10 chars)</Label>
              <Input
                id="password"
                type="password"
                autoComplete="new-password"
                minLength={10}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
              />
            </div>
            {setupState?.seed_available && (
              <div className="flex items-center gap-2">
                <Checkbox
                  id="seed"
                  checked={seedDemo}
                  onCheckedChange={(v) => setSeedDemo(v === true)}
                />
                <Label htmlFor="seed" className="text-sm font-normal">
                  Import demo topology (sample infra→app graph)
                </Label>
              </div>
            )}
            <Button type="submit" className="w-full" disabled={setup.isPending}>
              {setup.isPending ? "Creating…" : "Create admin"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </CenteredShell>
  );
}
