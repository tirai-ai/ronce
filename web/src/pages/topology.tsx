import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import {
  Background,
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
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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
}>;

type LNode = Node<{ label: string }>;

function ResourceNode({ data, selected }: NodeProps<RNode>) {
  return (
    <div
      className={cn(
        "w-48 rounded-lg border bg-card px-3 py-2 shadow-sm",
        selected ? "border-primary ring-2 ring-primary/30" : "border-border",
      )}
    >
      <Handle type="target" position={Position.Left} className="!bg-muted-foreground" />
      <Handle type="source" position={Position.Right} className="!bg-muted-foreground" />
      <div className="truncate text-sm font-medium">{data.label}</div>
      <div className="mt-1 flex gap-1">
        <KindBadge kind={data.kind} />
        <StatusBadge status={data.status} />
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

  return (
    <div className="flex h-[calc(100vh-3rem)] flex-col space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">Topology</h1>
          <p className="text-sm text-muted-foreground">
            {(data?.nodes ?? []).length} nodes · {(data?.edges ?? []).length} edges
            {data?.truncated ? " · truncated at limit" : ""}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Select value={view} onValueChange={(v) => setView(v as "flow" | "layers")}>
            <SelectTrigger className="w-32">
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
            <SelectTrigger className="w-52">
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
            <SelectTrigger className="w-44">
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
            <SelectTrigger className="w-32" disabled={!root}>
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
        </div>
      </div>
      {view === "layers" && (
        <div className="flex items-center gap-1.5">
          <span className="mr-1 text-xs text-muted-foreground">bands:</span>
          {LAYER_ORDER.map((l) => (
            <Badge
              key={l}
              variant={visible.has(l) ? "default" : "outline"}
              className="cursor-pointer font-mono text-xs select-none"
              onClick={() => toggleLayer(l)}
            >
              {l}
            </Badge>
          ))}
        </div>
      )}
      {isLoading ? (
        <Skeleton className="flex-1" />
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
  const navigate = useNavigate();
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [selected, setSelected] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    const ns: RNode[] = (topology.nodes ?? []).map((n) => ({
      id: n.id,
      type: "resource",
      position: { x: 0, y: 0 },
      data: { label: n.name, kind: n.kind, status: n.status },
    }));
    const ids = new Set(ns.map((n) => n.id));
    const es: Edge[] = (topology.edges ?? [])
      .filter((e) => ids.has(e.source_id) && ids.has(e.target_id))
      .map((e) => ({
        id: e.id || `${e.source_id}->${e.target_id}:${e.kind}`,
        source: e.source_id,
        target: e.target_id,
        label: e.kind,
        labelStyle: { fontSize: 10 },
        animated: e.kind === "depends_on",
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

  return (
    <div className="flex min-h-0 flex-1 gap-4">
      <div className="min-w-0 flex-1 rounded-lg border border-border">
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
          <Background gap={24} />
          <MiniMap pannable zoomable className="!bg-card" />
          <Controls />
        </ReactFlow>
      </div>
      {selectedNode && (
        <Card className="w-72 shrink-0 self-start">
          <CardHeader className="pb-2">
            <CardTitle className="truncate text-base">{selectedNode.name}</CardTitle>
            <div className="flex gap-1">
              <KindBadge kind={selectedNode.kind} />
              <StatusBadge status={selectedNode.status} />
              {kindLayer.get(selectedNode.kind) && (
                <Badge variant="secondary" className="font-mono text-[10px]">
                  {kindLayer.get(selectedNode.kind)}
                </Badge>
              )}
            </div>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <div className="text-xs text-muted-foreground">
              {selectedNode.environment || "—"} · {selectedNode.owner || "no owner"}
            </div>
            <Button
              size="sm"
              variant="outline"
              className="w-full"
              onClick={() => navigate({ to: "/resources/$id", params: { id: selectedNode.id } })}
            >
              Open details
            </Button>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
