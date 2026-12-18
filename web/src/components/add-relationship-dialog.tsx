import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Add01Icon,
  ArrowDown01Icon,
  ArrowUpDownIcon,
  Cancel01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { toast } from "sonner";
import { KindBadge } from "@/components/badges";
import { pairsToProps, type PropPair } from "@/components/properties-editor";
import { Button } from "@/components/ui/button";
import { RelationshipPropertiesEditor } from "@/components/relationship-properties-editor";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { api, ApiError, qs } from "@/lib/api";
import type { EdgeRules, Kind, Page, Resource } from "@/lib/types";

export function AddRelationshipDialog({
  resource,
  open,
  onOpenChange,
  presetKind = "depends_on",
  presetOther = null,
  showTrigger = true,
}: {
  resource: Resource;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  presetKind?: string;
  presetOther?: Resource | null;
  showTrigger?: boolean;
}) {
  const resourceId = resource.id;
  const searchRef = useRef<HTMLInputElement>(null);
  const qc = useQueryClient();
  const [direction, setDirection] = useState<"out" | "in">("out");
  const [kind, setKind] = useState(presetKind);
  useEffect(() => {
    if (open) setKind(presetKind);
  }, [open, presetKind]);
  const [otherQuery, setOtherQuery] = useState("");
  const [other, setOther] = useState<Resource | null>(presetOther);
  const [properties, setProperties] = useState<PropPair[]>([]);

  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });
  const { data: rules } = useQuery({
    queryKey: ["edge-rules"],
    queryFn: async () => (await api.get<{ data: EdgeRules }>("/edge-rules")).data,
    staleTime: 60_000,
  });

  // Kinds the "other" side may have, given direction + selected edge kind.
  // undefined = unconstrained; [] = nothing valid.
  const allowedKinds = useMemo(() => {
    const m = rules?.[kind];
    if (!m) return undefined;
    if (direction === "out") return m[resource.kind] ?? [];
    return Object.entries(m)
      .filter(([, tgts]) => tgts.includes(resource.kind))
      .map(([s]) => s);
  }, [rules, kind, direction, resource.kind]);

  const edgeAllows = (otherKind: string, k = kind) => {
    const m = rules?.[k];
    if (!m) return true;
    return direction === "out"
      ? (m[resource.kind] ?? []).includes(otherKind)
      : (m[otherKind] ?? []).includes(resource.kind);
  };

  const { data: candidates } = useQuery({
    queryKey: ["rel-candidates", otherQuery],
    queryFn: async () =>
      (await api.get<Page<Resource>>("/resources" + qs({ q: otherQuery, limit: 20 }))).data,
    enabled: open,
  });

  const create = useMutation({
    mutationFn: () => {
      const props = pairsToProps(properties);
      return api.post("/relationships", {
        source_id: direction === "out" ? resourceId : other!.id,
        target_id: direction === "out" ? other!.id : resourceId,
        kind,
        ...(Object.keys(props).length > 0 ? { properties: props } : {}),
      });
    },
    onSuccess: () => {
      toast.success("relationship created");
      qc.invalidateQueries({ queryKey: ["neighbors"] });
      qc.invalidateQueries({ queryKey: ["blast-radius"] });
      qc.invalidateQueries({ queryKey: ["topology"] });
      qc.invalidateQueries({ queryKey: ["gaps"] });
      qc.invalidateQueries({ queryKey: ["dashboard"] });
      onOpenChange(false);
      setOther(null);
      setOtherQuery("");
      setProperties([]);
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "create failed"),
  });

  const selfCard = (
    <div className="flex min-w-0 items-center gap-2 rounded-xl border border-indigo-500/30 bg-indigo-500/[0.07] px-3 py-2.5">
      <span className="shrink-0">
        <KindBadge kind={resource.kind} />
      </span>
      <span className="truncate text-sm font-semibold">{resource.name}</span>
    </div>
  );

  const otherSlot = other ? (
    <div className="flex min-w-0 items-center gap-2 rounded-xl border border-border bg-muted/40 px-3 py-2.5">
      <span className="shrink-0">
        <KindBadge kind={other.kind} />
      </span>
      <span className="truncate text-sm font-semibold">{other.name}</span>
      <button
        className="ml-auto shrink-0 text-muted-foreground transition hover:text-foreground"
        aria-label="Change resource"
        onClick={() => setOther(null)}
      >
        <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} className="size-3.5" />
      </button>
    </div>
  ) : (
    <button
      className="flex min-w-0 items-center justify-center rounded-xl border border-dashed border-border px-3 py-2.5 text-sm text-muted-foreground transition hover:border-indigo-500/50 hover:text-foreground"
      onClick={() => searchRef.current?.focus()}
    >
      <span className="truncate">pick a resource…</span>
    </button>
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {showTrigger && (
        <DialogTrigger asChild>
          <Button size="sm" variant="outline" className="gap-1.5">
            <HugeiconsIcon icon={Add01Icon} strokeWidth={2} className="size-3.5" /> Add
          </Button>
        </DialogTrigger>
      )}
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add relationship</DialogTitle>
          <DialogDescription>
            Build the edge, then pick the other side. Each relationship kind only accepts certain
            source→target kinds; the picker below filters to valid targets.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          {/* Edge sentence: this ↓ kind ↓ other (flip swaps direction) */}
          <div className="flex flex-col">
            {direction === "out" ? selfCard : otherSlot}
            <div className="relative h-16 w-full">
              <div className="absolute inset-y-0 left-1/2 w-px -translate-x-1/2 bg-border" />
              <HugeiconsIcon
                icon={ArrowDown01Icon}
                strokeWidth={2}
                className="absolute bottom-0 left-1/2 size-3.5 -translate-x-1/2 translate-y-1/2 text-muted-foreground"
              />
              <div className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2">
                <Select
                  value={kind}
                  onValueChange={(v) => {
                    setKind(v);
                    if (!presetOther && other && !edgeAllows(other.kind, v)) setOther(null);
                  }}
                >
                  <SelectTrigger
                    size="sm"
                    style={{ backgroundColor: "var(--card)" }}
                    className="relative w-auto max-w-36 gap-1.5 rounded-full border-indigo-500/40 px-3 font-mono text-[11px] text-indigo-500 shadow-none hover:border-indigo-500/60 [&_svg]:size-3"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {(relKinds ?? []).map((k) => (
                      <SelectItem key={k.name} value={k.name}>
                        {k.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <Button
                variant="ghost"
                size="icon"
                className="absolute top-1/2 right-0 size-7 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                title="Flip direction"
                onClick={() => setDirection((d) => (d === "out" ? "in" : "out"))}
              >
                <HugeiconsIcon icon={ArrowUpDownIcon} strokeWidth={2} className="size-3.5" />
              </Button>
            </div>
            {direction === "out" ? otherSlot : selfCard}
          </div>

          {allowedKinds && allowedKinds.length > 0 && !other && (
            <p className="font-mono text-[10px] text-muted-foreground">
              accepts: {allowedKinds.join(", ")}
            </p>
          )}
          {allowedKinds?.length === 0 && (
            <p className="font-mono text-[10px] text-amber-500">
              {resource.kind} cannot be a {direction === "out" ? "source" : "target"} of {kind} —
              flip direction or pick another kind.
            </p>
          )}
          {other && allowedKinds?.length !== 0 && !edgeAllows(other.kind) && (
            <p className="font-mono text-[10px] text-amber-500">
              {kind} does not allow this source→target combination. Flip direction or pick another
              kind.
            </p>
          )}
          {!other && allowedKinds?.length !== 0 && (
            <div className="space-y-1.5">
              <Input
                ref={searchRef}
                placeholder="Search by name…"
                value={otherQuery}
                onChange={(e) => setOtherQuery(e.target.value)}
              />
              <div className="max-h-40 overflow-auto rounded-md border border-border">
                {(candidates ?? [])
                  .filter((c) => c.id !== resourceId)
                  .filter((c) => !allowedKinds || allowedKinds.includes(c.kind))
                  .map((c) => (
                    <button
                      key={c.id}
                      className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-accent"
                      onClick={() => setOther(c)}
                    >
                      <KindBadge kind={c.kind} />
                      <span>{c.name}</span>
                    </button>
                  ))}
              </div>
            </div>
          )}

          <div className="space-y-1.5">
            <Label>Properties (optional)</Label>
            <RelationshipPropertiesEditor kind={kind} pairs={properties} onChange={setProperties} />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            disabled={!other || !edgeAllows(other.kind) || create.isPending}
            onClick={() => create.mutate()}
          >
            Create edge
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
