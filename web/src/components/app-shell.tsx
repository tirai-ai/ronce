import { Link, Outlet, useNavigate } from "@tanstack/react-router";
import {
  Boxes,
  GitBranch,
  LayoutDashboard,
  LogOut,
  Moon,
  Network,
  Settings,
  Sun,
  Zap,
} from "lucide-react";
import { useTheme } from "next-themes";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Separator } from "@/components/ui/separator";
import { useLogout, useMe } from "@/lib/auth";
import { cn } from "@/lib/utils";

const NAV = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard, exact: true },
  { to: "/inventory", label: "Inventory", icon: Boxes },
  { to: "/topology", label: "Topology", icon: Network },
  { to: "/impact", label: "Impact", icon: Zap },
  { to: "/settings", label: "Settings", icon: Settings },
] as const;

export function AppShell() {
  const { data: me } = useMe();
  const logout = useLogout();
  const { theme, setTheme } = useTheme();
  const navigate = useNavigate();

  return (
    <div className="flex min-h-screen bg-background text-foreground">
      <aside className="flex w-56 shrink-0 flex-col border-r border-border">
        <div className="flex h-14 items-center gap-2 px-4">
          <GitBranch className="size-5 text-primary" />
          <span className="text-base font-semibold tracking-tight">ronce</span>
        </div>
        <Separator />
        <nav className="flex-1 space-y-0.5 p-2">
          {NAV.map((n) => (
            <Link
              key={n.to}
              to={n.to}
              // @ts-expect-error exact matching for index route
              activeOptions={{ exact: n.exact }}
              activeProps={{ className: "bg-accent text-accent-foreground" }}
              className={cn(
                "flex items-center gap-2.5 rounded-md px-3 py-2 text-sm font-medium",
                "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
              )}
            >
              <n.icon className="size-4" />
              {n.label}
            </Link>
          ))}
        </nav>
        <Separator />
        <div className="flex items-center justify-between gap-2 p-3">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="sm" className="gap-2 px-2">
                <span className="flex size-6 items-center justify-center rounded-full bg-primary/15 text-xs font-semibold text-primary">
                  {me?.user?.username?.slice(0, 2).toUpperCase() ?? "?"}
                </span>
                <span className="max-w-24 truncate text-sm">{me?.user?.username}</span>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent side="top" align="start" className="w-48">
              <DropdownMenuItem disabled className="text-xs text-muted-foreground">
                role: {me?.user?.role}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => navigate({ to: "/settings" })}>
                Change password
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => logout.mutate()}>
                <LogOut className="size-4" /> Log out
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
            {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
          </Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-auto p-6">
        <Outlet />
      </main>
    </div>
  );
}
