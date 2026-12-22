export type ScratchpadTone = "neutral" | "cyan" | "emerald" | "purple" | "amber" | "rose";
export type ScratchpadTextTone = ScratchpadTone | "muted" | "accent";

export interface ScratchpadMeta {
  title: string;
  subtitle?: string;
  footer?: string;
}

export interface ScratchpadZone {
  id: string;
  type: "host" | "network" | "trust_boundary" | "group";
  label: string;
  description?: string;
  tone?: ScratchpadTone;
  style?: "solid" | "dashed";
}

export interface ScratchpadTextLine {
  text: string;
  tone?: ScratchpadTextTone;
}

export interface ScratchpadPlacement {
  region?: "auto" | "top" | "bottom" | "left" | "right" | "center";
  order?: number;
}

export interface ScratchpadNode {
  id: string;
  type: "actor" | "process" | "service" | "database" | "state" | "artifact" | "external" | "note";
  title: string;
  subtitle?: string;
  zone?: string;
  tone?: ScratchpadTone;
  details?: ScratchpadTextLine[];
  placement?: ScratchpadPlacement;
}

export interface ScratchpadEdge {
  id: string;
  source: string;
  target: string;
  type: "request" | "dependency" | "data" | "filesystem" | "control" | "reference";
  label?: string;
  sublabel?: string;
  protocol?: string;
  transport?: "tcp" | "udp" | "unix" | "ipc" | "internal";
  port?: number;
  tone?: ScratchpadTone;
  dashed?: boolean;
  direction?: "forward" | "bidirectional";
}

export interface ScratchpadAnnotation {
  id: string;
  type: "note" | "warning" | "decision" | "assumption" | "risk";
  title?: string;
  body: string;
  zone?: string;
  tone?: ScratchpadTone;
  placement?: Omit<ScratchpadPlacement, "region"> & {
    region?: "auto" | "top" | "bottom" | "left" | "right";
  };
}

export interface ScratchpadPanel {
  id: string;
  title: string;
  tone?: ScratchpadTone;
  bullets: string[];
}

export interface ScratchpadLegendItem {
  label: string;
  symbol?: "node" | "edge" | "boundary" | "note";
  tone?: ScratchpadTone;
}

export interface ScratchpadLegend {
  mode: "auto" | "custom";
  items?: ScratchpadLegendItem[];
}

export interface ScratchpadPin {
  x: number;
  y: number;
}

export interface ScratchpadLayout {
  mode: "auto";
  pins?: Record<string, ScratchpadPin>;
}

export interface ScratchpadDocument {
  schema_version: 1;
  meta: ScratchpadMeta;
  zones?: ScratchpadZone[];
  nodes: ScratchpadNode[];
  edges?: ScratchpadEdge[];
  annotations?: ScratchpadAnnotation[];
  panels?: ScratchpadPanel[];
  legend?: ScratchpadLegend;
  layout?: ScratchpadLayout;
}

export interface Scratchpad {
  id: string;
  title: string;
  document: ScratchpadDocument;
  source: string;
  created_by_actor_id: string;
  created_by_actor_type: string;
  created_by_actor_name: string;
  version: number;
  created_at: string;
  updated_at: string;
  archived_at?: string | null;
}

export interface ScratchpadSummary {
  id: string;
  title: string;
  source: string;
  created_by_actor_id: string;
  created_by_actor_type: string;
  created_by_actor_name: string;
  version: number;
  created_at: string;
  updated_at: string;
  archived_at?: string | null;
}

export interface ScratchpadLayoutResult {
  scratchpad: Scratchpad;
  dropped_pins?: string[];
  stale_base_version?: boolean;
}

export const scratchpadToneClasses: Record<
  ScratchpadTone,
  {
    card: string;
    soft: string;
    text: string;
    dot: string;
    stripe: string;
    border: string;
  }
> = {
  neutral: {
    card: "border-border bg-card",
    soft: "bg-zinc-500/10 border-zinc-500/30",
    text: "text-zinc-500 dark:text-zinc-400",
    dot: "bg-zinc-500",
    stripe: "border-l-zinc-500",
    border: "border-zinc-500/40",
  },
  cyan: {
    card: "border-cyan-500/50 bg-cyan-500/[0.07]",
    soft: "bg-cyan-500/10 border-cyan-500/30",
    text: "text-cyan-600 dark:text-cyan-400",
    dot: "bg-cyan-500",
    stripe: "border-l-cyan-500",
    border: "border-cyan-500/50",
  },
  emerald: {
    card: "border-emerald-500/50 bg-emerald-500/[0.07]",
    soft: "bg-emerald-500/10 border-emerald-500/30",
    text: "text-emerald-600 dark:text-emerald-400",
    dot: "bg-emerald-500",
    stripe: "border-l-emerald-500",
    border: "border-emerald-500/50",
  },
  purple: {
    card: "border-purple-500/50 bg-purple-500/[0.07]",
    soft: "bg-purple-500/10 border-purple-500/30",
    text: "text-purple-600 dark:text-purple-400",
    dot: "bg-purple-500",
    stripe: "border-l-purple-500",
    border: "border-purple-500/50",
  },
  amber: {
    card: "border-amber-500/50 bg-amber-500/[0.07]",
    soft: "bg-amber-500/10 border-amber-500/30",
    text: "text-amber-600 dark:text-amber-400",
    dot: "bg-amber-500",
    stripe: "border-l-amber-500",
    border: "border-amber-500/50",
  },
  rose: {
    card: "border-rose-500/50 bg-rose-500/[0.07]",
    soft: "bg-rose-500/10 border-rose-500/30",
    text: "text-rose-600 dark:text-rose-400",
    dot: "bg-rose-500",
    stripe: "border-l-rose-500",
    border: "border-rose-500/50",
  },
};

export function toneOf(tone: string | undefined): ScratchpadTone {
  return tone && tone in scratchpadToneClasses ? (tone as ScratchpadTone) : "neutral";
}

export function textToneClass(tone: ScratchpadTextTone | undefined): string {
  switch (tone) {
    case "muted":
      return "text-muted-foreground";
    case "accent":
      return "text-indigo-500 dark:text-indigo-400";
    case undefined:
    case "neutral":
      return "text-foreground/80";
    default:
      return scratchpadToneClasses[tone].text;
  }
}
