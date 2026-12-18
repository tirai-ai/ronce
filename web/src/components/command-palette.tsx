import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Search01Icon } from "@hugeicons/core-free-icons";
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

// ipOf surfaces the resource's address (ip_address/cidr/…) so IP matches are
// inspectable in the result row, not just its hostname-style name.
function ipOf(r: Resource): string | null {
  const p = r.properties ?? {};
  for (const k of ["ip_address", "ip", "address", "cidr"]) {
    if (p[k] != null) return String(p[k]);
  }
  for (const v of Object.values(p)) {
    const s = String(v);
    if (/^\d{1,3}(\.\d{1,3}){3}(\/\d{1,2})?$/.test(s)) return s;
  }
  return null;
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
        placeholder="Search resources…"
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
                const ip = ipOf(r);
                return (
                  <CommandItem
                    key={r.id}
                    value={`res:${r.id}`}
                    onSelect={select(() =>
                      navigate({ to: "/resources/$id", params: { id: r.id } }),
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
                value="goto:inventory"
                onSelect={select(() => navigate({ to: "/inventory", search: { q: dq } }))}
              >
                <HugeiconsIcon icon={Search01Icon} strokeWidth={2} className="size-4" />
                Search “{dq}” in Inventory
                <CommandShortcut>↵</CommandShortcut>
              </CommandItem>
            </CommandGroup>
          </>
        )}
      </CommandList>
    </CommandDialog>
  );
}
