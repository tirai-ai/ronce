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
