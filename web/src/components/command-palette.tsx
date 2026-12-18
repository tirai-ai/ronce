import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { NetworkIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { KindBadge } from "@/components/badges";
import {
  CommandDialog,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
} from "@/components/ui/command";
import { api, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { NAV } from "@/lib/nav";
import type { Page, Resource } from "@/lib/types";

declare module "@tanstack/react-router" {
  interface HistoryState {
    topologyFocus?: number;
  }
}

// Prefer the address matching the query when a resource has multiple IPs.
function ipOf(r: Resource, query: string): string | null {
  const properties = r.properties ?? {};
  const addresses = new Set<string>();
  for (const key of ["private_ip", "public_ip", "vip", "ip_address", "ip", "address", "cidr"]) {
    const value = properties[key];
    if (typeof value === "string" && value) addresses.add(value);
  }
  for (const value of Object.values(properties)) {
    const address = String(value);
    if (/^\d{1,3}(\.\d{1,3}){3}(\/\d{1,2})?$/.test(address)) addresses.add(address);
  }
  const candidates = [...addresses];
  const matching = candidates.find((address) =>
    address.toLowerCase().includes(query.toLowerCase()),
  );
  return matching ?? candidates[0] ?? null;
}

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const navigate = useNavigate();
  const { data: me } = useMe();
  const [q, setQ] = useState("");
  const [dq, setDq] = useState("");

  useEffect(() => {
    const t = setTimeout(() => setDq(q.trim()), 200);
    return () => clearTimeout(t);
  }, [q]);

  useEffect(() => {
    if (!open) {
      setQ("");
      setDq("");
    }
  }, [open]);

  const { data, isFetching } = useQuery({
    queryKey: ["palette-resources", dq],
    queryFn: async () =>
      (await api.get<Page<Resource>>("/resources" + qs({ q: dq, limit: 8 }))).data,
    enabled: open && dq !== "",
    placeholderData: keepPreviousData,
  });
  const results = data ?? [];

  const select = (fn: () => void) => () => {
    fn();
    onOpenChange(false);
  };

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Command center"
      description="Search resources or jump to a page"
      className="top-[15%] translate-y-0 sm:max-w-xl"
      shouldFilter={false}
    >
      <CommandInput
        placeholder="Search resources or IP addresses…"
        value={q}
        onValueChange={setQ}
        loading={isFetching}
      />
      <CommandList>
        {dq === "" ? (
          <CommandGroup heading="Jump to">
            {NAV.filter((n) => !n.adminOnly || me?.user?.role === "admin").map((n) => (
              <CommandItem
                key={n.to}
                value={`nav:${n.to}`}
                onSelect={select(() => navigate({ to: n.to }))}
              >
                <HugeiconsIcon icon={n.icon} strokeWidth={2} className="size-4" />
                {n.label}
              </CommandItem>
            ))}
          </CommandGroup>
        ) : (
          <>
            <CommandGroup heading="Resources">
              {results.map((r) => {
                const ip = ipOf(r, dq);
                return (
                  <CommandItem
                    key={r.id}
                    value={`res:${r.id}`}
                    onSelect={select(() =>
                      navigate({
                        to: "/topology",
                        search: { root: r.id, sel: r.id },
                        state: { topologyFocus: Date.now() },
                      }),
                    )}
                  >
                    <span className="truncate font-medium">{r.name}</span>
                    <KindBadge kind={r.kind} />
                    <span className="ml-auto truncate font-mono text-[11px] text-muted-foreground">
                      {[ip, r.environment || r.status].filter(Boolean).join(" · ")}
                    </span>
                  </CommandItem>
                );
              })}
              {isFetching && (
                <div className="px-2 py-3 text-xs text-muted-foreground">Searching…</div>
              )}
              {!isFetching && results.length === 0 && (
                <div className="px-2 py-3 text-xs text-muted-foreground">
                  No resources match “{dq}”.
                </div>
              )}
            </CommandGroup>
            <CommandGroup heading="Actions">
              <CommandItem
                value="goto:topology"
                onSelect={select(() =>
                  navigate({
                    to: "/topology",
                    search: results[0] ? { root: results[0].id, sel: results[0].id } : {},
                    state: { topologyFocus: Date.now() },
                  }),
                )}
              >
                <HugeiconsIcon icon={NetworkIcon} strokeWidth={2} className="size-4" />
                Show “{dq}” in Topology
                <CommandShortcut>↵</CommandShortcut>
              </CommandItem>
            </CommandGroup>
          </>
        )}
      </CommandList>
    </CommandDialog>
  );
}
