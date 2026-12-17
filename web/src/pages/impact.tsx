import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Zap } from "lucide-react";
import { KindBadge, StatusBadge } from "@/components/badges";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { api, qs } from "@/lib/api";
import type { AnalysisResult, Page, Resource } from "@/lib/types";

export function ImpactPage() {
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Resource | null>(null);
  const [depth, setDepth] = useState(5);
  const [includeContains, setIncludeContains] = useState(false);

  const { data: candidates } = useQuery({
    queryKey: ["impact-candidates", query],
    queryFn: async () =>
      (await api.get<Page<Resource>>("/resources" + qs({ q: query, limit: 20 }))).data,
  });

  const { data: impact, isFetching } = useQuery({
    queryKey: ["blast-radius", selected?.id, depth, includeContains],
    queryFn: async () =>
      (
        await api.get<{ data: AnalysisResult }>(
          `/resources/${selected!.id}/blast-radius` +
            qs({ depth, include_contains: includeContains }),
        )
      ).data,
    enabled: !!selected,
  });

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Impact analysis</h1>
        <p className="text-sm text-muted-foreground">
          Potential impact, not predicted outage — redundancy and failover are not modeled.
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <div className="relative w-80">
          <Input
            placeholder="Pick a resource…"
            value={selected ? selected.name : query}
            onChange={(e) => {
              setSelected(null);
              setQuery(e.target.value);
            }}
          />
          {!selected && query && (
            <div className="absolute top-full z-10 mt-1 max-h-56 w-full overflow-auto rounded-md border border-border bg-popover shadow-md">
              {(candidates ?? []).map((c) => (
                <button
                  key={c.id}
                  className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-accent"
                  onClick={() => setSelected(c)}
                >
                  <KindBadge kind={c.kind} />
                  {c.name}
                </button>
              ))}
            </div>
          )}
        </div>
        <Select value={String(depth)} onValueChange={(v) => setDepth(Number(v))}>
          <SelectTrigger className="w-32">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {[1, 2, 3, 4, 5, 6, 8, 10].map((d) => (
              <SelectItem key={d} value={String(d)}>
                depth {d}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="flex items-center gap-2">
          <Checkbox
            id="contains"
            checked={includeContains}
            onCheckedChange={(v) => setIncludeContains(v === true)}
          />
          <Label htmlFor="contains" className="text-sm font-normal">
            include contains (site/provider outage)
          </Label>
        </div>
      </div>

      {selected && isFetching && (
        <p className="text-sm text-muted-foreground">Computing blast radius…</p>
      )}

      {selected && impact && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Zap className="size-4 text-amber-500" />
              Blast radius of{" "}
              <Link
                to="/resources/$id"
                params={{ id: selected.id }}
                className="font-semibold hover:underline"
              >
                {selected.name}
              </Link>
            </CardTitle>
            <CardDescription>
              {(impact.nodes ?? []).length} resource
              {(impact.nodes ?? []).length === 1 ? "" : "s"} potentially affected
              {impact.truncated ? " (truncated — partial set)" : ""}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-wrap gap-1">
              {(impact.kinds ?? []).map((k) => (
                <Badge key={k} variant="secondary" className="font-mono text-xs">
                  {k}
                </Badge>
              ))}
            </div>
            <div className="space-y-1.5">
              {(impact.nodes ?? []).map((n) => (
                <div
                  key={n.resource.id}
                  className="flex items-center gap-3 rounded-md border border-border px-3 py-2 text-sm"
                  style={{ marginLeft: `${Math.min(n.depth, 5) * 16}px` }}
                >
                  <Badge variant="outline" className="font-mono text-xs">
                    d{n.depth}
                  </Badge>
                  <KindBadge kind={n.resource.kind} />
                  <Link
                    to="/resources/$id"
                    params={{ id: n.resource.id }}
                    className="font-medium hover:underline"
                  >
                    {n.resource.name}
                  </Link>
                  <StatusBadge status={n.resource.status} />
                  <span className="flex-1" />
                  {n.via && <span className="text-xs text-muted-foreground">via {n.via}</span>}
                </div>
              ))}
              {(impact.nodes ?? []).length === 0 && (
                <p className="py-6 text-center text-sm text-muted-foreground">
                  Nothing depends on {selected.name} — safe to change or retire.
                </p>
              )}
            </div>
            <div className="rounded-md bg-muted p-3 text-xs text-muted-foreground">
              <div className="mb-1 font-medium uppercase tracking-wide">Assumptions</div>
              <ul className="list-disc space-y-0.5 pl-4">
                {(impact.assumptions ?? []).map((a) => (
                  <li key={a}>{a}</li>
                ))}
              </ul>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
