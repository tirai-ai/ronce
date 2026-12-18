import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, Outlet, useNavigate, useRouterState } from "@tanstack/react-router";
import {
  GitForkIcon,
  Logout01Icon,
  Moon02Icon,
  Search01Icon,
  Sun03Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useTheme } from "next-themes";
import { CommandPalette } from "@/components/command-palette";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { api } from "@/lib/api";
import { useLogout, useMe } from "@/lib/auth";
import { NAV } from "@/lib/nav";
import { cn } from "@/lib/utils";
import type { Dashboard } from "@/lib/types";

function LogoMark() {
  return (
    <span className="flex size-7 items-center justify-center rounded-lg bg-indigo-500/15 text-indigo-500 ring-1 ring-indigo-500/30">
      <HugeiconsIcon icon={GitForkIcon} strokeWidth={2} className="size-4" />
    </span>
  );
}

export function AppShell() {
  const { data: me } = useMe();
  const logout = useLogout();
  const { theme, setTheme } = useTheme();
  const navigate = useNavigate();
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const [cmdOpen, setCmdOpen] = useState(false);
  const nav = NAV.filter((n) => !n.adminOnly || me?.user?.role === "admin");

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdOpen((o) => !o);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const { data: dash } = useQuery({
    queryKey: ["dashboard"],
    queryFn: async () => (await api.get<{ data: Dashboard }>("/dashboard")).data,
    staleTime: 30_000,
  });

  const isActive = (to: string, exact?: boolean) =>
    exact
      ? pathname === to
      : pathname.startsWith(to) || (to === "/inventory" && pathname.startsWith("/resources"));

  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-background text-foreground md:flex-row">
      {/* Mobile top bar */}
      <header className="flex h-14 shrink-0 items-center gap-3 border-b border-border bg-sidebar px-4 md:hidden">
        <Link to="/" className="flex items-center gap-2">
          <LogoMark />
          <span className="text-[15px] font-semibold tracking-tight">ronce</span>
        </Link>
        <nav className="flex flex-1 items-center gap-1 overflow-x-auto">
          {nav.map((n) => (
            <Link
              key={n.to}
              to={n.to}
              className={cn(
                "whitespace-nowrap rounded-md px-2 py-1 text-xs font-medium",
                isActive(n.to, n.exact)
                  ? "bg-indigo-500/10 text-indigo-600 dark:text-indigo-400"
                  : "text-muted-foreground",
              )}
            >
              {n.label}
            </Link>
          ))}
        </nav>
        <Button
          variant="ghost"
          size="icon"
          className="size-8 shrink-0"
          aria-label="Search"
          onClick={() => setCmdOpen(true)}
        >
          <HugeiconsIcon icon={Search01Icon} strokeWidth={2} className="size-4" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="size-8 shrink-0"
          aria-label="Toggle theme"
          onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
        >
          {theme === "dark" ? (
            <HugeiconsIcon icon={Sun03Icon} strokeWidth={2} className="size-4" />
          ) : (
            <HugeiconsIcon icon={Moon02Icon} strokeWidth={2} className="size-4" />
          )}
        </Button>
      </header>

      {/* Sidebar */}
      <aside className="hidden w-60 shrink-0 flex-col border-r border-border bg-sidebar md:flex">
        <div className="flex h-14 items-center justify-between border-b border-border px-4">
          <Link to="/" className="flex items-center gap-2.5">
            <LogoMark />
            <span className="text-[15px] font-semibold tracking-tight">ronce</span>
          </Link>
          <span className="rounded border border-border px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
            v0.1
          </span>
        </div>

        <div className="px-3 pt-3">
          <button
            onClick={() => setCmdOpen(true)}
            className="flex w-full items-center justify-between rounded-lg border border-border bg-card px-2.5 py-1.5 text-xs text-muted-foreground transition hover:border-ring/40"
          >
            <span className="flex items-center gap-2">
              <HugeiconsIcon icon={Search01Icon} strokeWidth={2} className="size-3.5" />
              Quick jump...
            </span>
            <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px]">⌘K</kbd>
          </button>
        </div>

        <nav className="flex-1 space-y-0.5 overflow-y-auto p-3">
          {nav.map((n) => {
            const active = isActive(n.to, n.exact);
            return (
              <Link
                key={n.to}
                to={n.to}
                className={cn(
                  "flex items-center justify-between rounded-lg px-3 py-2 text-sm font-medium transition",
                  active
                    ? "bg-indigo-500/10 text-indigo-600 ring-1 ring-indigo-500/20 dark:text-indigo-400"
                    : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                )}
              >
                <span className="flex items-center gap-2.5">
                  <HugeiconsIcon icon={n.icon} strokeWidth={2} className="size-4" />
                  {n.label}
                </span>
                {n.to === "/inventory" && (dash?.total ?? 0) > 0 && (
                  <span className="font-mono text-[11px] text-muted-foreground">{dash?.total}</span>
                )}
              </Link>
            );
          })}
        </nav>

        <div className="flex items-center gap-1 border-t border-border p-3">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button className="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition hover:bg-accent/60">
                <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-indigo-500/15 text-xs font-semibold text-indigo-500 ring-1 ring-indigo-500/25">
                  {me?.user?.username?.slice(0, 2).toUpperCase() ?? "?"}
                </span>
                <span className="min-w-0 leading-tight">
                  <span className="block truncate text-xs font-medium">{me?.user?.username}</span>
                  <span className="block truncate text-[11px] text-muted-foreground">
                    role: {me?.user?.role}
                  </span>
                </span>
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent side="top" align="start" className="w-48">
              <DropdownMenuItem onSelect={() => navigate({ to: "/settings" })}>
                Change password
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => logout.mutate()}>
                <HugeiconsIcon icon={Logout01Icon} strokeWidth={2} className="size-4" /> Log out
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button
            variant="ghost"
            size="icon"
            className="size-8"
            aria-label="Toggle theme"
            onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
          >
            {theme === "dark" ? (
              <HugeiconsIcon icon={Sun03Icon} strokeWidth={2} className="size-4" />
            ) : (
              <HugeiconsIcon icon={Moon02Icon} strokeWidth={2} className="size-4" />
            )}
          </Button>
        </div>
      </aside>

      <main className="min-w-0 flex-1 overflow-auto">
        <Outlet />
      </main>

      <CommandPalette open={cmdOpen} onOpenChange={setCmdOpen} />
    </div>
  );
}
