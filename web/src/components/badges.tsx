import {
  ApiIcon,
  AppWindowIcon,
  ArchiveIcon,
  BalanceScaleIcon,
  BoxesIcon,
  Building03Icon,
  Cabinet01Icon,
  Certificate01Icon,
  CloudServerIcon,
  ComputerIcon,
  ContainerIcon,
  CubeIcon,
  DatabaseIcon,
  EthernetPortIcon,
  FirewallIcon,
  GlobeIcon,
  InternetIcon,
  MapsIcon,
  NetworkIcon,
  RouterIcon,
  ServerStack01Icon,
  ServiceIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon, type IconSvgElement } from "@hugeicons/react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

const statusStyles: Record<string, string> = {
  active: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400 border-emerald-500/30",
  planned: "bg-blue-500/15 text-blue-700 dark:text-blue-400 border-blue-500/30",
  retired: "bg-zinc-500/15 text-zinc-600 dark:text-zinc-400 border-zinc-500/30",
  unknown: "bg-amber-500/15 text-amber-700 dark:text-amber-400 border-amber-500/30",
};

export function StatusBadge({ status }: { status: string }) {
  return (
    <Badge variant="outline" className={cn("capitalize", statusStyles[status])}>
      {status || "unknown"}
    </Badge>
  );
}

const kindColors: Record<string, string> = {
  provider: "bg-violet-500/15 text-violet-700 dark:text-violet-400",
  region: "bg-violet-500/10 text-violet-600 dark:text-violet-300",
  site: "bg-fuchsia-500/15 text-fuchsia-700 dark:text-fuchsia-400",
  network: "bg-sky-500/15 text-sky-700 dark:text-sky-400",
  subnet: "bg-sky-500/10 text-sky-600 dark:text-sky-300",
  server: "bg-blue-500/15 text-blue-700 dark:text-blue-400",
  vm: "bg-cyan-500/15 text-cyan-700 dark:text-cyan-400",
  cluster: "bg-indigo-500/15 text-indigo-700 dark:text-indigo-400",
  container: "bg-teal-500/15 text-teal-700 dark:text-teal-400",
  application: "bg-green-500/15 text-green-700 dark:text-green-400",
  service: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
  database: "bg-orange-500/15 text-orange-700 dark:text-orange-400",
  load_balancer: "bg-rose-500/15 text-rose-700 dark:text-rose-400",
  dns_record: "bg-pink-500/15 text-pink-700 dark:text-pink-400",
  storage: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  backup: "bg-lime-500/15 text-lime-700 dark:text-lime-400",
  firewall: "bg-red-500/15 text-red-700 dark:text-red-400",
};

export function KindBadge({ kind }: { kind: string }) {
  return (
    <Badge variant="secondary" className={cn("font-mono text-xs", kindColors[kind])}>
      {kind}
    </Badge>
  );
}

// Kind → glyph, tinted with the kindTones hues. Unmapped kinds fall back
// to a generic cube.
const kindIcons: Record<string, IconSvgElement> = {
  provider: CloudServerIcon,
  region: MapsIcon,
  site: Building03Icon,
  network: NetworkIcon,
  subnet: RouterIcon,
  server: ServerStack01Icon,
  vm: ComputerIcon,
  cluster: BoxesIcon,
  container: ContainerIcon,
  storage: Cabinet01Icon,
  backup: ArchiveIcon,
  ip_address: InternetIcon,
  load_balancer: BalanceScaleIcon,
  firewall: FirewallIcon,
  port_listener: EthernetPortIcon,
  application: AppWindowIcon,
  service: ServiceIcon,
  database: DatabaseIcon,
  dns_record: GlobeIcon,
  certificate: Certificate01Icon,
  api_endpoint: ApiIcon,
};

export function KindIcon({ kind, className }: { kind: string; className?: string }) {
  return (
    <HugeiconsIcon
      icon={kindIcons[kind] ?? CubeIcon}
      strokeWidth={2}
      className={cn("size-3.5", kindTones[kind]?.text ?? "text-muted-foreground", className)}
    />
  );
}

// Same hues as kindColors, exposed for charts/bars (mono text + filled bar).
export const kindTones: Record<string, { text: string; bar: string }> = {
  provider: { text: "text-violet-500", bar: "bg-violet-500/80" },
  region: { text: "text-violet-400", bar: "bg-violet-400/80" },
  site: { text: "text-fuchsia-500", bar: "bg-fuchsia-500/80" },
  network: { text: "text-sky-500", bar: "bg-sky-500/80" },
  subnet: { text: "text-sky-400", bar: "bg-sky-400/80" },
  server: { text: "text-blue-500", bar: "bg-blue-500/80" },
  vm: { text: "text-cyan-500", bar: "bg-cyan-500/80" },
  cluster: { text: "text-indigo-500", bar: "bg-indigo-500/80" },
  container: { text: "text-teal-500", bar: "bg-teal-500/80" },
  application: { text: "text-green-500", bar: "bg-green-500/80" },
  service: { text: "text-emerald-500", bar: "bg-emerald-500/80" },
  database: { text: "text-orange-500", bar: "bg-orange-500/80" },
  load_balancer: { text: "text-rose-500", bar: "bg-rose-500/80" },
  dns_record: { text: "text-pink-500", bar: "bg-pink-500/80" },
  storage: { text: "text-amber-500", bar: "bg-amber-500/80" },
  backup: { text: "text-lime-500", bar: "bg-lime-500/80" },
  firewall: { text: "text-red-500", bar: "bg-red-500/80" },
};
