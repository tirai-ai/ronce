import {
  scratchpadToneClasses,
  toneOf,
  type ScratchpadDocument,
  type ScratchpadLegendItem,
  type ScratchpadPanel,
  type ScratchpadTone,
} from "@/lib/scratchpad-types";
import { cn } from "@/lib/utils";

function autoLegend(document: ScratchpadDocument): ScratchpadLegendItem[] {
  const items: ScratchpadLegendItem[] = [];
  const seen = new Set<string>();
  const add = (item: ScratchpadLegendItem) => {
    const key = `${item.symbol}:${item.tone}:${item.label}`;
    if (seen.has(key)) return;
    seen.add(key);
    items.push(item);
  };
  for (const node of document.nodes) {
    const tone = toneOf(node.tone);
    add({ label: `${tone} component`, symbol: "node", tone });
  }
  for (const edge of document.edges ?? []) {
    const tone = toneOf(edge.tone ?? "cyan");
    add({ label: `${tone} ${edge.type.replace("_", " ")}`, symbol: "edge", tone });
  }
  for (const zone of document.zones ?? []) {
    add({
      label: zone.type === "trust_boundary" ? "trust boundary" : `${zone.type} boundary`,
      symbol: "boundary",
      tone: toneOf(zone.tone ?? "amber"),
    });
  }
  for (const annotation of document.annotations ?? []) {
    add({
      label: annotation.type,
      symbol: "note",
      tone: toneOf(
        annotation.tone ??
          (annotation.type === "warning" || annotation.type === "risk" ? "rose" : "amber"),
      ),
    });
  }
  return items.slice(0, 12);
}

function LegendSwatch({ item }: { item: ScratchpadLegendItem }) {
  const tone = scratchpadToneClasses[toneOf(item.tone)];
  if (item.symbol === "edge") {
    return <span className={cn("h-0.5 w-6 rounded-full", tone.dot)} />;
  }
  if (item.symbol === "boundary") {
    return <span className={cn("h-3.5 w-6 rounded-sm border border-dashed", tone.border)} />;
  }
  if (item.symbol === "note") {
    return <span className={cn("h-3.5 w-4 rounded-sm border border-dashed", tone.border)} />;
  }
  return <span className={cn("h-3.5 w-5 rounded-md border", tone.card)} />;
}

export function ScratchpadLegend({ document }: { document: ScratchpadDocument }) {
  const items =
    document.legend?.mode === "custom" ? (document.legend.items ?? []) : autoLegend(document);
  if (items.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-border px-5 py-3">
      <span className="font-mono text-[10px] font-semibold uppercase tracking-widest text-muted-foreground">
        legend
      </span>
      {items.map((item, i) => (
        <span key={i} className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <LegendSwatch item={item} />
          {item.label}
        </span>
      ))}
    </div>
  );
}

function panelTone(toneName: ScratchpadTone | undefined) {
  return scratchpadToneClasses[toneOf(toneName)];
}

export function ScratchpadPanels({ panels }: { panels: ScratchpadPanel[] }) {
  if (panels.length === 0) return null;
  return (
    <div className="grid gap-3 border-t border-border px-5 py-4 md:grid-cols-2 xl:grid-cols-3">
      {panels.map((panel) => {
        const tone = panelTone(panel.tone ?? "neutral");
        return (
          <section key={panel.id} className={cn("rounded-xl border bg-card p-3.5", tone.border)}>
            <div className="flex items-center gap-2">
              <span className={cn("size-2 rounded-full", tone.dot)} />
              <h3
                className={cn(
                  "font-mono text-[10px] font-semibold uppercase tracking-widest",
                  tone.text,
                )}
              >
                {panel.title}
              </h3>
            </div>
            <ul className="mt-2.5 space-y-1.5">
              {panel.bullets.map((bullet, i) => (
                <li key={i} className="flex gap-2 text-[11px] leading-4 text-muted-foreground">
                  <span className={cn("mt-1.5 size-1 shrink-0 rounded-full", tone.dot)} />
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}
