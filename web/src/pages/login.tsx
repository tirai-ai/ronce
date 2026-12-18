import { useEffect, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { GitForkIcon, Moon02Icon, Sun03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useTheme } from "next-themes";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api";
import { useLogin, useSetupRequired } from "@/lib/auth";
import { cn } from "@/lib/utils";

export function LoginPage() {
  const navigate = useNavigate();
  const login = useLogin();
  const { data: setupRequired, isLoading } = useSetupRequired();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");

  useEffect(() => {
    if (setupRequired) navigate({ to: "/setup" });
  }, [setupRequired, navigate]);

  const submit = (e: React.FormEvent) => {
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

  return (
    <CenteredShell mode="login">
      {isLoading || setupRequired ? (
        <p className="text-center text-sm text-muted-foreground">Loading…</p>
      ) : (
        <Card className="w-full rounded-2xl shadow-xl">
          <CardHeader>
            <CardTitle className="text-lg tracking-tight">Sign in</CardTitle>
            <CardDescription className="text-xs">
              Local credentials for this deployment.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={submit} className="space-y-4">
              <div className="space-y-1.5">
                <Label htmlFor="username" className="text-xs text-muted-foreground">
                  Username
                </Label>
                <Input
                  id="username"
                  autoFocus
                  autoComplete="username"
                  placeholder="admin"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  required
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="password" className="text-xs text-muted-foreground">
                  Password
                </Label>
                <Input
                  id="password"
                  type="password"
                  autoComplete="current-password"
                  placeholder="••••••••••••"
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
      )}
    </CenteredShell>
  );
}

export function CenteredShell({
  children,
  mode,
}: {
  children: React.ReactNode;
  mode: "login" | "setup";
}) {
  const { theme, setTheme } = useTheme();
  const { data: setupRequired } = useSetupRequired();
  return (
    <div className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-background p-6 text-foreground">
      <div className="pointer-events-none absolute -top-40 left-1/2 h-96 w-[600px] -translate-x-1/2 rounded-full bg-indigo-500/15 blur-3xl" />
      <div className="relative z-10 w-full max-w-sm space-y-6">
        <div className="flex items-center justify-between">
          <Link to="/login" className="flex items-center gap-2.5">
            <span className="flex size-8 items-center justify-center rounded-xl bg-indigo-500/15 text-indigo-500 ring-1 ring-indigo-500/30">
              <HugeiconsIcon icon={GitForkIcon} strokeWidth={2} className="size-4" />
            </span>
            <span className="text-lg font-semibold tracking-tight">ronce</span>
          </Link>
          <Button
            variant="outline"
            size="sm"
            className="h-7 gap-1.5 px-2.5 text-xs text-muted-foreground"
            onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
          >
            {theme === "dark" ? (
              <HugeiconsIcon icon={Sun03Icon} strokeWidth={2} className="size-3.5" />
            ) : (
              <HugeiconsIcon icon={Moon02Icon} strokeWidth={2} className="size-3.5" />
            )}
            Theme
          </Button>
        </div>

        {setupRequired === true && (
          <div className="grid grid-cols-2 rounded-xl border border-border bg-muted/80 p-1 text-xs font-medium">
            <Link
              to="/login"
              className={cn(
                "rounded-lg py-1.5 text-center transition",
                mode === "login" ? "bg-card shadow-sm" : "text-muted-foreground",
              )}
            >
              Sign in
            </Link>
            <Link
              to="/setup"
              className={cn(
                "rounded-lg py-1.5 text-center transition",
                mode === "setup" ? "bg-card shadow-sm" : "text-muted-foreground",
              )}
            >
              First-run setup
            </Link>
          </div>
        )}

        {children}
      </div>
    </div>
  );
}
