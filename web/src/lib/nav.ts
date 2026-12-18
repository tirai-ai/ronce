import {
  BookOpen,
  Boxes,
  LayoutDashboard,
  Network,
  ScrollText,
  Settings,
  Zap,
  type LucideIcon,
} from "lucide-react";

export const NAV: {
  to: string;
  label: string;
  icon: LucideIcon;
  exact?: boolean;
  adminOnly?: boolean;
}[] = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard, exact: true },
  { to: "/inventory", label: "Inventory", icon: Boxes },
  { to: "/topology", label: "Topology", icon: Network },
  { to: "/impact", label: "Impact", icon: Zap },
  { to: "/glossary", label: "Glossary", icon: BookOpen },
  { to: "/audit", label: "Audit", icon: ScrollText, adminOnly: true },
  { to: "/settings", label: "Settings", icon: Settings },
];
