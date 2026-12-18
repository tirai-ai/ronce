import { useRef } from "react";
import { Add01Icon, Cancel01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

export type PropPair = { id: number; key: string; value: string };

export function propsToPairs(obj: Record<string, unknown> | undefined): PropPair[] {
  return Object.entries(obj ?? {}).map(([key, v], i) => ({
    id: i,
    key,
    value: typeof v === "string" ? v : JSON.stringify(v),
  }));
}

export function pairsToProps(pairs: PropPair[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const { key, value } of pairs) {
    const k = key.trim();
    if (!k) continue;
    try {
      out[k] = JSON.parse(value);
    } catch {
      out[k] = value;
    }
  }
  return out;
}

export function PropertiesEditor({
  pairs,
  onChange,
}: {
  pairs: PropPair[];
  onChange: (pairs: PropPair[]) => void;
}) {
  const nextId = useRef(pairs.reduce((m, p) => Math.max(m, p.id + 1), 0));
  const update = (id: number, patch: Partial<PropPair>) =>
    onChange(pairs.map((p) => (p.id === id ? { ...p, ...patch } : p)));

  return (
    <div className="space-y-2">
      {pairs.map((p) => (
        <div key={p.id} className="flex items-center gap-2">
          <Input
            className="font-mono text-xs"
            placeholder="key"
            value={p.key}
            onChange={(e) => update(p.id, { key: e.target.value })}
          />
          <Input
            className="font-mono text-xs"
            placeholder="value — 8, true, or JSON for non-strings"
            value={p.value}
            onChange={(e) => update(p.id, { value: e.target.value })}
          />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-8 shrink-0"
            onClick={() => onChange(pairs.filter((x) => x.id !== p.id))}
          >
            <HugeiconsIcon
              icon={Cancel01Icon}
              strokeWidth={2}
              className="size-3.5 text-muted-foreground"
            />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="gap-1.5"
        onClick={() => onChange([...pairs, { id: nextId.current++, key: "", value: "" }])}
      >
        <HugeiconsIcon icon={Add01Icon} strokeWidth={2} className="size-3.5" /> Add property
      </Button>
    </div>
  );
}
