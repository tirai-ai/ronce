import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, Outlet, useNavigate, useRouterState } from "@tanstack/react-router";
import {
  Logout01Icon,
  Moon02Icon,
  PanelLeftCloseIcon,
  PanelLeftOpenIcon,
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
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import { useLogout, useMe } from "@/lib/auth";
import { NAV } from "@/lib/nav";
import { cn } from "@/lib/utils";
import type { Dashboard } from "@/lib/types";

function LogoMark() {
  return (
    <>
      <img src="/logo.png" alt="ronce" className="size-8 dark:hidden" />
      <img src="/logo-dark.png" alt="" aria-hidden className="hidden size-8 dark:block" />
    </>
  );
}

export function AppShell() {
  const { data: me } = useMe();
  const logout = useLogout();
  const { theme, setTheme } = useTheme();
  const navigate = useNavigate();
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const [cmdOpen, setCmdOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(
    () => localStorage.getItem("ronce.sidebar") === "collapsed",
  );
  useEffect(() => {
    localStorage.setItem("ronce.sidebar", collapsed ? "collapsed" : "expanded");
  }, [collapsed]);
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

  const { data: version } = useQuery({
    queryKey: ["version"],
    queryFn: async () => (await api.get<{ version: string }>("/version")).version,
    staleTime: Infinity,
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
      <aside
        className={cn(
          "hidden shrink-0 flex-col border-r border-border bg-sidebar md:flex",
          collapsed ? "w-16" : "w-60",
        )}
      >
        <div
          className={cn(
            "flex h-14 items-center border-b border-border",
            collapsed ? "justify-center px-2" : "justify-between px-4",
          )}
        >
          <Link to="/" className="flex items-center gap-2">
            <LogoMark />
            {!collapsed && (
              <span className="text-[15px] font-semibold tracking-tight">ronce</span>
            )}
          </Link>
          {!collapsed && (
            <div className="flex items-center gap-1">
              {version && (
                <span className="rounded border border-border px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                  v{version}
                </span>
              )}
              <Button
                variant="ghost"
                size="icon"
                className="size-7"
                aria-label="Collapse sidebar"
                onClick={() => setCollapsed(true)}
              >
                <HugeiconsIcon
                  icon={PanelLeftOpenIcon}
                  strokeWidth={2}
                  className="size-4"
                />
              </Button>
            </div>
          )}
        </div>

        <div className={cn(collapsed ? "flex flex-col items-center gap-1 px-2 pt-3" : "px-3 pt-3")}>
          {collapsed && (
            <Button
              variant="ghost"
              size="icon"
              className="size-9"
              aria-label="Expand sidebar"
              onClick={() => setCollapsed(false)}
            >
              <HugeiconsIcon icon={PanelLeftCloseIcon} strokeWidth={2} className="size-4" />
            </Button>
          )}
          <button
            onClick={() => setCmdOpen(true)}
            aria-label="Search"
            className={cn(
              "flex items-center rounded-lg border border-border bg-card text-muted-foreground transition hover:border-ring/40",
              collapsed
                ? "size-9 justify-center"
                : "w-full justify-between px-2.5 py-1.5 text-xs",
            )}
          >
            <span className="flex items-center gap-2">
              <HugeiconsIcon icon={Search01Icon} strokeWidth={2} className="size-3.5" />
              {!collapsed && "Quick jump..."}
            </span>
            {!collapsed && (
              <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px]">⌘K</kbd>
            )}
          </button>
        </div>

        <nav
          className={cn(
            "flex-1 space-y-0.5 overflow-y-auto",
            collapsed ? "flex flex-col items-center p-2" : "p-3",
          )}
        >
          {nav.map((n) => {
            const active = isActive(n.to, n.exact);
            const linkCls = cn(
              "rounded-lg transition",
              collapsed
                ? "flex size-9 items-center justify-center"
                : "flex items-center justify-between px-3 py-2 text-sm font-medium",
              active
                ? "bg-indigo-500/10 text-indigo-600 ring-1 ring-indigo-500/20 dark:text-indigo-400"
                : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
            );
            const icon = <HugeiconsIcon icon={n.icon} strokeWidth={2} className="size-4" />;
            return collapsed ? (
              <Tooltip key={n.to}>
                <TooltipTrigger asChild>
                  <Link to={n.to} className={linkCls} aria-label={n.label}>
                    {icon}
                  </Link>
                </TooltipTrigger>
                <TooltipContent side="right">{n.label}</TooltipContent>
              </Tooltip>
            ) : (
              <Link key={n.to} to={n.to} className={linkCls}>
                <span className="flex items-center gap-2.5">
                  {icon}
                  {n.label}
                </span>
                {n.to === "/inventory" && (dash?.total ?? 0) > 0 && (
                  <span className="font-mono text-[11px] text-muted-foreground">
                    {dash?.total}
                  </span>
                )}
              </Link>
            );
          })}
        </nav>

        <div
          className={cn(
            "flex items-center border-t border-border p-3",
            collapsed ? "flex-col gap-1" : "gap-1",
          )}
        >
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                className={cn(
                  "flex items-center rounded-md text-left transition hover:bg-accent/60",
                  collapsed
                    ? "justify-center p-1"
                    : "min-w-0 flex-1 gap-2.5 px-2 py-1.5",
                )}
              >
                <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-indigo-500/15 text-xs font-semibold text-indigo-500 ring-1 ring-indigo-500/25">
                  {me?.user?.username?.slice(0, 2).toUpperCase() ?? "?"}
                </span>
                {!collapsed && (
                  <span className="min-w-0 leading-tight">
                    <span className="block truncate text-xs font-medium">{me?.user?.username}</span>
                    <span className="block truncate text-[11px] text-muted-foreground">
                      role: {me?.user?.role}
                    </span>
                  </span>
                )}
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
