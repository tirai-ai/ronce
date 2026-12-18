import {
  BookOpen01Icon,
  BoxesIcon,
  LayoutDashboardIcon,
  LogsIcon,
  NetworkIcon,
  Settings02Icon,
  ZapIcon,
} from "@hugeicons/core-free-icons";
import type { IconSvgElement } from "@hugeicons/react";

export const NAV: {
  to: string;
  label: string;
  icon: IconSvgElement;
  exact?: boolean;
  adminOnly?: boolean;
}[] = [
  { to: "/", label: "Dashboard", icon: LayoutDashboardIcon, exact: true },
  { to: "/inventory", label: "Inventory", icon: BoxesIcon },
  { to: "/topology", label: "Topology", icon: NetworkIcon },
  { to: "/impact", label: "Impact", icon: ZapIcon },
  { to: "/glossary", label: "Glossary", icon: BookOpen01Icon },
  { to: "/audit", label: "Audit", icon: LogsIcon, adminOnly: true },
  { to: "/settings", label: "Settings", icon: Settings02Icon },
];
