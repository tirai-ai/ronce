import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { KindBadge } from "@/components/badges";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
} from "@/components/ui/command";
import { api, qs } from "@/lib/api";
import { NAV } from "@/lib/nav";
import type { Page, Resource } from "@/lib/types";

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const navigate = useNavigate();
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
            {NAV.map((n) => (
              <CommandItem
                key={n.to}
                value={`nav:${n.to}`}
                onSelect={select(() => navigate({ to: n.to }))}
              >
                <n.icon className="size-4" />
                {n.label}
              </CommandItem>
            ))}
          </CommandGroup>
        ) : (
          <>
            <CommandGroup heading="Resources">
              {results.map((r) => (
                <CommandItem
                  key={r.id}
                  value={`res:${r.id}`}
                  onSelect={select(() => navigate({ to: "/resources/$id", params: { id: r.id } }))}
                >
                  <span className="truncate font-medium">{r.name}</span>
                  <KindBadge kind={r.kind} />
                  <span className="ml-auto truncate font-mono text-[11px] text-muted-foreground">
                    {r.environment || r.status}
                  </span>
                </CommandItem>
              ))}
              {isFetching && results.length === 0 && (
                <div className="px-2 py-3 text-xs text-muted-foreground">Searching…</div>
              )}
            </CommandGroup>
            <CommandGroup heading="Actions">
              <CommandItem
                value="goto:inventory"
                onSelect={select(() => navigate({ to: "/inventory", search: { q: dq } }))}
              >
                <Search className="size-4" />
                Search “{dq}” in Inventory
                <CommandShortcut>↵</CommandShortcut>
              </CommandItem>
            </CommandGroup>
            {!isFetching && results.length === 0 && (
              <CommandEmpty>No resources match “{dq}”.</CommandEmpty>
            )}
          </>
        )}
      </CommandList>
    </CommandDialog>
  );
}
