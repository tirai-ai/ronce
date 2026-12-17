import { useEffect, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { GitBranch } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api";
import { useLogin, useSetupRequired } from "@/lib/auth";

export function LoginPage() {
  const navigate = useNavigate();
  const login = useLogin();
  const { data: setupRequired, isLoading } = useSetupRequired();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");

  useEffect(() => {
    if (setupRequired) navigate({ to: "/setup" });
  }, [setupRequired, navigate]);

  const submit = (e: React.SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    login.mutate(
      { username, password },
      {
        onSuccess: () => navigate({ to: "/" }),
        onError: (err) => {
          toast.error(err instanceof ApiError ? err.body.message : "login failed");
        },
      },
    );
  };

  if (isLoading || setupRequired) {
    return <CenteredShell>Loading…</CenteredShell>;
  }

  return (
    <CenteredShell>
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle>Sign in</CardTitle>
          <CardDescription>Local credentials for this deployment.</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="username">Username</Label>
              <Input
                id="username"
                autoFocus
                autoComplete="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password">Password</Label>
              <Input
                id="password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
              />
            </div>
            <Button type="submit" className="w-full" disabled={login.isPending}>
              {login.isPending ? "Signing in…" : "Sign in"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </CenteredShell>
  );
}

export function CenteredShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-6 bg-background p-6 text-foreground">
      <div className="flex items-center gap-2 text-xl font-semibold tracking-tight">
        <GitBranch className="size-6 text-primary" /> ronce
      </div>
      {children}
    </div>
  );
}
