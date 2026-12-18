import { Boxes, LayoutDashboard, Network, Settings, Zap, type LucideIcon } from "lucide-react";

export const NAV: { to: string; label: string; icon: LucideIcon; exact?: boolean }[] = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard, exact: true },
  { to: "/inventory", label: "Inventory", icon: Boxes },
  { to: "/topology", label: "Topology", icon: Network },
  { to: "/impact", label: "Impact", icon: Zap },
  { to: "/settings", label: "Settings", icon: Settings },
];
