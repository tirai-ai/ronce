import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useEdgesState,
  useNodesState,
  type Edge,
  type Node,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import ELK, { type ElkNode } from "elkjs/lib/elk.bundled.js";
import { KindBadge, StatusBadge } from "@/components/badges";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { api, qs } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { Kind, OSILayer, Page, Resource, TopologyResult } from "@/lib/types";

type RNode = Node<{
  label: string;
  kind: string;
  status: string;
  meta: string;
}>;

type LNode = Node<{ label: string }>;

const statusDot: Record<string, string> = {
  active: "bg-emerald-500",
  planned: "bg-sky-500",
  unknown: "bg-amber-500",
  retired: "bg-zinc-500",
};

function ResourceNode({ data, selected }: NodeProps<RNode>) {
  return (
    <div
      className={cn(
        "w-48 rounded-xl border bg-card p-3 text-left shadow-md transition",
        selected
          ? "border-indigo-500 shadow-lg ring-4 ring-indigo-500/15"
          : "border-border hover:border-indigo-500/60",
      )}
    >
      <Handle type="target" position={Position.Left} className="!bg-muted-foreground" />
      <Handle type="source" position={Position.Right} className="!bg-muted-foreground" />
      <div className="flex items-center justify-between">
        <span className="truncate text-sm font-semibold">{data.label}</span>
        <span
          className={cn("size-2 shrink-0 rounded-full", statusDot[data.status] ?? "bg-zinc-400")}
        />
      </div>
      <div className="mt-1.5 flex items-center gap-1.5">
        <KindBadge kind={data.kind} />
        {data.meta && (
          <span className="truncate font-mono text-[10px] text-muted-foreground">{data.meta}</span>
        )}
      </div>
    </div>
  );
}

function LayerLabelNode({ data }: NodeProps<LNode>) {
  return (
    <div className="w-44 px-2 py-1 font-mono text-xs uppercase tracking-widest text-muted-foreground">
      {data.label}
    </div>
  );
}

const nodeTypes = { resource: ResourceNode, layer: LayerLabelNode };
const elk = new ELK();

async function layout(nodes: RNode[], edges: Edge[]): Promise<{ nodes: Node[]; edges: Edge[] }> {
  const graph: ElkNode = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "RIGHT",
      "elk.layered.spacing.nodeNodeBetweenLayers": "80",
      "elk.spacing.nodeNode": "40",
    },
    children: nodes.map((n) => ({ id: n.id, width: 192, height: 64 })),
    edges: edges.map((e) => ({ id: e.id, sources: [e.source], targets: [e.target] })),
  };
  const result = await elk.layout(graph);
  const pos = new Map((result.children ?? []).map((c) => [c.id, c]));
  return {
    nodes: nodes.map((n) => ({
      ...n,
      position: { x: pos.get(n.id)?.x ?? 0, y: pos.get(n.id)?.y ?? 0 },
    })),
    edges,
  };
}

const LAYER_ORDER: OSILayer[] = ["L7", "L4", "L3", "infra"];
const LAYER_TITLES: Record<OSILayer, string> = {
  L7: "L7 · application",
  L4: "L4 · transport",
  L3: "L3 · network",
  infra: "infra · physical/org",
};

// layerLayout stacks nodes into OSI bands (L7 top → infra bottom) in a
// deterministic name-sorted grid — edges still render across bands.
function layerLayout(
  nodes: RNode[],
  edges: Edge[],
  kindLayer: Map<string, OSILayer>,
  visible: Set<OSILayer>,
): { nodes: Node[]; edges: Edge[] } {
  const bandOf = (n: RNode) => kindLayer.get(n.data.kind) ?? "infra";
  const kept = nodes.filter((n) => visible.has(bandOf(n)));
  const keptIds = new Set(kept.map((n) => n.id));
  const out: Node[] = [];
  const W = 192,
    H = 64,
    GAP_X = 40,
    GAP_Y = 36,
    COLS = 5,
    LABEL_W = 200;
  let y = 0;
  for (const layer of LAYER_ORDER) {
    if (!visible.has(layer)) continue;
    const band = kept
      .filter((n) => bandOf(n) === layer)
      .toSorted((a, b) => a.data.label.localeCompare(b.data.label));
    if (band.length === 0) continue;
    out.push({
      id: `band-${layer}`,
      type: "layer",
      position: { x: 8, y: y + 24 },
      data: { label: LAYER_TITLES[layer] },
      draggable: false,
      selectable: false,
    } as Node);
    band.forEach((n, i) => {
      const col = i % COLS;
      const row = Math.floor(i / COLS);
      n.position = { x: LABEL_W + col * (W + GAP_X), y: y + row * (H + GAP_Y) };
      out.push(n);
    });
    y += Math.ceil(band.length / COLS) * (H + GAP_Y) + 56;
  }
  return {
    nodes: out,
    edges: edges.filter((e) => keptIds.has(e.source) && keptIds.has(e.target)),
  };
}

