import { useEffect, useState } from "react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Moon02Icon, Sun03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useTheme } from "next-themes";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api";
import { useAuthProviders, useLogin, useSetupRequired } from "@/lib/auth";

// OAuth callback failures land on /login?error=<code>; keep the mapping
// terse — details stay in the server audit log.
const OAUTH_ERRORS: Record<string, string> = {
  oauth_denied: "sign-in was denied at the provider",
  oauth_state: "sign-in session expired — try again",
  oauth_exchange: "provider sign-in failed",
  oauth_provider: "unknown sign-in provider",
  oauth_email_unverified: "provider email is not verified",
  oauth_domain: "your email domain is not allowed",
  forbidden: "account is disabled",
  rate_limited: "too many attempts — try later",
};

export function LoginPage() {
  const navigate = useNavigate();
  const login = useLogin();
  const { data: setupState, isLoading } = useSetupRequired();
  const { data: providers } = useAuthProviders();
  const { error } = useSearch({ from: "/login" });
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");

  useEffect(() => {
    if (setupState?.required) navigate({ to: "/setup" });
  }, [setupState, navigate]);

  useEffect(() => {
    if (error) {
      toast.error(OAUTH_ERRORS[error] ?? "sign-in failed");
      navigate({ to: "/login", replace: true });
    }
  }, [error, navigate]);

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
      {isLoading || setupState?.required ? (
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
            {(providers ?? []).length > 0 && (
              <div className="mt-4 space-y-3">
                <div className="flex items-center gap-3 text-xs text-muted-foreground">
                  <span className="h-px flex-1 bg-border" />
                  or
                  <span className="h-px flex-1 bg-border" />
                </div>
                {(providers ?? []).map((p) => (
                  <Button key={p.id} variant="outline" className="w-full" asChild>
                    <a href={`/api/v1/auth/oauth/${p.id}`}>Continue with {p.name}</a>
                  </Button>
                ))}
              </div>
            )}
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
  const { data: setupState } = useSetupRequired();
  return (
    <div className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-background p-6 text-foreground">
      <div className="pointer-events-none absolute inset-0 [background:radial-gradient(125%_125%_at_50%_10%,#fff_40%,#a5b4fc_100%)] dark:[background:radial-gradient(125%_125%_at_50%_10%,#000_40%,#63e_100%)]" />
      <div className="relative z-10 w-full max-w-sm space-y-6">
        <div className="flex items-center justify-between">
          <Link to="/login" className="flex items-center gap-2">
            <img src="/logo.png" alt="ronce" className="size-10 dark:hidden" />
            <img src="/logo-dark.png" alt="" aria-hidden className="hidden size-10 dark:block" />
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

        {mode === "login" && setupState?.required === true && (
          <div className="grid grid-cols-2 rounded-xl border border-border bg-muted/80 p-1 text-xs font-medium">
            <Link
              to="/login"
              className="rounded-lg bg-card py-1.5 text-center shadow-sm transition"
            >
              Sign in
            </Link>
            <Link
              to="/setup"
              className="rounded-lg py-1.5 text-center text-muted-foreground transition"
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