const edgeSwatch: Record<string, string> = {
  depends_on: "bg-indigo-500",
  backed_up_by: "bg-emerald-500",
};

export function TopologyPage() {
  const [edgeKind, setEdgeKind] = useState("");
  const [depth, setDepth] = useState(3);
  const [root, setRoot] = useState("");
  const [view, setView] = useState<"flow" | "layers">("flow");
  const [visible, setVisible] = useState<Set<OSILayer>>(new Set(LAYER_ORDER));

  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });

  const { data: resKinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  const kindLayer = useMemo(() => {
    const m = new Map<string, OSILayer>();
    for (const k of resKinds ?? []) m.set(k.name, k.osi_layer ?? "infra");
    return m;
  }, [resKinds]);

  const { data: resources } = useQuery({
    queryKey: ["resources-all"],
    queryFn: async () => (await api.get<Page<Resource>>("/resources" + qs({ limit: 500 }))).data,
  });

  const { data, isLoading } = useQuery({
    queryKey: ["topology", edgeKind, depth, root],
    queryFn: async () =>
      (
        await api.get<{ data: TopologyResult }>(
          "/topology" +
            qs({ kinds: edgeKind || undefined, root: root || undefined, depth, limit: 500 }),
        )
      ).data,
  });

  const toggleLayer = (l: OSILayer) =>
    setVisible((prev) => {
      const next = new Set(prev);
      if (next.has(l)) next.delete(l);
      else next.add(l);
      return next;
    });

  const legendKinds = useMemo(
    () => [...new Set((data?.edges ?? []).map((e) => e.kind))].toSorted(),
    [data],
  );

  return (
    <div className="relative h-[calc(100dvh-3.5rem)] md:h-dvh">
      {isLoading ? (
        <Skeleton className="absolute inset-4" />
      ) : (
        <ReactFlowProvider>
          <FlowCanvas
            topology={data ?? { nodes: [], edges: [], truncated: false, depth }}
            view={view}
            kindLayer={kindLayer}
            visible={visible}
          />
        </ReactFlowProvider>
      )}

      {/* Floating top toolbar */}
      <div className="pointer-events-none absolute inset-x-4 top-4 z-10 flex flex-wrap items-start justify-between gap-3">
        <div className="pointer-events-auto flex max-w-full flex-wrap items-center gap-3 rounded-xl border border-border bg-card/90 px-4 py-2 shadow-lg backdrop-blur-md">
          <div>
            <h1 className="text-sm font-semibold">Topology</h1>
            <p className="font-mono text-[11px] text-muted-foreground">
              {(data?.nodes ?? []).length} nodes · {(data?.edges ?? []).length} edges
              {data?.truncated ? " · truncated" : ""}
            </p>
          </div>
          <div className="hidden h-6 w-px bg-border sm:block" />
          <Select value={view} onValueChange={(v) => setView(v as "flow" | "layers")}>
            <SelectTrigger size="sm" className="w-28 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="flow">Flow</SelectItem>
              <SelectItem value="layers">OSI layers</SelectItem>
            </SelectContent>
          </Select>
          <Select
            value={root || "__all__"}
            onValueChange={(v) => setRoot(v === "__all__" ? "" : v)}
          >
            <SelectTrigger size="sm" className="w-44 text-xs">
              <SelectValue placeholder="Focus root" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">Full graph</SelectItem>
              {(resources ?? []).map((r) => (
                <SelectItem key={r.id} value={r.id}>
                  {r.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={edgeKind || "__all__"}
            onValueChange={(v) => setEdgeKind(v === "__all__" ? "" : v)}
          >
            <SelectTrigger size="sm" className="w-36 text-xs">
              <SelectValue placeholder="Edge kind" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">All edge kinds</SelectItem>
              {(relKinds ?? []).map((k) => (
                <SelectItem key={k.name} value={k.name}>
                  {k.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={String(depth)} onValueChange={(v) => setDepth(Number(v))}>
            <SelectTrigger size="sm" className="w-28 font-mono text-xs" disabled={!root}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {[1, 2, 3, 4, 5].map((d) => (
                <SelectItem key={d} value={String(d)}>
                  depth {d}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {view === "layers" && (
            <div className="flex items-center gap-1.5">
              {LAYER_ORDER.map((l) => (
                <Badge
                  key={l}
                  variant={visible.has(l) ? "default" : "outline"}
                  className="cursor-pointer font-mono text-[10px] select-none"
                  onClick={() => toggleLayer(l)}
                >
                  {l}
                </Badge>
              ))}
            </div>
          )}
        </div>

        <div className="pointer-events-auto hidden items-center gap-2 rounded-xl border border-border bg-card/90 px-3 py-2 font-mono text-[11px] text-muted-foreground shadow-lg backdrop-blur-md sm:flex">
          {legendKinds.map((k) => (
            <span key={k} className="flex items-center gap-1.5">
              <span className={cn("h-0.5 w-4", edgeSwatch[k] ?? "bg-zinc-400")} />
              {k}
            </span>
          ))}
          {legendKinds.length === 0 && <span>no edges</span>}
        </div>
      </div>
    </div>
  );
}

function FlowCanvas({
  topology,
  view,
  kindLayer,
  visible,
}: {
  topology: TopologyResult;
  view: "flow" | "layers";
  kindLayer: Map<string, OSILayer>;
  visible: Set<OSILayer>;
}) {
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [selected, setSelected] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    const ns: RNode[] = (topology.nodes ?? []).map((n) => ({
      id: n.id,
      type: "resource",
      position: { x: 0, y: 0 },
      data: { label: n.name, kind: n.kind, status: n.status, meta: n.environment },
    }));
    const ids = new Set(ns.map((n) => n.id));
    const es: Edge[] = (topology.edges ?? [])
      .filter((e) => ids.has(e.source_id) && ids.has(e.target_id))
      .map((e) => ({
        id: e.id || `${e.source_id}->${e.target_id}:${e.kind}`,
        source: e.source_id,
        target: e.target_id,
        label: e.kind,
        labelStyle: { fontSize: 10, fontFamily: "JetBrains Mono, monospace" },
        labelBgStyle: { fill: "transparent" },
        animated: e.kind === "depends_on",
        style:
          e.kind === "depends_on"
            ? { stroke: "#6366f1", strokeWidth: 2 }
            : e.kind === "backed_up_by"
              ? { stroke: "#10b981" }
              : undefined,
      }));
    const apply = (g: { nodes: Node[]; edges: Edge[] }) => {
      if (!alive) return;
      setNodes(g.nodes);
      setEdges(g.edges);
    };
    if (view === "layers") {
      apply(layerLayout(ns, es, kindLayer, visible));
    } else {
      layout(ns, es).then(apply);
    }
    return () => {
      alive = false;
    };
  }, [topology, view, kindLayer, visible, setNodes, setEdges]);

  const onNodeClick = useCallback((_: unknown, node: Node) => {
    if (node.type === "resource") setSelected(node.id);
  }, []);

  const selectedNode = useMemo(
    () => (topology.nodes ?? []).find((n) => n.id === selected),
    [topology, selected],
  );

  const selectedEdgeCount = useMemo(
    () =>
      selected
        ? (topology.edges ?? []).filter((e) => e.source_id === selected || e.target_id === selected)
            .length
        : 0,
    [topology, selected],
  );

  return (
    <div className="relative h-full w-full">
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        onNodeClick={onNodeClick}
        onPaneClick={() => setSelected(null)}
        fitView
        proOptions={{ hideAttribution: true }}
      >
        <Background variant={BackgroundVariant.Dots} gap={24} />
        <MiniMap pannable zoomable position="bottom-right" className="!bg-card" />
        <Controls position="bottom-left" />
      </ReactFlow>

      {/* Floating inspector */}
      {selectedNode && (
        <div className="absolute top-24 right-4 bottom-4 z-10 flex w-72 flex-col justify-between overflow-auto rounded-2xl border border-border bg-card/95 p-5 shadow-2xl backdrop-blur-md">
          <div className="space-y-4">
            <div className="flex items-start justify-between gap-2">
              <div>
                <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
                  Selected node
                </div>
                <h2 className="mt-0.5 truncate text-base font-semibold">{selectedNode.name}</h2>
              </div>
              <StatusBadge status={selectedNode.status} />
            </div>
            <div className="flex flex-wrap gap-1.5">
              <KindBadge kind={selectedNode.kind} />
              {selectedNode.environment && (
                <Badge variant="secondary" className="font-mono text-xs font-normal">
                  {selectedNode.environment}
                </Badge>
              )}
              {kindLayer.get(selectedNode.kind) && (
                <Badge variant="secondary" className="font-mono text-[10px] font-normal">
                  {kindLayer.get(selectedNode.kind)}
                </Badge>
              )}
            </div>
            <div className="space-y-2 border-t border-border pt-3 text-xs">
              <div className="flex justify-between">
                <span className="text-muted-foreground">Owner</span>
                <span className="font-medium">{selectedNode.owner || "—"}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Connections</span>
                <span className="font-mono">{selectedEdgeCount} edges</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Criticality</span>
                <span
                  className={cn(
                    "font-mono",
                    selectedNode.criticality === "high" && "text-amber-500",
                  )}
                >
                  {selectedNode.criticality || "—"}
                </span>
              </div>
            </div>
          </div>
          <div className="mt-4 space-y-2">
            <Button variant="outline" size="sm" className="w-full" asChild>
              <Link to="/impact" search={{ resource: selectedNode.id }}>
                Analyze blast radius
              </Link>
            </Button>
            <Button size="sm" className="w-full" asChild>
              <Link to="/resources/$id" params={{ id: selectedNode.id }}>
                Open resource details →
              </Link>
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
